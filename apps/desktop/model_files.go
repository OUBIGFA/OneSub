package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
)

type modelDownloadPhase uint8

const (
	modelDownloadIdle modelDownloadPhase = iota
	modelDownloadRunning
	modelDownloadVerifying
	modelDownloadFailed
	modelDownloadCancelled
)

type modelDownloadState struct {
	modelID   string
	label     string
	dir       string
	files     []models.File
	phase     modelDownloadPhase
	stage     string
	file      string
	err       string
	done      int64
	total     int64
	fileDone  int64
	fileTotal int64
	speedBPS  float64
	startedAt time.Time
	lastAt    time.Time
	lastDone  int64
	cancel    context.CancelFunc
}

func (d *modelDownloadState) active() bool {
	return d != nil && (d.phase == modelDownloadRunning || d.phase == modelDownloadVerifying)
}

func (d *modelDownloadState) fraction() float64 {
	if d == nil || d.total <= 0 {
		return -1
	}
	return max(0, min(1, float64(d.done)/float64(d.total)))
}

func (d *modelDownloadState) percent() float64 {
	if f := d.fraction(); f >= 0 {
		return f * 100
	}
	return 0
}

func (a *NativeApp) dispatchUI(fn func()) {
	if a.win != nil {
		a.update(fn)
		return
	}
	if a.uiDispatch != nil {
		a.uiDispatch(func() { fn(); a.refresh() })
		return
	}
	fn()
}

func (a *NativeApp) modelDownload(id string) *modelDownloadState {
	if a.modelDownloads == nil {
		return nil
	}
	return a.modelDownloads[id]
}

func (a *NativeApp) modelDownloadActive(id string) bool {
	return a.modelDownload(id).active()
}

