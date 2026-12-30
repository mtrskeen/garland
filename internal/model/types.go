// Package model defines the normalized domain structures shared between the
// native Go core, protocol drivers, persistent store, and the WebView Bridge API.
package model

// Controller families.
const (
	FamilyZengge    = "zengge"
	FamilyBanlanX   = "banlanx"
	FamilyStarlight = "starlight"
	FamilyWLED      = "wled"
	FamilyUnknown   = "unknown"
)

// Transports.
const (
	TransportBLE     = "ble"
	TransportWiFiLAN = "wifi_lan"
)

// Connection states.
const (
	ConnDisconnected   = "disconnected"
	ConnScanning       = "scanning"
	ConnConnecting     = "connecting"
	ConnReady          = "ready"
	ConnBusyOtherApp   = "busy_other_app"
	ConnUnreachableLAN = "unreachable_lan"
	ConnError          = "error"
)

// Active light modes.
const (
	ModeColor       = "color"
	ModeWhiteCCT    = "white_cct"
	ModeScene       = "scene"
	ModePreset      = "preset"
	ModeHardwareMic = "hardware_mic"
)

// RGB holds 8-bit red, green, blue components.
type RGB struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
}

// RGBW holds 8-bit red, green, blue and optional white components.
type RGBW struct {
	R uint8  `json:"r"`
	G uint8  `json:"g"`
	B uint8  `json:"b"`
	W *uint8 `json:"w,omitempty"`
}

// CCT holds white warmth (0 = cool 6500K, 100 = warm 2700K) and white level.
type CCT struct {
	WarmthPct     int `json:"warmthPct"`
	WhiteLevelPct int `json:"whiteLevelPct"`
}

// TransportMeta describes transport-specific live metadata.
type TransportMeta struct {
	Kind     string `json:"kind"`               // "ble" | "wifi"
	MAC      string `json:"mac,omitempty"`      // BLE MAC
	RSSI     *int   `json:"rssi,omitempty"`     // BLE RSSI
	IP       string `json:"ip,omitempty"`       // WLED IP (LAN or 4.3.2.1)
	Host     string `json:"host,omitempty"`     // WLED hostname / mDNS
	WledMode string `json:"wledMode,omitempty"` // "" | "lan" | "ap"
	ApSsid   string `json:"apSsid,omitempty"`   // WLED AP SSID
	ApJoined bool   `json:"apJoined,omitempty"` // Joined to this WLED AP
	WS       bool   `json:"ws,omitempty"`       // WLED WebSocket live
}

// SceneState tracks the currently selected animation and its parameters.
type SceneState struct {
	SceneID          string `json:"sceneId"`
	NativeID         int    `json:"nativeId"`
	SpeedPct         int    `json:"speedPct"`
	IntensityPct     int    `json:"intensityPct"`
	DirectionForward bool   `json:"directionForward"`
	LengthPct        int    `json:"lengthPct"`
	Paused           bool   `json:"paused"`
	Loop             bool   `json:"loop"`
}

// HardwareMicState tracks controller-side autonomous sound reactivity.
type HardwareMicState struct {
	Enabled        bool   `json:"enabled"`
	EffectID       string `json:"effectId"`
	NativeEffectID int    `json:"nativeEffectId"`
	SensitivityPct int    `json:"sensitivityPct"`
	PrimaryColor   *RGB   `json:"primaryColor,omitempty"`
	SecondaryColor *RGB   `json:"secondaryColor,omitempty"`
}

// SegmentItem describes a WLED strip segment.
type SegmentItem struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Start    int    `json:"start"`
	Stop     int    `json:"stop"`
	Selected bool   `json:"selected"`
}

// SegmentsState describes segment selection for WLED.
type SegmentsState struct {
	All   bool          `json:"all"`
	Items []SegmentItem `json:"items"`
}

