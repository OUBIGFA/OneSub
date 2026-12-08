package transcribe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

// This previous v0.6.0 package has the same optional GPU binaries. A timing
// patch changes the versioned directory because it replaces transcribe.dll.
// Keep both versions usable and avoid fetching identical CUDA files again.
func ReusePreviousCUDA(ctx context.Context, dataRoot, bundled string) error {
	dst := CUDAPath(dataRoot)
	old := filepath.Join(filepath.Dir(dst), "transcribe-0.6.0-cuda-da36f31d718a")
	p := cudaPin()
	if err := p.reuseLocalCUDA(ctx, dst, old, bundled); err != nil {
		return err
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Before CUDA became an optional download, the same plugins shipped with
	// the app. The normal resolver can use an up-to-date legacy lane directly.
	legacy := filepath.Join(filepath.Dir(bundled), "cuda")
	if models.Verify(ctx, models.Model{Files: p.Bundled}, legacy) == nil {
		return nil
	}
	return p.reuseLocalCUDA(ctx, dst, legacy, bundled)
}

func (p runtimePin) reuseLocalCUDA(ctx context.Context, dst, old, bundled string) error {
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var files []models.File
	for _, pkg := range p.Packages {
		m := pkg.files()
		if !m.FilesPresent(old) || models.Verify(ctx, m, old) != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			if strings.HasPrefix(pkg.Archive.Name, "transcribe-native-") {
				return nil
			}
			continue // NVIDIA libraries may instead live in another installation
		}
		files = append(files, m.Files...)
	}
	if len(files) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".cuda-upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, group := range []struct {
		source string
		files  []models.File
	}{{old, files}, {bundled, p.Bundled}} {
		for _, file := range group.files {
			if err := ctx.Err(); err != nil {
				return err
			}
			source, target := filepath.Join(group.source, file.Name), filepath.Join(stage, file.Name)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			// The old cache is on the same volume. Link only previously verified
			// downloads; keep a separate copy of the current application's DLLs.
			if group.source == old && os.Link(source, target) == nil {
				continue
			}
			in, err := os.Open(source)
			if err != nil {
				return err
			}
			err = writeRuntimeFile(ctx, in, file, stage)
			in.Close()
			if err != nil {
				return err
			}
		}
	}
	if err = os.Rename(stage, dst); err != nil {
		// Another worker can have installed a complete cache while we verified.
		want := models.Model{Files: append(files, p.Bundled...)}
		if models.Verify(ctx, want, dst) == nil {
			return nil
		}
	}
	return err
}
