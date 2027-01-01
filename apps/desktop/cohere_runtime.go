package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/transcribe"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type cohereProbeRequest struct {
	Directory string               `json:"directory"`
	Files     transcribe.CUDAFiles `json:"files"`
}

type cohereCUDACandidate struct {
	Key      string
	Label    string
	Files    transcribe.CUDAFiles
	Verified bool
	Problem  string
}

type cohereCUDAStatus struct {
	Directory    string
	Files        transcribe.CUDAFiles
	SelectedKey  string
	Candidates   []cohereCUDACandidate
	BackendReady bool
	Ready        bool
	Download     int64
	Problem      string
}

func (s cohereCUDAStatus) activeLabel() string {
	for _, c := range s.Candidates {
		if (s.SelectedKey != "" && strings.EqualFold(c.Key, s.SelectedKey)) || (s.Files.Complete() && strings.EqualFold(c.Key, s.Files.Key())) {
			return c.Label
		}
	}
	return s.Files.Source
}

func (s cohereCUDAStatus) needed() error {
	if s.Problem != "" {
		return errors.New(locales.CohereCudaFailed() + "\n" + s.Problem)
	}
	return errors.New(locales.CohereCudaNeeded())
}

// cohereRouted reports whether any smart-routing language group resolves to a
// Cohere Transcribe model.
func (a *NativeApp) cohereRouted() bool {
	for _, group := range models.RouteGroups {
		if cohereSelected(routeModel(a.settings, group)) {
			return true
		}
	}
	return false
}

// cohereInUse reports whether the active recognition configuration uses Cohere.
func (a *NativeApp) cohereInUse() bool {
	if a.settings.RecognitionMode == recognitionManual {
		return cohereSelected(a.settings.AsrModel)
	}
	return a.cohereRouted()
}

// cohereNeedsSetup reports whether Cohere currently requires changes in its
// settings section before recognition can succeed (unready CUDA backend or
// enabled CTC realignment without its optional aligner downloaded).
func (a *NativeApp) cohereNeedsSetup() bool {
	if a.settings.CohereBackend == "cuda" && (a.cudaScan.status == nil || !a.cudaScan.status.Ready) {
		return true
	}
	if a.settings.CohereRealign {
		if aligner, err := models.ByID("omniASR-CTC-300M-v2-hf"); err != nil || !aligner.FilesPresent(a.modelPath(aligner.ID)) {
			return true
		}
	}
	return false
}

// cohereSettingsOpen returns whether the Cohere Transcribe 2.0 settings group
// should render expanded. Explicit user choices always take precedence.
func (a *NativeApp) cohereSettingsOpen() bool {
	if a.settings.CohereSettingsExpanded != nil {
		return *a.settings.CohereSettingsExpanded
	}
	return a.settings.CohereSettingsAutoExpanded
}

// maybeAutoExpandCohereSettings expands the Cohere settings section once when
// Cohere is selected and needs configuration to run, unless the user already
// explicitly chose a fold state.
func (a *NativeApp) maybeAutoExpandCohereSettings() {
	if a.settings.CohereSettingsExpanded != nil || a.settings.CohereSettingsAutoExpanded {
		return
	}
	if a.cohereInUse() && a.cohereNeedsSetup() {
		a.settings.CohereSettingsAutoExpanded = true
		a.saveSettings()
	}
}

// isCohereConfigError detects recognition failures that can be resolved inside
// the Cohere settings section.
func isCohereConfigError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if msg == locales.CohereCudaNeeded() || strings.HasPrefix(msg, locales.CohereCudaFailed()) {
		return true
	}
	if aligner, e := models.ByID("omniASR-CTC-300M-v2-hf"); e == nil && msg == locales.ErrRouteModelMissing(aligner.Label) {
		return true
	}
	return false
}

func (t toolset) cohereCPU() string { return filepath.Join(t.resources, "transcribe", "cpu-vulkan") }

var cohereCUDAProber = probeCohereCUDA