// DeviceCapabilities describes normalized controls supported by a controller.
type DeviceCapabilities struct {
	Transport                 string `json:"transport"`
	SupportsRGB               bool   `json:"supportsRgb"`
	SupportsWhite             bool   `json:"supportsWhite"`
	SupportsCCT               bool   `json:"supportsCct"`
	SupportsColorSlots        int    `json:"supportsColorSlots"`
	SupportsPalettes          bool   `json:"supportsPalettes"`
	SupportsDevicePresets     bool   `json:"supportsDevicePresets"`
	SupportsSegments          bool   `json:"supportsSegments"`
	SupportsSpeed             bool   `json:"supportsSpeed"`
	SupportsIntensity         bool   `json:"supportsIntensity"`
	SupportsDirection         bool   `json:"supportsDirection"`
	SupportsEffectLength      bool   `json:"supportsEffectLength"`
	SupportsEffectPause       bool   `json:"supportsEffectPause"`
	SupportsEffectLoop        bool   `json:"supportsEffectLoop"`
	SupportsHardwareMic       bool   `json:"supportsHardwareMic"`
	SupportsMicColor          bool   `json:"supportsMicColor"`
	SupportsMicBrightness     bool   `json:"supportsMicBrightness"`
	SupportsStateReadback     bool   `json:"supportsStateReadback"`
	SingleConnectionExclusive bool   `json:"singleConnectionExclusive"`
	MinWriteIntervalMs        int    `json:"minWriteIntervalMs"`
	ChannelsCount             int    `json:"channelsCount"`
}

// DeviceState holds the normalized live state of a garland.
type DeviceState struct {
	Connection      string           `json:"connection"`
	TransportMeta   *TransportMeta   `json:"transportMeta,omitempty"`
	Power           bool             `json:"power"`
	ActiveMode      string           `json:"activeMode"`
	Brightness      int              `json:"brightness"`
	Color           RGB              `json:"color"`
	SecondaryColors []RGB            `json:"secondaryColors"`
	CCT             CCT              `json:"cct"`
	PaletteID       *int             `json:"paletteId"`
	Scene           SceneState       `json:"scene"`
	ActivePresetID  *int             `json:"activePresetId"`
	Segments        *SegmentsState   `json:"segments"`
	HardwareMic     HardwareMicState `json:"hardwareMic"`
	RSSI            *int             `json:"rssi"`
	LastSeenMs      int64            `json:"lastSeenMs"`
	GroupPreset     string           `json:"groupPreset,omitempty"`
}

// TimerConfig represents a controller on/off timer (Star Lighting).
type TimerConfig struct {
	On      bool   `json:"on"`
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"` // "HH:MM"
	Days    string `json:"days"` // "daily" | "weekdays" | "weekends"
}

// NightlightConfig represents WLED nightlight parameters.
type NightlightConfig struct {
	On     bool `json:"on"`
	DurMin int  `json:"durMin"`
}

// UDPSyncConfig represents WLED UDP sync send/receive toggles.
type UDPSyncConfig struct {
	Send bool `json:"send"`
	Recv bool `json:"recv"`
}

// WledConnConfig stores WLED LAN vs AP connection settings.
type WledConnConfig struct {
	Mode         string `json:"mode"` // "lan" | "ap"
	Host         string `json:"host,omitempty"`
	ApSsid       string `json:"apSsid,omitempty"`
	ApPassphrase string `json:"apPassphrase,omitempty"`
	ApIP         string `json:"apIp,omitempty"`
}

// DeviceConfig stores persistent per-garland configuration.
type DeviceConfig struct {
	ColorOrder     string            `json:"colorOrder"`
	LEDCount       int               `json:"ledCount"`
	LightType      string            `json:"lightType,omitempty"`
	OnPowerState   string            `json:"onPowerState,omitempty"`
	Timers         []TimerConfig     `json:"timers,omitempty"`
	MaxPowerMa     int               `json:"maxPowerMa,omitempty"`
	BootOn         bool              `json:"bootOn,omitempty"`
	BootBrightness int               `json:"bootBrightness,omitempty"`
	BootPresetID   int               `json:"bootPresetId,omitempty"`
	Nightlight     *NightlightConfig `json:"nightlight,omitempty"`
	UDPSync        *UDPSyncConfig    `json:"udpSync,omitempty"`
	WledConn       *WledConnConfig   `json:"wledConn,omitempty"`
}

// ConfigPatch holds optional fields sent via device.setConfig.
type ConfigPatch struct {
	ColorOrder     *string           `json:"colorOrder,omitempty"`
	LEDCount       *int              `json:"ledCount,omitempty"`
	LightType      *string           `json:"lightType,omitempty"`
	OnPowerState   *string           `json:"onPowerState,omitempty"`
	Timers         []TimerConfig     `json:"timers,omitempty"`
	MaxPowerMa     *int              `json:"maxPowerMa,omitempty"`
	BootOn         *bool             `json:"bootOn,omitempty"`
	BootBrightness *int              `json:"bootBrightness,omitempty"`
	BootPresetID   *int              `json:"bootPresetId,omitempty"`
	Nightlight     *NightlightConfig `json:"nightlight,omitempty"`
	UDPSync        *UDPSyncConfig    `json:"udpSync,omitempty"`
	WledConn       *WledConnConfig   `json:"wledConn,omitempty"`
}

