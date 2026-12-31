//go:build android

package main

/*
#cgo LDFLAGS: -llog -landroid
#include <stdlib.h>
#include <string.h>
#include "jni_bridge.h"
*/
import "C"

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/mtrskeen/garland/internal/bridge"
	"github.com/mtrskeen/garland/internal/core"
	"github.com/mtrskeen/garland/internal/model"
	"github.com/mtrskeen/garland/internal/transport"
)

var (
	rtMu       sync.Mutex
	engine     *core.Engine
	dispatcher *bridge.Dispatcher
	bleAdapter *androidBLE
	netAdapter *androidNet
	audAdapter *androidAudio
)

func main() {}

func takeCString(p *C.char) string {
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

func parseJavaError(res string, fallbackCode string) error {
	if res == "" {
		return nil
	}
	if strings.HasPrefix(res, "ERROR:") {
		rest := strings.TrimPrefix(res, "ERROR:")
		parts := strings.SplitN(rest, ":", 2)
		code := parts[0]
		msg := rest
		if len(parts) == 2 {
			msg = parts[1]
		}
		if code == "" {
			code = fallbackCode
		}
		return model.NewError(code, msg)
	}
	return nil
}

// --- Android BLEAdapter implementation backed by Java BleBridge ---

type androidBLE struct {
	mu      sync.Mutex
	onScan  func(transport.BLEScanEvent)
	notSubs map[string]func(charUUID string, data []byte) // key: MAC|charUUID
}

func newAndroidBLE() *androidBLE {
	return &androidBLE{
		notSubs: make(map[string]func(string, []byte)),
	}
}

func (a *androidBLE) AdapterState() string {
	st := takeCString(C.garland_java_ble_adapter_state())
	if st == "" {
		return "off"
	}
	return st
}

func (a *androidBLE) StartScan(_ context.Context, onResult func(transport.BLEScanEvent)) error {
	a.mu.Lock()
	a.onScan = onResult
	a.mu.Unlock()
	res := takeCString(C.garland_java_ble_start_scan())
	return parseJavaError(res, model.ErrBLEAdapterOff)
}

func (a *androidBLE) StopScan() error {
	a.mu.Lock()
	a.onScan = nil
	a.mu.Unlock()
	C.garland_java_ble_stop_scan()
	return nil
}

func (a *androidBLE) Connect(_ context.Context, mac string, requestMTU int) (*transport.GattSession, error) {
	cmac := C.CString(mac)
	defer C.free(unsafe.Pointer(cmac))
	res := takeCString(C.garland_java_ble_connect(cmac, C.int(requestMTU)))
	if err := parseJavaError(res, model.ErrGATTDiscoveryFailed); err != nil {
		return nil, err
	}
	var tree model.GattTree
	if err := json.Unmarshal([]byte(res), &tree); err != nil {
		return nil, model.NewError(model.ErrGATTDiscoveryFailed, "invalid GATT JSON: "+err.Error())
	}
	return &transport.GattSession{
		MAC:      strings.ToUpper(mac),
		MTU:      tree.MTU,
		Services: tree.Services,
	}, nil
}

func (a *androidBLE) Disconnect(mac string) error {
	a.mu.Lock()
	prefix := strings.ToUpper(mac) + "|"
	for k := range a.notSubs {
		if strings.HasPrefix(k, prefix) {
			delete(a.notSubs, k)
		}
	}
	a.mu.Unlock()

	cmac := C.CString(mac)
	defer C.free(unsafe.Pointer(cmac))
	C.garland_java_ble_disconnect(cmac)
	return nil
}

func (a *androidBLE) Write(_ context.Context, mac, serviceUUID, charUUID string, data []byte, withResponse bool) error {
	cmac := C.CString(mac)
	csvc := C.CString(serviceUUID)
	cchr := C.CString(charUUID)
	defer C.free(unsafe.Pointer(cmac))
	defer C.free(unsafe.Pointer(csvc))
	defer C.free(unsafe.Pointer(cchr))

	var ptr *C.uint8_t
	if len(data) > 0 {
		ptr = (*C.uint8_t)(unsafe.Pointer(&data[0]))
	}
	wr := C.int(0)
	if withResponse {
		wr = 1
	}
	res := takeCString(C.garland_java_ble_write(cmac, csvc, cchr, ptr, C.int(len(data)), wr))
	return parseJavaError(res, model.ErrGATTWriteFailed)
}

func (a *androidBLE) Subscribe(_ context.Context, mac, serviceUUID, charUUID string, cb func(charUUID string, data []byte)) error {
	a.mu.Lock()
	a.notSubs[strings.ToUpper(mac)+"|"+strings.ToLower(charUUID)] = cb
	a.mu.Unlock()

	cmac := C.CString(mac)
	csvc := C.CString(serviceUUID)
	cchr := C.CString(charUUID)
	defer C.free(unsafe.Pointer(cmac))
	defer C.free(unsafe.Pointer(csvc))
	defer C.free(unsafe.Pointer(cchr))
	res := takeCString(C.garland_java_ble_subscribe(cmac, csvc, cchr))
	return parseJavaError(res, model.ErrGATTDiscoveryFailed)
}

func (a *androidBLE) Read(_ context.Context, mac, serviceUUID, charUUID string) ([]byte, error) {
	cmac := C.CString(mac)
	csvc := C.CString(serviceUUID)
	cchr := C.CString(charUUID)
	defer C.free(unsafe.Pointer(cmac))
	defer C.free(unsafe.Pointer(csvc))
	defer C.free(unsafe.Pointer(cchr))
	res := takeCString(C.garland_java_ble_read(cmac, csvc, cchr))
	if err := parseJavaError(res, model.ErrGATTDiscoveryFailed); err != nil {
		return nil, err
	}
	hexStr := strings.TrimPrefix(res, "OK:")
	if hexStr == "" {
		return []byte{}, nil
	}
	b, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, model.NewError(model.ErrGATTDiscoveryFailed, "invalid read hex: "+err.Error())
	}
	return b, nil
}