func (a *NativeApp) activeModelDownloads() []*modelDownloadState {
	if len(a.modelDownloads) == 0 {
		return nil
	}
	var active []*modelDownloadState
	for _, dl := range a.modelDownloads {
		if dl.active() {
			active = append(active, dl)
		}
	}
	slices.SortFunc(active, func(x, y *modelDownloadState) int {
		if !x.startedAt.Equal(y.startedAt) {
			if x.startedAt.Before(y.startedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(x.modelID, y.modelID)
	})
	return active
}

func (a *NativeApp) activeModelDownloadCount() int {
	count := 0
	for _, dl := range a.modelDownloads {
		if dl.active() {
			count++
		}
	}
	return count
}

func (a *NativeApp) hasActiveModelDownloads() bool {
	return a.activeModelDownloadCount() > 0
}

func (a *NativeApp) cancelModelDownload(id string) {
	if dl := a.modelDownload(id); dl.active() && dl.cancel != nil {
		dl.cancel()
	}
}

func (a *NativeApp) cancelAllModelDownloads() {
	for _, dl := range a.modelDownloads {
		if dl.active() && dl.cancel != nil {
			dl.cancel()
		}
	}
}

func (a *NativeApp) openActiveModelDownload() {
	id := a.modelSelection
	if !a.modelDownloadActive(id) {
		if active := a.activeModelDownloads(); len(active) > 0 {
			id = active[0].modelID
		}
	}
	if id == audiocppPins.Models[0].ID || id == audiocppRuntimePin().ID {
		a.openSoundModels(true, "")
		return
	}
	a.openRecognitionModels(id)
}

func (a *NativeApp) modelDownloadPathConflict(m models.Model, dir string) bool {
	targets := make(map[string]bool, len(m.Files))
	for _, f := range m.Files {
		targets[strings.ToLower(filepath.Clean(filepath.Join(dir, filepath.FromSlash(f.Name))))] = true
	}
	for id, dl := range a.modelDownloads {
		if id == m.ID || !dl.active() {
			continue
		}
		for _, f := range dl.files {
			p := strings.ToLower(filepath.Clean(filepath.Join(dl.dir, filepath.FromSlash(f.Name))))
			if targets[p] {
				return true
			}
		}
	}
	return false
}

// Only catalog assets and their own download partials belong to a model.
// Never recycle an arbitrary user-selected directory or unrelated files in it.
func modelAssetPaths(model models.Model, dir string) ([]string, error) {
	paths := []string{}
	for _, file := range model.Files {
		names := []string{file.Name, file.Name + ".partial"}
		if file.ArchiveMember != "" {
			names = append(names, file.Name+".archive", file.Name+".archive.partial")
		}
		for _, name := range names {
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if info.IsDir() {
				return nil, fmt.Errorf("model asset is a directory: %s", name)
			}
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// MyGo's native TrashItem refuses a permanent delete if the drive or recycle
// bin cannot accept the item. No Remove/RemoveAll fallback is permitted here.
func recycleModelAssets(ctx context.Context, model models.Model, dir string) error {
	paths, err := modelAssetPaths(model, dir)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return os.ErrNotExist
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := mygo.Shell.TrashItem(path); err != nil {
			return err
		}
	}
	return nil
}

func (a *NativeApp) modelRecycleView() {
	if a.modelRecycle == "" {
		return
	}
	model, err := models.ByID(a.modelRecycle)
	if err != nil {
		a.modelRecycle = ""
		return
	}
	open := true
	confirmationDialog(func(choice int) {
		if !open {
			a.modelRecycle = ""
		}
		if choice != 1 || a.busy || a.modelDownloadActive(model.ID) {
			return
		}
		dir := a.modelPath(model.ID)
		a.run(locales.TaskRecycleModel(), func(ctx context.Context) (func(), error) {
			err := recycleModelAssets(ctx, model, dir)
			// Even a failed/cancelled multi-file operation may have moved some
			// files. Refresh availability on every outcome, and keep the paths.
			a.dispatchUI(func() {
				delete(a.modelStates, model.ID)
				delete(a.modelDownloads, model.ID)
				a.clearError("model-download:" + model.ID)
				a.refreshDownloadedAsrModels()
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				err = fmt.Errorf("%s: %w", locales.ErrModelRecycle(), err)
			}
			return func() { a.status = locales.ModelRecycled() }, err
		})
	}, &open, locales.ModelRecycleTitle(), locales.ModelRecycleNote(), locales.ActionCancel(), locales.ModelDelete())
}

func (a *NativeApp) modelPath(id string) string { return a.toolset().modelPath(a.settings, id) }
func (a *NativeApp) pickModelDir(m models.Model) {
	if a.modelDownloadActive(m.ID) {
		return
	}
	a.run(locales.TaskChooseModelFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: m.Label, Directory: true, DefaultPath: a.modelPath(m.ID)})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() {
			a.settings.ModelPaths[m.ID] = paths[0]
			a.modelStates[m.ID] = locales.ModelStateUnverified()
			delete(a.modelDownloads, m.ID)
			a.clearError("model-download:" + m.ID)
			a.refreshDownloadedAsrModels()
			a.saveSettings()
		}, nil
	})
}
func (a *NativeApp) verifyModel(m models.Model) {
	if a.modelDownloadActive(m.ID) {
		return
	}
	dir := a.modelPath(m.ID)
	a.run(locales.TaskVerifyModel(), func(ctx context.Context) (func(), error) {
		err := models.Verify(ctx, m, dir)
		return a.modelVerificationResult(m, err)
	})
}
func (a *NativeApp) downloadModel(m models.Model) {
	if a.modelDownloadActive(m.ID) {
		return
	}
	if a.modelDownloads == nil {
		a.modelDownloads = map[string]*modelDownloadState{}
	}
	if a.modelStates == nil {
		a.modelStates = map[string]string{}
	}
	dir := a.modelPath(m.ID)
	if a.modelDownloadPathConflict(m, dir) {
		msg := locales.ModelDownloadConflict()
		a.modelDownloads[m.ID] = &modelDownloadState{
			modelID: m.ID,
			label:   m.Label,
			dir:     dir,
			files:   append([]models.File(nil), m.Files...),
			phase:   modelDownloadFailed,
			err:     msg,
			total:   m.Size(),
		}
		a.showError("model-download:"+m.ID, m.Label+": "+msg)
		return
	}
	client, err := a.settings.NetworkProxy.HTTPClient(2 * time.Hour)
	if err != nil {
		a.modelDownloads[m.ID] = &modelDownloadState{
			modelID: m.ID,
			label:   m.Label,
			dir:     dir,
			files:   append([]models.File(nil), m.Files...),
			phase:   modelDownloadFailed,
			err:     err.Error(),
			total:   m.Size(),
		}
		a.showError("model-download:"+m.ID, m.Label+": "+err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	dl := &modelDownloadState{
		modelID:   m.ID,
		label:     m.Label,
		dir:       dir,
		files:     append([]models.File(nil), m.Files...),
		phase:     modelDownloadRunning,
		stage:     models.StageDownload,
		total:     m.Size(),
		startedAt: now,
		lastAt:    now,
		cancel:    cancel,
	}
	a.modelDownloads[m.ID] = dl
	a.modelStates[m.ID] = locales.ModelProgress(modelStageLabel(models.StageDownload), 0)
	a.clearError("model-download:" + m.ID)

	go func() {
		defer cancel()
		err := models.Download(ctx, client, m, dir, func(p models.Progress) {
			tick := time.Now()
			a.dispatchUI(func() {
				if a.modelDownloads[m.ID] != dl || !dl.active() {
					return
				}
				dl.done = p.Done
				if p.Total > 0 {
					dl.total = p.Total
				}
				dl.stage = p.Stage
				dl.file = p.File
				dl.fileDone = p.FileDone
				dl.fileTotal = p.FileTotal
				if p.Stage == models.StageVerify {
					dl.phase = modelDownloadVerifying
					dl.speedBPS = 0
				} else {
					dl.phase = modelDownloadRunning
					if elapsed := tick.Sub(dl.lastAt).Seconds(); elapsed >= 0.25 && p.Done >= dl.lastDone {
						inst := float64(p.Done-dl.lastDone) / elapsed
						if dl.speedBPS <= 0 {
							dl.speedBPS = inst
						} else {
							dl.speedBPS = dl.speedBPS*0.7 + inst*0.3
						}
						dl.lastAt = tick
						dl.lastDone = p.Done
					} else if dl.lastAt.IsZero() {
						dl.lastAt = tick
						dl.lastDone = p.Done
					}
				}
				a.modelStates[m.ID] = locales.ModelProgress(modelStageLabel(p.Stage), dl.percent())
			})
		})
		a.dispatchUI(func() {
			if a.modelDownloads[m.ID] != dl {
				return
			}
			dl.cancel = nil
			dl.speedBPS = 0
			switch {
			case err == nil:
				delete(a.modelDownloads, m.ID)
				a.modelStates[m.ID] = locales.ModelStateVerified()
				a.clearError("model-download:" + m.ID)
				a.refreshDownloadedAsrModels()
				a.notifyInfo(locales.ModelDownloadComplete(m.Label))
			case errors.Is(err, context.Canceled):
				dl.phase = modelDownloadCancelled
				dl.err = ""
				a.modelStates[m.ID] = locales.ModelStateUnverified()
				a.refreshDownloadedAsrModels()
			default:
				dl.phase = modelDownloadFailed
				dl.err = err.Error()
				a.modelStates[m.ID] = locales.ModelStateUnverified()
				a.showError("model-download:"+m.ID, m.Label+": "+err.Error())
				a.refreshDownloadedAsrModels()
			}
			if a.quitAfterTask && !a.anyTaskRunning() && !a.hasActiveModelDownloads() {
				a.quitAfterTask = false
				a.requestExit()
			} else if !a.anyTaskRunning() && !a.hasActiveModelDownloads() {
				a.installAutomaticUpdate()
			}
		})
	}()
}

// Verification and download share the same model availability result.
func (a *NativeApp) modelVerificationResult(m models.Model, err error) (func(), error) {
	return func() {
		// A failed recheck also invalidates an earlier successful check or a
		// download's last progress message. Neither proves current integrity.
		delete(a.modelDownloads, m.ID)
		a.clearError("model-download:" + m.ID)
		a.modelStates[m.ID] = locales.ModelStateUnverified()
		if err == nil {
			a.modelStates[m.ID] = locales.ModelStateVerified()
		}
		a.refreshDownloadedAsrModels()
	}, err
}
