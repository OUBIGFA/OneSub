//go:build !windows

package transcribe

import "errors"

type Recognizer struct{}

func Open(string, string, string, string, string) (*Recognizer, error) {
	return nil, errors.New("Cohere runtime requires Windows")
}
func (*Recognizer) Close() {}
func (*Recognizer) Transcribe([]float32) (Result, error) {
	return Result{}, errors.New("Cohere runtime requires Windows")
}
