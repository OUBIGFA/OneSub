package soundbox

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestModelCatalogPreservesLiveStateAndOptionalModels(t *testing.T) {
	t.Setenv("MIRLI_API_TOKEN", "new")
	t.Setenv("SOUNDBOX_API_TOKEN", "old")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new" {
			t.Error("wrong token preference")
		}
		switch r.URL.Path {
		case "/api/models":
			fmt.Fprint(w, `[{"id":"voice","task":"tts","status":"installed","provider":"local"},{"id":"remote","provider":"endpoint","metered":true}]`)
		case "/api/models/audiocpp/catalog":
			fmt.Fprint(w, `[{"id":"voice","enabled":true,"verified":false},{"id":"stems","enabled":false,"verified":true}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	c := Client{s.Listener.Addr().(*net.TCPAddr).Port}
	m, err := c.Models(t.Context())
	if err != nil || len(m) != 3 || !m[0].Enabled || m[0].Verified || m[0].Task != "tts" || m[0].Status != "installed" ||
		!m[1].Metered || !m[1].Enabled || m[2].Enabled || !m[2].Verified {
		t.Fatal(m, err)
	}
}

// Explicit opt-in. The directory must contain the pinned Windows downloads.
func TestPreparedRuntime(t *testing.T) {
	root := os.Getenv("ONESUB_TEST_MIRLI_ROOT")
	if root == "" || !filepath.IsAbs(root) || !downloads.FilesPresent(filepath.Join(runtimeDir(root), "downloads")) {
		t.Skip("requires isolated runtime cache")
	}
	t.Setenv("MIRLI_DATA_DIR", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := Prepare(ctx, root, nil); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	client := Client{listener.Addr().(*net.TCPAddr).Port}
	listener.Close()
	var engine Engine
	defer engine.Close()
	h, err := engine.Connect(ctx, root, client)
	if err != nil || h.Version != Version {
		t.Fatal(h, err)
	}
	if err := client.Enable(ctx, "audiocpp-kokoro"); err != nil {
		t.Fatal(err)
	}
	models, err := client.Models(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		if m.ID == "audiocpp-kokoro" && m.Enabled && m.Task == "tts" {
			return
		}
	}
	t.Fatal("optional model did not become available")
}
