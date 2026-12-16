package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func picture(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGenerateReadsInlineAndLinkedPictures(t *testing.T) {
	pic := picture(t)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/generations":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if r.Header.Get("Authorization") != "Bearer k" || body["model"] != "m" || body["size"] != "1536x1024" {
				http.Error(w, `{"error":{"message":"bad request"}}`, http.StatusBadRequest)
				return
			}
			if body["prompt"] == "link" {
				json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"url": srv.URL + "/picture.png"}}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(pic)}}})
		case "/picture.png":
			w.Write(pic)
		}
	}))
	defer srv.Close()
	for _, prompt := range []string{"inline", "link"} {
		got, err := Generate(context.Background(), Request{Endpoint: srv.URL + "/v1", Model: "m", Key: "k", Prompt: prompt, Width: 1280, Height: 720, Client: srv.Client()})
		if err != nil || !bytes.Equal(got, pic) {
			t.Fatal(prompt, err)
		}
	}
	if _, err := Generate(context.Background(), Request{Endpoint: srv.URL + "/v1", Model: "m", Key: "wrong", Prompt: "x", Width: 1280, Height: 720, Client: srv.Client()}); err == nil || !strings.Contains(err.Error(), "bad request") {
		t.Fatal("the service error was not reported", err)
	}
	if _, err := Generate(context.Background(), Request{Endpoint: "http://example.com/v1", Model: "m", Prompt: "x"}); err == nil {
		t.Fatal("plain HTTP to another computer was accepted")
	}
}

// A service that requires a response format names it in its refusal; the
// request is sent once more with that format, and only then.
func TestOpenAIImagesRetriesWithTheRequiredFormat(t *testing.T) {
	pic := picture(t)
	var formats []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		formats = append(formats, body["response_format"])
		if body["response_format"] != "b64_json" {
			http.Error(w, `{"error":{"message":"response_format only supports b64_json"}}`, http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(pic)}}})
	}))
	defer srv.Close()
	got, err := Generate(context.Background(), Request{Protocol: OpenAIImages, Endpoint: srv.URL, Model: "m", Prompt: "x", Client: srv.Client()})
	if err != nil || !bytes.Equal(got, pic) || len(formats) != 2 || formats[0] != nil {
		t.Fatal(err, formats)
	}
}

// Each protocol sends its own route, credentials and shape, and reads the
// picture where its API puts it.
func TestEveryProtocolReadsItsPicture(t *testing.T) {
	pic := picture(t)
	b64 := base64.StdEncoding.EncodeToString(pic)
	cases := []struct {
		protocol, path, auth string
		check                func(map[string]any) bool
		answer               any
	}{
		{Responses, "/v1/responses", "Bearer k", func(b map[string]any) bool {
			tool := b["tools"].([]any)[0].(map[string]any)
			return tool["type"] == "image_generation" && tool["size"] == "1024x1536" && b["store"] == false
		}, map[string]any{"output": []any{map[string]any{"type": "image_generation_call", "result": b64}}}},
		{ChatImage, "/v1/chat/completions", "Bearer k", func(b map[string]any) bool {
			return b["modalities"].([]any)[0] == "image" && b["image_config"].(map[string]any)["aspect_ratio"] == "9:16"
		}, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"images": []any{map[string]any{"image_url": map[string]any{"url": "data:image/png;base64," + b64}}}}}}}},
		{Gemini, "/v1/models/gemini-image:generateContent", "k", func(b map[string]any) bool {
			config := b["generationConfig"].(map[string]any)
			return config["imageConfig"].(map[string]any)["aspectRatio"] == "9:16"
		}, map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": "here"}, map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": b64}}}}}}}},
		{Imagen, "/v1/models/imagen:predict", "k", func(b map[string]any) bool {
			return b["parameters"].(map[string]any)["aspectRatio"] == "9:16"
		}, map[string]any{"predictions": []any{map[string]any{"bytesBase64Encoded": b64, "mimeType": "image/png"}}}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			auth := r.Header.Get("Authorization")
			if tc.protocol == Gemini || tc.protocol == Imagen {
				auth = r.Header.Get("x-goog-api-key")
			}
			if r.URL.Path != tc.path || auth != tc.auth || !tc.check(body) {
				http.Error(w, `{"error":{"message":"unexpected request"}}`, http.StatusBadRequest)
				return
			}
			json.NewEncoder(w).Encode(tc.answer)
		}))
		model := map[string]string{Gemini: "gemini-image", Imagen: "models/imagen"}[tc.protocol]
		if model == "" {
			model = "m"
		}
		got, err := Generate(context.Background(), Request{Protocol: tc.protocol, Endpoint: srv.URL + "/v1", Model: model, Key: "k", Prompt: "cover", Width: 1080, Height: 1920, Client: srv.Client()})
		srv.Close()
		if err != nil || !bytes.Equal(got, pic) {
			t.Fatal(tc.protocol, err)
		}
	}
}
