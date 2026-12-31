package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/transport"
)

const (
	diagMaxAutoReads    = 16
	diagAutoReadTimeout = 1200 * time.Millisecond
	diagManualReadLimit = 1500 * time.Millisecond
	diagPortTimeout     = 800 * time.Millisecond
	diagHTTPTimeout     = 1500 * time.Millisecond
	diagMaxHTTPBody     = 2048
)

var diagProbePorts = []int{80, 5577, 8080}

var diagHTTPPaths = []string{"/", "/json/info", "/cm?cmnd=Status0"}

type diagSession struct {
	mu             sync.Mutex
	mac            string
	name           string
	ownedConn      bool
	connected      bool
	mtu            int
	adv            model.AdvInfoDiag
	deviceInfo     model.DiagDeviceInfo
	gatt           model.GattTree
	subscribed     []string
	classification model.DiagClassification
	reactions      []model.DiagReaction
	lastWrite      time.Time
	lastTX         *model.DiagFrame
}

type wifiProbeSession struct {
	mu        sync.Mutex
	result    model.DiagHTTPResult
	reactions []model.DiagReaction
}

// ProbeDialFunc dials a network address during local Wi-Fi probing (overridable in unit tests).
type ProbeDialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// ProbeLookupFunc resolves a hostname to IP addresses (overridable in unit tests).
type ProbeLookupFunc func(ctx context.Context, host string) ([]net.IP, error)

// ProbeWriteRequest carries parameters for diag.probeWrite.
type ProbeWriteRequest struct {
	DeviceID     string `json:"deviceId"`
	ServiceUUID  string `json:"serviceUuid"`
	CharUUID     string `json:"charUuid"`
	Hex          string `json:"hex"`
	ProbeID      string `json:"probeId"`
	Action       string `json:"action"`
	WithResponse *bool  `json:"withResponse"`
}

// MarkReactionRequest carries parameters for diag.markReaction.
type MarkReactionRequest struct {
	DeviceID string `json:"deviceId"`
	Reaction string `json:"reaction"`
	Note     string `json:"note"`
	FrameTS  int64  `json:"frameTs"`
	CharUUID string `json:"charUuid"`
	TXHex    string `json:"txHex"`
}

// SetProbeTestHooks installs test-only dial/lookup hooks for diag.probeHttp
// without relaxing IsAllowedLocalProbeIP validation.
func (e *Engine) SetProbeTestHooks(dialFn ProbeDialFunc, lookupFn ProbeLookupFunc) {
	e.mu.Lock()
	e.probeDial = dialFn
	e.probeLookup = lookupFn
	e.mu.Unlock()
}

// IsAllowedLocalProbeIP reports whether ip is strictly permitted for local LED probing:
// RFC1918 private IPv4, link-local (169.254.0.0/16, fe80::/10), or WLED-AP gateway 4.3.2.1.
// Loopback (127.0.0.0/8, ::1), unspecified, multicast and public internet IPs are rejected.
func IsAllowedLocalProbeIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsLinkLocalMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// Explicit WLED-AP gateway (4.3.2.1)
		if ip4[0] == 4 && ip4[1] == 3 && ip4[2] == 2 && ip4[3] == 1 {
			return true
		}
		// RFC1918: 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16
		if ip4[0] == 10 {
			return true
		}
		if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
			return true
		}
		if ip4[0] == 192 && ip4[1] == 168 {
			return true
		}
		// Link-local 169.254.0.0/16
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
		return false
	}
	// IPv6 link-local fe80::/10 or unique-local fc00::/7
	if ip.IsLinkLocalUnicast() {
		return true
	}
	if len(ip) == net.IPv6len && (ip[0]&0xFE) == 0xFC {
		return true
	}
	return false
}

// ValidateLocalProbeHost parses rawHost, rejects public/loopback hosts, and returns
// the cleaned host and its strictly validated local IP address.
func ValidateLocalProbeHost(ctx context.Context, rawHost string, lookup ProbeLookupFunc) (cleanHost string, resolvedIP net.IP, err error) {
	raw := strings.TrimSpace(rawHost)
	if raw == "" {
		return "", nil, model.NewError(model.ErrInvalidParams, "host is required")
	}
	if strings.Contains(raw, "://") {
		u, perr := url.Parse(raw)
		if perr != nil || u.Host == "" {
			return "", nil, model.NewError(model.ErrInvalidParams, "invalid host")
		}
		if u.User != nil {
			return "", nil, model.NewError(model.ErrInvalidParams, "credentials in host are not allowed")
		}
		raw = u.Hostname()
	} else {
		if strings.ContainsAny(raw, "/\\?#@ ") {
			return "", nil, model.NewError(model.ErrInvalidParams, "invalid characters in host")
		}
		if h, _, splitErr := net.SplitHostPort(raw); splitErr == nil {
			raw = h
		}
	}
	raw = strings.TrimSuffix(strings.TrimSpace(raw), ".")
	if raw == "" {
		return "", nil, model.NewError(model.ErrInvalidParams, "host is required")
	}
	lower := strings.ToLower(raw)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return "", nil, model.NewError(model.ErrInvalidParams, "loopback hosts are not allowed")
	}

	// Literal IP check
	if ip := net.ParseIP(raw); ip != nil {
		if !IsAllowedLocalProbeIP(ip) {
			return "", nil, model.NewError(model.ErrInvalidParams, "only local RFC1918, link-local, or WLED-AP addresses are allowed")
		}
		return raw, ip, nil
	}

	// Only .local mDNS hostnames are allowed for non-IP inputs.
	if !strings.HasSuffix(lower, ".local") {
		return "", nil, model.NewError(model.ErrInvalidParams, "only local IP addresses or .local hostnames are allowed")
	}

	var ips []net.IP
	if lookup != nil {
		ips, err = lookup(ctx, raw)
	} else {
		var addrs []net.IPAddr
		addrs, err = net.DefaultResolver.LookupIPAddr(ctx, raw)
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	if err != nil || len(ips) == 0 {
		return "", nil, model.NewError(model.ErrWLEDHostUnreachable, "cannot resolve local host "+raw)
	}
	// Every returned IP must be local; prefer first IPv4.
	var picked net.IP
	for _, ip := range ips {
		if !IsAllowedLocalProbeIP(ip) {
			return "", nil, model.NewError(model.ErrInvalidParams, "resolved IP is outside allowed local networks")
		}
		if picked == nil || (picked.To4() == nil && ip.To4() != nil) {
			picked = ip
		}
	}
	return raw, picked, nil
}

