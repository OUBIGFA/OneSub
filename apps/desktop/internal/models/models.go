// Package models consumes OneSub's exact model IDs, file sizes and hashes,
// and the pinned sherpa-onnx models of the other recognition engines.
package models

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

//go:embed catalog.json
var catalogJSON []byte

// catalog_sherpa.json lists the sherpa-onnx models. It stays apart from
// catalog.json, which tools/import_onesub_catalog.py regenerates.
//
//go:embed catalog_sherpa.json
var sherpaJSON []byte

// Cohere's GGUF assets belong to transcribe.cpp, never to the ONNX loader.
//
//go:embed catalog_cohere.json
var cohereJSON []byte

type File struct {
	ArchiveMember string `json:"archiveMember,omitempty"`
	ArchiveSize   int64  `json:"archiveSize,omitempty"`
	ArchiveSHA256 string `json:"archiveSha256,omitempty"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256"`
	URL           string `json:"url"`
}
type Model struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	// Engine is the sherpa-onnx model family that runs an ASR model; it is
	// empty for OneSub's own models. Languages are the source languages a
	// sherpa-onnx model recognizes.
	Engine    string   `json:"engine,omitempty"`
	Languages []string `json:"languages,omitempty"`
	Files     []File   `json:"files"`
}

// Sherpa engines.
const (
	EngineSenseVoice = "sense-voice"
	EngineParaformer = "paraformer"
	EngineTransducer = "transducer"
	EngineWhisperLID = "whisper-lid"
	EngineCohere     = "cohere-v2"
)

// Automatic recognition: the language detector, the model each language
// group uses unless the user chooses another, and the fallback model for
// speech whose language stays unclear. The groups cover Chinese, Cantonese,
// Japanese/Korean, English, other European languages that Parakeet-TDT
// recognizes, and other languages recognized by Qwen3-ASR.
const (
	LanguageDetector = "sherpa-whisper-tiny-int8"
	FallbackModel    = "sherpa-sense-voice-small-int8"
)

// RouteGroups are the language groups of automatic recognition, in the
// order the settings show them.
var RouteGroups = []string{"zh", "yue", "ja-ko", "en", "eu", "other"}

// NormalizeLanguageCode normalizes a detected or configured language code to
// the catalog's canonical lowercase identifier. Whisper LID reports "tl" for
// Tagalog/Filipino, while Qwen3-ASR uses "fil".
func NormalizeLanguageCode(language string) string {
	code := strings.ToLower(strings.TrimSpace(language))
	if code == "tl" {
		return "fil"
	}
	return code
}

// RouteGroup is the group of a detected language: "zh", "yue", "ja-ko" for
// Japanese/Korean, "en", "eu" for the other European languages of Parakeet-TDT,
// "other" for any other explicit language, or "" for empty/"auto".
func RouteGroup(language string) string {
	code := NormalizeLanguageCode(language)
	if code == "" || code == "auto" {
		return ""
	}
	switch code {
	case "zh", "yue", "en":
		return code
	case "ja", "ko":
		return "ja-ko"
	}
	if parakeet, err := ByID("sherpa-parakeet-tdt-0.6b-v3-int8"); err == nil && slices.Contains(parakeet.Languages, code) {
		return "eu"
	}
	return "other"
}

// DefaultRoute is the model a group uses by default: SenseVoiceSmall for
// Chinese, Cantonese, Japanese and Korean, Parakeet-TDT for English and
// European languages, and Qwen3-ASR 0.6B for other languages.
func DefaultRoute(group string) string {
	switch group {
	case "en", "eu":
		return "sherpa-parakeet-tdt-0.6b-v3-int8"
	case "other":
		return "Qwen3-ASR-0.6B-hf"
	}
	return FallbackModel
}

// GroupSupported reports whether model recognizes the languages of group.
func (m Model) GroupSupported(group string) bool {
	if m.Kind != "asr" {
		return false
	}
	switch group {
	case "ja-ko":
		return m.Supports("ja") && m.Supports("ko")
	case "eu":
		return m.OneSub() || m.Cohere() || m.Engine == EngineTransducer
	case "other":
		return m.OneSub() || m.Cohere()
	}
	return m.Supports(group)
}

// Part is the name of the model's file for part: the first file named
// part, then a dot, as encoder.int8.onnx or encoder.onnx for "encoder", or
// tokens.txt for "tokens". Data that an ONNX file loads beside itself, as
// encoder.weights, is no part of its own. A missing part is "".
func (m Model) Part(part string) string {
	for _, f := range m.Files {
		if rest, ok := strings.CutPrefix(f.Name, part+"."); ok && (strings.HasSuffix(rest, "onnx") || rest == "txt") {
			return f.Name
		}
	}
	return ""
}