// ConfigOptions declares what settings UI renders for this device.
type ConfigOptions struct {
	ColorOrders   []string `json:"colorOrders,omitempty"`
	LEDRange      []int    `json:"ledRange,omitempty"`
	LightTypes    []string `json:"lightTypes,omitempty"`
	OnPowerStates []string `json:"onPowerStates,omitempty"`
	Timers        bool     `json:"timers,omitempty"`
}

// WledInfo exposes live telemetry for a WLED controller.
type WledInfo struct {
	Ver           string `json:"ver"`
	Arch          string `json:"arch"`
	LEDs          int    `json:"leds"`
	FPS           int    `json:"fps"`
	WifiSignalPct *int   `json:"wifiSignalPct"`
	RSSI          *int   `json:"rssi"`
	UptimeS       int64  `json:"uptimeS"`
	FreeHeap      int64  `json:"freeHeap"`
	MAC           string `json:"mac"`
	Segments      int    `json:"segments"`
}

// SceneProfile describes one color/palette variant of a collapsed scene animation.
type SceneProfile struct {
	ID       string   `json:"id"`
	NativeID int      `json:"nativeId"`
	Name     string   `json:"name"`
	Palette  []string `json:"palette"`
}

// SceneItem represents one entry in a device's scene catalog.
type SceneItem struct {
	ID            string         `json:"id"`
	NativeID      int            `json:"nativeId"`
	Name          string         `json:"name"`
	Category      string         `json:"category"` // calm | rainbow | dynamic | holiday
	Palette       []string       `json:"palette"`
	Profiles      []SceneProfile `json:"profiles,omitempty"`
	SupportsColor bool           `json:"supportsColor,omitempty"`
}

// MicItem represents one controller-side hardware microphone mode.
type MicItem struct {
	ID            string `json:"id"`
	NativeID      int    `json:"nativeId"`
	Name          string `json:"name"`
	SupportsColor bool   `json:"supportsColor"`
}

// PaletteItem represents a WLED palette.
type PaletteItem struct {
	ID     int      `json:"id"`
	Name   string   `json:"name"`
	Colors []string `json:"colors"`
}

// DevicePresetItem represents an onboard WLED preset.
type DevicePresetItem struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Palette []string `json:"palette"`
}

// DeviceCatalog holds scenes, mic modes, palettes and controller presets.
type DeviceCatalog struct {
	Scenes   []SceneItem        `json:"scenes"`
	Mic      []MicItem          `json:"mic"`
	Palettes []PaletteItem      `json:"palettes,omitempty"`
	Presets  []DevicePresetItem `json:"presets,omitempty"`
}

// Device is the complete UI-facing descriptor of a saved garland.
type Device struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	Family        string             `json:"family"`
	Model         string             `json:"model"`
	SubProtocol   string             `json:"subProtocol"`
	Caps          DeviceCapabilities `json:"caps"`
	State         DeviceState        `json:"state"`
	Catalog       DeviceCatalog      `json:"catalog"`
	Config        DeviceConfig       `json:"config"`
	ConfigOptions ConfigOptions      `json:"configOptions"`
	Info          *WledInfo          `json:"info,omitempty"`
}

// Clone returns a deep copy of DeviceState safe for concurrent serialization.
func (s DeviceState) Clone() DeviceState {
	cp := s
	if s.TransportMeta != nil {
		tm := *s.TransportMeta
		if s.TransportMeta.RSSI != nil {
			r := *s.TransportMeta.RSSI
			tm.RSSI = &r
		}
		cp.TransportMeta = &tm
	}
	if s.SecondaryColors != nil {
		cp.SecondaryColors = append([]RGB(nil), s.SecondaryColors...)
	}
	if s.PaletteID != nil {
		v := *s.PaletteID
		cp.PaletteID = &v
	}
	if s.ActivePresetID != nil {
		v := *s.ActivePresetID
		cp.ActivePresetID = &v
	}
	if s.Segments != nil {
		sg := SegmentsState{All: s.Segments.All, Items: append([]SegmentItem(nil), s.Segments.Items...)}
		cp.Segments = &sg
	}
	if s.HardwareMic.PrimaryColor != nil {
		c := *s.HardwareMic.PrimaryColor
		cp.HardwareMic.PrimaryColor = &c
	}
	if s.HardwareMic.SecondaryColor != nil {
		c := *s.HardwareMic.SecondaryColor
		cp.HardwareMic.SecondaryColor = &c
	}
	if s.RSSI != nil {
		v := *s.RSSI
		cp.RSSI = &v
	}
	return cp
}

