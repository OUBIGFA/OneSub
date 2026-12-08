package transcribe

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

// Layouts are the x64 C ABI of transcribe.cpp v0.6.0. The runtime checks their
// sizes before writing into Go memory; every value is initialized by the DLL.
type loadParams struct {
	Size                 uint64
	Backend              int32
	Device               uintptr
	NoMmap, MetadataOnly bool
}
type sessionParams struct {
	Size                 uint64
	Threads, KV, Context int32
}
type runParams struct {
	Size                                uint64
	Task, Timestamps, PNC, ITN, Diarize int32
	Language, Target                    *byte
	KeepTags                            bool
	Family                              uintptr
	Drafts                              int32
	Vocabulary                          uintptr
	VocabularyCount                     int32
	Prompt, Prefix                      *byte
	Style                               int32
}
type nativeWord struct {
	Size                        uint64
	Start, End                  int64
	Segment, FirstToken, Tokens int32
	Text                        *byte
}
type library struct {
	handle       windows.Handle
	size         func(int32) uintptr
	version      func() *byte
	loadInit     func(*loadParams)
	sessionInit  func(*sessionParams)
	runInit      func(*runParams)
	wordInit     func(*nativeWord)
	initBackends func(*byte) int32
	load         func(*byte, *loadParams, *uintptr) int32
	freeModel    func(uintptr)
	newSession   func(uintptr, *sessionParams, *uintptr) int32
	freeSession  func(uintptr)
	run          func(uintptr, *float32, int32, *runParams) int32
	text         func(uintptr) *byte
	count        func(uintptr) int32
	word         func(uintptr, int32, *nativeWord) int32
	status       func(int32) *byte
}

func loadLibrary(dir string) (*library, error) {
	// ggml loads its backend modules after transcribe.dll. Pin CUDA's sibling
	// dependencies first because that later LoadLibrary call does not inherit
	// this call's DLL_LOAD_DIR search flag.
	for _, name := range []string{"cudart64_12.dll", "cublasLt64_12.dll", "cublas64_12.dll"} {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			if _, err = windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS); err != nil {
				return nil, err
			}
		}
	}
	handle, err := windows.LoadLibraryEx(filepath.Join(dir, "transcribe.dll"), 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if err != nil {
		return nil, err
	}
	a := &library{handle: handle}
	for _, entry := range []struct {
		name string
		fn   any
	}{
		{"transcribe_abi_struct_size", &a.size}, {"transcribe_version", &a.version},
		{"transcribe_model_load_params_init", &a.loadInit}, {"transcribe_session_params_init", &a.sessionInit},
		{"transcribe_run_params_init", &a.runInit}, {"transcribe_word_init", &a.wordInit},
		{"transcribe_init_backends", &a.initBackends}, {"transcribe_model_load_file", &a.load},
		{"transcribe_model_free", &a.freeModel}, {"transcribe_session_init", &a.newSession},
		{"transcribe_session_free", &a.freeSession}, {"transcribe_run", &a.run},
		{"transcribe_full_text", &a.text}, {"transcribe_n_words", &a.count},
		{"transcribe_get_word", &a.word}, {"transcribe_status_string", &a.status},
	} {
		address, err := windows.GetProcAddress(handle, entry.name)
		if err != nil {
			a.close()
			return nil, fmt.Errorf("%s: %w", entry.name, err)
		}
		purego.RegisterFunc(entry.fn, address)
	}
	if err := a.checkABI(); err != nil {
		a.close()
		return nil, err
	}
	return a, nil
}
func (a *library) close() { windows.FreeLibrary(a.handle) }
func (a *library) checkABI() error {
	if version := windows.BytePtrToString(a.version()); version != "0.6.0" {
		return fmt.Errorf("transcribe.cpp version differs: %s", version)
	}
	for _, shape := range []struct {
		id   int32
		size uintptr
	}{{0, unsafe.Sizeof(loadParams{})}, {1, unsafe.Sizeof(sessionParams{})}, {2, unsafe.Sizeof(runParams{})}, {7, unsafe.Sizeof(nativeWord{})}} {
		if got := a.size(shape.id); got != shape.size {
			return fmt.Errorf("transcribe.cpp ABI %d: %d != %d", shape.id, got, shape.size)
		}
	}
	return nil
}
func (a *library) check(code int32) error {
	if code == 0 {
		return nil
	}
	return fmt.Errorf("transcribe.cpp: %s (%d)", windows.BytePtrToString(a.status(code)), code)
}

// Recognizer owns one model and session for all regions of one task. Its child
// process boundary also contains GPU driver failures and cancellation.
type Recognizer struct {
	api            *library
	model, session uintptr
	params         runParams
	language       []byte
}

func Open(directory, modelPath, backend, language, mode string) (*Recognizer, error) {
	api, err := loadLibrary(directory)
	if err != nil {
		return nil, err
	}
	r := &Recognizer{api: api}
	ok := false
	defer func() {
		if !ok {
			r.Close()
		}
	}()
	dir, err := windows.BytePtrFromString(directory)
	if err != nil {
		return nil, err
	}
	if err = api.check(api.initBackends(dir)); err != nil {
		return nil, err
	}
	backends := map[string]int32{"auto": 0, "cpu": 1, "vulkan": 3, "cuda": 5}
	kind, found := backends[backend]
	if !found {
		return nil, fmt.Errorf("unsupported Cohere backend %q", backend)
	}
	var load loadParams
	api.loadInit(&load)
	load.Backend = kind
	path, err := windows.BytePtrFromString(modelPath)
	if err != nil {
		return nil, err
	}
	if err = api.check(api.load(path, &load, &r.model)); err != nil {
		return nil, err
	}
	var params sessionParams
	api.sessionInit(&params)
	params.Threads = int32(min(8, max(1, runtime.NumCPU()/2)))
	if err = api.check(api.newSession(r.model, &params, &r.session)); err != nil {
		return nil, err
	}
	api.runInit(&r.params)
	r.params.Timestamps = 3
	switch mode {
	case "verbatim":
		r.params.Style = 1
	case "clean":
		r.params.Style = 2
	default:
		return nil, fmt.Errorf("unsupported Cohere mode %q", mode)
	}
	if language != "auto" {
		r.language = append([]byte(language), 0)
		r.params.Language = &r.language[0]
	}
	ok = true
	return r, nil
}
func (r *Recognizer) Close() {
	if r.session != 0 {
		r.api.freeSession(r.session)
	}
	if r.model != 0 {
		r.api.freeModel(r.model)
	}
	r.api.close()
}
func (r *Recognizer) Transcribe(samples []float32) (Result, error) {
	if len(samples) < 320 || len(samples) > int(^uint32(0)>>1) {
		return Result{}, fmt.Errorf("invalid audio sample count")
	}
	if err := r.api.check(r.api.run(r.session, &samples[0], int32(len(samples)), &r.params)); err != nil {
		return Result{}, err
	}
	runtime.KeepAlive(samples)
	runtime.KeepAlive(r.language)
	out := Result{Text: windows.BytePtrToString(r.api.text(r.session)), Words: []Word{}}
	for i, n := int32(0), r.api.count(r.session); i < n; i++ {
		var w nativeWord
		r.api.wordInit(&w)
		if err := r.api.check(r.api.word(r.session, i, &w)); err != nil {
			return Result{}, err
		}
		out.Words = append(out.Words, Word{Text: windows.BytePtrToString(w.Text), StartMs: w.Start, EndMs: w.End})
	}
	return out, nil
}
