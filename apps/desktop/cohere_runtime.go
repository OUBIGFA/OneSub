package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/transcribe"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type cohereProbeRequest struct {
	Directory string               `json:"directory"`
	Files     transcribe.CUDAFiles `json:"files"`
}

type cohereCUDAStatus struct {
	Directory string
	Files     transcribe.CUDAFiles
	Sources13 []string
	Ready     bool
	Download  int64
	Problem   string
}

func (s cohereCUDAStatus) needed() error {
	if s.Problem != "" {
		return errors.New(locales.CohereCudaFailed() + "\n" + s.Problem)
	}
	return errors.New(locales.CohereCudaNeeded())
}

func (t toolset) cohereCPU() string { return filepath.Join(t.resources, "transcribe", "cpu-vulkan") }

// Only prepare the versioned cache on CUDA use/selection. Capabilities queries
// can still inspect the existing files without modifying application state.
func (t toolset) prepareCohereCUDAStatus(ctx context.Context, folder string) (cohereCUDAStatus, error) {
	if err := transcribe.ReusePreviousCUDA(ctx, t.dataRoot, t.cohereCPU()); err != nil {
		return cohereCUDAStatus{}, err
	}
	return t.findCohereCUDA(ctx, folder)
}

func probeCohereCUDA(ctx context.Context, dir string, files transcribe.CUDAFiles) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	data, err := json.Marshal(cohereProbeRequest{dir, files})
	if err != nil {
		return err
	}
	probe, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := jobs.CommandContext(probe, self, "cohere-probe")
	cmd.Stdin = bytes.NewReader(data)
	return jobs.Run(probe, cmd, nil)
}

// Desktop, batch and MCP resolve the same files. Rechecking before inference
// and download picks up third-party installs, updates and removals immediately.
func (t toolset) findCohereCUDA(ctx context.Context, folder string) (cohereCUDAStatus, error) {
	own := transcribe.CUDAPath(t.dataRoot)
	legacy := filepath.Join(t.resources, "transcribe", "cuda")
	status := cohereCUDAStatus{Directory: own}
	backend := ""
	for _, dir := range []string{own, legacy} {
		if transcribe.VerifyCUDABackend(ctx, dir) == nil {
			backend = dir
			status.Directory = dir
			break
		}
	}
	locations, err := transcribe.DiscoverCUDA(ctx, folder, own, legacy)
	if err != nil {
		return status, err
	}
	for _, f := range locations {
		if f.Major == 13 && !slices.Contains(status.Sources13, f.Source) {
			status.Sources13 = append(status.Sources13, f.Source)
		}
	}
	for _, files := range transcribe.CUDAChoices(locations, folder) {
		err = probeCohereCUDA(ctx, backend, files)
		if ctx.Err() != nil {
			return status, ctx.Err()
		}
		if err == nil {
			status.Files = files
			status.Ready = backend != ""
			status.Problem = ""
			if !status.Ready {
				status.Download = transcribe.CUDAMissingDownload(ctx, own, files)
			}
			return status, ctx.Err()
		}
		if status.Problem == "" {
			status.Problem = err.Error()
		}
	}
	// If just one component is installed, keep it and fetch only its missing
	// counterpart. Never combine a pair already rejected by the worker.
	var parts transcribe.CUDAFiles
	for _, f := range locations {
		if f.Major != 12 {
			continue
		}
		if parts.BLAS == "" && transcribe.TrustedCUDAFile(ctx, f.BLASLt) && transcribe.TrustedCUDAFile(ctx, f.BLAS) {
			parts.BLAS, parts.BLASLt, parts.Source = f.BLAS, f.BLASLt, f.Source
		}
		if parts.Runtime == "" && transcribe.TrustedCUDAFile(ctx, f.Runtime) {
			parts.Runtime = f.Runtime
			if parts.Source == "" {
				parts.Source = f.Source
			}
		}
		if parts.Complete() {
			break
		}
	}
	if parts.Complete() {
		// A complete set failed initialization. Do not offer to redownload the same
		// pinned libraries when the driver/device is the part that failed.
		if status.Problem != "" && transcribe.PinnedCUDAFiles(ctx, parts) {
			return status, ctx.Err()
		}
		parts = transcribe.CUDAFiles{}
	}
	status.Files = parts
	status.Download = transcribe.CUDAMissingDownload(ctx, own, parts)
	return status, ctx.Err()
}

const cudaStateKey = "cohere-cuda-runtime"

