package settings

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNetworkProxyDefaultsAndMigration(t *testing.T) {
	if got := Default().NetworkProxy.Mode; got != ProxyModeSystem {
		t.Fatalf("Default().NetworkProxy.Mode = %q, want %q", got, ProxyModeSystem)
	}
	for _, raw := range []string{
		`{"version":1}`,
		`{"version":7}`,
		`{"version":7,"networkProxy":{"mode":""}}`,
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%s): %v", raw, err)
		}
		if s.NetworkProxy.Mode != ProxyModeSystem {
			t.Fatalf("Load(%s) mode = %q, want %q", raw, s.NetworkProxy.Mode, ProxyModeSystem)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		loaded, err := Load(path)
		if err != nil || loaded.NetworkProxy.Mode != ProxyModeSystem {
			t.Fatalf("round-trip failed: %+v, err=%v", loaded.NetworkProxy, err)
		}
	}
}

func TestNetworkProxyPersistenceAndInvalidMode(t *testing.T) {
	for _, cfg := range []ProxySettings{
		{Mode: ProxyModeDirect},
		{Mode: ProxyModeSystem},
		{Mode: ProxyModeHTTP, Address: "127.0.0.1:7890"},
		{Mode: ProxyModeSOCKS5, Address: "socks5h://user:pass@127.0.0.1:1080"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		s := Default()
		s.NetworkProxy = cfg
		if err := Save(path, s); err != nil {
			t.Fatalf("Save(%+v): %v", cfg, err)
		}
		loaded, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%+v): %v", cfg, err)
		}
		if loaded.NetworkProxy != cfg {
			t.Fatalf("got %+v, want %+v", loaded.NetworkProxy, cfg)
		}
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	raw := `{"version":7,"networkProxy":{"mode":"ftp"}}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("invalid proxy mode accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != raw {
		t.Fatalf("invalid settings overwritten: %q", string(after))
	}
}

func TestNetworkProxyValidation(t *testing.T) {
	valid := []struct {
		mode, addr, wantScheme string
	}{
		{ProxyModeDirect, "", ""},
		{ProxyModeSystem, "", ""},
		{ProxyModeHTTP, "127.0.0.1:7890", "http"},
		{ProxyModeHTTP, "http://127.0.0.1:7890", "http"},
		{ProxyModeHTTP, "https://proxy.example:8443", "https"},
		{ProxyModeHTTP, "[::1]:7890", "http"},
		{ProxyModeSOCKS5, "127.0.0.1:1080", "socks5"},
		{ProxyModeSOCKS5, "socks5://127.0.0.1:1080", "socks5"},
		{ProxyModeSOCKS5, "socks5h://127.0.0.1:1080", "socks5h"},
	}
	for _, tc := range valid {
		p := ProxySettings{Mode: tc.mode, Address: tc.addr}
		u, err := p.ProxyURL()
		if err != nil {
			t.Fatalf("unexpected error for %+v: %v", p, err)
		}
		if tc.wantScheme == "" && u != nil {
			t.Fatalf("expected nil URL for %+v, got %v", p, u)
		}
		if tc.wantScheme != "" && (u == nil || u.Scheme != tc.wantScheme) {
			t.Fatalf("got URL %v for %+v, want scheme %q", u, p, tc.wantScheme)
		}
	}

	invalid := []ProxySettings{
		{Mode: "bad"},
		{Mode: ProxyModeHTTP, Address: ""},
		{Mode: ProxyModeHTTP, Address: "   "},
		{Mode: ProxyModeHTTP, Address: "127.0.0.1"},
		{Mode: ProxyModeHTTP, Address: "127.0.0.1:0"},
		{Mode: ProxyModeHTTP, Address: "127.0.0.1:70000"},
		{Mode: ProxyModeHTTP, Address: "127.0.0.1:7890/path"},
		{Mode: ProxyModeHTTP, Address: "127.0.0.1:7890?a=1"},
		{Mode: ProxyModeHTTP, Address: "http://127.0.0.1:7890 extra"},
		{Mode: ProxyModeHTTP, Address: "socks5://127.0.0.1:1080"},
		{Mode: ProxyModeSOCKS5, Address: ""},
		{Mode: ProxyModeSOCKS5, Address: "http://127.0.0.1:7890"},
		{Mode: ProxyModeSOCKS5, Address: "localhost"},
	}
	for _, tc := range invalid {
		if err := tc.Validate(); err == nil {
			t.Fatalf("expected validation error for %+v", tc)
		}
		if _, err := tc.HTTPClient(time.Second); err == nil {
			t.Fatalf("expected HTTPClient error for %+v", tc)
		}
	}
}

func TestNetworkProxyTransportRouting(t *testing.T) {
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "direct-ok")
	}))
	defer directServer.Close()

	httpProxyHits := 0
	httpProxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpProxyHits++
		_, _ = io.WriteString(w, "http-proxy:"+r.URL.String())
	}))
	defer httpProxyServer.Close()

	t.Run("direct ignores environment proxy", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", httpProxyServer.URL)
		t.Setenv("HTTPS_PROXY", httpProxyServer.URL)
		t.Setenv("ALL_PROXY", httpProxyServer.URL)
		client, err := (ProxySettings{Mode: ProxyModeDirect}).HTTPClient(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Get(directServer.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "direct-ok" || httpProxyHits != 0 {
			t.Fatalf("body=%q hits=%d", body, httpProxyHits)
		}
	})

	t.Run("system honors environment proxy", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", httpProxyServer.URL)
		client, err := (ProxySettings{Mode: ProxyModeSystem}).HTTPClient(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Get("http://example.invalid/ping")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "http-proxy:http://example.invalid/ping" {
			t.Fatalf("body=%q", body)
		}
	})

	t.Run("manual http proxy routes non-loopback and bypasses loopback", func(t *testing.T) {
		proxyURL, err := url.Parse(httpProxyServer.URL)
		if err != nil {
			t.Fatal(err)
		}
		client, err := (ProxySettings{Mode: ProxyModeHTTP, Address: proxyURL.Host}).HTTPClient(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Get("http://example.invalid/check")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "http-proxy:http://example.invalid/check" {
			t.Fatalf("body=%q", body)
		}
		before := httpProxyHits
		resp, err = client.Get(directServer.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "direct-ok" || httpProxyHits != before {
			t.Fatalf("loopback did not bypass proxy: body=%q", body)
		}
	})

	t.Run("manual socks5 proxy", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			buf := make([]byte, 256)
			if _, err := io.ReadFull(conn, buf[:2]); err != nil {
				return
			}
			if _, err := io.ReadFull(conn, buf[:int(buf[1])]); err != nil {
				return
			}
			_, _ = conn.Write([]byte{0x05, 0x00})
			if _, err := io.ReadFull(conn, buf[:4]); err != nil {
				return
			}
			var host string
			if buf[3] == 0x03 {
				_, _ = io.ReadFull(conn, buf[:1])
				l := int(buf[0])
				_, _ = io.ReadFull(conn, buf[:l])
				host = string(buf[:l])
			}
			_, _ = io.ReadFull(conn, buf[:2])
			_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
			req, err := http.ReadRequest(bufio.NewReader(conn))
			if err != nil {
				return
			}
			resp := &http.Response{
				StatusCode: http.StatusOK,
				ProtoMajor: 1,
				ProtoMinor: 1,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("socks5:" + host + req.URL.Path)),
			}
			_ = resp.Write(conn)
		}()
		client, err := (ProxySettings{Mode: ProxyModeSOCKS5, Address: ln.Addr().String()}).HTTPClient(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Get("http://example.invalid/hello")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != "socks5:example.invalid/hello" {
			t.Fatalf("body=%q", body)
		}
	})
}
