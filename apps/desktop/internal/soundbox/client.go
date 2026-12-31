package soundbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Client struct{ port int }

func Local() Client          { return Client{Port()} }
func (c Client) URL() string { return fmt.Sprintf("http://127.0.0.1:%d", c.port) }

type localTransport struct{}

func (localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != "127.0.0.1" {
		return nil, errors.New("Soundbox requires a loopback address")
	}
	token := os.Getenv("MIRLI_API_TOKEN")
	if token == "" {
		token = os.Getenv("SOUNDBOX_API_TOKEN")
	}
	if token != "" {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultTransport.RoundTrip(r)
}

var HTTP = &http.Client{Transport: localTransport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type Health struct {
	Status, Version, Device string
	Queue                   int `json:"queue_length"`
}
type Model struct {
	RequiresReference                                              bool `json:"requires_voice_reference"`
	ID, Name, Category, Task, Status, Provider, Description, Error string
	Enabled, Verified, Metered                                     bool
	License                                                        struct{ Name, Commercial, URL, Note string }
	Supports                                                       map[string]bool
	MaxDuration                                                    float64  `json:"max_duration_s"`
	MaxCFG                                                         *float64 `json:"max_cfg"`
	Voices                                                         []string `json:"voice_ids"`
	Defaults                                                       struct {
		Steps    int
		CFG      float64
		Duration float64 `json:"duration_s"`
	}
	ActiveJob string `json:"active_job_id"`
}
type LoopPoints struct {
	Start float64 `json:"start_s"`
	End   float64 `json:"end_s"`
}
type Sound struct {
	ID, Name, Model, Prompt, Lyrics string
	Negative                        string `json:"negative_prompt"`
	Favorite                        bool
	Tags                            []string
	Duration                        float64 `json:"duration_s"`
	Seed, Steps                     *int
	CFG                             *float64
	QA                              *struct {
		Verdict string
		Reasons []string
		LUFS    *float64
		Peak    *float64 `json:"true_peak_db"`
	}
	Loop   *LoopPoints `json:"loop_points"`
	Parent string      `json:"parent_id"`
}
type Page struct {
	Items []Sound
	Total int
}
type Sample struct {
	ID   string
	Text string `json:"reference_text"`
}
type Entry struct {
	Notes   string
	Samples []Sample
	Path    string
	StoryID string `json:"story_id"`
	VoiceID string `json:"voice_id"`
	Error   string

	ID, Name, Title, Kind, Builder, Status string
	Model                                  string `json:"model_id"`
}
type Device struct {
	ID       string             `json:"id,omitempty"`
	Kind     string             `json:"kind"`
	Bypassed bool               `json:"bypassed"`
	Params   map[string]float64 `json:"params"`
}
type Track struct {
	Name          string
	Devices       []Device
	Index         int     `json:"track_index"`
	Gain          float64 `json:"gain_db"`
	Muted, Soloed bool
}
type MidiNote struct {
	Pitch    int     `json:"note"`
	Start    float64 `json:"start_s"`
	Duration float64 `json:"duration_s"`
	Velocity float64 `json:"velocity"`
}
type MidiCover struct {
	Prompt   string  `json:"prompt"`
	Strength float64 `json:"strength"`
}
type Midi struct {
	Notes      []MidiNote `json:"notes"`
	BPM        float64    `json:"bpm,omitempty"`
	Instrument string     `json:"instrument"`
	Cover      *MidiCover `json:"cover,omitempty"`
	Role       string     `json:"role"`
	TakeID     string     `json:"take_id"`
}

type Segment struct {
	Midi                    *Midi
	Trim                    float64 `json:"trim_start_s"`
	FadeIn                  float64 `json:"fade_in_s"`
	FadeOut                 float64 `json:"fade_out_s"`
	Gain                    float64 `json:"gain_db"`
	Muted                   bool
	Voice                   string `json:"voice_id"`
	Speaker, Kind, Language string

	ID, Text string
	Track    int     `json:"track_index"`
	Start    float64 `json:"start_s"`
	Duration float64 `json:"duration_s"`
	Sound    struct{ ID, Name string }
}
type Studio struct {
	ID       string
	Tracks   []Track
	Segments []Segment
}

func (c Client) Studio(ctx context.Context, id string) (Studio, error) {
	s := Studio{ID: id}
	path := "stories/" + url.PathEscape(id)
	if err := c.Do(ctx, "GET", path+"/tracks", nil, &s.Tracks); err != nil {
		return Studio{}, err
	}
	if err := c.Do(ctx, "GET", path+"/segments", nil, &s.Segments); err != nil {
		return Studio{}, err
	}
	return s, nil
}

type Job struct {
	ID, Kind, Status, Phase, Message, Error string
	Progress                                float64
	Result                                  struct {
		Sounds  []string
		SoundID string   `json:"sound_id"`
		Sources []string `json:"sources"`
		Text    string
	}
}
type Body = map[string]any

func (c Client) request(ctx context.Context, method, path string, in any) (*http.Response, error) {
	var body io.Reader
	typ := "application/json"
	if r, ok := in.(io.Reader); ok {
		body = r
		typ = "audio/wav"
		if strings.Contains(path, "audiobooks/import/parse") {
			typ = "application/octet-stream"
		}
	} else if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL()+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Soundbox", "OneSub")
	if method != "GET" {
		req.Header.Set("Content-Type", typ)
	}
	res, err := HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 != 2 {
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		var detail struct{ Detail string }
		if json.Unmarshal(b, &detail) != nil || detail.Detail == "" {
			detail.Detail = string(b)
		}
		return nil, fmt.Errorf("Soundbox %s: %s", res.Status, detail.Detail)
	}
	return res, nil
}

func (c Client) Do(ctx context.Context, method, path string, in, out any) error {
	res, err := c.request(ctx, method, "/api/"+path, in)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil || res.StatusCode == 204 {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}
func (c Client) Health(ctx context.Context) (Health, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var h Health
	err := c.Do(ctx, "GET", "health", nil, &h)
	if err == nil && (h.Status != "ok" || h.Version == "") {
		err = errors.New("Invalid Soundbox health response")
	}
	return h, err
}

func (c Client) Models(ctx context.Context) ([]Model, error) {
	var models []Model
	if err := c.Do(ctx, "GET", "models", nil, &models); err != nil {
		return nil, err
	}
	// Only enabled models have live status, task and parameter metadata.
	// The catalog also contains disabled models and their verification flags.
	var catalog []Model
	if err := c.Do(ctx, "GET", "models/audiocpp/catalog", nil, &catalog); err != nil {
		return nil, err
	}
	active := make(map[string]int, len(models))
	for i := range models {
		active[models[i].ID] = i
		models[i].Enabled = true
	}
	for _, m := range catalog {
		if i, ok := active[m.ID]; ok {
			models[i].Verified = m.Verified
		} else {
			models = append(models, m)
		}
	}
	return models, nil
}

func (c Client) Enable(ctx context.Context, id string) error {
	var settings struct {
		Enabled []string `json:"enabled_audiocpp_models"`
	}
	if err := c.Do(ctx, "GET", "settings", nil, &settings); err != nil {
		return err
	}
	for _, s := range settings.Enabled {
		if s == id {
			return nil
		}
	}
	return c.Do(ctx, "PATCH", "settings", Body{"enabled_audiocpp_models": append(settings.Enabled, id)}, nil)
}

func (c Client) Run(ctx context.Context, path string, body any, progress func(Job)) (Job, error) {
	var r struct {
		ID string `json:"job_id"`
	}
	if err := c.Do(ctx, "POST", path, body, &r); err != nil {
		return Job{}, err
	}
	return c.Wait(ctx, r.ID, progress)
}
func (c Client) Wait(ctx context.Context, id string, progress func(Job)) (j Job, err error) {
	if id == "" {
		return j, errors.New("Missing Soundbox job ID")
	}
	path := "jobs/" + url.PathEscape(id)
	defer func() {
		if ctx.Err() != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			err = errors.Join(ctx.Err(), c.Do(cleanup, "POST", path+"/cancel", nil, nil))
		}
	}()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		j = Job{}
		if err = c.Do(ctx, "GET", path, nil, &j); err != nil {
			return j, err
		}
		if progress != nil {
			progress(j)
		}
		switch j.Status {
		case "done":
			return j, nil
		case "error":
			return j, fmt.Errorf("Soundbox %s: %s", id, j.Error)
		case "cancelled":
			return j, context.Canceled
		case "queued", "running":
		default:
			return j, fmt.Errorf("Soundbox %s: %q", id, j.Status)
		}
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-tick.C:
		}
	}
}

