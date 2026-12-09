package transcribe

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Each location contributes a runtime, a matched cuBLAS pair, or both. Keep
// the original paths so independently installed packages never need copying.
type CUDAFiles struct {
	Major   int    `json:"major"`
	Runtime string `json:"runtime,omitempty"`
	BLASLt  string `json:"blasLt,omitempty"`
	BLAS    string `json:"blas,omitempty"`
	Source  string `json:"source"`
}

func (f CUDAFiles) Paths() []string { return []string{f.Runtime, f.BLASLt, f.BLAS} }
func (f CUDAFiles) Complete() bool  { return f.Runtime != "" && f.BLAS != "" && f.BLASLt != "" }
func (f CUDAFiles) SingleSource() bool {
	if !f.Complete() || strings.Contains(f.Source, " + ") {
		return false
	}
	rtDir := filepath.Clean(filepath.Dir(f.Runtime))
	blasDir := filepath.Clean(filepath.Dir(f.BLAS))
	if strings.EqualFold(rtDir, blasDir) {
		return true
	}
	// Sibling NVIDIA pip wheels split cuda_runtime and cublas under one nvidia package root.
	rtPkg := filepath.Dir(rtDir)
	blasPkg := filepath.Dir(blasDir)
	return strings.EqualFold(filepath.Base(rtPkg), "cuda_runtime") &&
		strings.EqualFold(filepath.Base(blasPkg), "cublas") &&
		strings.EqualFold(filepath.Dir(rtPkg), filepath.Dir(blasPkg))
}

// Key identifies a complete CUDA 12 triplet canonically for persistent selection.
func (f CUDAFiles) Key() string {
	if !f.Complete() {
		return ""
	}
	return strings.ToLower(filepath.Clean(f.Runtime)) + "|" + strings.ToLower(filepath.Clean(f.BLASLt)) + "|" + strings.ToLower(filepath.Clean(f.BLAS))
}

// Equal reports whether two CUDAFile sets refer to the same verified triplet.
func (f CUDAFiles) Equal(other CUDAFiles) bool {
	return f.Key() != "" && f.Key() == other.Key()
}
func cudaNames(major int) []string {
	return []string{fmt.Sprintf("cudart64_%d.dll", major), fmt.Sprintf("cublasLt64_%d.dll", major), fmt.Sprintf("cublas64_%d.dll", major)}
}

type SearchRoot struct {
	Path, Source string
	Depth        int
}

// Python installations can contain hundreds of thousands of model and package
// files. Visit only the runtime layouts used by PyTorch, NVIDIA wheels and Conda.
func pythonRoots(base, source string) []SearchRoot {
	if !filepath.IsAbs(base) {
		return nil
	}
	var roots []SearchRoot
	for _, rel := range []string{".", "Library/bin", "Lib/site-packages/torch/lib", "Lib/site-packages/nvidia/cublas/bin", "Lib/site-packages/nvidia/cuda_runtime/bin", "Lib/site-packages/nvidia/cu13/bin", "Lib/site-packages/nvidia/cu13/bin/x64"} {
		roots = append(roots, SearchRoot{filepath.Join(base, rel), source, 0})
	}
	return roots
}

func comfySearchRoots(config string) []SearchRoot {
	var roots []SearchRoot
	addBase := func(base string) {
		if !filepath.IsAbs(base) {
			return
		}
		for _, rel := range []string{".venv", "venv", "python_embeded"} {
			roots = append(roots, pythonRoots(filepath.Join(base, rel), "ComfyUI")...)
		}
	}
	var installations []struct{ InstallPath, AdoptedBaseDir, AdoptedPythonPath string }
	if data, err := os.ReadFile(filepath.Join(config, "Comfy Desktop/installations.json")); err == nil && json.Unmarshal(data, &installations) == nil {
		for _, item := range installations {
			if item.AdoptedPythonPath != "" {
				roots = append(roots, pythonRoots(filepath.Dir(filepath.Dir(item.AdoptedPythonPath)), "ComfyUI")...)
			}
			addBase(item.AdoptedBaseDir)
			addBase(item.InstallPath)
		}
	}
	var legacy struct{ BasePath string }
	if data, err := os.ReadFile(filepath.Join(config, "ComfyUI/config.json")); err == nil && json.Unmarshal(data, &legacy) == nil {
		addBase(legacy.BasePath)
	}
	return roots
}