func (a *androidBLE) InspectGatt(_ context.Context, mac string) (*model.GattTree, error) {
	cmac := C.CString(mac)
	defer C.free(unsafe.Pointer(cmac))
	res := takeCString(C.garland_java_ble_inspect_gatt(cmac))
	if err := parseJavaError(res, model.ErrGATTDiscoveryFailed); err != nil {
		return nil, err
	}
	var tree model.GattTree
	if err := json.Unmarshal([]byte(res), &tree); err != nil {
		return nil, model.NewError(model.ErrGATTDiscoveryFailed, err.Error())
	}
	return &tree, nil
}

func (a *androidBLE) deliverScan(ev transport.BLEScanEvent) {
	a.mu.Lock()
	fn := a.onScan
	a.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}

func (a *androidBLE) deliverNotify(mac, charUUID string, data []byte) {
	key := strings.ToUpper(mac) + "|" + strings.ToLower(charUUID)
	a.mu.Lock()
	fn := a.notSubs[key]
	if fn == nil {
		macPrefix := strings.ToUpper(mac) + "|"
		lowChr := strings.ToLower(charUUID)
		for k, cb := range a.notSubs {
			if !strings.HasPrefix(k, macPrefix) {
				continue
			}
			subChr := strings.TrimPrefix(k, macPrefix)
			if subChr == lowChr || strings.Contains(subChr, lowChr) || strings.Contains(lowChr, subChr) {
				fn = cb
				break
			}
		}
	}
	a.mu.Unlock()
	if fn != nil {
		fn(charUUID, data)
	}
}

// --- Android NetAdapter implementation backed by Java WledNetBridge ---

type androidNet struct {
	mu           sync.Mutex
	onMDNS       func(transport.MDNSEvent)
	lanTransport *http.Transport
	apTransport  *http.Transport
	pubTransport *http.Transport
	lanClient    *http.Client
	apClient     *http.Client
	publicClient *http.Client
}

