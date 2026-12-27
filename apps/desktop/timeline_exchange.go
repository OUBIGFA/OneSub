package main

import (
	"cmp"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

type fcpxmlDoc struct {
	XMLName   xml.Name       `xml:"fcpxml"`
	Version   string         `xml:"version,attr"`
	Resources fcpxmlResources `xml:"resources"`
	Library   fcpxmlLibrary  `xml:"library"`
}

type fcpxmlResources struct {
	Format fcpxmlFormat  `xml:"format"`
	Assets []fcpxmlAsset `xml:"asset"`
}

type fcpxmlFormat struct {
	ID            string `xml:"id,attr"`
	Name          string `xml:"name,attr"`
	FrameDuration string `xml:"frameDuration,attr"`
	Width         int    `xml:"width,attr"`
	Height        int    `xml:"height,attr"`
}

type fcpxmlAsset struct {
	ID       string         `xml:"id,attr"`
	Name     string         `xml:"name,attr"`
	Start    string         `xml:"start,attr"`
	Duration string         `xml:"duration,attr"`
	HasVideo int            `xml:"hasVideo,attr,omitempty"`
	HasAudio int            `xml:"hasAudio,attr,omitempty"`
	MediaRep fcpxmlMediaRep `xml:"media-rep"`
}

type fcpxmlMediaRep struct {
	Kind string `xml:"kind,attr"`
	Src  string `xml:"src,attr"`
}

type fcpxmlLibrary struct {
	Event fcpxmlEvent `xml:"event"`
}

type fcpxmlEvent struct {
	Name    string        `xml:"name,attr"`
	Project fcpxmlProject `xml:"project"`
}

type fcpxmlProject struct {
	Name     string         `xml:"name,attr"`
	Sequence fcpxmlSequence `xml:"sequence"`
}

type fcpxmlSequence struct {
	Format   string      `xml:"format,attr"`
	Duration string      `xml:"duration,attr"`
	TCStart  string      `xml:"tcStart,attr"`
	TCFormat string      `xml:"tcFormat,attr"`
	Spine    fcpxmlSpine `xml:"spine"`
}

type fcpxmlSpine struct {
	Items []any
}

type fcpxmlGap struct {
	XMLName  xml.Name         `xml:"gap"`
	Name     string           `xml:"name,attr"`
	Offset   string           `xml:"offset,attr"`
	Start    string           `xml:"start,attr"`
	Duration string           `xml:"duration,attr"`
	Children []any
	Markers  []fcpxmlMarker   `xml:"marker,omitempty"`
}

type fcpxmlAssetClip struct {
	XMLName  xml.Name       `xml:"asset-clip"`
	Ref      string         `xml:"ref,attr"`
	Lane     int            `xml:"lane,attr,omitempty"`
	Offset   string         `xml:"offset,attr"`
	Name     string         `xml:"name,attr"`
	Start    string         `xml:"start,attr"`
	Duration string         `xml:"duration,attr"`
	Enabled  string         `xml:"enabled,attr,omitempty"`
	Markers  []fcpxmlMarker `xml:"marker,omitempty"`
}

type fcpxmlTitle struct {
	XMLName  xml.Name `xml:"title"`
	Lane     int      `xml:"lane,attr,omitempty"`
	Offset   string   `xml:"offset,attr"`
	Name     string   `xml:"name,attr"`
	Start    string   `xml:"start,attr"`
	Duration string   `xml:"duration,attr"`
	Text     string   `xml:"text"`
}

type fcpxmlMarker struct {
	Start    string `xml:"start,attr"`
	Duration string `xml:"duration,attr"`
	Value    string `xml:"value,attr"`
}

func fcpRational(ms int64, fps int) string {
	if fps <= 0 {
		fps = 30
	}
	frames := int64(math.Round(float64(ms) * float64(fps) / 1000.0))
	return fmt.Sprintf("%d/%ds", frames, fps)
}

func fileURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

// ExportFCPXML serializes a OneSub sequence node into Final Cut Pro XML 1.10
// suitable for DaVinci Resolve, Final Cut Pro, and Premiere Pro import.
func ExportFCPXML(seq flowNode, inputPaths []string, captions []subtitle.Cue, width, height, fps int) ([]byte, error) {
	if width <= 0 || height <= 0 {
		width, height = 1920, 1080
	}
	if fps <= 0 {
		fps = sequenceFPS(seq.FPS)
	}
	clips := flattenCompoundClips(seq.Clips)
	var durationMs int64
	for _, c := range clips {
		durationMs = max(durationMs, c.Start+c.Length)
	}
	for _, t := range seq.Titles {
		durationMs = max(durationMs, t.Start+t.Length)
	}
	if durationMs <= 0 {
		durationMs = 1000
	}

	assetDurMs := make([]int64, len(inputPaths))
	for i := range assetDurMs {
		assetDurMs[i] = durationMs
	}
	for _, c := range clips {
		if c.Adjustment || c.Source < 0 || c.Source >= len(assetDurMs) {
			continue
		}
		need := c.In + sourceSpanMs(c.Length, c.Speed, c.Freeze)
		assetDurMs[c.Source] = max(assetDurMs[c.Source], need)
	}

	assets := make([]fcpxmlAsset, 0, len(inputPaths))
	for i, p := range inputPaths {
		name := filepath.Base(p)
		if name == "" || name == "." {
			name = fmt.Sprintf("media_%d", i+1)
		}
		assets = append(assets, fcpxmlAsset{
			ID:       fmt.Sprintf("r%d", i+2),
			Name:     name,
			Start:    "0/1s",
			Duration: fcpRational(assetDurMs[i], fps),
			HasVideo: 1,
			HasAudio: 1,
			MediaRep: fcpxmlMediaRep{Kind: "original-media", Src: fileURI(p)},
		})
	}

	// Place a root gap spanning the sequence and attach clips, titles, captions, and markers cleanly by lane.
	rootGap := fcpxmlGap{
		Name:     "Timeline",
		Offset:   "0/1s",
		Start:    "0/1s",
		Duration: fcpRational(durationMs, fps),
	}
	for _, m := range seq.Markers {
		label := m.Label
		if label == "" {
			label = "Marker"
		}
		rootGap.Markers = append(rootGap.Markers, fcpxmlMarker{
			Start:    fcpRational(m.At, fps),
			Duration: fmt.Sprintf("1/%ds", fps),
			Value:    label,
		})
	}
	sorted := slices.Clone(clips)
	slices.SortFunc(sorted, func(a, b sequenceClip) int {
		if a.Start != b.Start {
			return cmp.Compare(a.Start, b.Start)
		}
		return cmp.Compare(a.Track, b.Track)
	})
	for idx, c := range sorted {
		if c.Adjustment || c.Source < 0 || c.Source >= len(assets) {
			continue
		}
		lane := 1
		if isVideoTrackID(c.Track) {
			lane = max(1, videoTrackOrder(c.Track))
		} else if isAudioTrackID(c.Track) {
			lane = -max(1, audioTrackOrder(c.Track))
		}
		enabled := ""
		if c.Disabled {
			enabled = "0"
		}
		name := assets[c.Source].Name
		if c.ID != "" {
			name = c.ID
		}
		rootGap.Children = append(rootGap.Children, fcpxmlAssetClip{
			Ref:      assets[c.Source].ID,
			Lane:     lane,
			Offset:   fcpRational(c.Start, fps),
			Name:     name,
			Start:    fcpRational(c.In, fps),
			Duration: fcpRational(c.Length, fps),
			Enabled:  enabled,
		})
		_ = idx
	}
	for _, t := range seq.Titles {
		rootGap.Children = append(rootGap.Children, fcpxmlTitle{
			Lane:     10,
			Offset:   fcpRational(t.Start, fps),
			Name:     "Title",
			Start:    "0/1s",
			Duration: fcpRational(t.Length, fps),
			Text:     t.Text,
		})
	}
	for i, capCue := range captions {
		if capCue.EndMs <= capCue.StartMs {
			continue
		}
		rootGap.Children = append(rootGap.Children, fcpxmlTitle{
			Lane:     11,
			Offset:   fcpRational(capCue.StartMs, fps),
			Name:     fmt.Sprintf("Caption %d", i+1),
			Start:    "0/1s",
			Duration: fcpRational(capCue.EndMs-capCue.StartMs, fps),
			Text:     capCue.Text,
		})
	}

	projName := strings.TrimSpace(seq.Name)
	if projName == "" {
		projName = "OneSub Sequence"
	}
	doc := fcpxmlDoc{
		Version: "1.10",
		Resources: fcpxmlResources{
			Format: fcpxmlFormat{
				ID:            "r1",
				Name:          fmt.Sprintf("FFVideoFormat%dp%d", height, fps),
				FrameDuration: fmt.Sprintf("1/%ds", fps),
				Width:         width,
				Height:        height,
			},
			Assets: assets,
		},
		Library: fcpxmlLibrary{
			Event: fcpxmlEvent{
				Name: "OneSub Export",
				Project: fcpxmlProject{
					Name: projName,
					Sequence: fcpxmlSequence{
						Format:   "r1",
						Duration: fcpRational(durationMs, fps),
						TCStart:  "0/1s",
						TCFormat: "NDF",
						Spine:    fcpxmlSpine{Items: []any{rootGap}},
					},
				},
			},
		},
	}
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	header := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE fcpxml>\n"
	return append([]byte(header), append(body, '\n')...), nil
}

// ExportOTIO serializes a OneSub sequence node into OpenTimelineIO (.otio)
// Timeline.1 JSON schema.
func ExportOTIO(seq flowNode, inputPaths []string, captions []subtitle.Cue, width, height, fps int) ([]byte, error) {
	if fps <= 0 {
		fps = sequenceFPS(seq.FPS)
	}
	rt := func(ms int64) map[string]any {
		frames := math.Round(float64(ms) * float64(fps) / 1000.0)
		return map[string]any{
			"OTIO_SCHEMA": "RationalTime.1",
			"rate":        float64(fps),
			"value":       frames,
		}
	}
	tr := func(startMs, durMs int64) map[string]any {
		return map[string]any{
			"OTIO_SCHEMA": "TimeRange.1",
			"start_time":  rt(startMs),
			"duration":    rt(max(int64(1), durMs)),
		}
	}
	clips := flattenCompoundClips(seq.Clips)
	vCount, aCount := sequenceTrackCounts(&seq)

	buildTrack := func(name, kind string, trackID int) map[string]any {
		var tClips []sequenceClip
		for _, c := range clips {
			if c.Track == trackID && !c.Adjustment && c.Source >= 0 && c.Source < len(inputPaths) {
				tClips = append(tClips, c)
			}
		}
		slices.SortFunc(tClips, func(a, b sequenceClip) int { return cmp.Compare(a.Start, b.Start) })
		children := []any{}
		var cursor int64
		for _, c := range tClips {
			if c.Start > cursor {
				children = append(children, map[string]any{
					"OTIO_SCHEMA":  "Gap.1",
					"name":         "",
					"source_range": tr(0, c.Start-cursor),
				})
			}
			srcPath := inputPaths[c.Source]
			clipName := filepath.Base(srcPath)
			if c.ID != "" {
				clipName = c.ID
			}
			children = append(children, map[string]any{
				"OTIO_SCHEMA": "Clip.2",
				"name":        clipName,
				"enabled":     !c.Disabled,
				"source_range": tr(c.In, c.Length),
				"media_reference": map[string]any{
					"OTIO_SCHEMA": "ExternalReference.1",
					"target_url":  fileURI(srcPath),
				},
				"metadata": map[string]any{
					"onesub": map[string]any{
						"speed":  effectiveSpeed(c.Speed),
						"muted":  c.Muted,
						"gain":   effectiveGain(c.Gain),
						"look":   c.Look,
						"lut":    c.LUTPath,
					},
				},
			})
			cursor = max(cursor, c.Start+c.Length)
		}
		return map[string]any{
			"OTIO_SCHEMA": "Track.1",
			"name":        name,
			"kind":        kind,
			"children":    children,
		}
	}

	tracks := []any{}
	for order := 1; order <= vCount; order++ {
		tracks = append(tracks, buildTrack(fmt.Sprintf("V%d", order), "Video", videoTrackID(order)))
	}
	for order := 1; order <= aCount; order++ {
		tracks = append(tracks, buildTrack(fmt.Sprintf("A%d", order), "Audio", audioTrackID(order)))
	}

	markers := []any{}
	for _, m := range seq.Markers {
		markers = append(markers, map[string]any{
			"OTIO_SCHEMA":  "Marker.2",
			"name":         m.Label,
			"color":        "PURPLE",
			"marked_range": tr(m.At, 0),
		})
	}
	for i, capCue := range captions {
		if capCue.EndMs <= capCue.StartMs {
			continue
		}
		markers = append(markers, map[string]any{
			"OTIO_SCHEMA":  "Marker.2",
			"name":         fmt.Sprintf("Caption %d: %s", i+1, capCue.Text),
			"color":        "CYAN",
			"marked_range": tr(capCue.StartMs, capCue.EndMs-capCue.StartMs),
		})
	}

	name := strings.TrimSpace(seq.Name)
	if name == "" {
		name = "OneSub Sequence"
	}
	timelineObj := map[string]any{
		"OTIO_SCHEMA": "Timeline.1",
		"name":        name,
		"global_start_time": rt(0),
		"metadata": map[string]any{
			"onesub": map[string]any{
				"width":  width,
				"height": height,
				"fps":    fps,
			},
		},
		"tracks": map[string]any{
			"OTIO_SCHEMA": "Stack.1",
			"name":        "tracks",
			"children":    tracks,
			"markers":     markers,
		},
	}
	raw, err := json.MarshalIndent(timelineObj, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// writeTimelineExchange exports seq to FCPXML or OTIO atomically.
func writeTimelineExchange(format, dest string, seq flowNode, inputPaths []string, captions []subtitle.Cue, width, height, fps int) (int64, error) {
	var data []byte
	var err error
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "fcpxml":
		data, err = ExportFCPXML(seq, inputPaths, captions, width, height, fps)
	case "otio":
		data, err = ExportOTIO(seq, inputPaths, captions, width, height, fps)
	default:
		return 0, fmt.Errorf("unsupported exchange format %q (expected fcpxml or otio)", format)
	}
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(dest) == "" {
		return 0, errors.New("destination path is required")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return 0, err
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return int64(len(data)), nil
}
