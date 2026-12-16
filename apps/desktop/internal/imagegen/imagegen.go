// Package imagegen asks an image service for one picture, for cover
// backgrounds. The service, model and key are the user's own; a request may
// be charged by the service.
//
// Each protocol follows its vendor's public API, as FreeFolio and LobeChat
// reach them: the OpenAI Images API (also offered by most compatible
// gateways), an OpenAI Responses model with its image_generation tool, Chat
// Completions with image output (OpenRouter), Gemini image models through
// generateContent, and Imagen through predict.
package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// The protocols. The zero value is the OpenAI Images API.
const (
	OpenAIImages = "openai-images"
	Responses    = "openai-responses"
	ChatImage    = "chat-image"
	Gemini       = "gemini"
	Imagen       = "imagen"
)

// Protocols lists the protocols in the order the settings show them.
var Protocols = []string{OpenAIImages, Responses, ChatImage, Gemini, Imagen}

type Request struct {
	Protocol, Endpoint, Model, Key, Prompt string
	// Width and Height are the shape of the wanted picture. Each protocol
	// asks for the nearest size or aspect ratio it accepts.
	Width, Height int
	Client        *http.Client
}

const maxImage = 32 << 20

// Generate returns the encoded picture (PNG, JPEG or WebP) of one image.
func Generate(ctx context.Context, r Request) ([]byte, error) {
	base, err := endpoint(r.Endpoint)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(r.Model) == "" || strings.TrimSpace(r.Prompt) == "" {
		return nil, errors.New(locales.StudioCoverImageNeeded())
	}
	if r.Protocol == Gemini || r.Protocol == Imagen {
		// One provider may serve chat through Google's OpenAI-compatible
		// address; the native image routes are one level up.
		base = strings.TrimSuffix(base, "/openai")
	}
	client := r.Client
	if client == nil {
		client = &http.Client{}
	}
	s := service{base: base, protocol: r.Protocol, key: r.Key, client: client}
	switch r.Protocol {
	case "", OpenAIImages:
		return s.images(ctx, r)
	case Responses:
		return s.responses(ctx, r)
	case ChatImage:
		return s.chat(ctx, r)
	case Gemini:
		return s.gemini(ctx, r)
	case Imagen:
		return s.imagen(ctx, r)
	}
	return nil, fmt.Errorf("unknown image protocol %q", r.Protocol)
}

type service struct {
	base, protocol, key string
	client              *http.Client
}

// serviceError is the service's refusal of a request.
type serviceError struct {
	status  int
	message string
}

func (e *serviceError) Error() string {
	return fmt.Sprintf("image service: HTTP %d: %s", e.status, e.message)
}

// post sends a JSON body with the protocol's credentials and decodes the
// JSON answer. A POST is never forwarded: its charge there is unknown.
func (s service) post(ctx context.Context, path string, body any) (map[string]any, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	switch {
	case s.protocol == Gemini || s.protocol == Imagen:
		req.Header.Set("x-goog-api-key", s.key)
	case s.key != "":
		req.Header.Set("Authorization", "Bearer "+s.key)
	}
	copied := *s.client
	copied.Timeout = 5 * time.Minute
	copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := copied.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxImage*2))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, &serviceError{status: resp.StatusCode, message: detail(raw)}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New(locales.StudioCoverImageInvalid())
	}
	if e, _ := out["error"].(map[string]any); e != nil {
		if msg, _ := e["message"].(string); msg != "" {
			return nil, &serviceError{status: resp.StatusCode, message: msg}
		}
	}
	return out, nil
}

// images uses /images/generations. The response format is left to the
// service, as gpt-image models reject it; a service that requires one
// names it in its refusal, and the request is sent once more with it.
func (s service) images(ctx context.Context, r Request) ([]byte, error) {
	body := map[string]any{"model": r.Model, "prompt": r.Prompt, "n": 1}
	if size := openAISize(r.Width, r.Height); size != "" {
		body["size"] = size
	}
	out, err := s.post(ctx, "/images/generations", body)
	if format := requiredFormat(err); format != "" && ctx.Err() == nil {
		body["response_format"] = format
		out, err = s.post(ctx, "/images/generations", body)
	}
	if err != nil {
		return nil, err
	}
	for _, item := range list(out["data"]) {
		if b64 := text(item["b64_json"]); b64 != "" {
			return decode(b64)
		}
		if link := text(item["url"]); link != "" {
			return s.download(ctx, link)
		}
	}
	return nil, errors.New(locales.StudioCoverImageInvalid())
}

// requiredFormat reads the one response format a refusal asks for.
func requiredFormat(err error) string {
	var refusal *serviceError
	if !errors.As(err, &refusal) || refusal.status != http.StatusBadRequest && refusal.status != http.StatusUnprocessableEntity {
		return ""
	}
	message := strings.ToLower(refusal.message)
	if !strings.Contains(message, "response_format") {
		return ""
	}
	for _, hint := range []string{"仅支持", "只支持", "仅允许", "only support", "only allow", "must be", "must use"} {
		if _, values, ok := strings.Cut(message, hint); ok {
			link, b64 := strings.Contains(values, "url"), strings.Contains(values, "b64_json")
			if link && !b64 {
				return "url"
			}
			if b64 && !link {
				return "b64_json"
			}
		}
	}
	return ""
}

// responses asks a model to call its built-in image_generation tool.
func (s service) responses(ctx context.Context, r Request) ([]byte, error) {
	tool := map[string]any{"type": "image_generation"}
	if size := openAISize(r.Width, r.Height); size != "" {
		tool["size"] = size
	}
	body := map[string]any{"model": r.Model, "input": r.Prompt, "tools": []any{tool}, "tool_choice": map[string]any{"type": "image_generation"}, "store": false}
	out, err := s.post(ctx, "/responses", body)
	if err != nil {
		return nil, err
	}
	for _, item := range list(out["output"]) {
		if text(item["type"]) == "image_generation_call" && text(item["result"]) != "" {
			return decode(text(item["result"]))
		}
	}
	return nil, errors.New(locales.StudioCoverImageInvalid())
}