// Clone returns a deep copy of Device safe for concurrent JSON marshaling.
func (d Device) Clone() Device {
	cp := d
	cp.State = d.State.Clone()
	if d.Config.Timers != nil {
		cp.Config.Timers = append([]TimerConfig(nil), d.Config.Timers...)
	}
	if d.Config.Nightlight != nil {
		nl := *d.Config.Nightlight
		cp.Config.Nightlight = &nl
	}
	if d.Config.UDPSync != nil {
		u := *d.Config.UDPSync
		cp.Config.UDPSync = &u
	}
	if d.Config.WledConn != nil {
		wc := *d.Config.WledConn
		cp.Config.WledConn = &wc
	}
	if d.Info != nil {
		inf := *d.Info
		if d.Info.WifiSignalPct != nil {
			v := *d.Info.WifiSignalPct
			inf.WifiSignalPct = &v
		}
		if d.Info.RSSI != nil {
			v := *d.Info.RSSI
			inf.RSSI = &v
		}
		cp.Info = &inf
	}
	return cp
}

// Group represents an optional synchronous group of garlands (mixed BLE + WLED).
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

// FavoriteTarget identifies the device or group a favorite applies to.
type FavoriteTarget struct {
	Kind string `json:"kind"` // "device" | "group"
	ID   string `json:"id"`
}

// FavoriteSnapshot captures saved state for one-tap recall.
type FavoriteSnapshot struct {
	ActiveMode    string `json:"activeMode,omitempty"`
	Color         *RGB   `json:"color,omitempty"`
	WarmthPct     *int   `json:"warmthPct,omitempty"`
	WhiteLevelPct *int   `json:"whiteLevelPct,omitempty"`
	SceneNativeID *int   `json:"sceneNativeId,omitempty"`
	PresetID      *int   `json:"presetId,omitempty"`
	PaletteID     *int   `json:"paletteId,omitempty"`
	MicEffectID   *int   `json:"micEffectId,omitempty"`
	Preset        string `json:"preset,omitempty"` // cross-brand preset ID for groups
	Brightness    *int   `json:"brightness,omitempty"`
}

// Favorite is a one-tap saved lighting scene.
type Favorite struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Target   FavoriteTarget    `json:"target"`
	Preview  []string          `json:"preview"`
	Snapshot *FavoriteSnapshot `json:"snapshot,omitempty"`
}

// CrossPreset maps a semantic group preset to native effect IDs per family.
type CrossPreset struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Category string         `json:"category"`
	Palette  []string       `json:"palette"`
	Mic      bool           `json:"mic,omitempty"`
	Map      map[string]int `json:"-"`
}

// DiscoveredDevice is emitted via scan.discovered during BLE/mDNS discovery.
type DiscoveredDevice struct {
	Address      string       `json:"address"`
	Name         string       `json:"name"`
	Family       string       `json:"family"`
	Model        string       `json:"model"`
	SubProtocol  string       `json:"subProtocol"`
	Transport    string       `json:"transport"` // "ble" | "wifi_lan"
	IP           string       `json:"ip,omitempty"`
	Host         string       `json:"host,omitempty"`
	RSSI         int          `json:"rssi"`
	Compatible   bool         `json:"compatible"`
	Busy         bool         `json:"busy"`
	CompanyID    string       `json:"companyId,omitempty"`
	ServiceUUIDs []string     `json:"serviceUuids,omitempty"`
	Hint         string       `json:"hint,omitempty"`
	BLEVersion   byte         `json:"-"`
	ProductID    uint16       `json:"-"`
	AdvDiag      *AdvInfoDiag `json:"-"`
}