func newAndroidNet() *androidNet {
	n := &androidNet{}
	n.lanTransport = &http.Transport{
		DialContext:           n.makeDialContext(false, false),
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
	}
	n.apTransport = &http.Transport{
		DialContext:           n.makeDialContext(true, false),
		MaxIdleConns:          8,
		IdleConnTimeout:       15 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
	}
	n.pubTransport = &http.Transport{
		DialContext:           n.makeDialContext(false, true),
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	n.lanClient = &http.Client{Transport: n.lanTransport, Timeout: 6 * time.Second}
	n.apClient = &http.Client{Transport: n.apTransport, Timeout: 6 * time.Second}
	n.publicClient = &http.Client{Transport: n.pubTransport, Timeout: 15 * time.Second}
	return n
}

func (n *androidNet) makeDialContext(isAP bool, isPublic bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		var handle int64
		if isPublic {
			handle = int64(C.garland_java_net_internet_handle())
		} else if isAP || transport.IsLocalAddr(addr) {
			prefer := C.int(0)
			if isAP {
				prefer = 1
			}
			handle = int64(C.garland_java_net_target_wifi_handle(prefer))
		}

		dialAddr := addr
		if handle > 0 {
			if host, port, err := net.SplitHostPort(addr); err == nil && net.ParseIP(host) == nil {
				chost := C.CString(host)
				resolved := takeCString(C.garland_resolve_host_for_network(chost, C.int64_t(handle)))
				C.free(unsafe.Pointer(chost))
				if resolved != "" {
					dialAddr = net.JoinHostPort(resolved, port)
				}
			}
		}

		d := &net.Dialer{
			Timeout:   4 * time.Second,
			KeepAlive: 20 * time.Second,
		}
		if handle > 0 {
			boundHandle := handle
			d.Control = func(_ string, _ string, c syscall.RawConn) error {
				return c.Control(func(fd uintptr) {
					_ = C.garland_bind_sock_network(C.int(fd), C.int64_t(boundHandle))
				})
			}
		}
		return d.DialContext(ctx, network, dialAddr)
	}
}

func (n *androidNet) NetworkState() (string, string, string) {
	raw := takeCString(C.garland_java_net_state_json())
	var st struct {
		Network string `json:"network"`
		SSID    string `json:"ssid"`
		ApSsid  string `json:"apSsid"`
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil || st.Network == "" {
		return "wifi", "", ""
	}
	return st.Network, st.SSID, st.ApSsid
}

func (n *androidNet) StartMDNS(_ context.Context, onFound func(transport.MDNSEvent)) error {
	n.mu.Lock()
	n.onMDNS = onFound
	n.mu.Unlock()
	res := takeCString(C.garland_java_net_start_mdns())
	return parseJavaError(res, model.ErrLANUnavailable)
}

func (n *androidNet) StopMDNS() error {
	n.mu.Lock()
	n.onMDNS = nil
	n.mu.Unlock()
	C.garland_java_net_stop_mdns()
	return nil
}

func (n *androidNet) ConnectAP(ctx context.Context, ssid, passphrase string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", model.NewError(model.ErrWLEDAPConnectFailed, err.Error())
	}
	type apRes struct {
		ip  string
		err error
	}
	ch := make(chan apRes, 1)
	go func() {
		cs := C.CString(ssid)
		cp := C.CString(passphrase)
		defer C.free(unsafe.Pointer(cs))
		defer C.free(unsafe.Pointer(cp))
		res := takeCString(C.garland_java_net_connect_ap(cs, cp))
		if err := parseJavaError(res, model.ErrWLEDAPConnectFailed); err != nil {
			ch <- apRes{err: err}
			return
		}
		if res == "" {
			res = "4.3.2.1"
		}
		n.apTransport.CloseIdleConnections()
		n.lanTransport.CloseIdleConnections()
		ch <- apRes{ip: res}
	}()
	select {
	case r := <-ch:
		return r.ip, r.err
	case <-ctx.Done():
		C.garland_java_net_disconnect_ap()
		n.apTransport.CloseIdleConnections()
		return "", model.NewError(model.ErrWLEDAPConnectFailed, ctx.Err().Error())
	}
}

func (n *androidNet) DisconnectAP(_ context.Context) error {
	C.garland_java_net_disconnect_ap()
	n.apTransport.CloseIdleConnections()
	return nil
}

func (n *androidNet) HTTPClient(isAP bool) *http.Client {
	if isAP {
		return n.apClient
	}
	return n.lanClient
}

func (n *androidNet) PublicHTTPClient() *http.Client {
	return n.publicClient
}