// Sherpa reports whether sherpa-onnx, not OneSub, runs the model. Such a
// model needs no forced aligner: it times its own tokens.
func (m Model) Sherpa() bool { return m.Engine != "" && !m.Cohere() }
func (m Model) Cohere() bool { return m.Engine == EngineCohere }
func (m Model) OneSub() bool { return m.Engine == "" }

// qwenAsrLanguages are all 30 languages recognized by Qwen3-ASR.
var qwenAsrLanguages = []string{
	"zh", "en", "yue", "ar", "de", "fr", "es", "pt", "id", "it",
	"ko", "ru", "th", "vi", "ja", "tr", "hi", "ms", "nl", "sv",
	"da", "fi", "pl", "cs", "fil", "fa", "el", "ro", "hu", "mk",
}

// qwenAlignerLanguages are the 11 languages supported by Qwen3-ForcedAligner.
var qwenAlignerLanguages = []string{"zh", "en", "yue", "ja", "ko", "de", "fr", "es", "it", "pt", "ru"}

// Supports reports whether the model recognizes or aligns language.
func (m Model) Supports(language string) bool {
	code := NormalizeLanguageCode(language)
	if m.Kind == "aligner" {
		if m.ID == "omniASR-CTC-300M-v2-hf" {
			return code != "" && code != "auto"
		}
		return slices.Contains(qwenAlignerLanguages, code)
	}
	if m.OneSub() {
		return slices.Contains(qwenAsrLanguages, code)
	}
	return slices.Contains(m.Languages, code)
}

func Catalog() []Model {
	models := []Model{}
	for _, data := range [][]byte{catalogJSON, sherpaJSON, cohereJSON, stemJSON} {
		var c struct {
			Models []Model `json:"models"`
		}
		if err := json.Unmarshal(data, &c); err != nil {
			panic(err)
		}
		models = append(models, c.Models...)
	}
	return models
}
func ByID(id string) (Model, error) {
	for _, m := range Catalog() {
		if m.ID == id {
			return m, nil
		}
	}
	return Model{}, errors.New(locales.ErrModelUnknown(id))
}
func (m Model) Size() int64 {
	var size int64
	for _, f := range m.Files {
		size += f.Size
	}
	return size
}

// FilesPresent checks that every asset is a complete file of its catalog
// length. Use it for local model choices without hashing gigabytes on UI
// frames. Download/import and inference still use Verify for SHA-256.
func (m Model) FilesPresent(dir string) bool {
	if len(m.Files) == 0 {
		return false
	}
	for _, file := range m.Files {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file.Name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() != file.Size {
			return false
		}
	}
	return true
}

func Verify(ctx context.Context, m Model, dir string) error {
	return VerifiedFiles(nil).Verify(ctx, m, dir)
}

// VerifiedFiles belongs to one sequential recognition queue. It retains only
// successfully checked files that the OS can protect against writes.
type VerifiedFiles map[string]verifiedFile

type verifiedFile struct {
	file *os.File
	info os.FileInfo
	spec File
}

func (files VerifiedFiles) Close() {
	for path, entry := range files {
		entry.file.Close()
		delete(files, path)
	}
}

func (files VerifiedFiles) Verify(ctx context.Context, m Model, dir string) error {
	for _, f := range m.Files {
		path := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := files.verify(ctx, path, f); err != nil {
			return err
		}
	}
	return nil
}

func (files VerifiedFiles) verify(ctx context.Context, path string, spec File) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if files == nil {
		return verifyFile(ctx, path, spec)
	}
	if prev, ok := files[path]; ok {
		info, err := os.Stat(path)
		if err == nil && prev.spec == spec && os.SameFile(prev.info, info) {
			return nil
		}
		prev.file.Close()
		delete(files, path)
	}
	file := holdReadOnly(path)
	if file == nil {
		return verifyFile(ctx, path, spec)
	}
	info, err := file.Stat()
	if err == nil {
		err = verifyContents(ctx, file, info, spec)
	}
	if err != nil {
		file.Close()
		return err
	}
	files[path] = verifiedFile{file, info, spec}
	return nil
}

var errModelHash = errors.New("model checksum mismatch")

