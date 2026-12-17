package translator

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// A valid answer followed by a broken body is still an interrupted request.
type brokenBody struct{ io.Reader }

func (r brokenBody) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func TestResponseRejectsOversizedSingleLineAndInterruptedJSON(t *testing.T) {
	s := &service{api: APIChatCompletions}
	for _, body := range []string{
		`{"choices":[{"message":{"content":"` + strings.Repeat("x", maxAnswer+1) + `"},"finish_reason":"stop"}]}`,
		"data: " + strings.Repeat(" ", maxEvent) + "\n",
	} {
		if _, err := s.read(strings.NewReader(body), func() {}, nil); err == nil {
			t.Fatal("oversized response accepted")
		}
	}
	body := "{\n\"choices\":[{\"message\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}"
	if _, err := s.read(brokenBody{strings.NewReader(body)}, func() {}, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("body read failure was lost: %v", err)
	}
	got, err := s.read(strings.NewReader(body), func() {}, nil)
	if err != nil || got.text != "done" {
		t.Fatalf("complete answer changed: %+v, %v", got, err)
	}
}

// Streamed events wrap every token in an envelope that is many times its
// size, and reasoning models stream long thoughts first. Only the answer
// itself is bounded, not the bytes on the wire.
func TestStreamLargerOnTheWireThanTheAnswerIsAccepted(t *testing.T) {
	envelope := `,"id":"chatcmpl-` + strings.Repeat("0", 40) + `","object":"chat.completion.chunk","created":1700000000,"model":"model","system_fingerprint":"fp_0123456789","logprobs":null`
	var body strings.Builder
	for body.Len() <= maxAnswer+maxAnswer/2 {
		body.WriteString(`data: {"choices":[{"index":0,"delta":{"reasoning_content":"think "}}]` + envelope + "}\n\n")
		body.WriteString(`data: {"choices":[{"index":0,"delta":{"content":"a"}}]` + envelope + "}\n\n")
	}
	body.WriteString(`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n")
	s := &service{api: APIChatCompletions}
	var thinking string
	got, err := s.read(strings.NewReader(body.String()), func() {}, func(_, th string) { thinking = th })
	if err != nil || got.text == "" || got.finish != "stop" {
		t.Fatalf("large stream rejected: %v", err)
	}
	if !strings.HasSuffix(thinking, "think") {
		t.Fatalf("thinking tail lost: %q", thinking)
	}
}
