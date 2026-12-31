package main

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type separateAudioIn struct {
	MediaPath string `json:"media_path" jsonschema:"absolute local audio or video file"`
	OutputDir string `json:"output_dir,omitempty" jsonschema:"absolute parent directory, defaults to the media folder"`
	Model     string `json:"model,omitempty" jsonschema:"stem-fission-v1-Small or stem-fission-v1-Large, defaults to the saved media tools selection"`
	Output    string `json:"output,omitempty" jsonschema:"vocals, pair (vocals and accompaniment, default), or four (vocals, bass, drums and other)"`
	Quality   string `json:"quality,omitempty" jsonschema:"default, medium, high or highest"`
	Device    string `json:"device,omitempty" jsonschema:"cpu or cuda, defaults to the saved device"`
	Dereverb  bool   `json:"dereverb,omitempty" jsonschema:"remove reverb from vocals using the additional dereverb-v1-Large model, also save reverb for pair and four"`
}
type separateAudioOut struct {
	Tracks map[string]string `json:"tracks" jsonschema:"new WAV paths by stem name"`
}

func (s mcpServer) separateAudio(ctx context.Context, req *mcp.CallToolRequest, in separateAudioIn) (*mcp.CallToolResult, separateAudioOut, error) {
	if err := mcpInputFile(in.MediaPath); err != nil {
		return nil, separateAudioOut{}, err
	}
	if in.OutputDir != "" && !filepath.IsAbs(in.OutputDir) {
		return nil, separateAudioOut{}, errors.New("output_dir must be an absolute path")
	}
	prefs, err := s.prefs()
	if err != nil {
		return nil, separateAudioOut{}, err
	}
	if in.Model == "" {
		in.Model = prefs.StemModel
	}
	if in.Output == "" {
		in.Output = "pair"
	}
	if in.Device == "" {
		in.Device = prefs.StemDevice
	}
	if in.Quality == "" {
		in.Quality = prefs.StemQuality
	}
	opts := stemOptions{Model: in.Model, Output: in.Output, Device: in.Device, Quality: in.Quality, Dereverb: in.Dereverb}
	events := 0
	paths, err := s.tools.exportStems(ctx, prefs, in.MediaPath, in.OutputDir, opts, func(p recognitionStep) {
		events++
		progress(ctx, req, float64(events), 0, recognitionStepLabel(p))
	})
	return nil, separateAudioOut{Tracks: paths}, err
}
