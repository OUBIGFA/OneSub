//go:build windows

package models

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processRedirectionTrustPolicy = 16

func redirectionTrustEnforced() bool {
	var flags uint32
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessMitigationPolicy")
	ret, _, _ := proc.Call(
		uintptr(windows.CurrentProcess()),
		processRedirectionTrustPolicy,
		uintptr(unsafe.Pointer(&flags)),
		unsafe.Sizeof(flags),
	)
	return ret != 0 && (flags&1) != 0
}

func TestRuntimeRootWorksUnderEnforcedRedirectionTrust(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestRuntimeRootRedirectionTrustHelper$")
	cmd.Env = append(os.Environ(), "ONESUB_TEST_REDIRECTION_TRUST=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("redirection trust helper failed: %v\n%s", err, string(output))
	}
}

func TestRuntimeRootRedirectionTrustHelper(t *testing.T) {
	if os.Getenv("ONESUB_TEST_REDIRECTION_TRUST") != "1" {
		return
	}
	var flags uint32 = 1
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetProcessMitigationPolicy")
	ret, _, callErr := proc.Call(
		processRedirectionTrustPolicy,
		uintptr(unsafe.Pointer(&flags)),
		unsafe.Sizeof(flags),
	)
	if ret == 0 {
		t.Skipf("ProcessRedirectionTrustPolicy unsupported on this Windows build: %v", callErr)
	}

	scratch := t.TempDir()
	dir := filepath.Join(t.TempDir(), "识别 &' 模型")
	const modelID = "cohere-transcribe-2.0-2b-f16"
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	weightPath := filepath.Join(dir, "cohere-transcribe-2.0-F16.gguf")
	if err := os.WriteFile(weightPath, []byte("gguf-payload"), 0600); err != nil {
		t.Fatal(err)
	}

	root, cleanup, err := RuntimeRoot(context.Background(), scratch, map[string]string{modelID: dir})
	if err != nil {
		t.Fatalf("RuntimeRoot failed under ProcessRedirectionTrustPolicy: %v", err)
	}
	mappedPath := filepath.Join(root, "models", modelID, "cohere-transcribe-2.0-F16.gguf")
	raw, readErr := os.ReadFile(mappedPath)
	if readErr != nil || string(raw) != "gguf-payload" {
		t.Fatalf("reading mapped weight failed: data=%q err=%v", string(raw), readErr)
	}
	origInfo, _ := os.Stat(weightPath)
	mappedInfo, statErr := os.Stat(mappedPath)
	if statErr != nil || !os.SameFile(origInfo, mappedInfo) {
		t.Fatalf("mapped weight is not same physical file: statErr=%v", statErr)
	}
	if err = cleanup(); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}
	if raw, err = os.ReadFile(weightPath); err != nil || string(raw) != "gguf-payload" {
		t.Fatalf("original weight modified or deleted: data=%q err=%v", string(raw), err)
	}

	junctionPath := filepath.Join(scratch, "untrusted-junction")
	if err = createDirectoryJunction(junctionPath, dir); err != nil {
		t.Fatalf("createDirectoryJunction failed: %v", err)
	}
	defer os.Remove(junctionPath)
	_, junctionStatErr := os.Stat(junctionPath)
	if junctionStatErr == nil {
		t.Fatal("expected Windows RedirectionGuard to block traversing user-created junction")
	}
	wrapped := wrapModelLinkCheckError(modelID, junctionStatErr)
	if !errors.Is(wrapped, junctionStatErr) || !strings.Contains(wrapped.Error(), junctionStatErr.Error()) {
		t.Fatalf("expected wrapped link check error to keep OS error, got: %v", wrapped)
	}
}

func TestCreateDirectoryJunctionFallback(t *testing.T) {
	if redirectionTrustEnforced() {
		t.Skip("current process enforces RedirectionTrust; covered by helper test")
	}
	target := filepath.Join(t.TempDir(), "中文 目标 &' 目录")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(target, "marker.bin")
	if err := os.WriteFile(marker, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "junction-link")
	if err := createDirectoryJunction(link, target); err != nil {
		t.Fatalf("createDirectoryJunction failed: %v", err)
	}
	targetInfo, _ := os.Stat(target)
	linkInfo, err := os.Stat(link)
	if err != nil || !os.SameFile(targetInfo, linkInfo) {
		t.Fatalf("junction stat/SameFile failed: err=%v", err)
	}
	data, err := os.ReadFile(filepath.Join(link, "marker.bin"))
	if err != nil || string(data) != "ok" {
		t.Fatalf("reading through junction failed: data=%q err=%v", string(data), err)
	}
	if err = os.Remove(link); err != nil {
		t.Fatalf("removing junction failed: %v", err)
	}
	if _, err = os.Stat(marker); err != nil {
		t.Fatalf("removing junction affected target file: %v", err)
	}
}
