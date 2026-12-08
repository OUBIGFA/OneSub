package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/transcribe"
)

type cohereRequest struct {
	CUDA     *transcribe.CUDAFiles `json:"cuda,omitempty"`
	Model    string                `json:"model"`
	Backend  string                `json:"backend"`
	Language string                `json:"language"`
	Mode     string                `json:"mode"`
	Audio    string                `json:"audio"`
	Regions  []speechRegion        `json:"regions"`
}

// runCohere owns the DLL/model in a windowless child. One model load serves all
// regions; the parent kills the job on cancellation and never accepts partial output.
func runCohere(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: cohere RUNTIME")
	}
	var request cohereRequest
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 16*1024*1024)).Decode(&request); err != nil {
		return err
	}
	pcm, err := openPCM(request.Audio)
	if err != nil {
		return err
	}
	defer pcm.Close()
	r, err := transcribe.Open(args[0], request.Model, request.Backend, request.Language, request.Mode, request.CUDA)
	if err != nil {
		return err
	}
	defer r.Close()
	out := json.NewEncoder(os.Stdout)
	for i, region := range request.Regions {
		start, end, err := coherePCMRange(region, pcm.length)
		if err != nil {
			return err
		}
		data := make([]byte, end-start)
		if _, err := pcm.file.ReadAt(data, pcm.data+start); err != nil {
			return err
		}
		samples := make([]float32, len(data)/2)
		for n := range samples {
			samples[n] = float32(int16(binary.LittleEndian.Uint16(data[n*2:]))) / 32768
		}
		result, err := r.Transcribe(samples)
		if err != nil {
			return err
		}
		result.Index = i
		if err = out.Encode(result); err != nil {
			return err
		}
	}
	return nil
}

func runCohereProbe() error {
	var request cohereProbeRequest
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 64*1024)).Decode(&request); err != nil {
		return err
	}
	return transcribe.ProbeCUDA(request.Directory, request.Files)
}

func coherePCMRange(region speechRegion, length int64) (int64, int64, error) {
	// Detection rounds the last sample to a millisecond. Accept only that
	// sub-millisecond tail, retaining all available samples without padding.
	if region.StartMs < 0 || region.EndMs <= region.StartMs || region.EndMs-region.StartMs > 180000 || region.StartMs > length/pcmBytesPerMs || region.EndMs > (length+pcmBytesPerMs-1)/pcmBytesPerMs {
		return 0, 0, fmt.Errorf("invalid Cohere audio region")
	}
	start, end := region.StartMs*pcmBytesPerMs, min(region.EndMs*pcmBytesPerMs, length)
	if end <= start {
		return 0, 0, fmt.Errorf("invalid Cohere audio region")
	}
	return start, end, nil
}
