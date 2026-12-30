package transport

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mtrskeen/garland/internal/model"
)

func TestDeviceQueueCoalescingAndCommit(t *testing.T) {
	q := NewDeviceQueue(50 * time.Millisecond)
	defer q.Close()

	var (
		mu      sync.Mutex
		values  []int
		times   []time.Time
		ordered []string
	)

	// Burst 15 rapid non-commit slider inputs within a few milliseconds.
	for i := 1; i <= 15; i++ {
		v := i
		if err := q.EnqueueCoalesced(context.Background(), "brightness", false, func(context.Context) error {
			mu.Lock()
			values = append(values, v)
			times = append(times, time.Now())
			mu.Unlock()
			return nil
		}); err != nil {
			t.Fatalf("EnqueueCoalesced %d: %v", i, err)
		}
	}

	// Final commit=true must flush immediately with value 99.
	if err := q.EnqueueCoalesced(context.Background(), "brightness", true, func(context.Context) error {
		mu.Lock()
		values = append(values, 99)
		times = append(times, time.Now())
		mu.Unlock()
		return nil
	}); err != nil {
		t.Fatalf("commit failed: %v", err)
	}

	mu.Lock()
	gotVals := append([]int(nil), values...)
	mu.Unlock()
	if len(gotVals) == 0 || gotVals[len(gotVals)-1] != 99 {
		t.Fatalf("expected final committed value 99, got %v", gotVals)
	}
	if len(gotVals) > 4 {
		t.Fatalf("expected coalescing to drop intermediate burst writes, got %d writes: %v", len(gotVals), gotVals)
	}

	// Ordered commands must execute strictly FIFO and respect >= 50 ms spacing.
	for _, label := range []string{"power", "scene", "mic"} {
		lbl := label
		if err := q.EnqueueOrdered(context.Background(), func(context.Context) error {
			mu.Lock()
			ordered = append(ordered, lbl)
			times = append(times, time.Now())
			mu.Unlock()
			return nil
		}); err != nil {
			t.Fatalf("EnqueueOrdered %s: %v", lbl, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ordered) != 3 || ordered[0] != "power" || ordered[1] != "scene" || ordered[2] != "mic" {
		t.Fatalf("ordered commands out of sequence: %v", ordered)
	}
	if len(times) >= 3 {
		gap := times[len(times)-1].Sub(times[len(times)-2])
		if gap < 40*time.Millisecond {
			t.Fatalf("expected >= 50ms pacing between sequential writes, got %v", gap)
		}
	}
}

func TestClassifyBLEScanAllFamilies(t *testing.T) {
	// 1. Zengge Symphony
	name := "LEDnetWF010203"
	var zgRec []byte
	zgRec = append(zgRec, byte(len(name)+1), 0x09)
	zgRec = append(zgRec, []byte(name)...)
	mfr := make([]byte, 29)
	mfr[0], mfr[1], mfr[2], mfr[3] = 0x01, 0x5A, 0x53, 6
	mfr[10], mfr[11] = 0x00, 0xA3
	zgRec = append(zgRec, byte(len(mfr)+1), 0xFF)
	zgRec = append(zgRec, mfr...)

	dZg := ClassifyBLEScan(BLEScanEvent{MAC: "02:00:5a:00:00:01", Name: name, RSSI: -54, ScanRecord: zgRec})
	if dZg.Family != model.FamilyZengge || dZg.SubProtocol != "zengge_symphony" || !dZg.Compatible {
		t.Fatalf("unexpected Zengge classification: %+v", dZg)
	}

	// 2. BanlanX Gen 4 (SP630E: Company ID 0x5053 LE -> 53 50 + prefix 1F 10)
	bxRec := []byte{0x02, 0x01, 0x06, 0x05, 0xFF, 0x53, 0x50, 0x1F, 0x10}
	dBx := ClassifyBLEScan(BLEScanEvent{MAC: "02:00:b1:00:00:02", Name: "SP630E", RSSI: -62, ScanRecord: bxRec})
	if dBx.Family != model.FamilyBanlanX || dBx.SubProtocol != "banlanx_gen4" || dBx.Model != "SP630E" {
		t.Fatalf("unexpected BanlanX classification: %+v", dBx)
	}

	// 3. Star Lighting (0x15 0x35 at offset b+3..b+4)
	slRec := []byte{0x02, 0x01, 0x06, 0x06, 0xFF, 0x15, 0x35, 0x01, 0x02, 0x03}
	dSl := ClassifyBLEScan(BLEScanEvent{MAC: "02:00:57:00:00:03", Name: "Star Lighting", RSSI: -70, ScanRecord: slRec})
	if dSl.Family != model.FamilyStarlight || dSl.SubProtocol != "starlight_v1" || !dSl.Compatible {
		t.Fatalf("unexpected Star Lighting classification: %+v", dSl)
	}

	// 4. Unknown BLE device
	unkRec := []byte{0x02, 0x01, 0x06, 0x05, 0xFF, 0x4C, 0x00, 0x10, 0x05}
	dUnk := ClassifyBLEScan(BLEScanEvent{MAC: "02:00:00:00:00:99", Name: "Speaker", RSSI: -80, ScanRecord: unkRec})
	if dUnk.Family != model.FamilyUnknown || dUnk.Compatible {
		t.Fatalf("expected unknown device, got %+v", dUnk)
	}
}
