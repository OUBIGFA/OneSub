package transcribe

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeComfyRegistration(t *testing.T, path, python string) {
	t.Helper()
	data, _ := json.Marshal([]map[string]string{{"adoptedPythonPath": python}})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// Minimal PE headers test discovery without executing fixture DLLs. Actual
// loading is separately checked in the worker and opt-in host integration.
func discoveryDLL(t *testing.T, root, name string, machine uint16) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 88)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 64)
	copy(data[64:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[68:], machine)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCUDADiscoveryScatteredFiles(t *testing.T) {
	root := t.TempDir()
	discoveryDLL(t, filepath.Join(root, "pip/nvidia/cuda_runtime/bin"), "cudart64_12.dll", 0x8664)
	blas := filepath.Join(root, "pip/nvidia/cublas/bin")
	discoveryDLL(t, blas, "cublas64_12.dll", 0x8664)
	discoveryDLL(t, blas, "cublasLt64_12.dll", 0x8664)
	v13 := filepath.Join(root, "python/Lib/site-packages/torch/lib")
	for _, name := range cudaNames(13) {
		discoveryDLL(t, v13, name, 0x8664)
	}
	for _, name := range cudaNames(12) {
		discoveryDLL(t, filepath.Join(root, "wrong-arch"), name, 0x14c)
	}
	// Do not combine independently supplied BLAS and BLAS Lt builds.
	discoveryDLL(t, filepath.Join(root, "split-a"), "cublas64_12.dll", 0x8664)
	discoveryDLL(t, filepath.Join(root, "split-b"), "cublasLt64_12.dll", 0x8664)
	sets, err := discoverCUDA(context.Background(), []SearchRoot{{Path: root, Source: "fixture", Depth: 7}})
	if err != nil || len(sets) != 4 {
		t.Fatal(sets, err)
	}
	choices := CUDAChoices(sets, "")
	if len(choices) != 1 || choices[0].Runtime != filepath.Join(root, "pip/nvidia/cuda_runtime/bin/cudart64_12.dll") || choices[0].BLAS != filepath.Join(blas, "cublas64_12.dll") {
		t.Fatal(choices)
	}
	for _, set := range sets {
		if set.Major == 13 {
			t.Fatal("unexpected CUDA 13 candidate returned:", sets)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = discoverCUDA(ctx, []SearchRoot{{Path: root, Depth: 7}}); err == nil {
		t.Fatal("cancelled scan succeeded")
	}
}

func TestCUDADiscoveryComfyRegisteredPython(t *testing.T) {
	root := t.TempDir()
	python := filepath.Join(root, "custom-env", "Scripts", "python.exe")
	lib := filepath.Join(root, "custom-env", "Lib", "site-packages", "torch", "lib")
	for _, name := range cudaNames(12) {
		discoveryDLL(t, lib, name, 0x8664)
	}
	config := filepath.Join(root, "Comfy Desktop")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	writeComfyRegistration(t, filepath.Join(config, "installations.json"), python)
	sets, err := discoverCUDA(context.Background(), comfySearchRoots(root))
	if err != nil || len(sets) != 1 || sets[0].Major != 12 || sets[0].Runtime != filepath.Join(lib, "cudart64_12.dll") {
		t.Fatal(sets, err)
	}
}

func TestCUDAPartialDownload(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	sizes := map[string]int64{}
	for _, pkg := range cudaPin().Packages {
		sizes[pkg.Members[len(pkg.Members)-1].File.Name] = pkg.Archive.Size
	}
	full := CUDAMissingDownload(ctx, dir, CUDAFiles{})
	for _, f := range []CUDAFiles{{Runtime: "external"}, {BLAS: "external", BLASLt: "external"}, {Runtime: "external", BLAS: "external", BLASLt: "external"}} {
		want := full
		if f.Runtime != "" {
			want -= sizes["cudart64_12.dll"]
		}
		if f.BLAS != "" {
			want -= sizes["cublasLt64_12.dll"]
		}
		if got := CUDAMissingDownload(ctx, dir, f); got != want {
			t.Fatalf("%+v: download %d, want %d", f, got, want)
		}
	}
}

func TestCUDADiscoveryRequiresPublishedSplitBLASPair(t *testing.T) {
	root := t.TempDir()
	a := discoveryDLL(t, filepath.Join(root, "a"), "cublas64_12.dll", 0x8664)
	b := discoveryDLL(t, filepath.Join(root, "b"), "cublasLt64_12.dll", 0x8664)
	data, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, 1)
	if err = os.WriteFile(b, data, 0600); err != nil {
		t.Fatal(err)
	}
	aBytes, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	blas := runtimeFile("cublas64_12.dll", aBytes)
	lt := runtimeFile("cublaslt64_12.dll", data)
	catalog := cudaDigests{files: map[string]map[int64][]string{blas.Name: {blas.Size: {blas.SHA256}}, lt.Name: {lt.Size: {lt.SHA256}}}, pairs: map[[2]string]bool{{blas.SHA256, lt.SHA256}: true}}
	inputs := []CUDAFiles{{Major: 12, BLAS: a, Source: "A"}, {Major: 12, BLASLt: b, Source: "B"}}
	got := catalog.pairSplitBLAS(context.Background(), inputs)
	if len(got) != 3 || got[2].BLAS != a || got[2].BLASLt != b {
		t.Fatal(got)
	}
	data[len(data)-1]++
	if err = os.WriteFile(b, data, 0600); err != nil {
		t.Fatal(err)
	}
	if got = catalog.pairSplitBLAS(context.Background(), inputs); len(got) != 2 {
		t.Fatal("accepted a different BLAS Lt build", got)
	}
}

func TestCUDACandidateKeysLabelsAndPrioritization(t *testing.T) {
	root := t.TempDir()
	lm := filepath.Join(root, "LM Studio/backends/cuda-v1")
	v124 := filepath.Join(root, "CUDA/v12.4/bin")
	v128 := filepath.Join(root, "CUDA/v12.8/bin")
	for _, dir := range []string{lm, v124, v128} {
		for _, name := range cudaNames(12) {
			discoveryDLL(t, dir, name, 0x8664)
		}
	}
	pipRoot := filepath.Join(root, "Python/Lib/site-packages/nvidia")
	discoveryDLL(t, filepath.Join(pipRoot, "cuda_runtime/bin"), "cudart64_12.dll", 0x8664)
	discoveryDLL(t, filepath.Join(pipRoot, "cublas/bin"), "cublas64_12.dll", 0x8664)
	discoveryDLL(t, filepath.Join(pipRoot, "cublas/bin"), "cublasLt64_12.dll", 0x8664)
	sets, err := discoverCUDA(context.Background(), []SearchRoot{
		{Path: lm, Source: "LM Studio"},
		{Path: v124, Source: "CUDA Toolkit"},
		{Path: v128, Source: "CUDA Toolkit"},
		{Path: filepath.Join(pipRoot, "cuda_runtime/bin"), Source: "Python"},
		{Path: filepath.Join(pipRoot, "cublas/bin"), Source: "Python"},
	})
	if err != nil {
		t.Fatal(err)
	}
	choices := CUDAChoices(sets, "")
	var primary []CUDAFiles
	for _, c := range choices {
		if c.SingleSource() {
			primary = append(primary, c)
		}
	}
	if len(primary) != 4 {
		t.Fatalf("expected 4 primary sets, got %d: %+v", len(primary), primary)
	}
	labels := FormatCUDACandidateLabels(primary)
	if labels[0] != "LM Studio" || labels[1] != "CUDA Toolkit · v12.4" || labels[2] != "CUDA Toolkit · v12.8" || labels[3] != "Python" {
		t.Fatalf("unexpected candidate labels: %v", labels)
	}
	targetKey := primary[2].Key()
	if targetKey == "" || !primary[2].Equal(primary[2]) || primary[0].Equal(primary[2]) {
		t.Fatal("key/equality check failed", targetKey)
	}
	prioritized := CUDAChoicesPrioritized(sets, "", targetKey)
	if !prioritized[0].Equal(primary[2]) || len(prioritized) != len(choices) {
		t.Fatalf("selected key not prioritized: got %+v, want %+v", prioritized[0], primary[2])
	}
}
