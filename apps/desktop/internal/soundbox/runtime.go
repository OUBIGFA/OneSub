// Package soundbox runs the bundled, headless Soundbox server. Only the
// process which started a server can stop it.
package soundbox

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

const Version = "0.11.1"
const bundleHash = "ee2bb7be12bcd17d7b4c7fd05d6fabbe753540394bd249595f7a2ee75a4cfc06"

var engine = models.Model{Files: []models.File{
	{Name: "node.exe", Size: 86973768, SHA256: "9c9245166b4a8e182e0b797da9c20136117ff24368eaff1fec8343a123c8db0e"},
	{Name: "app/server/dist/cli.js", Size: 22352, SHA256: "3d42f332101318de17d85261fbc340a0f2a1ac20f7c1df8f29942bd182f93f63"},
}}

// Prepared lets the voice desk discover existing models without unpacking
// the engine for people who use only the other speech providers.
func Prepared(root string) bool {
	entries, _ := os.ReadDir(filepath.Join(root, "runtimes"))
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "soundbox-") {
			return true
		}
	}
	return false
}

// Publish only a fully extracted release. Preserve old installations and
// user libraries. The versioned engine directory contains no user data.
func prepare(ctx context.Context, resources, root string) (string, error) {
	dir := filepath.Join(root, "runtimes", "soundbox-"+Version+"-"+bundleHash[:12])
	if engine.FilesPresent(dir) {
		return dir, models.Verify(ctx, engine, dir)
	}
	source := filepath.Join(resources, "soundbox")
	bundle := models.Model{Files: []models.File{{Name: "engine.zip", Size: 214965471, SHA256: bundleHash}}}
	if err := models.Verify(ctx, bundle, source); err != nil {
		return "", fmt.Errorf("Soundbox: %w", err)
	}
	f, err := zip.OpenReader(filepath.Join(source, "engine.zip"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".soundbox-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err = os.CopyFS(stage, f); err != nil {
		return "", err
	}
	if err = models.Verify(ctx, engine, stage); err != nil {
		return "", err
	}
	if err = os.Rename(stage, dir); err != nil {
		if !engine.FilesPresent(dir) {
			return "", err
		}
		return dir, models.Verify(ctx, engine, dir)
	}
	return dir, nil
}

var localPort = sync.OnceValue(func() int {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
})

func Port() int {
	for _, key := range []string{"MIRLI_DESKTOP_PORT", "SOUNDBOX_DESKTOP_PORT"} {
		if port, err := strconv.Atoi(os.Getenv(key)); err == nil && port > 0 && port <= 65535 {
			return port
		}
	}
	return localPort()
}

type Engine struct {
	Resources string

	mu   sync.Mutex
	stop context.CancelFunc
}

func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stop != nil {
		e.stop()
		e.stop = nil
	}
}

var startMu sync.Mutex

func (e *Engine) Connect(ctx context.Context, root string, c Client) (Health, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	startMu.Lock()
	defer startMu.Unlock()
	h, err := c.Health(ctx)
	if err == nil {
		if h.Version != Version {
			return h, fmt.Errorf("Soundbox %s required, got %s", Version, h.Version)
		}
		return h, nil
	}
	var network *net.OpError
	if !errors.As(err, &network) || ctx.Err() != nil {
		return h, err
	}
	dir, err := prepare(ctx, e.Resources, root)
	if err != nil {
		return h, err
	}
	if e.stop != nil {
		e.stop()
	}
	lifetime, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cmd := jobs.CommandContext(lifetime, filepath.Join(dir, "node.exe"), "dist/cli.js", "--host", "127.0.0.1", "--port", strconv.Itoa(c.port), "--no-ui")
	cmd.Dir = filepath.Join(dir, "app", "server")
	// The audiobook encoder resolves ffmpeg by name. Limit the PATH change to the child.
	if e.Resources != "" {
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(e.Resources, "media-tools")+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	// Cancel starts shutdown. Wait until the bundled server releases its
	// port, database and native modules before reusing or closing the profile.
	e.stop = func() {
		stop()
		<-done
	}
	go func() {
		defer close(done)
		done <- jobs.Run(lifetime, cmd, nil)
	}()
	wait, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-wait.Done():
			stop()
			return h, wait.Err()
		case err := <-done:
			stop()
			return h, fmt.Errorf("Soundbox: %v", err)
		case <-tick.C:
			if h, err = c.Health(wait); err == nil {
				if h.Version != Version {
					stop()
					return h, fmt.Errorf("Soundbox %s required, got %s", Version, h.Version)
				}
				return h, nil
			}
		}
	}
}
