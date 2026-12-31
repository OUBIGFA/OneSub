package models

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestStemDownloadProtectsSharedPartials(t *testing.T) {
	dir := t.TempDir()
	unlock, err := holdStemDownload(dir, StemLarge)
	if err != nil {
		t.Fatal(err)
	}
	// An empty model needs no network. A concurrent request must still
	// respect the writer for a subset of the same model.
	m := Model{ID: StemLarge}
	err = Download(t.Context(), nil, m, dir, nil)
	unlock()
	if err == nil {
		t.Fatal("a second writer entered the active download")
	}
	if err := Download(t.Context(), nil, m, dir, nil); err != nil {
		t.Fatal("the download did not release its writer", err)
	}
}

func TestRecognitionQueueVerifiesOnlyProtectedModelFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "model.bin")
	data := []byte("good")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	model := Model{Files: []File{{Name: "model.bin", Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}}}
	files := make(VerifiedFiles)
	defer files.Close()
	ctx := context.Background()
	if err := files.Verify(ctx, model, dir); err != nil {
		t.Fatal(err)
	}
	first := files[path].file
	if err := files.Verify(ctx, model, dir); err != nil || first == nil || files[path].file != first {
		t.Fatal("the next clip did not reuse the protected model", err)
	}
	if writer, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		writer.Close()
		t.Fatal("model writable while reusing its digest")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := files.Verify(cancelled, model, dir); !errors.Is(err, context.Canceled) {
		t.Fatal("cached verification ignored cancellation", err)
	}
	if err := os.Rename(path, path+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := files.Verify(ctx, model, dir); !errors.Is(err, errModelHash) {
		t.Fatal("same-size replacement escaped verification", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := files.Verify(ctx, model, dir); err != nil {
		t.Fatal(err)
	}
	files.Close()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal("queue kept the model locked", err)
	}
}
