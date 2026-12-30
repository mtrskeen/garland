package model

import "errors"

// Standard Bridge API error codes (must match ui/js/bridge.js ERROR_CODES).
const (
	ErrBLEAdapterOff        = "BLE_ADAPTER_OFF"
	ErrBLEPermissionsDenied = "BLE_PERMISSIONS_DENIED"
	ErrMicPermissionDenied  = "MIC_PERMISSION_DENIED"
	ErrLANUnavailable       = "LAN_UNAVAILABLE"
	ErrWLEDHostUnreachable  = "WLED_HOST_UNREACHABLE"
	ErrWLEDAPConnectFailed  = "WLED_AP_CONNECT_FAILED"
	ErrDeviceNotFound       = "DEVICE_NOT_FOUND"
	ErrDeviceDisconnected   = "DEVICE_DISCONNECTED"
	ErrDeviceBusySingleConn = "DEVICE_BUSY_SINGLE_CONN"
	ErrGATTDiscoveryFailed  = "GATT_DISCOVERY_FAILED"
	ErrGATTWriteFailed      = "GATT_WRITE_FAILED"
	ErrGATTTimeout          = "GATT_TIMEOUT"
	ErrUnsupportedCap       = "UNSUPPORTED_CAPABILITY"
	ErrInvalidParams        = "INVALID_PARAMS"
)

// AllErrorCodes returns all standard Bridge API error codes.
var AllErrorCodes = []string{
	ErrBLEAdapterOff,
	ErrBLEPermissionsDenied,
	ErrMicPermissionDenied,
	ErrLANUnavailable,
	ErrWLEDHostUnreachable,
	ErrWLEDAPConnectFailed,
	ErrDeviceNotFound,
	ErrDeviceDisconnected,
	ErrDeviceBusySingleConn,
	ErrGATTDiscoveryFailed,
	ErrGATTWriteFailed,
	ErrGATTTimeout,
	ErrUnsupportedCap,
	ErrInvalidParams,
}

// BridgeError is a structured error returned over the Bridge API.
type BridgeError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *BridgeError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// NewError creates a BridgeError with the given standard code and message.
func NewError(code, msg string) *BridgeError {
	return &BridgeError{Code: code, Message: msg}
}

// AsBridgeError extracts a BridgeError from err, wrapping unknown errors under fallbackCode.
func AsBridgeError(err error, fallbackCode string) *BridgeError {
	if err == nil {
		return nil
	}
	var be *BridgeError
	if errors.As(err, &be) && be != nil {
		return be
	}
	if fallbackCode == "" {
		fallbackCode = ErrGATTWriteFailed
	}
	return &BridgeError{Code: fallbackCode, Message: err.Error()}
}
