package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

type proxyState string

const (
	proxyMissing    proxyState = "missing"
	proxyGenerating proxyState = "generating"
	proxyReady      proxyState = "ready"
	proxyFailed     proxyState = "failed"
)

// proxyStatus describes the proxy file state for one source media path.
type proxyStatus struct {
	State      proxyState `json:"state"`
	SourcePath string     `json:"sourcePath"`
	ProxyPath  string     `json:"proxyPath"`
	Enabled    bool       `json:"enabled"`
	Error      string     `json:"error,omitempty"`
}

// proxyManager tracks in-flight background proxy generation jobs and global/per-file
// proxy enablement. Export never consults proxyManager and always reads originals.
type proxyManager struct {
	mu        sync.Mutex
	enabled   bool
	disabled  map[string]bool
	running   map[string]proxyRun
	nextRun   uint64
	lastError map[string]string
}

type proxyRun struct {
	cancel context.CancelFunc
	token  uint64
}

func newProxyManager() *proxyManager {
	return &proxyManager{
		disabled:  map[string]bool{},
		running:   map[string]proxyRun{},
		lastError: map[string]string{},
	}
}

// proxyFilePath returns a deterministic cache path for sourcePath based on
// path, byte size and modification time so stale proxies are never reused.
func proxyFilePath(cacheRoot, sourcePath string) (string, error) {
	trimmed := strings.TrimSpace(sourcePath)
	if trimmed == "" {
		return "", errors.New("source path is empty")
	}
	clean := filepath.Clean(trimmed)
	st, err := os.Stat(clean)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "proxy-v1|%s|%d|%d", strings.ToLower(clean), st.Size(), st.ModTime().UnixNano())
	key := hex.EncodeToString(h.Sum(nil))[:24]
	return filepath.Join(cacheRoot, "proxy", key+".mp4"), nil
}

// generateProxyFile atomically encodes a 720p editing proxy (.working -> .mp4).
// On failure or cancellation, the .working file is always removed.
func generateProxyFile(ctx context.Context, ffmpeg, cacheRoot, sourcePath string) (string, error) {
	if strings.TrimSpace(ffmpeg) == "" {
		return "", errors.New("ffmpeg path is required")
	}
	target, err := proxyFilePath(cacheRoot, sourcePath)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(target); err == nil && st.Size() > 0 {
		return target, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return "", err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+".*.working")
	if err != nil {
		return "", err
	}
	working := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() {
		_ = os.Remove(working)
	}()
	args := []string{
		"-nostdin", "-hide_banner", "-v", "error",
		"-i", sourcePath,
		"-map", "0:V:0", "-map", "0:a:0?",
		"-vf", "scale=-2:'max(2,trunc(min(720,ih)/2)*2)',format=yuv420p",
	}
	args = append(args, media.H264EncodeArgs(ctx, ffmpeg, 23, true)...)
	args = append(args,
		"-g", "30",
		"-c:a", "aac", "-ar", "48000", "-ac", "2", "-b:a", "128k",
		"-movflags", "+faststart",
		"-f", "mp4", "-y", working,
	)
	if err := jobs.Run(ctx, exec.Command(ffmpeg, args...), nil); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	st, err := os.Stat(working)
	if err != nil || st.Size() == 0 {
		return "", errors.New("proxy encoder produced an empty file")
	}
	if err := os.Rename(working, target); err != nil {
		return "", err
	}
	return target, nil
}

func (pm *proxyManager) Status(cacheRoot, sourcePath string) proxyStatus {
	st := proxyStatus{State: proxyMissing, SourcePath: sourcePath}
	if pm == nil {
		return st
	}
	path, err := proxyFilePath(cacheRoot, sourcePath)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.ProxyPath = path
	pm.mu.Lock()
	defer pm.mu.Unlock()
	key := strings.ToLower(filepath.Clean(sourcePath))
	st.Enabled = pm.enabled && !pm.disabled[key]
	if _, busy := pm.running[key]; busy {
		st.State = proxyGenerating
		return st
	}
	if fi, statErr := os.Stat(path); statErr == nil && fi.Size() > 0 {
		st.State = proxyReady
		return st
	}
	if msg := pm.lastError[key]; msg != "" {
		st.State = proxyFailed
		st.Error = msg
	}
	return st
}

// EffectivePreviewPath returns the proxy path only when proxies are enabled
// and the proxy file exists on disk; otherwise it safely falls back to sourcePath.
func (pm *proxyManager) EffectivePreviewPath(cacheRoot, sourcePath string) string {
	if pm == nil || strings.TrimSpace(sourcePath) == "" {
		return sourcePath
	}
	st := pm.Status(cacheRoot, sourcePath)
	if st.Enabled && st.State == proxyReady && st.ProxyPath != "" {
		return st.ProxyPath
	}
	return sourcePath
}

