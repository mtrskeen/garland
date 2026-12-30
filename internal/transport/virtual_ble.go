package transport

import (
	"context"
	"strings"
	"sync"

	"github.com/mtrskeen/garland/internal/model"
)

// VirtualWrite records a single GATT write made against a VirtualBLEDevice.
type VirtualWrite struct {
	ServiceUUID  string
	CharUUID     string
	Data         []byte
	WithResponse bool
}

// VirtualBLEDevice models one BLE peripheral in VirtualBLEAdapter.
type VirtualBLEDevice struct {
	ScanEvent  BLEScanEvent
	MTU        int
	Services   []model.GattService
	CharValues map[string][]byte // keyed by lowercase short or full UUID
	Busy       bool
	ConnectErr error
	WriteErr   error
	ReadErr    error
	OnWrite    func(dev *VirtualBLEDevice, svc, chr string, data []byte, emitNotify func(charUUID string, payload []byte))
	OnRead     func(dev *VirtualBLEDevice, svc, chr string) ([]byte, error)

	mu        sync.Mutex
	connected bool
	writes    []VirtualWrite
	subs      map[string]func(charUUID string, data []byte)
}

// Writes returns a copy of all writes sent to this virtual device.
func (d *VirtualBLEDevice) Writes() []VirtualWrite {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]VirtualWrite, len(d.writes))
	for i, w := range d.writes {
		out[i] = VirtualWrite{
			ServiceUUID:  w.ServiceUUID,
			CharUUID:     w.CharUUID,
			Data:         append([]byte(nil), w.Data...),
			WithResponse: w.WithResponse,
		}
	}
	return out
}

// ClearWrites resets recorded writes.
func (d *VirtualBLEDevice) ClearWrites() {
	d.mu.Lock()
	d.writes = nil
	d.mu.Unlock()
}

// EmitNotify delivers a simulated GATT notification to subscribed callbacks.
func (d *VirtualBLEDevice) EmitNotify(charUUID string, data []byte) {
	low := strings.ToLower(charUUID)
	d.mu.Lock()
	cb := d.subs[low]
	if cb == nil {
		for k, fn := range d.subs {
			if k == low || strings.Contains(k, low) || strings.Contains(low, k) {
				cb = fn
				break
			}
		}
	}
	d.mu.Unlock()
	if cb != nil {
		cb(charUUID, append([]byte(nil), data...))
	}
}

// IsConnected reports whether this virtual peripheral currently has an active GATT connection.
func (d *VirtualBLEDevice) IsConnected() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.connected
}

// VirtualBLEAdapter is a thread-safe in-memory BLEAdapter for contract tests.
type VirtualBLEAdapter struct {
	mu             sync.Mutex
	state          string
	devices        map[string]*VirtualBLEDevice
	scanning       bool
	startScanCalls int
	onScanCb       func(BLEScanEvent)
}

func NewVirtualBLEAdapter() *VirtualBLEAdapter {
	return &VirtualBLEAdapter{
		state:   "on",
		devices: make(map[string]*VirtualBLEDevice),
	}
}

func (a *VirtualBLEAdapter) SetAdapterState(st string) {
	a.mu.Lock()
	a.state = st
	a.mu.Unlock()
}

func (a *VirtualBLEAdapter) AddDevice(dev *VirtualBLEDevice) {
	a.mu.Lock()
	mac := strings.ToUpper(dev.ScanEvent.MAC)
	dev.ScanEvent.MAC = mac
	if dev.MTU == 0 {
		dev.MTU = 186
	}
	if dev.subs == nil {
		dev.subs = make(map[string]func(string, []byte))
	}
	a.devices[mac] = dev
	a.mu.Unlock()
}

func (a *VirtualBLEAdapter) Device(mac string) *VirtualBLEDevice {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.devices[strings.ToUpper(mac)]
}

func (a *VirtualBLEAdapter) AdapterState() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

func (a *VirtualBLEAdapter) StartScanCalls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.startScanCalls
}

// EmitScan pushes an advertisement packet to an active scan listener (for throttle tests).
func (a *VirtualBLEAdapter) EmitScan(ev BLEScanEvent) {
	a.mu.Lock()
	cb := a.onScanCb
	a.mu.Unlock()
	if cb != nil {
		cb(ev)
	}
}

func (a *VirtualBLEAdapter) StartScan(ctx context.Context, onResult func(BLEScanEvent)) error {
	a.mu.Lock()
	a.startScanCalls++
	if a.state == "off" {
		a.mu.Unlock()
		return model.NewError(model.ErrBLEAdapterOff, "Bluetooth is off")
	}
	if a.state == "permissions_missing" {
		a.mu.Unlock()
		return model.NewError(model.ErrBLEPermissionsDenied, "BLE permissions denied")
	}
	a.scanning = true
	a.onScanCb = onResult
	list := make([]BLEScanEvent, 0, len(a.devices))
	for _, d := range a.devices {
		list = append(list, d.ScanEvent)
	}
	a.mu.Unlock()

	for _, ev := range list {
		if ctx.Err() != nil {
			break
		}
		onResult(ev)
	}
	return nil
}

func (a *VirtualBLEAdapter) StopScan() error {
	a.mu.Lock()
	a.scanning = false
	a.onScanCb = nil
	a.mu.Unlock()
	return nil
}

