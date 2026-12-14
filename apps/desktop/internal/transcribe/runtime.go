package transcribe

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

// Generated from the same checksum manifest used to verify bundled DLLs.
// Only official CUDA archives are fetched; the patched inference DLL and CRT
// are reused from this app's CPU/Vulkan runtime.
//
//go:embed runtime_cuda.json
var cudaJSON []byte

type runtimeMember struct {
	File   models.File `json:"file"`
	Member string      `json:"member"`
}
type runtimePackage struct {
	Archive models.File     `json:"archive"`
	Members []runtimeMember `json:"members"`
}
type runtimePin struct {
	Directory string           `json:"directory"`
	Packages  []runtimePackage `json:"packages"`
	Bundled   []models.File    `json:"bundled"`
}

var pinnedCUDA = func() runtimePin {
	var pin runtimePin
	if err := json.Unmarshal(cudaJSON, &pin); err != nil {
		panic(err)
	}
	return pin
}()

func cudaPin() runtimePin { return pinnedCUDA }

func (p runtimePin) files() models.Model {
	m := models.Model{Files: append([]models.File{}, p.Bundled...)}
	for _, pkg := range p.Packages {
		for _, member := range pkg.Members {
			m.Files = append(m.Files, member.File)
		}
	}
	return m
}

// CUDAPath is versioned by the exact runtime/patch identity, so upgrades cannot
// reuse a half-compatible DLL set. It is outside the installation directory.
func CUDAPath(dataRoot string) string {
	return filepath.Join(dataRoot, "runtimes", cudaPin().Directory)
}
func CUDAReady(dir string) bool { return cudaPin().files().FilesPresent(dir) }
func VerifyCUDA(ctx context.Context, dir string) error {
	return models.Verify(ctx, cudaPin().files(), dir)
}

// A reused component stays in its original directory. Only install packages
// whose files are missing, and always retain the pinned transcribe backend.
func cudaPackages(needRuntime, needBLAS bool) runtimePin {
	p := cudaPin()
	p.Packages = nil
	for _, pkg := range cudaPin().Packages {
		if !needRuntime && strings.HasPrefix(pkg.Archive.Name, "cuda_cudart-") {
			continue
		}
		if !needBLAS && strings.HasPrefix(pkg.Archive.Name, "libcublas-") {
			continue
		}
		p.Packages = append(p.Packages, pkg)
	}
	return p
}
func VerifyCUDABackend(ctx context.Context, dir string) error {
	return models.Verify(ctx, cudaPackages(false, false).files(), dir)
}

// Compare each file against its own directory when the libraries are split.
func PinnedCUDAFiles(ctx context.Context, files CUDAFiles) bool {
	if !files.Complete() {
		return false
	}
	for _, path := range files.Paths() {
		if !pinnedCUDAFile(ctx, path) {
			return false
		}
	}
	return true
}
func pinnedCUDAFile(ctx context.Context, path string) bool {
	for _, pkg := range cudaPin().Packages {
		for _, member := range pkg.Members {
			f := member.File
			if strings.EqualFold(f.Name, filepath.Base(path)) {
				return models.Verify(ctx, models.Model{Files: []models.File{f}}, filepath.Dir(path)) == nil
			}
		}
	}
	return false
}
func (pkg runtimePackage) files() models.Model {
	var m models.Model
	for _, member := range pkg.Members {
		m.Files = append(m.Files, member.File)
	}
	return m
}
func CUDAMissingDownload(ctx context.Context, dir string, external CUDAFiles) int64 {
	var size int64
	for _, pkg := range cudaPackages(external.Runtime == "", external.BLAS == "" || external.BLASLt == "").Packages {
		if models.Verify(ctx, pkg.files(), dir) != nil {
			size += pkg.Archive.Size
		}
	}
	return size
}

// Recognition never calls the downloader. External files are read-only inputs.
func InstallCUDA(ctx context.Context, client *http.Client, dir, bundled string, progress func(models.Progress), reuse CUDAFiles) error {
	return cudaPackages(reuse.Runtime == "", reuse.BLAS == "" || reuse.BLASLt == "").install(ctx, client, dir, bundled, progress)
}

func (p runtimePin) install(ctx context.Context, client *http.Client, dir, bundled string, progress func(models.Progress)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := models.Verify(ctx, p.files(), dir); err == nil {
		return nil
	}
	var total, completed int64
	for _, pkg := range p.Packages {
		total += pkg.Archive.Size
	}
	cache := filepath.Join(dir, ".downloads")
	for _, pkg := range p.Packages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := models.Verify(ctx, pkg.files(), dir); err != nil {
			if err = models.Download(ctx, client, models.Model{Files: []models.File{pkg.Archive}}, cache, func(v models.Progress) {
				progress(models.Progress{Done: completed + v.Done, Total: total, Stage: v.Stage})
			}); err != nil {
				return err
			}
			if err = extractRuntime(ctx, filepath.Join(cache, pkg.Archive.Name), pkg.Members, dir); err != nil {
				return err
			}
		}
		completed += pkg.Archive.Size
	}
	for _, file := range p.Bundled {
		if err := models.Verify(ctx, models.Model{Files: []models.File{file}}, dir); err == nil {
			continue
		}
		in, err := os.Open(filepath.Join(bundled, file.Name))
		if err != nil {
			return err
		}
		err = writeRuntimeFile(ctx, in, file, dir)
		in.Close()
		if err != nil {
			return err
		}
	}
	if err := models.Verify(ctx, p.files(), dir); err != nil {
		return err
	}
	// These are private download caches, never user model files. Completed DLLs
	// survive upgrades; retaining another full copy of the archives would waste
	// roughly 790 MiB. Failed/cancelled downloads keep their resumable partials.
	for _, pkg := range p.Packages {
		if err := os.Remove(filepath.Join(cache, pkg.Archive.Name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	progress(models.Progress{Done: total, Total: total, Stage: models.StageDone})
	return nil
}

func extractRuntime(ctx context.Context, path string, members []runtimeMember, dir string) error {
	wanted := make(map[string]models.File, len(members))
	for _, member := range members {
		wanted[member.Member] = member.File
	}
	return models.ExtractMembers(ctx, path, wanted, dir)
}

func writeRuntimeFile(ctx context.Context, in io.Reader, spec models.File, dir string) error {
	return models.WriteVerified(ctx, in, spec, dir)
}

type runtimeReader struct {
	context.Context
	io.Reader
}

func (r runtimeReader) Read(p []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}