// OpenDiagSession opens a live raw BLE GATT diagnostic session to any discovered or saved MAC
// without requiring device.add, reads 0x1800/0x180A and readable characteristics sequentially,
// subscribes to all NOTIFY/INDICATE characteristics, and classifies the controller.
func (e *Engine) OpenDiagSession(ctx context.Context, rawAddr string) (*model.DiagSessionInfo, error) {
	mac := strings.ToUpper(strings.TrimSpace(rawAddr))
	if mac == "" {
		return nil, model.NewError(model.ErrInvalidParams, "deviceId or address is required")
	}

	// Close any previous diagnostic session cleanly before opening a new one.
	_ = e.CloseDiagSession("")

	var (
		name      string
		adv       model.AdvInfoDiag
		ownedConn = true
		gattTree  *model.GattTree
	)

	e.mu.RLock()
	rt := e.devices[mac]
	disc, hasDisc := e.discovered[mac]
	e.mu.RUnlock()

	if rt != nil {
		rt.mu.Lock()
		name = rt.dev.Name
		alreadyReady := rt.dev.State.Connection == model.ConnReady && rt.dev.Caps.Transport == model.TransportBLE
		if rt.advDiag != nil {
			adv = *rt.advDiag
		} else {
			rssi := 0
			if rt.dev.State.RSSI != nil {
				rssi = *rt.dev.State.RSSI
			}
			adv = model.AdvInfoDiag{MAC: mac, Name: name, RSSI: rssi, CompanyID: "—", ServiceData: "—", ManufacturerData: "—"}
		}
		rt.mu.Unlock()
		if alreadyReady {
			if tree, err := e.ble.InspectGatt(ctx, mac); err == nil && tree != nil {
				gattTree = tree
				ownedConn = false
			}
		}
	} else if hasDisc {
		name = disc.Name
		if disc.AdvDiag != nil {
			adv = *disc.AdvDiag
		} else {
			adv = model.AdvInfoDiag{
				MAC:              mac,
				Name:             disc.Name,
				RSSI:             disc.RSSI,
				CompanyID:        disc.CompanyID,
				ServiceUUIDs:     append([]string(nil), disc.ServiceUUIDs...),
				ServiceData:      "—",
				ManufacturerData: "—",
			}
		}
	} else {
		adv = model.AdvInfoDiag{MAC: mac, Name: "", CompanyID: "—", ServiceData: "—", ManufacturerData: "—"}
	}

	if gattTree == nil {
		sess, err := e.ble.Connect(ctx, mac, 186)
		if err != nil {
			return nil, err
		}
		gattTree = &model.GattTree{
			MTU:      sess.MTU,
			Services: cloneGattServices(sess.Services),
		}
		ownedConn = true
	} else {
		gattTree = &model.GattTree{
			MTU:      gattTree.MTU,
			Services: cloneGattServices(gattTree.Services),
		}
	}

	ds := &diagSession{
		mac:       mac,
		name:      name,
		ownedConn: ownedConn,
		connected: true,
		mtu:       gattTree.MTU,
		adv:       adv,
		gatt:      *gattTree,
	}

	// 1. Sequentially auto-read standard 0x1800 / 0x180A characteristics first, then other READ chars.
	readsDone := 0
	readOne := func(si, ci int) {
		if readsDone >= diagMaxAutoReads {
			return
		}
		if ctx.Err() != nil {
			return
		}
		sv := &ds.gatt.Services[si]
		ch := &sv.Chars[ci]
		if !hasProp(ch.Props, "R") {
			return
		}
		readsDone++
		rctx, cancel := context.WithTimeout(ctx, diagAutoReadTimeout)
		val, err := e.ble.Read(rctx, mac, sv.UUID, ch.UUID)
		cancel()
		if err != nil {
			return
		}
		ch.ValueHex = transport.FormatHex(val)
		ch.ValueASCII = transport.PrintableASCII(val)
		applyDeviceInfoChar(&ds.deviceInfo, ch.UUID, val)
		if len(val) > 0 {
			note := "READ " + strings.ToUpper(shortUUID(ch.UUID))
			if ch.ValueASCII != "" {
				note += " (" + ch.ValueASCII + ")"
			}
			e.frames.Record(mac, "RX", strings.ToUpper(shortUUID(ch.UUID)), val, false, note)
		}
	}

	// Pass 1: 0x1800 (Generic Access) and 0x180A (Device Information).
	for si := range ds.gatt.Services {
		su := strings.ToLower(ds.gatt.Services[si].UUID)
		if !strings.Contains(su, "1800") && !strings.Contains(su, "180a") {
			continue
		}
		for ci := range ds.gatt.Services[si].Chars {
			readOne(si, ci)
		}
	}
	// Pass 2: remaining READ characteristics up to diagMaxAutoReads.
	for si := range ds.gatt.Services {
		su := strings.ToLower(ds.gatt.Services[si].UUID)
		if strings.Contains(su, "1800") || strings.Contains(su, "180a") {
			continue
		}
		for ci := range ds.gatt.Services[si].Chars {
			readOne(si, ci)
		}
	}

	if ds.name == "" && ds.deviceInfo.DeviceName != "" {
		ds.name = ds.deviceInfo.DeviceName
		ds.adv.Name = ds.deviceInfo.DeviceName
	}

	// 2. Sequentially subscribe to every NOTIFY / INDICATE characteristic on raw diagnostic connections.
	// When reusing an already-connected saved device's link (!ownedConn), preserve its driver's
	// active notification callbacks (which already stream RX frames into e.frames).
	for si := range ds.gatt.Services {
		sv := ds.gatt.Services[si]
		for ci := range sv.Chars {
			ch := sv.Chars[ci]
			if !hasProp(ch.Props, "N") && !hasProp(ch.Props, "I") {
				continue
			}
			if !ownedConn {
				ds.subscribed = append(ds.subscribed, ch.UUID)
				continue
			}
			if ctx.Err() != nil {
				break
			}
			kind := "NOTIFY"
			if !hasProp(ch.Props, "N") {
				kind = "INDICATE"
			}
			short := strings.ToUpper(shortUUID(ch.UUID))
			sctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
			err := e.ble.Subscribe(sctx, mac, sv.UUID, ch.UUID, func(chrUUID string, data []byte) {
				lbl := strings.ToUpper(shortUUID(chrUUID))
				if lbl == "" {
					lbl = short
				}
				e.frames.Record(mac, "RX", lbl, data, false, kind)
			})
			cancel()
			if err == nil {
				ds.subscribed = append(ds.subscribed, ch.UUID)
			}
		}
	}

	// 3. Heuristic classification across Advertisement + GATT + DeviceInfo.
	ds.classification = transport.ClassifyUnknownDevice(&ds.adv, &ds.gatt, &ds.deviceInfo)
	if ds.adv.Classifier == "" || strings.HasPrefix(ds.adv.Classifier, "Совпадений не найдено") {
		if len(ds.classification.Reasons) > 0 {
			ds.adv.Classifier = ds.classification.GuessedFamily + ": " + strings.Join(ds.classification.Reasons, "; ")
		} else {
			ds.adv.Classifier = ds.classification.GuessedFamily
		}
	}

	e.mu.Lock()
	e.activeDiag = ds
	e.mu.Unlock()

	return ds.snapshot(), nil
}

