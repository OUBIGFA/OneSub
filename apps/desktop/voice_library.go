package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
)

// A cloned voice is a short reference recording kept in the user's data
// folder, with the words it says. Projects and flow nodes refer to it as
// "clone:<id>" and never carry the recording or a path.
type clonedVoice struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Text    string    `json:"text,omitempty"`
	SHA256  string    `json:"sha256"`
	Created time.Time `json:"created"`
}

const clonePrefix = "clone:"

// maxReference keeps the part of a recording that cloning models use.
const maxReference = 20 * time.Second

func voicesDir(data string) string { return filepath.Join(data, "voices") }

func (t toolset) voiceLibrary() []clonedVoice {
	entries, _ := os.ReadDir(voicesDir(t.dataRoot))
	voices := []clonedVoice{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !flowID.MatchString(id) {
			continue
		}
		if v, _, err := t.clonedVoice(id); err == nil {
			voices = append(voices, v)
		}
	}
	slices.SortFunc(voices, func(a, b clonedVoice) int { return a.Created.Compare(b.Created) })
	return voices
}

// clonedVoice reads a voice and checks that its recording is the one saved.
func (t toolset) clonedVoice(id string) (clonedVoice, string, error) {
	var v clonedVoice
	if !flowID.MatchString(id) {
		return v, "", fmt.Errorf("invalid voice %q", id)
	}
	raw, err := os.ReadFile(filepath.Join(voicesDir(t.dataRoot), id+".json"))
	if err != nil {
		return v, "", errors.New(locales.VoiceMissing(id))
	}
	if err = json.Unmarshal(raw, &v); err != nil || v.ID != id {
		return v, "", fmt.Errorf("invalid voice %q", id)
	}
	path := filepath.Join(voicesDir(t.dataRoot), id+".wav")
	audio, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(audio)) != v.SHA256 {
		return v, "", errors.New(locales.VoiceMissing(v.Name))
	}
	return v, path, nil
}

// addClonedVoice cuts up to maxReference of speech from source, starting at
// start (and ending at end when it is set), to a mono 24 kHz WAV.
func (t toolset) addClonedVoice(ctx context.Context, source string, start, end time.Duration, name, text string) (clonedVoice, error) {
	v := clonedVoice{ID: strings.ReplaceAll(uuid.NewString(), "-", "")[:16], Name: strings.TrimSpace(name), Text: strings.TrimSpace(text), Created: time.Now()}
	dir := voicesDir(t.dataRoot)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return v, err
	}
	length := maxReference
	if end > start {
		length = min(end-start, maxReference)
	}
	wav := filepath.Join(dir, v.ID+".wav")
	if err := (mcpServer{tools: t}).ff(ctx, "-ss", fmt.Sprintf("%.3f", start.Seconds()), "-t", fmt.Sprintf("%.3f", length.Seconds()), "-i", source, "-map", "0:a:0", "-ac", "1", "-ar", "24000", "-c:a", "pcm_s16le", wav); err != nil {
		os.Remove(wav)
		return v, err
	}
	audio, err := os.ReadFile(wav)
	// A RIFF header is 44 bytes; half a second of 24 kHz speech is 24000.
	if err != nil || len(audio) < 44+24000 {
		os.Remove(wav)
		return v, errors.New(locales.VoiceTooShort())
	}
	v.SHA256 = fmt.Sprintf("%x", sha256.Sum256(audio))
	raw, err := json.MarshalIndent(v, "", "  ")
	if err == nil {
		err = subtitle.Replace(filepath.Join(dir, v.ID+".json"), raw)
	}
	if err != nil {
		os.Remove(wav)
	}
	return v, err
}

// voiceNames are the cloned voices by flow-node value, for display.
func voiceNames(voices []clonedVoice) map[string]string {
	names := map[string]string{}
	for _, v := range voices {
		names[clonePrefix+v.ID] = v.Name
	}
	return names
}