// chat uses Chat Completions with image output: modalities image and text,
// pictures in message.images, as OpenRouter documents.
func (s service) chat(ctx context.Context, r Request) ([]byte, error) {
	body := map[string]any{"model": r.Model, "messages": []any{map[string]any{"role": "user", "content": r.Prompt}}, "modalities": []string{"image", "text"}, "stream": false}
	if ratio := aspectRatio(r.Width, r.Height); ratio != "" {
		body["image_config"] = map[string]any{"aspect_ratio": ratio}
	}
	out, err := s.post(ctx, "/chat/completions", body)
	if err != nil {
		return nil, err
	}
	for _, choice := range list(out["choices"]) {
		message, _ := choice["message"].(map[string]any)
		for _, img := range list(message["images"]) {
			holder, _ := img["image_url"].(map[string]any)
			if address := text(holder["url"]); strings.HasPrefix(address, "data:") {
				return decode(address)
			} else if address != "" {
				return s.download(ctx, address)
			}
		}
	}
	return nil, errors.New(locales.StudioCoverImageInvalid())
}

func (s service) model(name string) string {
	return "/models/" + url.PathEscape(strings.TrimPrefix(strings.TrimSpace(name), "models/"))
}

// gemini uses a Gemini image model's native output: responseModalities
// TEXT and IMAGE, the picture as inlineData.
func (s service) gemini(ctx context.Context, r Request) ([]byte, error) {
	config := map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}}
	if ratio := aspectRatio(r.Width, r.Height); ratio != "" {
		config["imageConfig"] = map[string]any{"aspectRatio": ratio}
	}
	body := map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": r.Prompt}}}}, "generationConfig": config}
	out, err := s.post(ctx, s.model(r.Model)+":generateContent", body)
	if err != nil {
		return nil, err
	}
	feedback, _ := out["promptFeedback"].(map[string]any)
	if reason := text(feedback["blockReason"]); reason != "" {
		return nil, &serviceError{status: http.StatusOK, message: reason}
	}
	for _, candidate := range list(out["candidates"]) {
		content, _ := candidate["content"].(map[string]any)
		for _, part := range list(content["parts"]) {
			if thought, _ := part["thought"].(bool); thought {
				continue
			}
			if data, _ := part["inlineData"].(map[string]any); text(data["data"]) != "" {
				return decode(text(data["data"]))
			}
		}
	}
	return nil, errors.New(locales.StudioCoverImageInvalid())
}

// imagen uses the Gemini API's predict method of Imagen models.
func (s service) imagen(ctx context.Context, r Request) ([]byte, error) {
	params := map[string]any{"sampleCount": 1}
	if ratio := aspectRatio(r.Width, r.Height); ratio != "" {
		params["aspectRatio"] = ratio
	}
	out, err := s.post(ctx, s.model(r.Model)+":predict", map[string]any{"instances": []any{map[string]any{"prompt": r.Prompt}}, "parameters": params})
	if err != nil {
		return nil, err
	}
	for _, p := range list(out["predictions"]) {
		if b64 := text(p["bytesBase64Encoded"]); b64 != "" {
			return decode(b64)
		}
	}
	return nil, errors.New(locales.StudioCoverImageInvalid())
}

// download fetches a picture the service gave as an address. Signed result
// addresses need no credentials, so none are sent.
func (s service) download(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "https" && !(u.Scheme == "http" && local(u.Hostname())) {
		return nil, errors.New(locales.StudioCoverImageInvalid())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	copied := *s.client
	copied.Timeout = 3 * time.Minute
	resp, err := copied.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("image download: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxImage))
}

// decode reads base64 picture data, with or without a data: prefix.
func decode(data string) ([]byte, error) {
	if strings.HasPrefix(data, "data:") {
		_, value, ok := strings.Cut(data, ",")
		if !ok {
			return nil, errors.New(locales.StudioCoverImageInvalid())
		}
		data = value
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	if err != nil || len(raw) == 0 {
		return nil, errors.New(locales.StudioCoverImageInvalid())
	}
	return raw, nil
}

// openAISize is the nearest size the OpenAI image models accept.
func openAISize(w, h int) string {
	switch {
	case w <= 0 || h <= 0:
		return ""
	case w > h*5/4:
		return "1536x1024"
	case h > w*5/4:
		return "1024x1536"
	}
	return "1024x1024"
}

// aspectRatio is the nearest ratio that Gemini, Imagen and OpenRouter
// image models all accept.
func aspectRatio(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	best, distance := "", 0.0
	for _, r := range []struct {
		name string
		w, h float64
	}{{"1:1", 1, 1}, {"4:3", 4, 3}, {"3:4", 3, 4}, {"16:9", 16, 9}, {"9:16", 9, 16}} {
		d := math.Abs(float64(w)/float64(h) - r.w/r.h)
		if best == "" || d < distance {
			best, distance = r.name, d
		}
	}
	return best
}

func list(v any) []map[string]any {
	items, _ := v.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func local(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// endpoint accepts HTTPS, or plain HTTP on this computer, without
// credentials, query or fragment in the address.
func endpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New(locales.ErrEndpointInvalid())
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New(locales.ErrEndpointParts())
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && local(u.Hostname())) {
		return "", errors.New(locales.ErrImageEndpointHTTPS())
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func detail(raw []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	text := []rune(strings.TrimSpace(string(raw)))
	if len(text) > 300 {
		text = text[:300]
	}
	return string(text)
}