func (n *androidNet) DialContext(isAP bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return n.makeDialContext(isAP, false)
}

func (n *androidNet) OpenNativeSettings(url string) error {
	cu := C.CString(url)
	defer C.free(unsafe.Pointer(cu))
	res := takeCString(C.garland_java_net_open_settings(cu))
	return parseJavaError(res, model.ErrWLEDHostUnreachable)
}

func (n *androidNet) ShareText(title, text string) error {
	ct := C.CString(title)
	cx := C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(cx))
	res := takeCString(C.garland_java_net_share_text(ct, cx))
	return parseJavaError(res, model.ErrGATTWriteFailed)
}

func (n *androidNet) InstallAPK(apkPath string) error {
	cp := C.CString(apkPath)
	defer C.free(unsafe.Pointer(cp))
	res := takeCString(C.garland_java_net_install_apk(cp))
	return parseJavaError(res, model.ErrGATTWriteFailed)
}

func (n *androidNet) deliverMDNS(ev transport.MDNSEvent) {
	n.mu.Lock()
	fn := n.onMDNS
	n.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}

// --- Android AudioAdapter implementation backed by Java MicBridge ---

type androidAudio struct{}

func (a *androidAudio) Start() error {
	res := takeCString(C.garland_java_audio_start())
	return parseJavaError(res, model.ErrMicPermissionDenied)
}

func (a *androidAudio) Stop() error {
	C.garland_java_audio_stop()
	return nil
}

// --- JNI Exports (io.github.mtrskeen.garland.NativeCore) ---

func goStringFromJString(env *C.JNIEnv, js C.jstring) string {
	if js == 0 {
		return ""
	}
	utf := C.garland_get_utf(env, js)
	if utf == nil {
		return ""
	}
	s := C.GoString(utf)
	C.garland_release_utf(env, js, utf)
	return s
}

