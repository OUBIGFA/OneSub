package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
)

// The graph is ComfyUI's API format, not a serialization of its web canvas.
// Only installed local templates can introduce additional node classes.
type comfyGraph map[string]struct {
	Class  string         `json:"class_type"`
	Inputs map[string]any `json:"inputs"`
}

type comfySpeech struct {
	base     string
	dataRoot string
	stop     func()
	nodes    map[string]struct {
		API bool `json:"api_node"`
	}
}

// A private engine is opt-in via a machine-local config, never project JSON.
// Keep its model directory across runs but not its queue or intermediate files.
type comfyInstallation struct {
	Python    string `json:"python"`
	Main      string `json:"main"`
	Dir       string `json:"directory,omitempty"`
	URL       string `json:"url,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Models    string `json:"models,omitempty"`
	Nodes     string `json:"nodes,omitempty"`
	Templates string `json:"templates,omitempty"`
}

func (c *comfySpeech) launch(ctx context.Context, root string, install comfyInstallation) error {
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := fmt.Sprint(socket.Addr().(*net.TCPAddr).Port)
	c.base = "http://127.0.0.1:" + port
	if err = socket.Close(); err != nil {
		return err
	}
	work, err := os.MkdirTemp(root, "job-")
	if err != nil {
		return err
	}
	run, cancel := context.WithCancel(ctx)
	cmd := jobs.CommandContext(run, install.Python, "-u", install.Main,
		"--base-directory", root, "--output-directory", work, "--temp-directory", filepath.Join(work, "tmp"),
		"--disable-auto-launch", "--disable-api-nodes", "--database-url", "sqlite:///:memory:", "--listen", "127.0.0.1", "--port", port)
	if install.Models != "" || install.Nodes != "" {
		extra := map[string]string{}
		if install.Models != "" {
			extra["tts"] = filepath.Join(root, "models", "TTS") + "\n" + filepath.Join(install.Models, "TTS")
		}
		if install.Nodes != "" {
			extra["custom_nodes"] = install.Nodes
		}
		paths := filepath.Join(work, "paths.yaml")
		raw, _ := json.Marshal(map[string]any{"onesub": extra})
		if err := os.WriteFile(paths, raw, 0600); err != nil {
			cancel()
			os.RemoveAll(work)
			return err
		}
		cmd.Args = append(cmd.Args, "--extra-model-paths-config", paths)
	}
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "PYTHONPATH="+filepath.Join(root, "extra"), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "PYTHONUTF8=1", "PYTHONNOUSERSITE=1", "PYTHONDONTWRITEBYTECODE=1")
	done := make(chan struct{})
	var stopped error
	go func() {
		defer close(done)
		stopped = jobs.Run(run, cmd, nil)
	}()
	c.stop = func() { cancel(); <-done; os.RemoveAll(work) }
	ready, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ready.Done():
			return fmt.Errorf("starting ComfyUI: %w", ready.Err())
		case <-done:
			return fmt.Errorf("ComfyUI stopped during startup: %v", stopped)
		case <-ticker.C:
			var stats json.RawMessage
			if c.request(ready, "/system_stats", nil, &stats) == nil {
				return nil
			}
		}
	}
}

var comfyHTTP = &http.Client{
	Timeout:       45 * time.Second,
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c *comfySpeech) request(ctx context.Context, path string, payload, output any) error {
	var body io.Reader
	method := http.MethodGet
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		method, body = http.MethodPost, bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := comfyHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("ComfyUI %s: %w", path, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("ComfyUI %s: %s", res.Status, msg)
	}
	if audio, ok := output.(*[]byte); ok {
		const limit = 128 << 20
		*audio, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil {
			return err
		}
		if len(*audio) == 0 || len(*audio) > limit {
			return errors.New("invalid ComfyUI audio size")
		}
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(output)
}

// upload puts a reference recording in the server's input folder, where a
// LoadAudio node reads it by the returned name.
func (c *comfySpeech) upload(ctx context.Context, path string) (string, error) {
	audio, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("image", "onesub-"+filepath.Base(path))
	if err == nil {
		_, err = part.Write(audio)
	}
	if err == nil {
		err = form.WriteField("type", "input")
	}
	if err == nil {
		err = form.WriteField("overwrite", "true")
	}
	if err == nil {
		err = form.Close()
	}
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/upload/image", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := comfyHTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("ComfyUI /upload/image: %w", err)
	}
	defer res.Body.Close()
	var uploaded struct{ Name, Subfolder string }
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return "", fmt.Errorf("ComfyUI %s: %s", res.Status, msg)
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&uploaded); err != nil || uploaded.Name == "" {
		return "", errors.New("invalid ComfyUI upload response")
	}
	if uploaded.Subfolder != "" {
		return uploaded.Subfolder + "/" + uploaded.Name, nil
	}
	return uploaded.Name, nil
}

func (c *comfySpeech) probe(ctx context.Context) error {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("ONESUB_COMFY_URL")), "/")
	if base == "" && filepath.IsAbs(c.dataRoot) {
		install, err := readComfy(c.dataRoot)
		if err != nil {
			return err
		}
		return c.connect(ctx, install)
	}
	return c.connect(ctx, comfyInstallation{Mode: "server", URL: base})
}

func (c *comfySpeech) connect(ctx context.Context, install comfyInstallation) error {
	if err := install.validate(); err != nil {
		return err
	}
	if install.Mode == "server" {
		c.base = install.URL
	} else {
		root := filepath.Join(c.dataRoot, "models", "comfyui")
		if err := os.MkdirAll(root, 0700); err != nil {
			return err
		}
		if err := c.launch(ctx, root, install); err != nil {
			return err
		}
	}
	return c.request(ctx, "/object_info", nil, &c.nodes)
}

// The basic node forces greedy decoding, which can loop on short utterances.
// Use the checkpoint's sampling defaults and cap generation in 256-frame blocks.
func qwenFrames(text string) int {
	return min(4096, 256*((utf8.RuneCountInString(text)+31)/32))
}

func speechGraph(n flowNode, item speechRequest, template []byte) (comfyGraph, error) {
	if !strings.HasPrefix(n.Model, "comfy:") {
		if utf8.RuneCountInString(item.Text) > 1000 {
			return nil, errors.New("split Qwen3-TTS text into lines of at most 1000 characters")
		}
		size := "1.7B"
		if n.Model == qwenSmall {
			size = "0.6B"
		}
		voice := item.Voice
		if voice == "" {
			voice = "Vivian"
		}
		return comfyGraph{
			"speech": {Class: "AILab_Qwen3TTSCustomVoice_Advanced", Inputs: map[string]any{
				"text": item.Text, "speaker": voice, "language": qwenLanguages[n.Language], "instruct": n.Style, "model_size": size, "seed": 42, "unload_models": true,
				"device": "auto", "precision": "bf16", "do_sample": true, "top_p": 1.0, "repetition_penalty": 1.05, "max_new_tokens": qwenFrames(item.Text),
			}},
			"save": {Class: "SaveAudio", Inputs: map[string]any{"audio": []any{"speech", 0}, "filename_prefix": "OneSub/speech"}},
		}, nil
	}
	var g comfyGraph
	dec := json.NewDecoder(bytes.NewReader(template))
	dec.UseNumber()
	if err := dec.Decode(&g); err != nil {
		return nil, fmt.Errorf("ComfyUI API workflow: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid trailing ComfyUI workflow data")
	}
	if len(g) == 0 || len(g) > 512 {
		return nil, errors.New("expected a ComfyUI API workflow with 1 to 512 nodes")
	}
	// Replace complete string inputs only. A line of dialogue must not
	// alter links, node types or other input values in the template.
	seen := map[string]bool{}
	values := map[string]string{"{{text}}": item.Text, "{{voice}}": item.Voice, "{{style}}": n.Style, "{{language}}": n.Language, "{{reference_audio}}": item.ReferenceName, "{{reference_text}}": item.ReferenceText}
	for _, node := range g {
		for k, v := range node.Inputs {
			if key, ok := v.(string); ok {
				if value, ok := values[key]; ok {
					node.Inputs[k] = value
					seen[key] = true
				}
			}
		}
	}
	for key, value := range values {
		// The words of a reference recording only help a template that reads them.
		if value != "" && !seen[key] && key != "{{reference_text}}" {
			return nil, fmt.Errorf("ComfyUI workflow needs an input equal to %s", key)
		}
	}
	return g, nil
}

func (c *comfySpeech) synthesize(ctx context.Context, n flowNode, item speechRequest, template []byte) ([]byte, error) {
	if c.nodes == nil {
		if err := c.probe(ctx); err != nil {
			return nil, err
		}
	}
	if item.Reference != "" {
		name, err := c.upload(ctx, item.Reference)
		if err != nil {
			return nil, err
		}
		item.ReferenceName = name
	}
	g, err := speechGraph(n, item, template)
	if err != nil {
		return nil, err
	}
	if c.stop != nil && (n.Model == qwenLarge || n.Model == qwenSmall) {
		// Private workers exit at the end of this batch. Keep the weights
		// resident between lines, never in a shared external process.
		g["speech"].Inputs["unload_models"] = false
	}
	for _, node := range g {
		info, ok := c.nodes[node.Class]
		if !ok || info.API {
			return nil, fmt.Errorf("ComfyUI: local node unavailable: %s", node.Class)
		}
	}
	var queued struct {
		ID string `json:"prompt_id"`
	}
	if err := c.request(ctx, "/prompt", map[string]any{"prompt": g, "client_id": "onesub"}, &queued); err != nil {
		return nil, err
	}
	if queued.ID == "" || len(queued.ID) > 128 || strings.ContainsAny(queued.ID, "/\\?#.") {
		return nil, errors.New("invalid ComfyUI prompt ID")
	}
	// The service may be shared with other clients. Never interrupt the
	// global queue or read the most recent job in place of this prompt.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
		var history map[string]struct {
			Status struct {
				State     string              `json:"status_str"`
				Completed bool                `json:"completed"`
				Messages  [][]json.RawMessage `json:"messages"`
			}
			Outputs map[string]struct {
				Audio []struct{ Filename, Subfolder, Type string }
			}
		}
		if err := c.request(ctx, "/history/"+queued.ID, nil, &history); err != nil {
			return nil, err
		}
		job, ok := history[queued.ID]
		if !ok {
			continue
		}
		if job.Status.State == "error" {
			for _, msg := range job.Status.Messages {
				if len(msg) < 2 {
					continue
				}
				var detail struct {
					Message string `json:"exception_message"`
				}
				if json.Unmarshal(msg[1], &detail) == nil && detail.Message != "" {
					return nil, fmt.Errorf("ComfyUI: %.1024s", detail.Message)
				}
			}
			return nil, fmt.Errorf("ComfyUI prompt %s failed", queued.ID)
		}
		if !job.Status.Completed {
			continue
		}
		var path string
		for _, o := range job.Outputs {
			for _, file := range o.Audio {
				if file.Type != "output" || file.Filename == "" {
					continue
				}
				if path != "" {
					return nil, errors.New("ComfyUI speech needs exactly one audio output")
				}
				q := url.Values{"filename": {file.Filename}, "subfolder": {file.Subfolder}, "type": {"output"}}
				path = "/view?" + q.Encode()
			}
		}
		if path == "" {
			return nil, errors.New("ComfyUI speech needs a SaveAudio output")
		}
		var data []byte
		err := c.request(ctx, path, nil, &data)
		return data, err
	}
}