// AdvInfoDiag stores raw BLE advertisement details for one-tap diagnostics.
type AdvInfoDiag struct {
	MAC              string   `json:"mac"`
	Name             string   `json:"name"`
	RSSI             int      `json:"rssi"`
	CompanyID        string   `json:"companyId"`
	ServiceUUIDs     []string `json:"serviceUuids,omitempty"`
	ServiceData      string   `json:"serviceData"`
	ManufacturerData string   `json:"manufacturerData"`
	ScanRecordHex    string   `json:"scanRecordHex"`
	Classifier       string   `json:"classifier"`
}

// GattChar describes a GATT characteristic for diagnostics.
type GattChar struct {
	UUID       string   `json:"uuid"`
	Props      []string `json:"props"`
	Desc       []string `json:"desc,omitempty"`
	ValueHex   string   `json:"valueHex,omitempty"`
	ValueASCII string   `json:"valueAscii,omitempty"`
}

// GattService describes a GATT service and its characteristics.
type GattService struct {
	UUID  string     `json:"uuid"`
	Chars []GattChar `json:"chars"`
}

// GattTree describes the negotiated MTU and discovered GATT hierarchy.
type GattTree struct {
	MTU      int           `json:"mtu"`
	Services []GattService `json:"services"`
}

// DiagFrame is a single TX or RX frame in the diagnostic ring buffer.
type DiagFrame struct {
	TS       int64  `json:"ts"`
	DeviceID string `json:"deviceId"`
	Dir      string `json:"dir"` // "TX" | "RX"
	Char     string `json:"char"`
	Hex      string `json:"hex"`
	JSON     bool   `json:"json,omitempty"`
	Note     string `json:"note,omitempty"`
}

// GroupFailure reports a single device failure during group fan-out.
type GroupFailure struct {
	DeviceID string `json:"deviceId"`
	Code     string `json:"code"`
	Message  string `json:"message,omitempty"`
}

// BootstrapPayload is returned by app.getBootstrap.
type BootstrapPayload struct {
	App       AppInfo       `json:"app"`
	BLE       BLEStatus     `json:"ble"`
	LAN       LANStatus     `json:"lan"`
	Devices   []Device      `json:"devices"`
	Groups    []Group       `json:"groups"`
	Favorites []Favorite    `json:"favorites"`
	Presets   []CrossPreset `json:"presets"`
}

type AppInfo struct {
	Version   string `json:"version"`
	Simulator bool   `json:"simulator"`
}

type BLEStatus struct {
	Adapter string `json:"adapter"` // "on" | "off" | "permissions_missing"
}

type LANStatus struct {
	Network string  `json:"network"` // "wifi" | "unavailable"
	SSID    string  `json:"ssid"`
	ApSsid  *string `json:"apSsid"`
}

// DiagDeviceInfo holds parsed standard 0x1800 (Generic Access) and 0x180A (Device Info) fields.
type DiagDeviceInfo struct {
	DeviceName   string `json:"deviceName,omitempty"`
	Appearance   string `json:"appearance,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	ModelNumber  string `json:"modelNumber,omitempty"`
	SerialNumber string `json:"serialNumber,omitempty"`
	HardwareRev  string `json:"hardwareRev,omitempty"`
	FirmwareRev  string `json:"firmwareRev,omitempty"`
	SoftwareRev  string `json:"softwareRev,omitempty"`
	PnPID        string `json:"pnpId,omitempty"`
}

// DiagClassification summarizes heuristic protocol matching for an unknown device.
type DiagClassification struct {
	GuessedFamily   string   `json:"guessedFamily"`
	Confidence      string   `json:"confidence"` // "high" | "medium" | "low"
	Reasons         []string `json:"reasons"`
	SuggestedProbes []string `json:"suggestedProbes,omitempty"`
}

// DiagProbeAction describes one safe one-tap probe command (on / red / off).
type DiagProbeAction struct {
	Action string `json:"action"` // "on" | "red" | "off"
	Label  string `json:"label"`
	Hex    string `json:"hex"`
}

// DiagProbePreset groups one-tap probe commands for a known LED controller protocol.
type DiagProbePreset struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Hint         string            `json:"hint,omitempty"`
	ServiceUUIDs []string          `json:"serviceUuids,omitempty"`
	WriteUUIDs   []string          `json:"writeUuids,omitempty"`
	Actions      []DiagProbeAction `json:"actions"`
}

// DiagReaction binds a user-observed light reaction to the TX command and recent RX frames.
type DiagReaction struct {
	TS        int64       `json:"ts"`
	Reaction  string      `json:"reaction"` // "turned_on" | "changed_color" | "blinked" | "turned_off" | "other"
	Note      string      `json:"note,omitempty"`
	CharUUID  string      `json:"charUuid,omitempty"`
	TXHex     string      `json:"txHex,omitempty"`
	TXFrameTS int64       `json:"txFrameTs,omitempty"`
	RecentRX  []DiagFrame `json:"recentRx,omitempty"`
}

// DiagSessionInfo is returned by diag.openSession for an interactive BLE GATT session.
type DiagSessionInfo struct {
	DeviceID       string             `json:"deviceId"`
	Name           string             `json:"name"`
	Connected      bool               `json:"connected"`
	MTU            int                `json:"mtu"`
	Advertisement  AdvInfoDiag        `json:"advertisement"`
	DeviceInfo     DiagDeviceInfo     `json:"deviceInfo"`
	Gatt           GattTree           `json:"gatt"`
	Subscribed     []string           `json:"subscribed"`
	Classification DiagClassification `json:"classification"`
	Probes         []DiagProbePreset  `json:"probes"`
	Reactions      []DiagReaction     `json:"reactions"`
}

// DiagPortResult reports the TCP reachability of a typical local LED port.
type DiagPortResult struct {
	Port   int    `json:"port"`
	Open   bool   `json:"open"`
	Banner string `json:"banner,omitempty"`
}

// DiagHTTPProbe holds a short bounded HTTP probe snapshot for a local path.
type DiagHTTPProbe struct {
	Path        string `json:"path"`
	Status      int    `json:"status,omitempty"`
	Server      string `json:"server,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Preview     string `json:"preview,omitempty"`
	Error       string `json:"error,omitempty"`
}