func (a *VirtualBLEAdapter) IsScanning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.scanning
}

func (a *VirtualBLEAdapter) Connect(_ context.Context, mac string, requestMTU int) (*GattSession, error) {
	a.mu.Lock()
	st := a.state
	dev := a.devices[strings.ToUpper(mac)]
	a.mu.Unlock()

	if st == "off" {
		return nil, model.NewError(model.ErrBLEAdapterOff, "Bluetooth is off")
	}
	if st == "permissions_missing" {
		return nil, model.NewError(model.ErrBLEPermissionsDenied, "BLE permissions denied")
	}
	if dev == nil {
		return nil, model.NewError(model.ErrDeviceNotFound, "BLE device not found")
	}
	dev.mu.Lock()
	defer dev.mu.Unlock()
	if dev.ConnectErr != nil {
		return nil, dev.ConnectErr
	}
	if dev.Busy {
		return nil, model.NewError(model.ErrDeviceBusySingleConn, "controller busy with another connection")
	}
	dev.connected = true
	mtu := dev.MTU
	if requestMTU > 0 && requestMTU < mtu {
		mtu = requestMTU
	}
	return &GattSession{
		MAC:      dev.ScanEvent.MAC,
		MTU:      mtu,
		Services: append([]model.GattService(nil), dev.Services...),
	}, nil
}

func (a *VirtualBLEAdapter) Disconnect(mac string) error {
	a.mu.Lock()
	dev := a.devices[strings.ToUpper(mac)]
	a.mu.Unlock()
	if dev != nil {
		dev.mu.Lock()
		dev.connected = false
		dev.mu.Unlock()
	}
	return nil
}

func (a *VirtualBLEAdapter) Write(_ context.Context, mac, serviceUUID, charUUID string, data []byte, withResponse bool) error {
	a.mu.Lock()
	dev := a.devices[strings.ToUpper(mac)]
	a.mu.Unlock()
	if dev == nil {
		return model.NewError(model.ErrDeviceNotFound, "BLE device not found")
	}
	dev.mu.Lock()
	if !dev.connected {
		dev.mu.Unlock()
		return model.NewError(model.ErrDeviceDisconnected, "BLE device disconnected")
	}
	if dev.WriteErr != nil {
		err := dev.WriteErr
		dev.mu.Unlock()
		return err
	}
	cp := append([]byte(nil), data...)
	dev.writes = append(dev.writes, VirtualWrite{
		ServiceUUID:  serviceUUID,
		CharUUID:     charUUID,
		Data:         cp,
		WithResponse: withResponse,
	})
	cb := dev.OnWrite
	dev.mu.Unlock()

	if cb != nil {
		cb(dev, serviceUUID, charUUID, cp, dev.EmitNotify)
	}
	return nil
}

func (a *VirtualBLEAdapter) Read(_ context.Context, mac, serviceUUID, charUUID string) ([]byte, error) {
	a.mu.Lock()
	dev := a.devices[strings.ToUpper(mac)]
	a.mu.Unlock()
	if dev == nil {
		return nil, model.NewError(model.ErrDeviceNotFound, "BLE device not found")
	}
	dev.mu.Lock()
	if !dev.connected {
		dev.mu.Unlock()
		return nil, model.NewError(model.ErrDeviceDisconnected, "BLE device disconnected")
	}
	if dev.ReadErr != nil {
		err := dev.ReadErr
		dev.mu.Unlock()
		return nil, err
	}
	onRead := dev.OnRead
	low := strings.ToLower(charUUID)
	var val []byte
	var found bool
	if dev.CharValues != nil {
		if v, ok := dev.CharValues[low]; ok {
			val = append([]byte(nil), v...)
			found = true
		} else {
			for k, v := range dev.CharValues {
				lk := strings.ToLower(k)
				if lk == low || strings.Contains(lk, low) || strings.Contains(low, lk) {
					val = append([]byte(nil), v...)
					found = true
					break
				}
			}
		}
	}
	dev.mu.Unlock()
	if onRead != nil {
		return onRead(dev, serviceUUID, charUUID)
	}
	if found {
		return val, nil
	}
	return []byte{}, nil
}

func (a *VirtualBLEAdapter) Subscribe(_ context.Context, mac, _, charUUID string, cb func(charUUID string, data []byte)) error {
	a.mu.Lock()
	dev := a.devices[strings.ToUpper(mac)]
	a.mu.Unlock()
	if dev == nil {
		return model.NewError(model.ErrDeviceNotFound, "BLE device not found")
	}
	dev.mu.Lock()
	if dev.subs == nil {
		dev.subs = make(map[string]func(string, []byte))
	}
	dev.subs[strings.ToLower(charUUID)] = cb
	dev.mu.Unlock()
	return nil
}

func (a *VirtualBLEAdapter) InspectGatt(_ context.Context, mac string) (*model.GattTree, error) {
	a.mu.Lock()
	dev := a.devices[strings.ToUpper(mac)]
	a.mu.Unlock()
	if dev == nil {
		return nil, model.NewError(model.ErrDeviceNotFound, "BLE device not found")
	}
	dev.mu.Lock()
	defer dev.mu.Unlock()
	return &model.GattTree{
		MTU:      dev.MTU,
		Services: append([]model.GattService(nil), dev.Services...),
	}, nil
}