// DiscoverCUDA checks known install locations before PATH and OneSub copies.
// Only the selected folder and small backend directories get a bounded walk.
func DiscoverCUDA(ctx context.Context, extra string, installed ...string) ([]CUDAFiles, error) {
	var roots []SearchRoot
	add := func(path, source string, depth int) {
		if filepath.IsAbs(path) {
			roots = append(roots, SearchRoot{path, source, depth})
		}
	}
	if filepath.IsAbs(extra) {
		roots = append(roots, pythonRoots(extra, filepath.Base(extra))...)
		add(extra, filepath.Base(extra), 7)
	}
	user, _ := os.UserHomeDir()
	for _, path := range []string{".lmstudio/extensions/backends", ".cache/lm-studio/extensions/backends"} {
		add(filepath.Join(user, path), "LM Studio", 5)
	}
	add(filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs/Ollama/lib/ollama"), "Ollama", 3)
	if path, err := exec.LookPath("ollama"); err == nil {
		add(filepath.Join(filepath.Dir(path), "lib/ollama"), "Ollama", 3)
	}
	roots = append(roots, comfySearchRoots(os.Getenv("APPDATA"))...)
	addToolkit := func(base string) {
		if !filepath.IsAbs(base) {
			return
		}
		for _, rel := range []string{".", "bin", "bin/x64"} {
			add(filepath.Join(base, rel), "CUDA Toolkit", 0)
		}
	}
	for _, v := range os.Environ() {
		key, path, _ := strings.Cut(v, "=")
		if strings.HasPrefix(strings.ToUpper(key), "CUDA_PATH") {
			addToolkit(path)
		}
	}
	add(os.Getenv("TRANSCRIBE_CUDA_RUNTIME_DIR"), "CUDA", 1)
	toolkit := filepath.Join(os.Getenv("ProgramFiles"), "NVIDIA GPU Computing Toolkit/CUDA")
	if entries, err := os.ReadDir(toolkit); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				addToolkit(filepath.Join(toolkit, e.Name()))
			}
		}
	}
	for _, r := range registeredCUDARoots() {
		switch label := strings.ToLower(r.Source); {
		case strings.Contains(label, "cuda"):
			addToolkit(r.Path)
		case strings.Contains(label, "ollama"):
			add(filepath.Join(r.Path, "lib/ollama"), "Ollama", 3)
		case strings.Contains(label, "lm studio"):
			add(filepath.Join(r.Path, "resources/app/.webpack/lib"), "LM Studio", 3)
		default:
			roots = append(roots, pythonRoots(r.Path, r.Source)...)
			roots = append(roots, pythonRoots(filepath.Join(r.Path, ".venv"), r.Source)...)
		}
	}
	for _, key := range []string{"VIRTUAL_ENV", "CONDA_PREFIX"} {
		roots = append(roots, pythonRoots(os.Getenv(key), "Python")...)
	}
	if path, err := exec.LookPath("python"); err == nil {
		roots = append(roots, pythonRoots(filepath.Dir(path), "Python")...)
	}
	if data, err := os.ReadFile(filepath.Join(user, ".conda/environments.txt")); err == nil {
		for _, p := range strings.Split(string(data), "\n") {
			roots = append(roots, pythonRoots(strings.TrimSpace(p), "Conda")...)
		}
	}
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		add(strings.Trim(p, "\""), "PATH", 0)
	}
	for _, p := range installed {
		add(p, "OneSub", 0)
	}
	return discoverCUDA(ctx, roots)
}