type cohereCUDAScan struct {
	status  *cohereCUDAStatus
	pending bool
}

func (a *NativeApp) refreshCohereCUDA() {
	if a.cudaScan.pending || a.win == nil {
		return
	}
	a.cudaScan = cohereCUDAScan{pending: true}
	t, folder := a.toolset(), a.settings.CohereCUDAFolder
	go func() {
		status, err := t.prepareCohereCUDAStatus(context.Background(), folder)
		if err != nil {
			status.Problem = err.Error()
		}
		a.win.Update(func() {
			a.cudaScan = cohereCUDAScan{status: &status}
			if folder != a.settings.CohereCUDAFolder {
				a.refreshCohereCUDA()
			}
		})
	}()
}

func (a *NativeApp) cohereCUDAView(c *ui.Context) {
	s := a.cudaScan.status
	if s == nil {
		a.refreshCohereCUDA()
		muted(c, locales.CohereCudaScanning()).FontSize(em(c, captionSize))
		return
	}
	if s.Files.Source != "" {
		label := locales.CohereCudaFound(s.Files.Source)
		if s.Ready {
			label = locales.CohereCudaReuse(s.Files.Source)
		}
		muted(c, label).Tooltip(strings.TrimSpace(strings.Join(s.Files.Paths(), "\n"))).FontSize(em(c, captionSize))
	}
	if len(s.Sources13) > 0 {
		muted(c, locales.CohereCudaOtherMajor(strings.Join(s.Sources13, ", "))).FontSize(em(c, captionSize))
		if !s.Ready && s.Files.Source == "" {
			muted(c, locales.CohereCudaMajorNeeded()).FontSize(em(c, captionSize))
		}
	}
	if s.Problem != "" {
		muted(c, locales.CohereCudaFailed()).Tooltip(s.Problem).FontSize(em(c, captionSize))
	}
	if message := a.modelStates[cudaStateKey]; message != "" {
		muted(c, message)
	} else if s.Download > 0 {
		muted(c, locales.CohereCudaSize(formatModelSize(s.Download))).FontSize(em(c, captionSize))
	}
	ui.Row(c).Wrap().Gap(em(c, 8)).Children(func() {
		if !s.Ready && (s.Download > 0 || s.Problem == "") {
			label := locales.CohereCudaDownload()
			if s.Download == 0 {
				label = locales.CohereCudaRepair()
			}
			lobeButton(c, label).Disabled(a.busy).OnClick(a.prepareCohereCUDA)
		}
		lobeButton(c, locales.CohereCudaRescan()).Disabled(a.busy).OnClick(a.refreshCohereCUDA)
		lobeButton(c, locales.CohereCudaFolder()).Disabled(a.busy).OnClick(a.pickCohereCUDAFolder)
	})
}

func (a *NativeApp) pickCohereCUDAFolder() {
	folder := a.settings.CohereCUDAFolder
	a.run(locales.CohereCudaFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.CohereCudaFolder(), Directory: true, DefaultPath: folder})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.settings.CohereCUDAFolder = paths[0]; a.saveSettings(); a.refreshCohereCUDA() }, nil
	})
}
func (a *NativeApp) prepareCohereCUDA() {
	t, folder := a.toolset(), a.settings.CohereCUDAFolder
	shown := a.cudaScan.status
	if shown == nil {
		return
	}
	a.run(locales.CohereCudaDownload(), func(ctx context.Context) (func(), error) {
		status, err := t.prepareCohereCUDAStatus(ctx, folder)
		// If an external install disappeared, show the new size before downloading.
		if err == nil && !status.Ready && status.Download <= shown.Download && (status.Download > 0 || status.Problem == "") {
			err = transcribe.InstallCUDA(ctx, &http.Client{Timeout: 2 * time.Hour}, transcribe.CUDAPath(t.dataRoot), t.cohereCPU(), func(p models.Progress) {
				if p.Total > 0 {
					a.win.Update(func() {
						a.modelStates[cudaStateKey] = locales.ModelProgress(modelStageLabel(p.Stage), float64(p.Done)*100/float64(p.Total))
					})
				}
			}, status.Files)
			if err == nil {
				status, err = t.findCohereCUDA(ctx, folder)
				if err == nil && !status.Ready {
					err = status.needed()
				}
			}
		}
		return func() { delete(a.modelStates, cudaStateKey); a.cudaScan = cohereCUDAScan{status: &status} }, err
	})
}
