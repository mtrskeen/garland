// Package driver defines the unified controller driver interface shared by
// Zengge, BanlanX, Star Lighting, and WLED implementations.
package driver

import (
	"context"
	"sync"

	"github.com/mtrskeen/garland/internal/model"
)

// SceneReq describes a scene selection and/or parameter update.
type SceneReq struct {
	NativeID         *int
	SpeedPct         *int
	IntensityPct     *int
	DirectionForward *bool
	LengthPct        *int
	Paused           *bool
	Loop             *bool
	PaletteID        *int
}

// MicReq describes a controller hardware microphone command.
type MicReq struct {
	Enabled        *bool
	NativeEffectID *int
	SensitivityPct *int
	PrimaryColor   *model.RGB
	SecondaryColor *model.RGB
	PaletteID      *int
	BrightnessPct  *int
}

// Hooks connects a driver instance back to the core engine for state/catalog/conn events.
type Hooks struct {
	Lock            *sync.Mutex
	OnStateChanged  func(deviceID string, st model.DeviceState)
	OnConnChanged   func(deviceID string, conn string)
	OnCatalogLoaded func(deviceID, kind string, items any)
	OnInfoUpdated   func(deviceID string, info *model.WledInfo)
	OnConfigSynced  func(deviceID string, cfg model.DeviceConfig)
}

// Driver is the per-device protocol driver interface.
type Driver interface {
	Connect(ctx context.Context) error
	Disconnect(ctx context.Context) error
	QueryState(ctx context.Context) error

	SetPower(ctx context.Context, on bool) error
	SetBrightness(ctx context.Context, pct int) error
	SetColor(ctx context.Context, r, g, b byte, slot int) error
	SetCCT(ctx context.Context, warmthPct, whiteLevelPct int) error
	SetScene(ctx context.Context, req SceneReq) error
	SetPalette(ctx context.Context, paletteID int) error
	SetPreset(ctx context.Context, presetID int) error
	SetSegments(ctx context.Context, all bool, ids []int) error
	SetHardwareMic(ctx context.Context, req MicReq) error
	ApplyConfig(ctx context.Context, patch model.ConfigPatch) error

	// SendRawChannels drives physical wire channels raw[0..3] (0..255) directly,
	// bypassing or inverting the current colorOrder for the calibration wizard.
	SendRawChannels(ctx context.Context, raw [4]byte) error
	// RestoreState restores a previously snapshotted state after calibration completes/cancels.
	RestoreState(ctx context.Context, saved model.DeviceState) error
	// CaptureDump gathers a complete diagnostic JSON snapshot (BLE GATT or WLED JSON).
	CaptureDump(ctx context.Context) (any, error)
}

// SoftColorStreamer is optionally implemented by drivers to stream real-time
// software pastel animations and phone-microphone audio-reactive color frames
// without overwriting DeviceState.ActiveMode.
type SoftColorStreamer interface {
	StreamSoftColor(ctx context.Context, r, g, b byte) error
	PreparePhoneMic(ctx context.Context) error
	StreamPhoneMicColor(ctx context.Context, r, g, b byte) error
}