// CloseDiagSession closes the active BLE diagnostic session and disconnects raw GATT connections.
func (e *Engine) CloseDiagSession(rawAddr string) error {
	want := strings.ToUpper(strings.TrimSpace(rawAddr))
	e.mu.Lock()
	ds := e.activeDiag
	if ds == nil || (want != "" && ds.mac != want) {
		e.mu.Unlock()
		return nil
	}
	e.activeDiag = nil
	e.mu.Unlock()

	ds.mu.Lock()
	mac := ds.mac
	owned := ds.ownedConn
	ds.connected = false
	ds.mu.Unlock()

	if owned && e.ble != nil {
		_ = e.ble.Disconnect(mac)
	}
	return nil
}

// ReadDiagChar reads a single READ characteristic on the active diagnostic GATT session.
func (e *Engine) ReadDiagChar(ctx context.Context, rawAddr, svcUUID, charUUID string) (map[string]any, error) {
	mac := strings.ToUpper(strings.TrimSpace(rawAddr))
	if charUUID == "" {
		return nil, model.NewError(model.ErrInvalidParams, "charUuid is required")
	}
	ds := e.getActiveDiag(mac)
	if ds == nil {
		return nil, model.NewError(model.ErrDeviceDisconnected, "diagnostic session is not open")
	}

	rctx, cancel := context.WithTimeout(ctx, diagManualReadLimit)
	defer cancel()
	val, err := e.ble.Read(rctx, ds.mac, svcUUID, charUUID)
	if err != nil {
		return nil, err
	}
	hexStr := transport.FormatHex(val)
	asciiStr := transport.PrintableASCII(val)
	short := strings.ToUpper(shortUUID(charUUID))
	note := "READ " + short
	if asciiStr != "" {
		note += " (" + asciiStr + ")"
	}
	e.frames.Record(ds.mac, "RX", short, val, false, note)

	ds.mu.Lock()
	for si := range ds.gatt.Services {
		for ci := range ds.gatt.Services[si].Chars {
			ch := &ds.gatt.Services[si].Chars[ci]
			if sameUUID(ch.UUID, charUUID) {
				ch.ValueHex = hexStr
				ch.ValueASCII = asciiStr
			}
		}
	}
	applyDeviceInfoChar(&ds.deviceInfo, charUUID, val)
	ds.mu.Unlock()

	return map[string]any{
		"deviceId":    ds.mac,
		"serviceUuid": svcUUID,
		"charUuid":    charUUID,
		"hex":         hexStr,
		"ascii":       asciiStr,
	}, nil
}

