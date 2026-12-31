package models

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStemSelection(t *testing.T) {
	for _, tc := range []struct {
		id   string
		four bool
		size int64
	}{
		{StemSmall, false, 1774401470}, {StemLarge, false, 3618005671}, {StemLarge, true, 4136593336}, {StemDereverb, false, 3634680254},
	} {
		m, err := StemWeights(tc.id, tc.four)
		if err != nil || m.Size() != tc.size {
			t.Fatal(tc, m.Size(), err)
		}
		for _, file := range m.Files {
			if !tc.four && (strings.Contains(file.Name, "-bass-") || strings.Contains(file.Name, "-drums-")) {
				t.Fatal(file.Name)
			}
			if !strings.Contains(file.Name, file.SHA256[:8]) {
				t.Fatal(file.Name)
			}
		}
	}
	if _, err := StemWeights(Demucs, false); err == nil {
		t.Fatal("wrong model family")
	}
	var catalog map[string][]File
	if err := json.Unmarshal(stemRuntimeJSON, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"common", "cpu", "cu128"} {
		if len(catalog[key]) == 0 {
			t.Fatal(key)
		}
		for _, f := range catalog[key] {
			if f.Size <= 0 || len(f.SHA256) != 64 || !strings.HasPrefix(f.URL, "https://") || filepath.Base(f.Name) != f.Name {
				t.Fatal(f)
			}
		}
	}
}

func TestStemArchiveBoundary(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.whl")
	out, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(out)
	for _, name := range []string{"torch/module.py", "../escaped.py"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("body")); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	out.Close()
	target := filepath.Join(dir, "env")
	if err = unpackStem(t.Context(), file, target); err == nil {
		t.Fatal("traversal")
	}
	if b, err := os.ReadFile(filepath.Join(target, "torch/module.py")); err != nil || string(b) != "body" {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "escaped.py")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = unpackStem(ctx, file, target); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestStemLocalRuntime(t *testing.T) {
	root := os.Getenv("ONESUB_TEST_STEM_ROOT")
	if root == "" {
		t.Skip("requires local pinned runtime archives")
	}
	exe, err := StemRuntime(t.Context(), &http.Client{}, root, os.Getenv("ONESUB_TEST_STEM_DEVICE"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(exe)
}
