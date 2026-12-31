package transport

import (
	"context"
	"net"
	"net/http"
	"strings"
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
	PublicHTTPClient() *http.Client
	DialContext(isAP bool) func(ctx context.Context, network, addr string) (net.Conn, error)
	OpenNativeSettings(url string) error
	ShareText(title, text string) error
	InstallAPK(apkPath string) error
}

// IsLocalAddr reports whether addr (host or host:port) targets a local network
// controller (RFC1918, link-local, unique-local IPv6, WLED-AP 4.3.2.1, or .local).
func IsLocalAddr(addr string) bool {
	host := strings.TrimSpace(addr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if host == "" {
		return false
	}
	if strings.HasSuffix(strings.ToLower(host), ".local") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 4 && ip4[1] == 3 && ip4[2] == 2 && ip4[3] == 1 {
			return true
		}
		if ip4[0] == 10 {
			return true
		}
		if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
			return true
		}
		if ip4[0] == 192 && ip4[1] == 168 {
			return true
		}
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
		return false
	}
	if ip.IsLinkLocalUnicast() {
		return true
	}
	return len(ip) == net.IPv6len && (ip[0]&0xFE) == 0xFC
}

// DefaultNetAdapter provides a lightweight Go-only NetAdapter suitable for tests
// and non-Android harnesses (can be customized via fields in tests).
type DefaultNetAdapter struct {
	Network        string
	SSID           string
	ApSsid         string
	Client         *http.Client
	APClient       *http.Client
	PublicClient   *http.Client
	OnDial         func(isAP bool, ctx context.Context, network, addr string) (net.Conn, error)
	OnConnectAP    func(ctx context.Context, ssid, passphrase string) (string, error)
	OnDisconnectAP func(ctx context.Context) error
	OnStartMDNS    func(ctx context.Context, onFound func(MDNSEvent)) error
	OnStopMDNS     func() error
	OnOpenSettings func(url string) error
	OnShareText    func(title, text string) error
	OnInstallAPK   func(apkPath string) error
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

func (n *DefaultNetAdapter) PublicHTTPClient() *http.Client {
	if n.PublicClient != nil {
		return n.PublicClient
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (n *DefaultNetAdapter) DialContext(isAP bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if n.OnDial != nil {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			return n.OnDial(isAP, ctx, network, addr)
		}
	}
	d := &net.Dialer{Timeout: 4 * time.Second}
	return d.DialContext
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

func (n *DefaultNetAdapter) InstallAPK(apkPath string) error {
	if n.OnInstallAPK != nil {
		return n.OnInstallAPK(apkPath)
	}
	return nil
}