// ProbeDiagWrite sends either arbitrary HEX or a built-in safe one-tap LED probe
// to a chosen WRITE / WRITE_NO_RSP characteristic on the active diagnostic GATT session,
// enforcing >= 50 ms write pacing.
func (e *Engine) ProbeDiagWrite(ctx context.Context, req ProbeWriteRequest) (map[string]any, error) {
	mac := strings.ToUpper(strings.TrimSpace(req.DeviceID))
	ds := e.getActiveDiag(mac)
	if ds == nil {
		return nil, model.NewError(model.ErrDeviceDisconnected, "diagnostic session is not open")
	}

	var (
		payload []byte
		note    string
		err     error
	)
	if strings.TrimSpace(req.ProbeID) != "" {
		act := req.Action
		if act == "" {
			act = "on"
		}
		var ok bool
		payload, note, ok = transport.LookupDiagProbe(req.ProbeID, act)
		if !ok {
			return nil, model.NewError(model.ErrInvalidParams, "unknown probeId or action")
		}
	} else {
		payload, err = transport.ParseHexPayload(req.Hex)
		if err != nil {
			return nil, err
		}
		note = "Проба HEX"
	}

	// Pick target characteristic if omitted: first writable char in GATT tree.
	svcUUID := strings.TrimSpace(req.ServiceUUID)
	chrUUID := strings.TrimSpace(req.CharUUID)
	withResp := false
	hasExplicitResp := req.WithResponse != nil
	if hasExplicitResp {
		withResp = *req.WithResponse
	}

	ds.mu.Lock()
	if chrUUID == "" {
		svcUUID, chrUUID, withResp = pickDefaultWritableChar(ds.gatt.Services, req.ProbeID)
	} else if !hasExplicitResp {
		withResp = preferWithResponse(ds.gatt.Services, chrUUID)
	}
	if chrUUID == "" {
		ds.mu.Unlock()
		return nil, model.NewError(model.ErrInvalidParams, "no writable characteristic selected or available")
	}
	pace := e.minWritePace
	if pace <= 0 {
		pace = transport.DefaultMinWriteInterval
	}
	if !ds.lastWrite.IsZero() {
		wait := pace - time.Since(ds.lastWrite)
		if wait > 0 {
			ds.mu.Unlock()
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return nil, model.NewError(model.ErrGATTTimeout, ctx.Err().Error())
			}
			ds.mu.Lock()
		}
	}
	ds.lastWrite = time.Now()
	ds.mu.Unlock()

	if err := e.ble.Write(ctx, ds.mac, svcUUID, chrUUID, payload, withResp); err != nil {
		return nil, err
	}

	short := strings.ToUpper(shortUUID(chrUUID))
	hexStr := transport.FormatHex(payload)
	e.frames.Record(ds.mac, "TX", short, payload, false, note)

	fr := model.DiagFrame{
		TS:       time.Now().UnixMilli(),
		DeviceID: ds.mac,
		Dir:      "TX",
		Char:     short,
		Hex:      hexStr,
		Note:     note,
	}
	ds.mu.Lock()
	ds.lastTX = &fr
	ds.mu.Unlock()

	return map[string]any{
		"deviceId":    ds.mac,
		"serviceUuid": svcUUID,
		"charUuid":    chrUUID,
		"hex":         hexStr,
		"note":        note,
		"frame":       fr,
	}, nil
}