func (c Client) Upload(ctx context.Context, path, name string) (Sound, error) {
	return c.upload(ctx, path, name, "")
}

// UploadRendered keeps relative track levels and explicit mastering targets.
func (c Client) UploadRendered(ctx context.Context, path, name string) (Sound, error) {
	return c.upload(ctx, path, name, "&normalize=false")
}

func (c Client) upload(ctx context.Context, path, name, options string) (Sound, error) {
	var s Sound
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	err = c.Do(ctx, "POST", "sounds/upload?source=import&name="+url.QueryEscape(name)+options, f, &s)
	return s, err
}

// Export publishes a complete WAV without replacing an existing file.
// Use an independent copy: later edits or trash in Soundbox must not break a cut.
func (c Client) Export(ctx context.Context, id, path string) error {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".wav") || id == "" {
		return errors.New("Expected a sound ID and absolute WAV path")
	}
	return c.download(ctx, "/files/"+url.PathEscape(id)+".wav", path, true)
}

func (c Client) SaveDocument(ctx context.Context, endpoint, path string) error {
	return c.download(ctx, "/api/"+endpoint, path, false)
}

func (c Client) download(ctx context.Context, endpoint, path string, wav bool) error {
	res, err := c.request(ctx, "GET", endpoint, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var source io.Reader = res.Body
	if wav {
		var header [12]byte
		if _, err = io.ReadFull(res.Body, header[:]); err != nil {
			return err
		}
		if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
			return errors.New("Invalid Soundbox WAV")
		}
		source = io.MultiReader(bytes.NewReader(header[:]), res.Body)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".onesub-audio-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, source)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

type Instrument struct {
	ID, Label, Family string
	Installed         bool
}

func (c Client) InstrumentSample(ctx context.Context, id, path string) ([]byte, error) {
	if !filepath.IsLocal(path) {
		return nil, errors.New("Invalid sample path")
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	res, err := c.request(ctx, "GET", "/api/instruments/"+url.PathEscape(id)+"/files/"+strings.Join(parts, "/"), nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(res.Body)
}
