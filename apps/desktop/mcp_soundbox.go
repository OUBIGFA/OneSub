package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Keep the upstream schemas, annotations, structured results and tool errors.
// Register only the Mirli namespace. A reconnect refreshes the complete set.
type soundBridge struct {
	engine soundbox.Engine
	client soundbox.Client
	root   string
	mu     sync.Mutex
	names  []string
}

func (b *soundBridge) session(ctx context.Context) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "OneSub", Version: BuildNumber}, nil)
	return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: b.client.URL() + "/mcp", HTTPClient: soundbox.HTTP, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
}

func (b *soundBridge) refresh(ctx context.Context, server *mcp.Server) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.engine.Connect(ctx, b.root, b.client); err != nil {
		return nil, err
	}
	session, err := b.session(ctx)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	var names []string
	var list []*mcp.Tool
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(tool.Name, "mirli.") && !strings.HasPrefix(tool.Name, "soundbox.") {
			continue
		}
		names = append(names, tool.Name)
		list = append(list, tool)
	}
	if len(names) == 0 {
		return nil, errors.New("No Soundbox tools available")
	}
	if len(b.names) > 0 {
		server.RemoveTools(b.names...)
	}
	for _, tool := range list {
		server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			session, err := b.session(ctx)
			if err != nil {
				return nil, err
			}
			defer session.Close()
			return session.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: req.Params.Arguments})
		})
	}
	b.names = names
	return names, nil
}

type soundConnectOut struct {
	Tools []string `json:"tools"`
}
type soundExportIn struct {
	ID   string `json:"sound_id"`
	Path string `json:"output_path"`
}
type soundImportIn struct {
	Path string `json:"media_path"`
}
type soundFileOut struct {
	ID   string `json:"sound_id"`
	Path string `json:"path,omitempty"`
}

func (b *soundBridge) register(server *mcp.Server, ffmpeg string) {
	mcp.AddTool(server, &mcp.Tool{Annotations: &mcp.ToolAnnotations{Title: "Soundbox"}, Name: "soundbox_connect", Description: "Refresh tools from the built-in Soundbox engine and list all mirli.* tools. Ask before paid generation, voice cloning, sending content off-device or destructive actions."}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, soundConnectOut, error) {
		names, err := b.refresh(ctx, server)
		return nil, soundConnectOut{names}, err
	})
	mcp.AddTool(server, &mcp.Tool{Annotations: &mcp.ToolAnnotations{Title: "Soundbox"}, Name: "soundbox_export", Description: "Copy one Soundbox library sound to a new absolute WAV path for editing, mixing or use in a workflow."}, func(ctx context.Context, _ *mcp.CallToolRequest, in soundExportIn) (*mcp.CallToolResult, soundFileOut, error) {
		err := b.client.Export(ctx, in.ID, in.Path)
		if err != nil {
			return nil, soundFileOut{}, err
		}
		return nil, soundFileOut{in.ID, in.Path}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Annotations: &mcp.ToolAnnotations{Title: "Soundbox"}, Name: "soundbox_import", Description: "Import the first audio stream of a local file (absolute path) into the built-in Soundbox library. Returns the new sound ID."}, func(ctx context.Context, _ *mcp.CallToolRequest, in soundImportIn) (*mcp.CallToolResult, soundFileOut, error) {
		s, err := importSound(ctx, b.client, ffmpeg, b.root, in.Path)
		return nil, soundFileOut{ID: s.ID}, err
	})
}

func importSound(ctx context.Context, c soundbox.Client, ffmpeg, root, path string) (soundbox.Sound, error) {
	return importSoundWith(ctx, ffmpeg, root, path, c.Upload)
}

func importSoundWith(ctx context.Context, ffmpeg, root, path string, upload func(context.Context, string, string) (soundbox.Sound, error)) (soundbox.Sound, error) {
	if !filepath.IsAbs(path) {
		return soundbox.Sound{}, errors.New("Expected an absolute media path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return soundbox.Sound{}, err
	}
	if !info.Mode().IsRegular() {
		return soundbox.Sound{}, fmt.Errorf("Invalid audio file: %s", path)
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if !strings.EqualFold(filepath.Ext(path), ".wav") {
		cache := filepath.Join(root, "cache", "worker")
		if err := os.MkdirAll(cache, 0700); err != nil {
			return soundbox.Sound{}, err
		}
		tmp, err := os.CreateTemp(cache, "mirli-*.wav")
		if err != nil {
			return soundbox.Sound{}, err
		}
		tmp.Close()
		defer os.Remove(tmp.Name())
		cmd := jobs.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-y", "-i", path, "-map", "0:a:0", "-ac", "2", "-c:a", "pcm_s16le", tmp.Name())
		if err := jobs.Run(ctx, cmd, nil); err != nil {
			return soundbox.Sound{}, err
		}
		path = tmp.Name()
	}
	return upload(ctx, path, name)
}

func (b *soundBridge) discover(server *mcp.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := b.refresh(ctx, server); err != nil {
		fmt.Fprintln(os.Stderr, "Soundbox:", err)
	}
}
