package onebot

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRoundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (f fakeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f.fn(req)
}

func TestRateLimitRetryTransportRetries429AndHonorsCancel(t *testing.T) {
	var calls atomic.Int32
	var slept []time.Duration
	rt := &rateLimitRetryTransport{
		maxRetries: 2,
		sleep: func(ctx context.Context, d time.Duration) error {
			slept = append(slept, d)
			return ctx.Err()
		},
		base: fakeRoundTripper{fn: func(req *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(req.Body)
			if string(body) != `{"hi":1}` {
				t.Fatalf("request body lost on retry: %q", string(body))
			}
			n := calls.Add(1)
			if n == 1 {
				h := http.Header{}
				h.Set("Retry-After", "2")
				return &http.Response{StatusCode: http.StatusTooManyRequests, Header: h, Body: io.NopCloser(bytes.NewBufferString("slow down"))}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString("ok"))}, nil
		}},
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.com/v1/chat", bytes.NewBufferString(`{"hi":1}`))
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || calls.Load() != 2 || len(slept) != 1 || slept[0] != 2*time.Second {
		t.Fatalf("unexpected retry outcome: status=%d calls=%d slept=%v", resp.StatusCode, calls.Load(), slept)
	}

	// Context cancellation stops retry sleep immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req2, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://example.com/v1/chat", bytes.NewBufferString(`{"hi":1}`))
	rt.base = fakeRoundTripper{fn: func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}, Body: io.NopCloser(bytes.NewBufferString("rate limited"))}, nil
	}}
	if _, err := rt.RoundTrip(req2); err == nil {
		t.Fatal("expected canceled context error on 429 retry")
	}
}

func TestModelValidationRejectsEmptyModelOrBadEndpoint(t *testing.T) {
	if _, err := Model(Config{Endpoint: "https://api.example.com/v1", Model: ""}); err == nil {
		t.Fatal("expected error for empty model")
	}
	if _, err := Model(Config{Endpoint: "ftp://invalid.example.com", Model: "gpt-4o"}); err == nil {
		t.Fatal("expected error for invalid endpoint scheme")
	}
}