// DiagHTTPResult is returned by diag.probeHttp for an unknown local Wi-Fi node.
type DiagHTTPResult struct {
	DeviceID       string             `json:"deviceId"`
	Host           string             `json:"host"`
	ResolvedIP     string             `json:"resolvedIp"`
	Ports          []DiagPortResult   `json:"ports"`
	HTTPProbes     []DiagHTTPProbe    `json:"httpProbes"`
	Classification DiagClassification `json:"classification"`
	Reactions      []DiagReaction     `json:"reactions"`
}

// BleDump is the JSON schema returned by diag.captureDump for BLE devices.
type BleDump struct {
	Schema         string              `json:"schema"`
	CapturedAt     string              `json:"capturedAt"`
	Device         BleDumpDevice       `json:"device"`
	Advertisement  AdvInfoDiag         `json:"advertisement"`
	DeviceInfo     *DiagDeviceInfo     `json:"deviceInfo,omitempty"`
	Gatt           GattTree            `json:"gatt"`
	Classification *DiagClassification `json:"classification,omitempty"`
	Frames         []DiagFrame         `json:"frames"`
	Reactions      []DiagReaction      `json:"reactions,omitempty"`
}

// WiFiProbeDump is the JSON schema returned by diag.captureDump for unknown local Wi-Fi nodes.
type WiFiProbeDump struct {
	Schema         string             `json:"schema"`
	CapturedAt     string             `json:"capturedAt"`
	Host           string             `json:"host"`
	ResolvedIP     string             `json:"resolvedIp"`
	Ports          []DiagPortResult   `json:"ports"`
	HTTPProbes     []DiagHTTPProbe    `json:"httpProbes"`
	Classification DiagClassification `json:"classification"`
	Reactions      []DiagReaction     `json:"reactions,omitempty"`
	Frames         []DiagFrame        `json:"frames"`
}

type BleDumpDevice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Family      string `json:"family"`
	SubProtocol string `json:"subProtocol"`
	Model       string `json:"model"`
}

// WledDump is the JSON schema returned by diag.captureDump for WLED devices.
type WledDump struct {
	Schema     string         `json:"schema"`
	CapturedAt string         `json:"capturedAt"`
	Device     WledDumpDevice `json:"device"`
	Info       map[string]any `json:"info"`
	State      map[string]any `json:"state"`
	Cfg        map[string]any `json:"cfg,omitempty"`
	Frames     []DiagFrame    `json:"frames"`
}

type WledDumpDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Family    string `json:"family"`
	Host      string `json:"host"`
	IP        string `json:"ip"`
	WebSocket string `json:"websocket"` // "live" | "closed"
}
