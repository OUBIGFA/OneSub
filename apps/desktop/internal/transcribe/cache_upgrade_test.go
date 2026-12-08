package transcribe

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

func TestReuseCUDAAfterTimingPatch(t *testing.T) {
	root, bundled := t.TempDir(), t.TempDir()
	old := filepath.Join(root, "old")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	core := runtimeFile("transcribe.dll", []byte("new core"))
	plugin := runtimeFile("ggml-cuda.dll", []byte("gpu"))
	p := runtimePin{Bundled: []models.File{core}, Packages: []runtimePackage{{Archive: models.File{Name: "transcribe-native-gpu.tar.gz"}, Members: []runtimeMember{{File: plugin}}}}}
	write(old, core.Name, "old core")
	write(old, plugin.Name, "gpu")
	write(bundled, core.Name, "new core")
	dst := filepath.Join(root, "new-user-cache", "current")
	if err := p.reuseLocalCUDA(context.Background(), dst, old, bundled); err != nil {
		t.Fatal(err)
	}
	if err := models.Verify(context.Background(), p.files(), dst); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(old, core.Name)); string(data) != "old core" {
		t.Fatal("older installation modified")
	}
	write(old, plugin.Name, "bad") // same size, wrong digest
	badDst := filepath.Join(root, "corrupt-source")
	if err := p.reuseLocalCUDA(context.Background(), badDst, old, bundled); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(badDst); !os.IsNotExist(err) {
		t.Fatal("published an unverified plugin", err)
	}
}
