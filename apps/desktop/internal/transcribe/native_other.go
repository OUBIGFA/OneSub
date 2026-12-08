//go:build !windows

package transcribe

import (
	"context"
	"errors"
)

type Recognizer struct{}

func Open(string, string, string, string, string, *CUDAFiles) (*Recognizer, error) {
	return nil, errors.New("Cohere runtime requires Windows")
}
func ProbeCUDA(string, CUDAFiles) error { return errors.New("CUDA runtime requires Windows") }
func (*Recognizer) Close()              {}
func (*Recognizer) Transcribe([]float32) (Result, error) {
	return Result{}, errors.New("Cohere runtime requires Windows")
}

func TrustedCUDAFile(context.Context, string) bool { return false }
