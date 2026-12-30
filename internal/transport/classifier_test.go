package transport_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/transport"
)

func TestParseADFullUUIDs(t *testing.T) {
	// AD 0x09 "ELK-BLEDOM", AD 0x03 16-bit 0xFFF0, AD 0x07 128-bit 00010203-0405-0607-0809-0a0b0c0d1910
	rec := []byte{
		0x0B, 0x09, 'E', 'L', 'K', '-', 'B', 'L', 'E', 'D', 'O', 'M',
		0x03, 0x03, 0xF0, 0xFF,
		0x11, 0x07, 0x10, 0x19, 0x0D, 0x0C, 0x0B, 0x0A, 0x09, 0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01, 0x00,
	}
	name, _, _, uuids := transport.ParseADFull(rec)
	if name != "ELK-BLEDOM" {
		t.Fatalf("expected name ELK-BLEDOM, got %q", name)
	}
	if len(uuids) != 2 || uuids[0] != "fff0" || uuids[1] != "00010203-0405-0607-0809-0a0b0c0d1910" {
		t.Fatalf("unexpected service UUIDs: %+v", uuids)
	}
}

func TestClassifyUnknownDeviceSignatures(t *testing.T) {
	cases := []struct {
		name      string
		adv       *model.AdvInfoDiag
		gatt      *model.GattTree
		info      *model.DiagDeviceInfo
		wantSub   string
		wantConf  string
		wantProbe string
	}{
		{
			name:      "ELK-BLEDOM prefix + 0xFFF0",
			adv:       &model.AdvInfoDiag{Name: "ELK-BLEDOM0C", ServiceUUIDs: []string{"fff0"}},
			wantSub:   "ELK-BLEDOM",
			wantConf:  "high",
			wantProbe: "elk_bledom",
		},
		{
			name:      "Zengge company + 0xFFFF",
			adv:       &model.AdvInfoDiag{Name: "LEDnetWF1234", CompanyID: "0x5A53"},
			wantSub:   "Zengge",
			wantConf:  "high",
			wantProbe: "zengge",
		},
		{
			name:      "BanlanX company 0x5053",
			adv:       &model.AdvInfoDiag{Name: "SP630E", CompanyID: "0x5053"},
			wantSub:   "BanlanX",
			wantConf:  "high",
			wantProbe: "banlanx",
		},
		{
			name:      "Triones GATT 0xFFD5/0xFFD9",
			adv:       &model.AdvInfoDiag{Name: "Triones-A1B2"},
			gatt:      &model.GattTree{Services: []model.GattService{{UUID: "ffd5", Chars: []model.GattChar{{UUID: "ffd9", Props: []string{"W"}}}}}},
			wantSub:   "Triones",
			wantConf:  "high",
			wantProbe: "triones",
		},
		{
			name:      "MagicHome 0xFFE5/0xFFE9",
			gatt:      &model.GattTree{Services: []model.GattService{{UUID: "ffe5", Chars: []model.GattChar{{UUID: "ffe9", Props: []string{"WNR"}}}}}},
			wantSub:   "MagicHome",
			wantConf:  "high",
			wantProbe: "magichome",
		},
		{
			name:     "Govee BLE",
			adv:      &model.AdvInfoDiag{Name: "Govee_H6159_1A2B"},
			wantSub:  "Govee",
			wantConf: "high",
		},
		{
			name:     "Tuya BLE",
			adv:      &model.AdvInfoDiag{CompanyID: "0x07D0", ServiceUUIDs: []string{"fd50"}},
			wantSub:  "Tuya",
			wantConf: "high",
		},
		{
			name:      "Star Lighting LenzeTech",
			info:      &model.DiagDeviceInfo{Manufacturer: "LenzeTech", ModelNumber: "ST17H66"},
			wantSub:   "Star Lighting",
			wantConf:  "high",
			wantProbe: "starlight",
		},
		{
			name:      "Telink chipset",
			adv:       &model.AdvInfoDiag{CompanyID: "0x0211"},
			wantSub:   "Telink",
			wantConf:  "medium",
			wantProbe: "elk_bledom",
		},
		{
			name:      "Jieli chipset",
			adv:       &model.AdvInfoDiag{CompanyID: "0x05D6"},
			wantSub:   "Jieli",
			wantConf:  "medium",
			wantProbe: "elk_bledom",
		},
		{
			name:      "Beken chipset",
			info:      &model.DiagDeviceInfo{Manufacturer: "Beken Corp"},
			wantSub:   "Beken",
			wantConf:  "medium",
			wantProbe: "elk_bledom",
		},
		{
			name:      "Generic writable char fallback",
			gatt:      &model.GattTree{Services: []model.GattService{{UUID: "1234", Chars: []model.GattChar{{UUID: "5678", Props: []string{"W"}}}}}},
			wantSub:   "с записью",
			wantConf:  "low",
			wantProbe: "elk_bledom",
		},
		{
			name:     "Completely unknown without writable chars",
			adv:      &model.AdvInfoDiag{CompanyID: "0x004C"},
			wantSub:  "Неизвестный контроллер",
			wantConf: "low",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := transport.ClassifyUnknownDevice(tc.adv, tc.gatt, tc.info)
			if !strings.Contains(got.GuessedFamily, tc.wantSub) {
				t.Errorf("GuessedFamily=%q, want substring %q", got.GuessedFamily, tc.wantSub)
			}
			if got.Confidence != tc.wantConf {
				t.Errorf("Confidence=%q, want %q", got.Confidence, tc.wantConf)
			}
			if tc.wantProbe != "" {
				found := false
				for _, p := range got.SuggestedProbes {
					if p == tc.wantProbe {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("SuggestedProbes=%v does not include %q", got.SuggestedProbes, tc.wantProbe)
				}
			}
		})
	}
}

func TestDiagProbesAndHexParser(t *testing.T) {
	probes := transport.DiagProbes()
	if len(probes) != 6 {
		t.Fatalf("expected 6 built-in probe families, got %d", len(probes))
	}
	for _, p := range probes {
		for _, act := range []string{"on", "red", "off"} {
			b, lbl, ok := transport.LookupDiagProbe(p.ID, act)
			if !ok || len(b) == 0 || lbl == "" {
				t.Errorf("LookupDiagProbe(%q, %q) failed: ok=%v len=%d lbl=%q", p.ID, act, ok, len(b), lbl)
			}
		}
	}

	got, err := transport.ParseHexPayload("0x7E:00-04,F0 00 01 FF 00 EF")
	if err != nil {
		t.Fatalf("ParseHexPayload valid failed: %v", err)
	}
	want := []byte{0x7E, 0x00, 0x04, 0xF0, 0x00, 0x01, 0xFF, 0x00, 0xEF}
	if !bytes.Equal(got, want) {
		t.Fatalf("got % X, want % X", got, want)
	}

	for _, bad := range []string{"", "   ", "ABC", "GG", strings.Repeat("AA", 513)} {
		if _, err := transport.ParseHexPayload(bad); err == nil {
			t.Errorf("ParseHexPayload(%q) unexpectedly succeeded", bad[:min(len(bad), 20)])
		}
	}

	if s := transport.PrintableASCII([]byte("ELK-Tech\x00\x00")); s != "ELK-Tech" {
		t.Errorf("PrintableASCII=%q, want ELK-Tech", s)
	}
	if s := transport.PrintableASCII([]byte{0x01, 0x02, 0xFF, 0xFE}); s != "" {
		t.Errorf("PrintableASCII binary=%q, want empty", s)
	}
}