func (pm *proxyManager) SetEnabled(enabled bool) {
	if pm == nil {
		return
	}
	pm.mu.Lock()
	pm.enabled = enabled
	pm.mu.Unlock()
}

func (pm *proxyManager) Enabled() bool {
	if pm == nil {
		return false
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.enabled
}

func (pm *proxyManager) previewHint() string {
	if pm != nil {
		pm.mu.Lock()
		defer pm.mu.Unlock()
		if pm.enabled && len(pm.running) > 0 {
			return locales.StudioProxyGenerating()
		}
	}
	return locales.StudioProxyHint()
}

func (pm *proxyManager) DeleteProxy(cacheRoot, sourcePath string) error {
	path, err := proxyFilePath(cacheRoot, sourcePath)
	if err != nil {
		return err
	}
	pm.mu.Lock()
	key := strings.ToLower(filepath.Clean(sourcePath))
	if run, ok := pm.running[key]; ok {
		run.cancel()
		delete(pm.running, key)
	}
	delete(pm.lastError, key)
	pm.mu.Unlock()
	_ = os.Remove(path + ".working")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (pm *proxyManager) StartGenerate(ffmpeg, cacheRoot, sourcePath string, onDone func(proxyStatus)) error {
	if pm == nil {
		return errors.New("proxy manager unavailable")
	}
	key := strings.ToLower(filepath.Clean(sourcePath))
	pm.mu.Lock()
	if _, busy := pm.running[key]; busy {
		pm.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	pm.nextRun++
	token := pm.nextRun
	pm.running[key] = proxyRun{cancel: cancel, token: token}
	delete(pm.lastError, key)
	pm.mu.Unlock()

	go func() {
		defer cancel()
		_, err := generateProxyFile(ctx, ffmpeg, cacheRoot, sourcePath)
		pm.mu.Lock()
		current, ok := pm.running[key]
		isCurrent := ok && current.token == token
		if isCurrent {
			delete(pm.running, key)
			if err != nil && !errors.Is(err, context.Canceled) {
				pm.lastError[key] = err.Error()
			}
		}
		pm.mu.Unlock()
		if isCurrent && onDone != nil {
			onDone(pm.Status(cacheRoot, sourcePath))
		}
	}()
	return nil
}

func (pm *proxyManager) CancelAll() {
	if pm == nil {
		return
	}
	pm.mu.Lock()
	for k, run := range pm.running {
		run.cancel()
		delete(pm.running, k)
	}
	pm.mu.Unlock()
}

func (a *NativeApp) ensureProxyManager() *proxyManager {
	if a.production.proxies == nil {
		a.production.proxies = newProxyManager()
	}
	return a.production.proxies
}

func (a *NativeApp) proxyCacheRoot() string {
	return filepath.Join(a.dataRoot, "cache")
}

func (a *NativeApp) clearProxyError() {
	if strings.HasPrefix(a.errorScope, "proxy:") {
		a.clearError(a.errorScope)
	}
}

func (a *NativeApp) generateAssetProxy(assetID string) {
	p := &a.production
	m := p.assets[assetID]
	pm := p.proxies
	if !pm.Enabled() || m == nil || m.path == "" || !m.video || hasAlpha(m.info) {
		return
	}
	scope := "proxy:" + assetID
	a.clearError(scope)
	if pm.Status(a.proxyCacheRoot(), m.path).State == proxyReady {
		return
	}
	_ = pm.StartGenerate(a.ffmpeg, a.proxyCacheRoot(), m.path, func(st proxyStatus) {
		if a.win != nil {
			a.update(func() {
				if pm != p.proxies || !pm.Enabled() || p.assets[assetID] != m {
					return
				}
				if st.State == proxyReady {
					a.clearError(scope)
					a.status = locales.StudioProxyReady(filepath.Base(st.SourcePath))
					a.syncProgram()
				} else if st.Error != "" {
					a.showError(scope, locales.StudioProxyFailed(filepath.Base(st.SourcePath))+" · "+st.Error)
				}
			})
		}
	})
}

func (a *NativeApp) toggleUseProxies() {
	pm := a.ensureProxyManager()
	enabled := !pm.Enabled()
	pm.SetEnabled(enabled)
	a.clearProxyError()
	if enabled {
		for id := range a.production.assets {
			a.generateAssetProxy(id)
		}
	} else {
		pm.CancelAll()
	}
	a.syncProgram()
}
