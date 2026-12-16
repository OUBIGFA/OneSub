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
	"testing"
)

func TestGenerateReadsInlineAndLinkedPictures(t *testing.T) {
	var picture bytes.Buffer
	png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/generations":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if r.Header.Get("Authorization") != "Bearer k" || body["model"] != "m" || body["size"] != "1024x1024" {
				http.Error(w, `{"error":{"message":"bad request"}}`, http.StatusBadRequest)
				return
			}
			if body["prompt"] == "link" {
				json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"url": srv.URL + "/picture.png"}}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(picture.Bytes())}}})
		case "/picture.png":
			w.Write(picture.Bytes())
		}
	}))
	defer srv.Close()
	for _, prompt := range []string{"inline", "link"} {
		got, err := Generate(context.Background(), Request{Endpoint: srv.URL + "/v1", Model: "m", Key: "k", Prompt: prompt, Size: "1024x1024", Client: srv.Client()})
		if err != nil || !bytes.Equal(got, picture.Bytes()) {
			t.Fatal(prompt, err)
		}
	}
	if _, err := Generate(context.Background(), Request{Endpoint: srv.URL + "/v1", Model: "m", Key: "wrong", Prompt: "x", Size: "1024x1024", Client: srv.Client()}); err == nil || !bytes.Contains([]byte(err.Error()), []byte("bad request")) {
		t.Fatal("the service error was not reported", err)
	}
	if _, err := Generate(context.Background(), Request{Endpoint: "http://example.com/v1", Model: "m", Prompt: "x"}); err == nil {
		t.Fatal("plain HTTP to another computer was accepted")
	}
}
