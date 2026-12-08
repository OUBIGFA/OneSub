package transcribe

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

func runtimeFile(name string, data []byte) models.File {
	return models.File{Name: name, Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
}

// Opt-in integration: run the production installer from predownloaded official
// archives. The caller chooses a persistent destination; model weights are never
// touched. An unavailable loopback client proves this path needs no redownload.
func TestCUDARealInstall(t *testing.T) {
	cache, dir, bundled := os.Getenv("ONESUB_CUDA_TEST_CACHE"), os.Getenv("ONESUB_CUDA_TEST_DEST"), os.Getenv("ONESUB_CUDA_TEST_BUNDLED")
	if cache == "" || dir == "" || bundled == "" {
		t.Skip("set CUDA cache, destination and bundled runtime")
	}
	if !CUDAReady(dir) {
		if err := os.MkdirAll(filepath.Join(dir, ".downloads"), 0700); err != nil {
			t.Fatal(err)
		}
		for _, pkg := range cudaPin().Packages {
			in, err := os.Open(filepath.Join(cache, pkg.Archive.Name))
			if err != nil {
				t.Fatal(err)
			}
			out, err := os.Create(filepath.Join(dir, ".downloads", pkg.Archive.Name))
			if err != nil {
				in.Close()
				t.Fatal(err)
			}
			_, err = io.Copy(out, in)
			in.Close()
			closeErr := out.Close()
			if err != nil {
				t.Fatal(err)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
		}
	}
	client := &http.Client{Transport: &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return nil, fmt.Errorf("unexpected network request") }}}
	for range 2 {
		if err := InstallCUDA(context.Background(), client, dir, bundled, func(models.Progress) {}, CUDAFiles{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := VerifyCUDA(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	t.Log("verified persistent optional CUDA runtime", dir)
}

// Exercise actual zip/tar bytes through the resumable HTTP downloader, including
// a traversal member that must never be extracted and a retry without network.
func TestOptionalRuntimeDownload(t *testing.T) {
	for _, format := range []string{"zip", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			var raw bytes.Buffer
			data := []byte("backend dll")
			if format == "zip" {
				w := zip.NewWriter(&raw)
				f, _ := w.Create("upstream/backend.dll")
				f.Write(data)
				f, _ = w.Create("../escape.dll")
				f.Write([]byte("unexpected"))
				w.Close()
			} else {
				gz := gzip.NewWriter(&raw)
				w := tar.NewWriter(gz)
				w.WriteHeader(&tar.Header{Name: "upstream/backend.dll", Mode: 0600, Size: int64(len(data))})
				w.Write(data)
				w.Close()
				gz.Close()
			}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.Write(raw.Bytes()) }))
			defer server.Close()
			archive := runtimeFile("backend."+format, raw.Bytes())
			archive.URL = server.URL
			file := runtimeFile("backend.dll", data)
			pin := runtimePin{Packages: []runtimePackage{{Archive: archive, Members: []runtimeMember{{File: file, Member: "upstream/backend.dll"}}}}}
			dir := filepath.Join(t.TempDir(), "cuda")
			for range 2 {
				if err := pin.install(context.Background(), server.Client(), dir, t.TempDir(), func(models.Progress) {}); err != nil {
					t.Fatal(err)
				}
			}
			if requests != 1 {
				t.Fatalf("downloaded complete package %d times", requests)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.dll")); !os.IsNotExist(err) {
				t.Fatal("archive escaped destination")
			}
			if err := models.Verify(context.Background(), models.Model{Files: []models.File{file}}, dir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "backend.dll"), []byte("broken file"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := pin.install(context.Background(), server.Client(), dir, t.TempDir(), func(models.Progress) {}); err != nil {
				t.Fatal(err)
			}
			if requests != 2 {
				t.Fatal("corrupt installed file was not repaired")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := pin.install(ctx, server.Client(), t.TempDir(), t.TempDir(), func(models.Progress) {}); err == nil {
				t.Fatal("ignored cancellation")
			}
			pin.Packages[0].Members[0].File.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte("wrong")))
			bad := t.TempDir()
			if err := pin.install(context.Background(), server.Client(), bad, t.TempDir(), func(models.Progress) {}); err == nil {
				t.Fatal("accepted member hash mismatch")
			}
			if _, err := os.Stat(filepath.Join(bad, "backend.dll")); !os.IsNotExist(err) {
				t.Fatal("published unverified DLL")
			}
		})
	}
}
