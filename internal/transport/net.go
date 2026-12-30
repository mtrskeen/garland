package transport

import (
	"context"
	"net/http"
	"time"
)

// MDNSEvent represents a WLED controller discovered via _wled._tcp.local.
type MDNSEvent struct {
	Name string
	Host string
	IP   string
	Port int
}

// NetAdapter abstracts platform Wi-Fi / mDNS / WLED-AP binding / UI intents.
type NetAdapter interface {
	NetworkState() (network string, ssid string, apSsid string)
	StartMDNS(ctx context.Context, onFound func(MDNSEvent)) error
	StopMDNS() error
	ConnectAP(ctx context.Context, ssid, passphrase string) (apIP string, err error)
	DisconnectAP(ctx context.Context) error
	HTTPClient(isAP bool) *http.Client
	OpenNativeSettings(url string) error
	ShareText(title, text string) error
}

// DefaultNetAdapter provides a lightweight Go-only NetAdapter suitable for tests
// and non-Android harnesses (can be customized via fields in tests).
type DefaultNetAdapter struct {
	Network        string
	SSID           string
	ApSsid         string
	Client         *http.Client
	APClient       *http.Client
	OnConnectAP    func(ctx context.Context, ssid, passphrase string) (string, error)
	OnDisconnectAP func(ctx context.Context) error
	OnStartMDNS    func(ctx context.Context, onFound func(MDNSEvent)) error
	OnStopMDNS     func() error
	OnOpenSettings func(url string) error
	OnShareText    func(title, text string) error
}

func NewDefaultNetAdapter() *DefaultNetAdapter {
	return &DefaultNetAdapter{
		Network: "wifi",
		SSID:    "LAN",
		Client:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (n *DefaultNetAdapter) NetworkState() (string, string, string) {
	if n.Network == "" {
		return "wifi", n.SSID, n.ApSsid
	}
	return n.Network, n.SSID, n.ApSsid
}

func (n *DefaultNetAdapter) StartMDNS(ctx context.Context, onFound func(MDNSEvent)) error {
	if n.OnStartMDNS != nil {
		return n.OnStartMDNS(ctx, onFound)
	}
	return nil
}

func (n *DefaultNetAdapter) StopMDNS() error {
	if n.OnStopMDNS != nil {
		return n.OnStopMDNS()
	}
	return nil
}

func (n *DefaultNetAdapter) ConnectAP(ctx context.Context, ssid, passphrase string) (string, error) {
	if n.OnConnectAP != nil {
		ip, err := n.OnConnectAP(ctx, ssid, passphrase)
		if err == nil {
			n.ApSsid = ssid
		}
		return ip, err
	}
	n.ApSsid = ssid
	return "4.3.2.1", nil
}

func (n *DefaultNetAdapter) DisconnectAP(ctx context.Context) error {
	n.ApSsid = ""
	if n.OnDisconnectAP != nil {
		return n.OnDisconnectAP(ctx)
	}
	return nil
}

func (n *DefaultNetAdapter) HTTPClient(isAP bool) *http.Client {
	if isAP && n.APClient != nil {
		return n.APClient
	}
	if n.Client != nil {
		return n.Client
	}
	return &http.Client{Timeout: 5 * time.Second}
}

func (n *DefaultNetAdapter) OpenNativeSettings(url string) error {
	if n.OnOpenSettings != nil {
		return n.OnOpenSettings(url)
	}
	return nil
}

func (n *DefaultNetAdapter) ShareText(title, text string) error {
	if n.OnShareText != nil {
		return n.OnShareText(title, text)
	}
	return nil
}