func discoverCUDA(ctx context.Context, roots []SearchRoot) ([]CUDAFiles, error) {
	var sets []CUDAFiles
	seen := map[string]bool{}
	inspect := func(dir, source string) {
		key := strings.ToLower(filepath.Clean(dir))
		if seen[key] {
			return
		}
		seen[key] = true
		for _, major := range []int{12, 13} {
			names := cudaNames(major)
			file := func(name string) string {
				path := filepath.Join(dir, name)
				if amd64DLL(path) {
					return path
				}
				return ""
			}
			f := CUDAFiles{Major: major, Source: source, Runtime: file(names[0]), BLASLt: file(names[1]), BLAS: file(names[2])}
			if f.Runtime != "" || f.BLAS != "" || f.BLASLt != "" {
				sets = append(sets, f)
			}
		}
	}
	for _, r := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !filepath.IsAbs(r.Path) {
			continue
		}
		// Avoid accessing network shares from the environment during a local scan.
		if strings.HasPrefix(filepath.VolumeName(r.Path), `\\`) {
			continue
		}
		if r.Depth == 0 {
			inspect(r.Path, r.Source)
			continue
		}
		visited := 0
		err := filepath.WalkDir(r.Path, func(path string, entry fs.DirEntry, err error) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			if err != nil || !entry.IsDir() {
				return nil
			}
			if path != r.Path {
				switch strings.ToLower(entry.Name()) {
				case "models", ".git", "node_modules", "cache", ".cache", "__pycache__", "input", "output":
					return fs.SkipDir
				}
			}
			visited++
			if visited > 2048 {
				return fs.SkipAll
			}
			inspect(path, r.Source)
			rel, _ := filepath.Rel(r.Path, path)
			if rel != "." && strings.Count(rel, string(filepath.Separator))+1 >= r.Depth {
				return fs.SkipDir
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return nvidiaDLLs.pairSplitBLAS(ctx, sets), ctx.Err()
}

// Prefer a complete external installation, then combine its separately packaged
// components. Keep both cuBLAS files together and try OneSub's copies last.
func CUDAChoices(locations []CUDAFiles, preferred string) []CUDAFiles {
	var choices []CUDAFiles
	seen := map[[2]string]bool{}
	add := func(blas, rt CUDAFiles) {
		if blas.Major != 12 || rt.Major != 12 || blas.BLAS == "" || blas.BLASLt == "" || rt.Runtime == "" {
			return
		}
		k := [2]string{blas.BLAS, rt.Runtime}
		if seen[k] {
			return
		}
		seen[k] = true
		blas.Runtime = rt.Runtime
		if blas.Source != rt.Source {
			blas.Source += " + " + rt.Source
		}
		choices = append(choices, blas)
	}
	// Keep a manually selected component ahead of alternative complete sets.
	// Reserve mixed trials for each fallback group so a large custom folder
	// cannot crowd out a complete installation or create unbounded workers.
	addMixed := func(accept func(CUDAFiles, CUDAFiles) bool) {
		start := len(choices)
		for _, b := range locations {
			if b.Major != 12 || b.BLAS == "" || b.BLASLt == "" {
				continue
			}
			for _, r := range locations {
				if accept(b, r) {
					add(b, r)
					if len(choices)-start >= 16 {
						return
					}
				}
			}
		}
	}
	if preferred != "" {
		src := filepath.Base(preferred)
		addMixed(func(b, r CUDAFiles) bool { return b.Source == src || r.Source == src })
	}
	for _, l := range locations {
		if l.Source != "OneSub" {
			add(l, l)
		}
	}
	addMixed(func(b, r CUDAFiles) bool { return b.Source != "OneSub" && r.Source != "OneSub" })
	for _, l := range locations {
		add(l, l)
	}
	addMixed(func(b, r CUDAFiles) bool { return true })
	return choices
}

// CUDAChoicesPrioritized orders CUDAChoices with any saved candidate key first,
// preserving all other complete CUDA 12 candidates for fallback or switching.
func CUDAChoicesPrioritized(locations []CUDAFiles, preferred, selectedKey string) []CUDAFiles {
	choices := CUDAChoices(locations, preferred)
	if selectedKey == "" {
		return choices
	}
	for i, choice := range choices {
		if strings.EqualFold(choice.Key(), selectedKey) {
			if i == 0 {
				return choices
			}
			ordered := make([]CUDAFiles, 0, len(choices))
			ordered = append(ordered, choice)
			ordered = append(ordered, choices[:i]...)
			ordered = append(ordered, choices[i+1:]...)
			return ordered
		}
	}
	return choices
}

var cudaGenericSegments = map[string]bool{
	"": true, ".": true, "bin": true, "x64": true, "lib": true, "cuda": true,
	"cublas": true, "cuda_runtime": true, "cu12": true, "cu13": true, "torch": true,
	"site-packages": true, "library": true, "nvidia": true, "ollama": true,
	"backends": true, "vendor": true, "resources": true, "app": true, ".webpack": true,
	"runtimes": true, "extensions": true,
}

func cudaCandidateDetail(f CUDAFiles, twoSegments bool) string {
	dirs := []string{filepath.Dir(f.Runtime)}
	if blasDir := filepath.Dir(f.BLAS); !strings.EqualFold(filepath.Clean(blasDir), filepath.Clean(dirs[0])) {
		dirs = append(dirs, blasDir)
	}
	for _, dir := range dirs {
		cleaned := filepath.Clean(dir)
		parts := strings.FieldsFunc(cleaned, func(r rune) bool { return r == '/' || r == '\\' })
		if twoSegments && len(parts) >= 2 {
			tail := parts[len(parts)-2:]
			return filepath.Join(tail[0], tail[1])
		}
		for i := len(parts) - 1; i >= 0; i-- {
			seg := parts[i]
			if strings.HasSuffix(seg, ":") || cudaGenericSegments[strings.ToLower(seg)] {
				continue
			}
			return seg
		}
		if len(parts) > 0 {
			return parts[len(parts)-1]
		}
	}
	return ""
}

// FormatCUDACandidateLabels builds distinct, human-readable labels for detected
// CUDA candidates so multiple installs from the same product remain clear.
func FormatCUDACandidateLabels(candidates []CUDAFiles) []string {
	sourceCount := map[string]int{}
	for _, c := range candidates {
		sourceCount[c.Source]++
	}
	labels := make([]string, len(candidates))
	labelCount := map[string]int{}
	for i, c := range candidates {
		label := c.Source
		if sourceCount[c.Source] > 1 {
			if detail := cudaCandidateDetail(c, false); detail != "" && !strings.EqualFold(detail, c.Source) {
				label += " · " + detail
			}
		}
		labels[i] = label
		labelCount[label]++
	}
	for i, c := range candidates {
		if labelCount[labels[i]] > 1 {
			if detail := cudaCandidateDetail(c, true); detail != "" {
				labels[i] = c.Source + " · " + detail
			}
		}
	}
	return labels
}

// Inspect the PE machine without executing any discovered file. The inference
// worker separately checks provenance and exercises CUDA before reporting ready.
func amd64DLL(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var dos [64]byte
	if _, err = f.ReadAt(dos[:], 0); err != nil || string(dos[:2]) != "MZ" {
		return false
	}
	var pe [6]byte
	if _, err = f.ReadAt(pe[:], int64(binary.LittleEndian.Uint32(dos[60:]))); err != nil {
		return false
	}
	return string(pe[:4]) == "PE\x00\x00" && binary.LittleEndian.Uint16(pe[4:]) == 0x8664
}
