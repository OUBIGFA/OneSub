//go:build windows && mygo_nowebview

package main

import (
	"testing"

	"github.com/egoist/mygo"
)

// Test the production backend's capability, not a manifest field that an
// upstream CLI may ignore. This does not create a window or browser process.
func TestNativePlayerBuildExcludesWebView(t *testing.T) {
	if mygo.WebViewAvailable() {
		t.Fatal("native-only build still exposes WebView2")
	}
}
