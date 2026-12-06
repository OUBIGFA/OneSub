package subtitlerender

import (
	"path/filepath"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

// Load the exact packaged runtime and its siblings without changing PATH or
// the process DLL search directory. Each renderer releases its own reference.
func loadLibrary(directory string) (*library, error) {
	path, err := filepath.Abs(filepath.Join(directory, "libass-9.dll"))
	if err != nil {
		return nil, err
	}
	handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if err != nil {
		return nil, err
	}
	api := &library{unload: func() error { return windows.FreeLibrary(handle) }}
	functions := []struct {
		name   string
		target any
	}{
		{"ass_library_init", &api.init}, {"ass_library_done", &api.done},
		{"ass_renderer_init", &api.newRenderer}, {"ass_renderer_done", &api.freeRenderer},
		{"ass_read_memory", &api.readMemory}, {"ass_free_track", &api.freeTrack},
		{"ass_add_font", &api.addFont}, {"ass_set_fonts", &api.setFonts},
		{"ass_set_frame_size", &api.setFrameSize}, {"ass_set_storage_size", &api.setStorageSize},
		{"ass_set_cache_limits", &api.setCacheLimits}, {"ass_render_frame", &api.renderFrame},
	}
	for _, fn := range functions {
		address, err := windows.GetProcAddress(handle, fn.name)
		if err != nil {
			api.unload()
			return nil, err
		}
		purego.RegisterFunc(fn.target, address)
	}
	return api, nil
}
