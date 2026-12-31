package main

import (
	"context"
	"fmt"
	"os"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
)

// An imported workflow cannot opt a user into a hosted voice service.
func localMirliVoice(m soundbox.Model) bool {
	return m.Provider == "local" && !m.Metered && m.Task == "tts" && (m.Status == "installed" || m.Status == "loaded")
}
func (s mcpServer) mirliSpeech(ctx context.Context, model string, n flowNode, item speechRequest) error {
	c := soundbox.Local()
	line := soundbox.Body{"text": item.Text}
	if item.Voice != "" {
		line["voice_id"] = item.Voice
	}
	job, err := c.Run(ctx, "speak", soundbox.Body{"model": model, "lines": []soundbox.Body{line}}, nil)
	if err != nil {
		return err
	}
	if len(job.Result.Sounds) != 1 {
		return fmt.Errorf("Soundbox: expected one speech take, got %d", len(job.Result.Sounds))
	}
	path := item.File + ".wav"
	if err := c.Export(ctx, job.Result.Sounds[0], path); err != nil {
		return err
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return s.storeSpeech(ctx, n, item, data)
}
