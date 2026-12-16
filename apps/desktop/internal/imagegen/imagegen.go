// Package imagegen asks an OpenAI-compatible image service for one picture,
// for cover backgrounds. The service, model and key are the user's own; a
// request may be charged by the service.
package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

type Request struct {
	Endpoint, Model, Key, Prompt string
	// Size is "WIDTHxHEIGHT"; "" lets the service choose.
	Size   string
	Client *http.Client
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
	client := r.Client
	if client == nil {
		client = &http.Client{}
	}
	copied := *client
	copied.Timeout = 3 * time.Minute
	// A POST is never forwarded: its charge there is unknown.
	copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	body := map[string]any{"model": r.Model, "prompt": r.Prompt, "n": 1, "response_format": "b64_json"}
	if r.Size != "" {
		body["size"] = r.Size
	}
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/images/generations", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.Key != "" {
		req.Header.Set("Authorization", "Bearer "+r.Key)
	}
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
		return nil, fmt.Errorf("image service: HTTP %d: %s", resp.StatusCode, detail(raw))
	}
	var answer struct {
		Data []struct {
			B64 string `json:"b64_json"`
			URL string `json:"url"`
		} `json:"data"`
	}
	if err = json.Unmarshal(raw, &answer); err != nil || len(answer.Data) == 0 {
		return nil, errors.New(locales.StudioCoverImageInvalid())
	}
	if b := answer.Data[0].B64; b != "" {
		return base64.StdEncoding.DecodeString(b)
	}
	if answer.Data[0].URL == "" {
		return nil, errors.New(locales.StudioCoverImageInvalid())
	}
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, answer.Data[0].URL, nil)
	if err != nil {
		return nil, err
	}
	picture, err := client.Do(get)
	if err != nil {
		return nil, err
	}
	defer picture.Body.Close()
	if picture.StatusCode/100 != 2 {
		return nil, fmt.Errorf("image download: HTTP %d", picture.StatusCode)
	}
	return io.ReadAll(io.LimitReader(picture.Body, maxImage))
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
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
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
	text := strings.TrimSpace(string(raw))
	if len(text) > 300 {
		text = text[:300]
	}
	return text
}
