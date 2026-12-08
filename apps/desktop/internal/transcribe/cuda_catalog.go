package transcribe

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
)

// The upstream Windows redistributables often lack Authenticode signatures.
// The wheel RECORDs let us recognize compatible minor releases offline as well.
//
//go:embed cuda12_wheels.json
var cudaWheels []byte

type cudaDigests struct {
	files map[string]map[int64][]string
	pairs map[[2]string]bool
}

var nvidiaDLLs = func() cudaDigests {
	var wheels []struct{ Files []models.File }
	if err := json.Unmarshal(cudaWheels, &wheels); err != nil {
		panic(err)
	}
	d := cudaDigests{map[string]map[int64][]string{}, map[[2]string]bool{}}
	register := func(files []models.File) {
		var pair [2]string
		for _, f := range files {
			name := strings.ToLower(f.Name)
			switch name {
			case "cudart64_12.dll":
			case "cublas64_12.dll":
				pair[0] = f.SHA256
			case "cublaslt64_12.dll":
				pair[1] = f.SHA256
			default:
				continue
			}
			if d.files[name] == nil {
				d.files[name] = map[int64][]string{}
			}
			d.files[name][f.Size] = append(d.files[name][f.Size], f.SHA256)
		}
		if pair[0] != "" && pair[1] != "" {
			d.pairs[pair] = true
		}
	}
	for _, pkg := range cudaPin().Packages {
		register(pkg.files().Files)
	}
	for _, w := range wheels {
		register(w.Files)
	}
	return d
}()

func (d cudaDigests) digest(ctx context.Context, path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	allowed := d.files[strings.ToLower(filepath.Base(path))][info.Size()]
	if len(allowed) == 0 {
		return ""
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, runtimeReader{ctx, f}); err != nil {
		return ""
	}
	got := hex.EncodeToString(hash.Sum(nil))
	for _, expected := range allowed {
		if got == expected {
			return got
		}
	}
	return ""
}

// Cross-directory cuBLAS files must be members of the same published NVIDIA
// build. Hash only unpaired files and keep the original paths for loading.
func (d cudaDigests) pairSplitBLAS(ctx context.Context, locations []CUDAFiles) []CUDAFiles {
	var blas, lt []CUDAFiles
	for _, f := range locations {
		if f.Major != 12 {
			continue
		}
		if f.BLAS != "" && f.BLASLt == "" {
			blas = append(blas, f)
		}
		if f.BLASLt != "" && f.BLAS == "" {
			lt = append(lt, f)
		}
	}
	if len(blas) == 0 || len(lt) == 0 {
		return locations
	}
	digests := map[string]string{}
	digest := func(path string) string {
		if h, ok := digests[path]; ok {
			return h
		}
		h := d.digest(ctx, path)
		digests[path] = h
		return h
	}
	for _, b := range blas {
		for _, l := range lt {
			if d.pairs[[2]string{digest(b.BLAS), digest(l.BLASLt)}] {
				pair := b
				pair.BLASLt = l.BLASLt
				if pair.Source != l.Source {
					pair.Source += " + " + l.Source
				}
				locations = append(locations, pair)
				break
			}
		}
	}
	return locations
}
