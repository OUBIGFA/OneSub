package models

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The path keeps Chinese text, a space and shell metacharacters to guard
// against quoting or encoding regressions when mounting model directories.
func TestIndependentRuntimeDirectoriesDoNotCopyOrDeleteWeights(t *testing.T) {
	scratch := t.TempDir()
	dir := filepath.Join(t.TempDir(), "识别 &' 模型")
	const id = "Qwen3-ASR-0.6B-hf"
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "marker"), []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	root, cleanup, err := RuntimeRoot(context.Background(), scratch, map[string]string{id: dir})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := os.Stat(filepath.Join(dir, "marker"))
	b, err := os.Stat(filepath.Join(root, "models", id, "marker"))
	if err != nil || !os.SameFile(a, b) {
		t.Fatal("not same physical file", err)
	}
	if err = cleanup(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "marker"))
	if err != nil || string(data) != "untouched" {
		t.Fatal("weights removed", err)
	}
	if _, err = os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("runtime root remains", err)
	}
}

func TestRuntimeRootMirrorsNestedAndReadOnlyFilesWithoutModifyingOriginals(t *testing.T) {
	scratch := t.TempDir()
	dir := filepath.Join(t.TempDir(), "模型 &' 目录")
	nestedDir := filepath.Join(dir, "local_head")
	if err := os.MkdirAll(nestedDir, 0700); err != nil {
		t.Fatal(err)
	}
	rootFile := filepath.Join(dir, "cohere-transcribe-2.0-F16.gguf")
	nestedFile := filepath.Join(nestedDir, "model.safetensors")
	if err := os.WriteFile(rootFile, []byte("weights"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nestedFile, []byte("head"), 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(nestedFile, 0444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(nestedFile, 0600) })

	const modelID = "cohere-transcribe-2.0-2b-f16"
	root, cleanup, err := RuntimeRoot(context.Background(), scratch, map[string]string{modelID: dir})
	if err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{"cohere-transcribe-2.0-F16.gguf", filepath.Join("local_head", "model.safetensors")} {
		origInfo, origErr := os.Stat(filepath.Join(dir, rel))
		mappedInfo, mappedErr := os.Stat(filepath.Join(root, "models", modelID, rel))
		if origErr != nil || mappedErr != nil || !os.SameFile(origInfo, mappedInfo) {
			t.Fatalf("mapped file %s does not match original: origErr=%v mappedErr=%v", rel, origErr, mappedErr)
		}
	}

	if err = cleanup(); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}
	if _, err = os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("runtime root remains after cleanup: %v", err)
	}
	data, err := os.ReadFile(nestedFile)
	if err != nil || string(data) != "head" {
		t.Fatalf("original nested file altered: data=%q err=%v", string(data), err)
	}
	info, err := os.Stat(nestedFile)
	if err != nil || info.Mode()&0200 != 0 {
		t.Fatalf("expected original read-only mode to be preserved, mode=%v err=%v", info.Mode(), err)
	}
}

func TestWrapModelLinkCheckErrorPreservesCause(t *testing.T) {
	cause := errors.New("untrusted mount point")
	wrapped := wrapModelLinkCheckError("cohere-transcribe-2.0-2b-f16", cause)
	if !errors.Is(wrapped, cause) {
		t.Fatalf("expected wrapped error to retain cause, got %v", wrapped)
	}
	if !strings.Contains(wrapped.Error(), "untrusted mount point") {
		t.Fatalf("expected error text to include cause, got %q", wrapped.Error())
	}
}