func verifyFile(ctx context.Context, path string, expected File) error {
	file, err := os.Open(path)
	if err != nil {
		return errors.New(locales.ErrModelMissing(expected.Name))
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	return verifyContents(ctx, file, info, expected)
}

func verifyContents(ctx context.Context, file *os.File, info os.FileInfo, expected File) error {
	if info.Size() != expected.Size {
		return errors.New(locales.ErrModelSize(expected.Name))
	}
	hash := sha256.New()
	buf := make([]byte, 1024*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := file.Read(buf)
		if n > 0 {
			hash.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected.SHA256 {
		return apperr.Wrap(locales.ErrModelHash(expected.Name), errModelHash)
	}
	return nil
}

// Download stages; the interface says them in its language.
const (
	StageDownload = "download"
	StageVerify   = "verify"
	StageDone     = "done"
)

type Progress struct {
	Done, Total         int64
	Stage               string
	File                string
	FileDone, FileTotal int64
}

// Download resumes only the requested model's partials. A file becomes visible
// under its final name only after exact length and SHA-256 validation.
func Download(ctx context.Context, client *http.Client, m Model, dir string, progress func(Progress)) error {
	if strings.HasPrefix(m.ID, "stem-fission-") {
		release, err := holdStemDownload(dir, m.ID)
		if err != nil {
			return err
		}
		defer release()
	}
	if progress == nil {
		progress = func(Progress) {}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var completed int64
	for _, spec := range m.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		final := filepath.Join(dir, filepath.FromSlash(spec.Name))
		if err := verifyFile(ctx, final, spec); err == nil {
			completed += spec.Size
			progress(Progress{Done: completed, Total: m.Size(), Stage: StageDone, File: spec.Name, FileDone: spec.Size, FileTotal: spec.Size})
			continue
		}
		if spec.ArchiveMember != "" {
			if err := downloadArchiveMember(ctx, client, spec, dir, func(p Progress) {
				progress(Progress{Done: completed + p.Done, Total: m.Size(), Stage: p.Stage, File: spec.Name, FileDone: p.FileDone, FileTotal: spec.Size})
			}); err != nil {
				return err
			}
			completed += spec.Size
			continue
		}
		// Ultra's local refinement files live below local_head/.
		if err := os.MkdirAll(filepath.Dir(final), 0700); err != nil {
			return err
		}
		partial := final + ".partial"
		var offset int64
		if info, err := os.Stat(partial); err == nil {
			offset = info.Size()
		}
		if offset > spec.Size {
			return errors.Join(errors.New(locales.ErrModelPartial(spec.Name)), os.Truncate(partial, 0))
		}
		progress(Progress{Done: completed + offset, Total: m.Size(), Stage: StageDownload, File: spec.Name, FileDone: offset, FileTotal: spec.Size})
		if offset < spec.Size {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
			if err != nil {
				return err
			}
			if offset > 0 {
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			}
			response, err := client.Do(req)
			if err != nil {
				return err
			}
			if response.StatusCode != 200 && response.StatusCode != 206 {
				response.Body.Close()
				return errors.New(locales.ErrModelHttp(response.StatusCode))
			}
			if response.StatusCode == 200 {
				offset = 0
			} else if !strings.HasPrefix(response.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(offset, 10)+"-") {
				response.Body.Close()
				return errors.New(locales.ErrModelRange())
			}
			flag := os.O_CREATE | os.O_WRONLY
			if offset == 0 {
				flag |= os.O_TRUNC
			} else {
				flag |= os.O_APPEND
			}
			file, err := os.OpenFile(partial, flag, 0600)
			if err != nil {
				response.Body.Close()
				return err
			}
			buf := make([]byte, 256*1024)
			last := time.Time{}
			for {
				n, readErr := response.Body.Read(buf)
				if offset+int64(n) > spec.Size {
					err = errors.New(locales.ErrModelOversize())
					break
				}
				if n > 0 {
					var written int
					written, err = file.Write(buf[:n])
					offset += int64(written)
					if err != nil {
						break
					}
				}
				if time.Since(last) > 200*time.Millisecond {
					progress(Progress{Done: completed + offset, Total: m.Size(), Stage: StageDownload, File: spec.Name, FileDone: offset, FileTotal: spec.Size})
					last = time.Now()
				}
				if readErr == io.EOF {
					progress(Progress{Done: completed + offset, Total: m.Size(), Stage: StageDownload, File: spec.Name, FileDone: offset, FileTotal: spec.Size})
					break
				}
				if readErr != nil {
					err = readErr
					break
				}
			}
			if syncErr := file.Sync(); err == nil {
				err = syncErr
			}
			closeErr := file.Close()
			response.Body.Close()
			if err == nil {
				err = closeErr
			}
			if err != nil {
				return err
			}
		}
		progress(Progress{Done: completed + offset, Total: m.Size(), Stage: StageVerify, File: spec.Name, FileDone: offset, FileTotal: spec.Size})
		if err := verifyFile(ctx, partial, spec); err != nil {
			// A complete but corrupt cache cannot be resumed. Report the failed
			// verification and reset only this model's partial for the next retry;
			// short downloads and cancellation keep their resumable bytes.
			if errors.Is(err, errModelHash) {
				return errors.Join(err, os.Truncate(partial, 0))
			}
			return err
		}
		if err := os.Rename(partial, final); err != nil {
			return err
		}
		completed += spec.Size
	}
	progress(Progress{Done: m.Size(), Total: m.Size(), Stage: StageDone})
	return nil
}