// Only prepare the versioned cache on CUDA use/selection. Capabilities queries
// can still inspect the existing files without modifying application state.
func (t toolset) prepareCohereCUDAStatus(ctx context.Context, folder, selectedKey string, discoverAll bool) (cohereCUDAStatus, error) {
	if err := transcribe.ReusePreviousCUDA(ctx, t.dataRoot, t.cohereCPU()); err != nil {
		return cohereCUDAStatus{}, err
	}
	return t.findCohereCUDA(ctx, folder, selectedKey, discoverAll)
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

const maxCohereCUDACandidates = 12

// Desktop, batch and MCP resolve the same files. Rechecking before inference
// and download picks up third-party installs, updates and removals immediately.
func (t toolset) findCohereCUDA(ctx context.Context, folder, selectedKey string, discoverAll bool) (cohereCUDAStatus, error) {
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
	status.BackendReady = backend != ""
	locations, err := transcribe.DiscoverCUDA(ctx, folder, own, legacy)
	if err != nil {
		return status, err
	}
	choices := transcribe.CUDAChoicesPrioritized(locations, folder, selectedKey)
	if !discoverAll {
		for _, files := range choices {
			err = cohereCUDAProber(ctx, backend, files)
			if ctx.Err() != nil {
				return status, ctx.Err()
			}
			key := files.Key()
			isSelected := selectedKey != "" && strings.EqualFold(key, selectedKey)
			if err == nil {
				status.Files = files
				status.SelectedKey = key
				status.Ready = status.BackendReady
				status.Problem = ""
				if !status.Ready {
					status.Download = transcribe.CUDAMissingDownload(ctx, own, files)
				}
				return status, ctx.Err()
			}
			if isSelected {
				status.Files = files
				status.SelectedKey = key
				status.Ready = false
				status.Problem = err.Error()
				return status, ctx.Err()
			}
			if status.Problem == "" {
				status.Problem = err.Error()
			}
		}
	} else {
		var primary, secondary []transcribe.CUDAFiles
		for _, files := range choices {
			isSelected := selectedKey != "" && strings.EqualFold(files.Key(), selectedKey)
			if files.SingleSource() || isSelected {
				if len(primary) < maxCohereCUDACandidates {
					primary = append(primary, files)
				}
			} else {
				secondary = append(secondary, files)
			}
		}
		var verified []transcribe.CUDAFiles
		var selectedFailed *transcribe.CUDAFiles
		var selectedErr error
		firstErr := ""
		for _, files := range primary {
			err = cohereCUDAProber(ctx, backend, files)
			if ctx.Err() != nil {
				return status, ctx.Err()
			}
			if err == nil {
				verified = append(verified, files)
			} else {
				if selectedKey != "" && strings.EqualFold(files.Key(), selectedKey) {
					f := files
					selectedFailed = &f
					selectedErr = err
				}
				if firstErr == "" {
					firstErr = err.Error()
				}
			}
		}
		if len(verified) == 0 {
			for _, files := range secondary {
				err = cohereCUDAProber(ctx, backend, files)
				if ctx.Err() != nil {
					return status, ctx.Err()
				}
				if err == nil {
					verified = append(verified, files)
					break
				}
				if firstErr == "" {
					firstErr = err.Error()
				}
			}
		}
		if len(verified) > 0 || selectedFailed != nil {
			allFiles := make([]transcribe.CUDAFiles, 0, len(verified)+1)
			var failedIdx = -1
			if selectedFailed != nil {
				failedIdx = 0
				allFiles = append(allFiles, *selectedFailed)
			}
			allFiles = append(allFiles, verified...)
			labels := transcribe.FormatCUDACandidateLabels(allFiles)
			status.Candidates = make([]cohereCUDACandidate, len(allFiles))
			for i, files := range allFiles {
				isFailed := i == failedIdx
				problem := ""
				if isFailed && selectedErr != nil {
					problem = selectedErr.Error()
				}
				status.Candidates[i] = cohereCUDACandidate{
					Key:      files.Key(),
					Label:    labels[i],
					Files:    files,
					Verified: !isFailed,
					Problem:  problem,
				}
			}
			if selectedFailed != nil {
				status.Files = *selectedFailed
				status.SelectedKey = selectedFailed.Key()
				status.Ready = false
				status.Problem = selectedErr.Error()
				return status, ctx.Err()
			}
			chosen := verified[0]
			if selectedKey != "" {
				for _, f := range verified {
					if strings.EqualFold(f.Key(), selectedKey) {
						chosen = f
						break
					}
				}
			}
			status.Files = chosen
			status.SelectedKey = chosen.Key()
			status.Ready = status.BackendReady
			status.Problem = ""
			if !status.Ready {
				status.Download = transcribe.CUDAMissingDownload(ctx, own, chosen)
			}
			return status, ctx.Err()
		}
		status.Problem = firstErr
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
	// Preserve existing detected options while rescanning so the UI updates
	// optimistically without wiping previously visible state.
	a.cudaScan.pending = true
	t, folder, selected := a.toolset(), a.settings.CohereCUDAFolder, a.settings.CohereCUDASelection
	go func() {
		status, err := t.prepareCohereCUDAStatus(context.Background(), folder, selected, true)
		if err != nil {
			status.Problem = err.Error()
		}
		a.update(func() {
			a.cudaScan = cohereCUDAScan{status: &status}
			if folder != a.settings.CohereCUDAFolder || selected != a.settings.CohereCUDASelection {
				a.refreshCohereCUDA()
			}
		})
	}()
}

func (a *NativeApp) selectCohereCUDA(key string) {
	a.settings.CohereCUDASelection = key
	a.saveSettings()
	if s := a.cudaScan.status; s != nil {
		for _, cand := range s.Candidates {
			if strings.EqualFold(cand.Key, key) {
				s.SelectedKey = cand.Key
				s.Files = cand.Files
				s.Problem = cand.Problem
				s.Ready = cand.Verified && s.BackendReady
				if s.Ready {
					s.Download = 0
				} else if cand.Verified {
					s.Download = transcribe.CUDAMissingDownload(context.Background(), transcribe.CUDAPath(a.dataRoot), cand.Files)
				}
				if !cand.Verified {
					a.refreshCohereCUDA()
				}
				return
			}
		}
	}
	a.refreshCohereCUDA()
}

func (a *NativeApp) cohereCUDAView() {
	s := a.cudaScan.status
	scanning := s == nil || a.cudaScan.pending
	if s == nil {
		a.refreshCohereCUDA()
		s = &cohereCUDAStatus{}
	}
	// The selector shares the status row, including on first discovery.
	ui.Row().Style(style.Align(style.Center), style.MinHeight(em(28)), style.Gap(em(8)), style.MinWidth(0), style.FontSize(em(captionSize)), style.TextColor(style.Palette.TextMuted)).Children(func() {
		active := s.activeLabel()
		label := locales.CohereCudaFound(active)
		if s.Ready {
			label = locales.CohereCudaReuse(active)
		}
		paths := strings.TrimSpace(strings.Join(s.Files.Paths(), "\n"))
		if len(s.Candidates) > 1 {
			options := make([]option, len(s.Candidates))
			for i, cand := range s.Candidates {
				options[i] = option{ID: cand.Key, Label: cand.Label}
			}
			chosen := s.SelectedKey
			if chosen == "" && s.Files.Complete() {
				chosen = s.Files.Key()
			}
			idSelectWithProps(&chosen, options, pickerOptions{
				Placeholder: locales.CohereCudaLibrary(),
				RenderLabel: func(o pickerOption, inMenu bool) {
					if !inMenu {
						o.Label = label
					}
					elidedText(o.Label).Style(style.Grow(1))
				},
			}).Label(locales.CohereCudaLibrary()).Tooltip(paths).
				Style(style.Width(em(256)), style.NoShrink(true), style.TextColor(style.Palette.Text)).Disabled(a.busy || scanning).
				OnChange(viewAction(func() { a.selectCohereCUDA(chosen) }))
		} else if active != "" {
			elidedText(label).Tooltip(paths)
		}
		if scanning {
			ui.Text(locales.CohereCudaScanning()).Style(style.NoShrink(true), style.NoWrap(true))
		} else if s.Problem != "" {
			elidedText(locales.CohereCudaFailed()).Tooltip(s.Problem)
		}
		if message := a.modelStates[cudaStateKey]; message != "" {
			elidedText(message)
		} else if s.Download > 0 {
			elidedText(locales.CohereCudaSize(formatModelSize(s.Download)))
		}
	})
	ui.Row().Style(style.Wrap(true), style.Gap(em(8))).Children(func() {
		lobeButton(locales.CohereCudaRescan()).Disabled(a.busy || scanning).OnClick(viewAction(a.refreshCohereCUDA))
		lobeButton(locales.CohereCudaFolder()).Disabled(a.busy || scanning).OnClick(viewAction(a.pickCohereCUDAFolder))
		if a.cudaScan.status != nil && !s.Ready && (s.Download > 0 || s.Problem == "") {
			label := locales.CohereCudaDownload()
			if s.Download == 0 {
				label = locales.CohereCudaRepair()
			}
			lobeButton(label).Disabled(a.busy || a.cudaScan.pending).OnClick(viewAction(a.prepareCohereCUDA))
		}
	})
}

func (a *NativeApp) pickCohereCUDAFolder() {
	folder := a.settings.CohereCUDAFolder
	a.run(locales.CohereCudaFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.CohereCudaFolder(), Directory: true, DefaultPath: folder})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() {
			a.settings.CohereCUDAFolder = paths[0]
			a.settings.CohereCUDASelection = ""
			a.saveSettings()
			a.refreshCohereCUDA()
		}, nil
	})
}
func (a *NativeApp) prepareCohereCUDA() {
	t, folder, selected := a.toolset(), a.settings.CohereCUDAFolder, a.settings.CohereCUDASelection
	client, clientErr := a.settings.NetworkProxy.HTTPClient(2 * time.Hour)
	shown := a.cudaScan.status
	if shown == nil {
		return
	}
	a.run(locales.CohereCudaDownload(), func(ctx context.Context) (func(), error) {
		status, err := t.prepareCohereCUDAStatus(ctx, folder, selected, false)
		// If an external install disappeared, show the new size before downloading.
		if err == nil && !status.Ready && status.Download <= shown.Download && (status.Download > 0 || status.Problem == "") {
			if clientErr != nil {
				err = clientErr
			} else {
				err = transcribe.InstallCUDA(ctx, client, transcribe.CUDAPath(t.dataRoot), t.cohereCPU(), func(p models.Progress) {
					if p.Total > 0 {
						a.update(func() {
							a.modelStates[cudaStateKey] = locales.ModelProgress(modelStageLabel(p.Stage), float64(p.Done)*100/float64(p.Total))
						})
					}
				}, status.Files)
			}
			if err == nil {
				status, err = t.findCohereCUDA(ctx, folder, selected, true)
				if err == nil && !status.Ready {
					err = status.needed()
				}
			}
		} else if err == nil {
			if full, scanErr := t.findCohereCUDA(ctx, folder, selected, true); scanErr == nil {
				status = full
			}
		}
		return func() { delete(a.modelStates, cudaStateKey); a.cudaScan = cohereCUDAScan{status: &status} }, err
	})
}
