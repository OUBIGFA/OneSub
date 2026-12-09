package settings

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/netproxy"
)

const (
	ProxyModeDirect = "direct"
	ProxyModeSystem = "system"
	ProxyModeHTTP   = "http"
	ProxyModeSOCKS5 = "socks5"
)

type ProxySettings struct {
	Mode    string `json:"mode"`
	Address string `json:"address,omitempty"`
}

func (p ProxySettings) NormalizedMode() string {
	if p.Mode == "" {
		return ProxyModeSystem
	}
	return p.Mode
}

func (p ProxySettings) ValidMode() bool {
	switch p.NormalizedMode() {
	case ProxyModeDirect, ProxyModeSystem, ProxyModeHTTP, ProxyModeSOCKS5:
		return true
	default:
		return false
	}
}

func (p ProxySettings) ProxyURL() (*url.URL, error) {
	mode := p.NormalizedMode()
	switch mode {
	case ProxyModeDirect, ProxyModeSystem:
		return nil, nil
	case ProxyModeHTTP, ProxyModeSOCKS5:
	default:
		return nil, errors.New(locales.ErrProxyMode())
	}

	raw := strings.TrimSpace(p.Address)
	if raw == "" {
		return nil, errors.New(locales.ErrProxyAddressRequired())
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return nil, errors.New(locales.ErrProxyAddressInvalid())
		}
	}

	hasScheme := strings.Contains(raw, "://")
	candidate := raw
	if !hasScheme {
		if mode == ProxyModeHTTP {
			candidate = "http://" + raw
		} else {
			candidate = "socks5://" + raw
		}
	}

	u, err := url.Parse(candidate)
	if err != nil {
		return nil, errors.New(locales.ErrProxyAddressInvalid())
	}
	u.Scheme = strings.ToLower(u.Scheme)
	switch mode {
	case ProxyModeHTTP:
		if u.Scheme != "http" && u.Scheme != "https" {
			return nil, errors.New(locales.ErrProxySchemeHttp())
		}
	case ProxyModeSOCKS5:
		if u.Scheme != "socks5" && u.Scheme != "socks5h" {
			return nil, errors.New(locales.ErrProxySchemeSocks5())
		}
	}

	if u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New(locales.ErrProxyAddressInvalid())
	}
	portStr := u.Port()
	if !hasScheme && portStr == "" {
		return nil, errors.New(locales.ErrProxyAddressInvalid())
	}
	if portStr != "" {
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New(locales.ErrProxyAddressInvalid())
		}
	}
	return u, nil
}

func (p ProxySettings) Validate() error {
	_, err := p.ProxyURL()
	return err
}

func (p ProxySettings) ProxyFunc() (func(*http.Request) (*url.URL, error), error) {
	switch p.NormalizedMode() {
	case ProxyModeDirect:
		return nil, nil
	case ProxyModeSystem:
		return netproxy.Proxy, nil
	case ProxyModeHTTP, ProxyModeSOCKS5:
		u, err := p.ProxyURL()
		if err != nil {
			return nil, err
		}
		return func(req *http.Request) (*url.URL, error) {
			if req != nil && req.URL != nil && isLoopbackHost(req.URL.Hostname()) {
				return nil, nil
			}
			cp := *u
			return &cp, nil
		}, nil
	default:
		return nil, errors.New(locales.ErrProxyMode())
	}
}

func (p ProxySettings) Transport() (*http.Transport, error) {
	proxyFn, err := p.ProxyFunc()
	if err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = proxyFn
	return tr, nil
}

func (p ProxySettings) HTTPClient(timeout time.Duration) (*http.Client, error) {
	tr, err := p.Transport()
	if err != nil {
		return nil, err
	}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}

type errorRoundTripper struct {
	err error
}

func (e errorRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, e.err
}

// ErrorClient returns an HTTP client whose requests fail immediately with err.
func ErrorClient(err error) *http.Client {
	return &http.Client{Transport: errorRoundTripper{err: err}}
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
