// Package soundbox connects to Mirli's local engine. An existing desktop
// session owns its own lifetime. Only a server started here is stopped here.
package soundbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

const Version = "0.11.1"

var downloads = models.Model{ID: "mirli-" + Version, Files: []models.File{
	{Name: "Mirli_0.11.1_x64-setup.exe", Size: 57965756, SHA256: "bb6bf8a30b2a8335bf3496c20840f9a7d6694e0dc06f92706dcde60075d01620", URL: "https://github.com/mirli-ai/soundbox/releases/download/v0.11.1/Mirli_0.11.1_x64-setup.exe"},
	{Name: "7zr.exe", Size: 601600, SHA256: "62eaefc9b69b9e9946438f552ba465521988c10611ed5e703e6bbb15747f2beb", URL: "https://github.com/ip7z/7zip/releases/download/26.07/7zr.exe"},
	{Name: "7z2607-x64.exe", Size: 1662272, SHA256: "8e060d5a418d7f546bfe731676c8eccf7955f529f17b15a33bf4059200c37e49", URL: "https://github.com/ip7z/7zip/releases/download/26.07/7z2607-x64.exe"},
}}
var unpacker = models.Model{Files: []models.File{
	{Name: "7z.exe", Size: 576000, SHA256: "bb01856d2733130c4ab11c24b102963f18c55d8da331cba117e2b46255f6d99f"},
	{Name: "7z.dll", Size: 1903104, SHA256: "aa5c209fe2eb088dc13532fa81b0c8e5d3837343a67688c9e5ff00b640e130d2"},
}}
var engine = models.Model{Files: []models.File{
	{Name: "node.exe", Size: 86973768, SHA256: "9c9245166b4a8e182e0b797da9c20136117ff24368eaff1fec8343a123c8db0e"},
	{Name: "app/server/dist/cli.js", Size: 22352, SHA256: "3d42f332101318de17d85261fbc340a0f2a1ac20f7c1df8f29942bd182f93f63"},
	{Name: "soundbox-desktop.exe", Size: 6184960, SHA256: "94f19f3655d7f693e93f6a3af6224a45e26da8580acc93151ae83cb29f23dffa"},
}}

func runtimeDir(root string) string { return filepath.Join(root, "runtimes", downloads.ID) }
func Available(root string) bool    { return engine.FilesPresent(runtimeDir(root)) }

// Prepare extracts only the application payload. Neither installer is run.
func Prepare(ctx context.Context, root string, progress func(models.Progress)) error {
	dir := runtimeDir(root)
	cache := filepath.Join(dir, "downloads")
	if err := models.Download(ctx, http.DefaultClient, downloads, cache, progress); err != nil {
		return err
	}
	unpack := func(program, archive, dst string, files ...string) error {
		args := []string{"x", filepath.Join(cache, archive), "-o" + dst, "-y", "-aoa"}
		return jobs.Run(ctx, jobs.CommandContext(ctx, filepath.Join(cache, program), append(args, files...)...), nil)
	}
	if err := unpack("7zr.exe", downloads.Files[2].Name, cache, "7z.exe", "7z.dll", "License.txt"); err != nil {
		return err
	}
	if err := models.Verify(ctx, unpacker, cache); err != nil {
		return err
	}
	if err := unpack("7z.exe", downloads.Files[0].Name, dir, "app/*", "node.exe", "soundbox-desktop.exe"); err != nil {
		return err
	}
	return models.Verify(ctx, engine, dir)
}

func Port() int {
	for _, key := range []string{"MIRLI_DESKTOP_PORT", "SOUNDBOX_DESKTOP_PORT"} {
		if port, err := strconv.Atoi(os.Getenv(key)); err == nil && port > 0 && port <= 65535 {
			return port
		}
	}
	return 17494
}

type Engine struct {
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

var ErrMissing = errors.New("Mirli runtime missing")

func (e *Engine) Connect(ctx context.Context, root string, c Client) (Health, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	h, err := c.Health(ctx)
	if err == nil {
		return h, nil
	}
	var network *net.OpError
	if !errors.As(err, &network) || ctx.Err() != nil {
		return h, err
	}
	if !Available(root) {
		return h, ErrMissing
	}
	dir := runtimeDir(root)
	if err := models.Verify(ctx, engine, dir); err != nil {
		return h, err
	}
	if e.stop != nil {
		e.stop()
	}
	lifetime, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cmd := jobs.CommandContext(lifetime, filepath.Join(dir, "node.exe"), "dist/cli.js", "--host", "127.0.0.1", "--port", strconv.Itoa(c.port))
	cmd.Dir = filepath.Join(dir, "app", "server")
	e.stop = stop
	go func() { done <- jobs.Run(lifetime, cmd, nil) }()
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
			return h, fmt.Errorf("Mirli: %v", err)
		case <-tick.C:
			if h, err = c.Health(wait); err == nil {
				return h, nil
			}
		}
	}
}
