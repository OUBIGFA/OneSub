package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/transcribe"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// The existing full installation remains usable after an upgrade; new downloads
// live in versioned user data. CPU/Vulkan never depends on optional CUDA files.
func (t toolset) cohereRuntime(backend string) string {
	if backend != "cuda" {
		return filepath.Join(t.resources, "transcribe", "cpu-vulkan")
	}
	dir := transcribe.CUDAPath(t.dataRoot)
	if transcribe.CUDAReady(dir) {
		return dir
	}
	legacy := filepath.Join(t.resources, "transcribe", "cuda")
	if transcribe.CUDAReady(legacy) {
		return legacy
	}
	return dir
}

func (t toolset) checkCohereCUDA(ctx context.Context) error {
	dir := t.cohereRuntime("cuda")
	if !transcribe.CUDAReady(dir) {
		return errors.New(locales.CohereCudaNeeded())
	}
	return transcribe.VerifyCUDA(ctx, dir)
}

const cudaStateKey = "cohere-cuda-runtime"

func (a *NativeApp) cohereCUDAView(c *ui.Context) {
	ready := transcribe.CUDAReady(a.toolset().cohereRuntime("cuda"))
	state := a.modelStates[cudaStateKey]
	if state == "" {
		if ready {
			state = locales.CohereCudaReady()
		} else {
			state = locales.CohereCudaSize(formatModelSize(transcribe.CUDADownloadSize()))
		}
	}
	muted(c, state).FontSize(em(c, captionSize))
	label := locales.CohereCudaDownload()
	if ready {
		label = locales.CohereCudaRepair()
	}
	lobeButton(c, label).Disabled(a.busy).OnClick(a.prepareCohereCUDA)
}

func (a *NativeApp) prepareCohereCUDA() {
	t := a.toolset()
	a.run(locales.CohereCudaDownload(), func(ctx context.Context) (func(), error) {
		err := transcribe.InstallCUDA(ctx, &http.Client{Timeout: 2 * time.Hour}, transcribe.CUDAPath(t.dataRoot), t.cohereRuntime("cpu"), func(p models.Progress) {
			a.win.Update(func() {
				a.modelStates[cudaStateKey] = locales.ModelProgress(modelStageLabel(p.Stage), float64(p.Done)*100/float64(p.Total))
			})
		})
		return func() {
			delete(a.modelStates, cudaStateKey)
			if err == nil {
				a.modelStates[cudaStateKey] = locales.ModelStateVerified()
			}
		}, err
	})
}