// MarkDiagReaction records a user-observed reaction bound to the triggering TX frame
// and recent RX frames in the active BLE or Wi-Fi diagnostic session.
func (e *Engine) MarkDiagReaction(req MarkReactionRequest) (map[string]any, error) {
	reaction := strings.ToLower(strings.TrimSpace(req.Reaction))
	switch reaction {
	case "turned_on", "changed_color", "blinked", "turned_off", "other":
	default:
		return nil, model.NewError(model.ErrInvalidParams, "invalid reaction value")
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 300 {
		note = note[:300]
	}

	// Wi-Fi diagnostic session?
	if ws := e.getWiFiProbe(req.DeviceID); ws != nil {
		recentRX := collectRecentRX(e.frames.ForDevice(ws.result.DeviceID, 30), 5)
		rec := model.DiagReaction{
			TS:       time.Now().UnixMilli(),
			Reaction: reaction,
			Note:     note,
			CharUUID: req.CharUUID,
			TXHex:    req.TXHex,
			RecentRX: recentRX,
		}
		ws.mu.Lock()
		ws.reactions = append(ws.reactions, rec)
		all := append([]model.DiagReaction(nil), ws.reactions...)
		ws.mu.Unlock()
		return map[string]any{"reaction": rec, "reactions": all}, nil
	}

	mac := strings.ToUpper(strings.TrimSpace(req.DeviceID))
	ds := e.getActiveDiag(mac)
	if ds == nil {
		return nil, model.NewError(model.ErrDeviceNotFound, "diagnostic session not found")
	}

	allFrames := e.frames.ForDevice(ds.mac, 60)
	var txFrame *model.DiagFrame
	if req.FrameTS > 0 {
		for i := range allFrames {
			if allFrames[i].Dir == "TX" && allFrames[i].TS == req.FrameTS {
				cp := allFrames[i]
				txFrame = &cp
				break
			}
		}
	}
	if txFrame == nil {
		ds.mu.Lock()
		if ds.lastTX != nil {
			cp := *ds.lastTX
			txFrame = &cp
		}
		ds.mu.Unlock()
	}
	if txFrame == nil {
		for i := range allFrames {
			if allFrames[i].Dir == "TX" {
				cp := allFrames[i]
				txFrame = &cp
				break
			}
		}
	}

	rec := model.DiagReaction{
		TS:       time.Now().UnixMilli(),
		Reaction: reaction,
		Note:     note,
		CharUUID: strings.TrimSpace(req.CharUUID),
		TXHex:    strings.TrimSpace(req.TXHex),
		RecentRX: collectRecentRX(allFrames, 5),
	}
	if txFrame != nil {
		if rec.CharUUID == "" {
			rec.CharUUID = txFrame.Char
		}
		if rec.TXHex == "" {
			rec.TXHex = txFrame.Hex
		}
		rec.TXFrameTS = txFrame.TS
	}

	ds.mu.Lock()
	ds.reactions = append(ds.reactions, rec)
	all := append([]model.DiagReaction(nil), ds.reactions...)
	ds.mu.Unlock()

	return map[string]any{"reaction": rec, "reactions": all}, nil
}

// ProbeDiagHTTP safely probes a strictly local LAN/AP host (RFC1918, link-local, 4.3.2.1, or .local)
// on TCP ports 80, 5577, 8080 and short bounded HTTP GETs (/, /json/info, /cm?cmnd=Status0).
func (e *Engine) ProbeDiagHTTP(ctx context.Context, rawHost string) (*model.DiagHTTPResult, error) {
	e.mu.RLock()
	dialFn := e.probeDial
	lookupFn := e.probeLookup
	e.mu.RUnlock()

	cleanHost, resolvedIP, err := ValidateLocalProbeHost(ctx, rawHost, lookupFn)
	if err != nil {
		return nil, err
	}

	pinnedIP := resolvedIP.String()
	dialPinned := func(dctx context.Context, network, addr string) (net.Conn, error) {
		hostPart, port, serr := net.SplitHostPort(addr)
		if serr != nil {
			return nil, serr
		}
		dialIP := pinnedIP
		if !strings.EqualFold(strings.TrimSuffix(hostPart, "."), cleanHost) {
			_, redirIP, verr := ValidateLocalProbeHost(dctx, hostPart, lookupFn)
			if verr != nil {
				return nil, verr
			}
			dialIP = redirIP.String()
		}
		target := net.JoinHostPort(dialIP, port)
		if dialFn != nil {
			return dialFn(dctx, network, target)
		}
		if e.net != nil {
			if netDial := e.net.DialContext(false); netDial != nil {
				return netDial(dctx, network, target)
			}
		}
		var d net.Dialer
		return d.DialContext(dctx, network, target)
	}

	// 1. Check typical local LED TCP ports: 80, 5577, 8080.
	ports := make([]model.DiagPortResult, 0, len(diagProbePorts))
	for _, port := range diagProbePorts {
		pctx, cancel := context.WithTimeout(ctx, diagPortTimeout)
		conn, derr := dialPinned(pctx, "tcp", net.JoinHostPort(cleanHost, strconv.Itoa(port)))
		cancel()
		res := model.DiagPortResult{Port: port, Open: derr == nil}
		if derr == nil && conn != nil {
			_ = conn.Close()
		}
		ports = append(ports, res)
	}

	// 2. Bounded HTTP snapshot on /, /json/info, /cm?cmnd=Status0.
	client := &http.Client{
		Timeout: diagHTTPTimeout,
		Transport: &http.Transport{
			DialContext:       dialPinned,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 2 {
				return model.NewError(model.ErrInvalidParams, "too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return model.NewError(model.ErrInvalidParams, "redirect scheme not allowed")
			}
			if _, _, verr := ValidateLocalProbeHost(req.Context(), req.URL.Hostname(), lookupFn); verr != nil {
				return verr
			}
			return nil
		},
	}

	httpPort := 80
	if !ports[0].Open && len(ports) >= 3 && ports[2].Open {
		httpPort = 8080
	}
	baseHost := cleanHost
	if httpPort != 80 {
		baseHost = net.JoinHostPort(cleanHost, strconv.Itoa(httpPort))
	} else if resolvedIP.To4() == nil {
		baseHost = "[" + cleanHost + "]"
	}

	deviceID := "wifi:" + strings.ToLower(cleanHost)
	httpProbes := make([]model.DiagHTTPProbe, 0, len(diagHTTPPaths))
	for _, path := range diagHTTPPaths {
		probe := model.DiagHTTPProbe{Path: path}
		reqURL := "http://" + baseHost + path
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if rerr != nil {
			probe.Error = rerr.Error()
			httpProbes = append(httpProbes, probe)
			continue
		}
		req.Header.Set("User-Agent", "Garland-Probe/1.0")
		resp, herr := client.Do(req)
		if herr != nil {
			probe.Error = herr.Error()
			httpProbes = append(httpProbes, probe)
			continue
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, diagMaxHTTPBody))
		_ = resp.Body.Close()
		probe.Status = resp.StatusCode
		probe.Server = resp.Header.Get("Server")
		probe.ContentType = resp.Header.Get("Content-Type")
		probe.Preview = strings.TrimSpace(string(bodyBytes))
		httpProbes = append(httpProbes, probe)

		summary := fmt.Sprintf("HTTP %d %s", probe.Status, path)
		if probe.Server != "" {
			summary += " · " + probe.Server
		}
		e.frames.Record(deviceID, "RX", "HTTP", bodyBytes[:min(len(bodyBytes), 180)], true, summary)
	}

	cls := classifyWiFiProbe(ports, httpProbes)
	result := model.DiagHTTPResult{
		DeviceID:       deviceID,
		Host:           cleanHost,
		ResolvedIP:     pinnedIP,
		Ports:          ports,
		HTTPProbes:     httpProbes,
		Classification: cls,
		Reactions:      []model.DiagReaction{},
	}

	e.mu.Lock()
	if e.wifiProbes == nil {
		e.wifiProbes = make(map[string]*wifiProbeSession)
	}
	e.wifiProbes[deviceID] = &wifiProbeSession{result: result}
	e.mu.Unlock()

	return &result, nil
}

// CaptureDump builds a complete JSON diagnostic passport for a saved device,
// an active/discovered unknown BLE device, or a probed local Wi-Fi node.
func (e *Engine) CaptureDump(ctx context.Context, deviceID string, share bool) (any, error) {
	var dump any

	// 1. Probed unknown local Wi-Fi node?
	if ws := e.getWiFiProbe(deviceID); ws != nil {
		ws.mu.Lock()
		res := ws.result
		reacts := append([]model.DiagReaction(nil), ws.reactions...)
		ws.mu.Unlock()
		dump = model.WiFiProbeDump{
			Schema:         "garland.wifiProbeDump/1",
			CapturedAt:     time.Now().UTC().Format(time.RFC3339),
			Host:           res.Host,
			ResolvedIP:     res.ResolvedIP,
			Ports:          res.Ports,
			HTTPProbes:     res.HTTPProbes,
			Classification: res.Classification,
			Reactions:      reacts,
			Frames:         e.frames.ForDevice(res.DeviceID, 200),
		}
	} else if rt, err := e.getDevice(deviceID); err == nil {
		dump, err = rt.drv.CaptureDump(ctx)
		if err != nil {
			return nil, err
		}
		if bd, ok := dump.(model.BleDump); ok {
			if ds := e.getActiveDiag(strings.ToUpper(deviceID)); ds != nil {
				ds.mu.Lock()
				di := ds.deviceInfo
				cls := ds.classification
				bd.DeviceInfo = &di
				bd.Classification = &cls
				bd.Gatt = model.GattTree{MTU: ds.mtu, Services: cloneGattServices(ds.gatt.Services)}
				bd.Reactions = append([]model.DiagReaction(nil), ds.reactions...)
				ds.mu.Unlock()
			}
			bd.Frames = e.frames.ForDevice(deviceID, 200)
			dump = bd
		}
	} else if ds := e.getActiveDiag(strings.ToUpper(deviceID)); ds != nil {
		ds.mu.Lock()
		di := ds.deviceInfo
		cls := ds.classification
		dump = model.BleDump{
			Schema:     "garland.gattDump/1",
			CapturedAt: time.Now().UTC().Format(time.RFC3339),
			Device: model.BleDumpDevice{
				ID:     ds.mac,
				Name:   ds.name,
				Family: model.FamilyUnknown,
			},
			Advertisement:  ds.adv,
			DeviceInfo:     &di,
			Gatt:           model.GattTree{MTU: ds.mtu, Services: cloneGattServices(ds.gatt.Services)},
			Classification: &cls,
			Frames:         e.frames.ForDevice(ds.mac, 200),
			Reactions:      append([]model.DiagReaction(nil), ds.reactions...),
		}
		ds.mu.Unlock()
	} else {
		// Fallback raw BLE dump for discovered peripheral without an open diag session.
		e.mu.RLock()
		disc, ok := e.discovered[deviceID]
		if !ok {
			disc, ok = e.discovered[strings.ToUpper(deviceID)]
		}
		e.mu.RUnlock()
		if !ok {
			return nil, model.NewError(model.ErrDeviceNotFound, "device not found for diagnostics")
		}
		gatt, _ := e.ble.InspectGatt(ctx, disc.Address)
		if gatt == nil {
			if sess, err := e.ble.Connect(ctx, disc.Address, 186); err == nil && sess != nil {
				gatt = &model.GattTree{MTU: sess.MTU, Services: sess.Services}
				_ = e.ble.Disconnect(disc.Address)
			} else {
				gatt = &model.GattTree{MTU: 23, Services: []model.GattService{}}
			}
		}
		adv := model.AdvInfoDiag{MAC: disc.Address, Name: disc.Name, RSSI: disc.RSSI, CompanyID: "—", ServiceData: "—", ManufacturerData: "—"}
		if disc.AdvDiag != nil {
			adv = *disc.AdvDiag
		}
		cls := transport.ClassifyUnknownDevice(&adv, gatt, nil)
		dump = model.BleDump{
			Schema:     "garland.gattDump/1",
			CapturedAt: time.Now().UTC().Format(time.RFC3339),
			Device: model.BleDumpDevice{
				ID:          disc.Address,
				Name:        disc.Name,
				Family:      disc.Family,
				SubProtocol: disc.SubProtocol,
				Model:       disc.Model,
			},
			Advertisement:  adv,
			Gatt:           *gatt,
			Classification: &cls,
			Frames:         e.frames.ForDevice(disc.Address, 200),
		}
	}

	if share && e.net != nil {
		raw, _ := json.MarshalIndent(dump, "", "  ")
		_ = e.net.ShareText("Garland Diagnostics", string(raw))
	}
	return dump, nil
}

// --- helpers ---

func (ds *diagSession) snapshot() *model.DiagSessionInfo {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return &model.DiagSessionInfo{
		DeviceID:       ds.mac,
		Name:           ds.name,
		Connected:      ds.connected,
		MTU:            ds.mtu,
		Advertisement:  ds.adv,
		DeviceInfo:     ds.deviceInfo,
		Gatt:           model.GattTree{MTU: ds.mtu, Services: cloneGattServices(ds.gatt.Services)},
		Subscribed:     append([]string(nil), ds.subscribed...),
		Classification: ds.classification,
		Probes:         transport.DiagProbes(),
		Reactions:      append([]model.DiagReaction(nil), ds.reactions...),
	}
}

func (e *Engine) getActiveDiag(mac string) *diagSession {
	e.mu.RLock()
	ds := e.activeDiag
	e.mu.RUnlock()
	if ds == nil {
		return nil
	}
	if mac != "" && !strings.EqualFold(ds.mac, mac) {
		return nil
	}
	return ds
}

func (e *Engine) getWiFiProbe(id string) *wifiProbeSession {
	key := strings.ToLower(strings.TrimSpace(id))
	if key == "" {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if ws, ok := e.wifiProbes[key]; ok {
		return ws
	}
	if !strings.HasPrefix(key, "wifi:") {
		if ws, ok := e.wifiProbes["wifi:"+key]; ok {
			return ws
		}
	}
	return nil
}

func cloneGattServices(src []model.GattService) []model.GattService {
	out := make([]model.GattService, len(src))
	for i, sv := range src {
		chars := make([]model.GattChar, len(sv.Chars))
		for j, ch := range sv.Chars {
			chars[j] = model.GattChar{
				UUID:       ch.UUID,
				Props:      append([]string(nil), ch.Props...),
				Desc:       append([]string(nil), ch.Desc...),
				ValueHex:   ch.ValueHex,
				ValueASCII: ch.ValueASCII,
			}
		}
		out[i] = model.GattService{UUID: sv.UUID, Chars: chars}
	}
	return out
}

func hasProp(props []string, want string) bool {
	for _, p := range props {
		if p == want {
			return true
		}
	}
	return false
}

func shortUUID(u string) string {
	s := strings.ToLower(strings.TrimSpace(u))
	if strings.HasPrefix(s, "0000") && strings.HasSuffix(s, "-0000-1000-8000-00805f9b34fb") && len(s) == 36 {
		return s[4:8]
	}
	return s
}

func sameUUID(a, b string) bool {
	sa, sb := shortUUID(a), shortUUID(b)
	return sa == sb || strings.Contains(sa, sb) || strings.Contains(sb, sa)
}

func applyDeviceInfoChar(info *model.DiagDeviceInfo, charUUID string, val []byte) {
	if len(val) == 0 {
		return
	}
	text := transport.PrintableASCII(val)
	switch shortUUID(charUUID) {
	case "2a00":
		if text != "" {
			info.DeviceName = text
		}
	case "2a01":
		if len(val) >= 2 {
			info.Appearance = fmt.Sprintf("0x%04X", binary.LittleEndian.Uint16(val[0:2]))
		}
	case "2a29":
		if text != "" {
			info.Manufacturer = text
		}
	case "2a24":
		if text != "" {
			info.ModelNumber = text
		}
	case "2a25":
		if text != "" {
			info.SerialNumber = text
		}
	case "2a27":
		if text != "" {
			info.HardwareRev = text
		}
	case "2a26":
		if text != "" {
			info.FirmwareRev = text
		}
	case "2a28":
		if text != "" {
			info.SoftwareRev = text
		}
	case "2a50":
		info.PnPID = transport.FormatHex(val)
	}
}

func pickDefaultWritableChar(services []model.GattService, probeID string) (svcUUID, chrUUID string, withResp bool) {
	// If probeID specifies preferred write UUIDs, check those first.
	if probeID != "" {
		for _, p := range transport.DiagProbes() {
			if p.ID != strings.ToLower(probeID) {
				continue
			}
			for _, wantChr := range p.WriteUUIDs {
				for _, sv := range services {
					for _, ch := range sv.Chars {
						if sameUUID(ch.UUID, wantChr) && (hasProp(ch.Props, "W") || hasProp(ch.Props, "WNR")) {
							return sv.UUID, ch.UUID, !hasProp(ch.Props, "WNR")
						}
					}
				}
			}
		}
	}
	for _, sv := range services {
		lu := strings.ToLower(sv.UUID)
		if strings.Contains(lu, "1800") || strings.Contains(lu, "1801") || strings.Contains(lu, "180a") {
			continue
		}
		for _, ch := range sv.Chars {
			if hasProp(ch.Props, "W") || hasProp(ch.Props, "WNR") {
				return sv.UUID, ch.UUID, !hasProp(ch.Props, "WNR")
			}
		}
	}
	return "", "", false
}

func preferWithResponse(services []model.GattService, chrUUID string) bool {
	for _, sv := range services {
		for _, ch := range sv.Chars {
			if sameUUID(ch.UUID, chrUUID) {
				return !hasProp(ch.Props, "WNR")
			}
		}
	}
	return false
}

func collectRecentRX(frames []model.DiagFrame, limit int) []model.DiagFrame {
	var out []model.DiagFrame
	for _, f := range frames {
		if f.Dir == "RX" {
			out = append(out, f)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func classifyWiFiProbe(ports []model.DiagPortResult, probes []model.DiagHTTPProbe) model.DiagClassification {
	var reasons []string
	portOpen := func(p int) bool {
		for _, r := range ports {
			if r.Port == p && r.Open {
				return true
			}
		}
		return false
	}

	var allText strings.Builder
	for _, pr := range probes {
		allText.WriteString(strings.ToLower(pr.Server))
		allText.WriteByte(' ')
		allText.WriteString(strings.ToLower(pr.Preview))
		allText.WriteByte(' ')
		if pr.Path == "/json/info" && pr.Status == 200 && strings.Contains(strings.ToLower(pr.Preview), `"leds"`) && strings.Contains(strings.ToLower(pr.Preview), `"ver"`) {
			reasons = append(reasons, "Ответил /json/info с полями WLED (ver, leds)")
			return model.DiagClassification{
				GuessedFamily: "WLED",
				Confidence:    "high",
				Reasons:       reasons,
			}
		}
		if pr.Path == "/cm?cmnd=Status0" && pr.Status == 200 && (strings.Contains(strings.ToLower(pr.Preview), `"status"`) || strings.Contains(strings.ToLower(pr.Preview), `"statusfwr"`)) {
			reasons = append(reasons, "Ответил Tasmota JSON API (/cm?cmnd=Status0)")
			return model.DiagClassification{
				GuessedFamily: "Tasmota",
				Confidence:    "high",
				Reasons:       reasons,
			}
		}
	}

	combined := allText.String()
	if strings.Contains(combined, "tasmota") {
		reasons = append(reasons, "В заголовке Server или теле ответа найдена строка Tasmota")
		return model.DiagClassification{GuessedFamily: "Tasmota", Confidence: "high", Reasons: reasons}
	}
	if strings.Contains(combined, "esphome") {
		reasons = append(reasons, "В ответе веб-сервера обнаружена сигнатура ESPHome")
		return model.DiagClassification{GuessedFamily: "ESPHome", Confidence: "high", Reasons: reasons}
	}
	if strings.Contains(combined, "wled") {
		reasons = append(reasons, "В HTTP-ответе найдена сигнатура WLED")
		return model.DiagClassification{GuessedFamily: "WLED", Confidence: "medium", Reasons: reasons}
	}
	if portOpen(5577) {
		reasons = append(reasons, "Открыт TCP-порт 5577 — характерно для MagicHome / Flux Wi-Fi контроллеров")
		return model.DiagClassification{GuessedFamily: "MagicHome Wi-Fi (TCP 5577)", Confidence: "high", Reasons: reasons}
	}
	if portOpen(80) || portOpen(8080) {
		reasons = append(reasons, "Открыт локальный HTTP-порт, но прошивка не совпала с WLED / Tasmota / ESPHome")
		return model.DiagClassification{GuessedFamily: "Неизвестный Wi-Fi HTTP-узел", Confidence: "low", Reasons: reasons}
	}
	reasons = append(reasons, "Порты 80, 5577 и 8080 не ответили — проверьте питание и адрес устройства")
	return model.DiagClassification{GuessedFamily: "Узел не отвечает", Confidence: "low", Reasons: reasons}
}