func goBytesFromJByteArray(env *C.JNIEnv, arr C.jbyteArray) []byte {
	if arr == 0 {
		return nil
	}
	n := int(C.garland_array_len(env, arr))
	if n <= 0 {
		return nil
	}
	out := make([]byte, n)
	C.garland_copy_bytes(env, arr, (*C.jbyte)(unsafe.Pointer(&out[0])), C.jsize(n))
	return out
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeInit
func Java_io_github_mtrskeen_garland_NativeCore_nativeInit(env *C.JNIEnv, _ C.jclass, jDataDir C.jstring, hostObj C.jobject) C.jboolean {
	dataDir := goStringFromJString(env, jDataDir)
	C.garland_jni_init_refs(env, hostObj)

	rtMu.Lock()
	defer rtMu.Unlock()
	if engine != nil {
		engine.Close()
		engine = nil
	}
	bleAdapter = newAndroidBLE()
	netAdapter = newAndroidNet()
	audAdapter = &androidAudio{}
	eng, err := core.New(core.Options{
		DataDir: dataDir,
		BLE:     bleAdapter,
		Net:     netAdapter,
		Audio:   audAdapter,
	})
	if err != nil {
		return C.JNI_FALSE
	}
	engine = eng
	dispatcher = bridge.New(eng, func(jsonMsg string) {
		cs := C.CString(jsonMsg)
		defer C.free(unsafe.Pointer(cs))
		C.garland_java_on_core_message(cs)
	})
	return C.JNI_TRUE
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeShutdown
func Java_io_github_mtrskeen_garland_NativeCore_nativeShutdown(env *C.JNIEnv, _ C.jclass) {
	rtMu.Lock()
	eng := engine
	engine = nil
	dispatcher = nil
	rtMu.Unlock()
	if eng != nil {
		eng.Close()
	}
	C.garland_jni_release_refs(env)
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeHandleRequest
func Java_io_github_mtrskeen_garland_NativeCore_nativeHandleRequest(env *C.JNIEnv, _ C.jclass, jReq C.jstring) {
	reqStr := goStringFromJString(env, jReq)
	rtMu.Lock()
	disp := dispatcher
	rtMu.Unlock()
	if disp == nil {
		return
	}
	go func() {
		timeout := 15 * time.Second
		if strings.Contains(reqStr, `"wled.connectAp"`) {
			timeout = 40 * time.Second
		} else if strings.Contains(reqStr, `"app.installUpdate"`) {
			timeout = 115 * time.Second
		} else if strings.Contains(reqStr, `"diag.openSession"`) || strings.Contains(reqStr, `"diag.probeHttp"`) {
			timeout = 25 * time.Second
		} else if strings.Contains(reqStr, `"scenepack.updateUrl"`) || strings.Contains(reqStr, `"app.checkUpdate"`) {
			timeout = 20 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		resp := disp.HandleJSON(ctx, reqStr)
		cs := C.CString(resp)
		defer C.free(unsafe.Pointer(cs))
		C.garland_java_on_core_message(cs)
	}()
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleAdapterState
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleAdapterState(env *C.JNIEnv, _ C.jclass, jState C.jstring) {
	st := goStringFromJString(env, jState)
	rtMu.Lock()
	eng := engine
	rtMu.Unlock()
	if eng != nil {
		go eng.NotifyBLEAdapterState(st)
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleScanResult
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleScanResult(env *C.JNIEnv, _ C.jclass, jMac C.jstring, jName C.jstring, rssi C.jint, jRec C.jbyteArray) {
	ev := transport.BLEScanEvent{
		MAC:        goStringFromJString(env, jMac),
		Name:       goStringFromJString(env, jName),
		RSSI:       int(rssi),
		ScanRecord: goBytesFromJByteArray(env, jRec),
	}
	rtMu.Lock()
	ble := bleAdapter
	rtMu.Unlock()
	if ble != nil {
		go ble.deliverScan(ev)
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleNotify
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleNotify(env *C.JNIEnv, _ C.jclass, jMac C.jstring, jChr C.jstring, jData C.jbyteArray) {
	mac := goStringFromJString(env, jMac)
	chr := goStringFromJString(env, jChr)
	data := goBytesFromJByteArray(env, jData)
	rtMu.Lock()
	ble := bleAdapter
	rtMu.Unlock()
	if ble != nil {
		go ble.deliverNotify(mac, chr, data)
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleDisconnected
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnBleDisconnected(env *C.JNIEnv, _ C.jclass, jMac C.jstring) {
	mac := strings.ToUpper(goStringFromJString(env, jMac))
	rtMu.Lock()
	eng := engine
	rtMu.Unlock()
	if eng != nil {
		go func() {
			_ = eng.Disconnect(context.Background(), mac)
		}()
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnMdnsFound
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnMdnsFound(env *C.JNIEnv, _ C.jclass, jName C.jstring, jHost C.jstring, jIP C.jstring, port C.jint) {
	ev := transport.MDNSEvent{
		Name: goStringFromJString(env, jName),
		Host: goStringFromJString(env, jHost),
		IP:   goStringFromJString(env, jIP),
		Port: int(port),
	}
	rtMu.Lock()
	netA := netAdapter
	rtMu.Unlock()
	if netA != nil {
		go netA.deliverMDNS(ev)
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnLanState
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnLanState(env *C.JNIEnv, _ C.jclass, jNet C.jstring, jSSID C.jstring, jApSsid C.jstring) {
	netName := goStringFromJString(env, jNet)
	ssid := goStringFromJString(env, jSSID)
	apSsid := goStringFromJString(env, jApSsid)
	rtMu.Lock()
	eng := engine
	rtMu.Unlock()
	if eng != nil {
		go eng.NotifyLANState(netName, ssid, apSsid)
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnPhoneAudio
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnPhoneAudio(env *C.JNIEnv, cls C.jclass, level C.jint, beat C.jboolean) {
	_, _ = env, cls
	rtMu.Lock()
	eng := engine
	rtMu.Unlock()
	if eng != nil {
		go eng.OnPhoneAudioFrame(int(level), beat != 0)
	}
}

//export Java_io_github_mtrskeen_garland_NativeCore_nativeOnMicPermissionResult
func Java_io_github_mtrskeen_garland_NativeCore_nativeOnMicPermissionResult(env *C.JNIEnv, cls C.jclass, granted C.jboolean) {
	_, _ = env, cls
	rtMu.Lock()
	eng := engine
	rtMu.Unlock()
	if eng != nil {
		go eng.OnMicPermissionResult(granted != 0)
	}
}
