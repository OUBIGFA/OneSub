package transcribe

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Installation registration locates applications on non-default drives without
// hardcoding this developer's directories or scanning every drive recursively.
func registeredCUDARoots() []SearchRoot {
	roots := []SearchRoot{}
	for _, hive := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			key, err := registry.OpenKey(hive, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, registry.READ|view)
			if err == nil {
				names, _ := key.ReadSubKeyNames(-1)
				for _, name := range names {
					app, err := registry.OpenKey(key, name, registry.READ|view)
					if err != nil {
						continue
					}
					label, _, _ := app.GetStringValue("DisplayName")
					lower := strings.ToLower(label)
					wanted := false
					for _, part := range []string{"cuda", "python", "ollama", "lm studio", "comfyui", "comfy desktop", "miniconda", "anaconda"} {
						wanted = wanted || strings.Contains(lower, part)
					}
					if wanted {
						path, _, _ := app.GetStringValue("InstallLocation")
						// Some portable-drive installers register only the executable icon.
						if path == "" {
							icon, _, _ := app.GetStringValue("DisplayIcon")
							icon = strings.Trim(strings.TrimSuffix(icon, ",0"), `"`)
							if filepath.IsAbs(icon) {
								path = filepath.Dir(icon)
							}
						}
						if path != "" {
							roots = append(roots, SearchRoot{path, label, 7})
						}
					}
					app.Close()
				}
				key.Close()
			}
			python, err := registry.OpenKey(hive, `SOFTWARE\Python\PythonCore`, registry.READ|view)
			if err != nil {
				continue
			}
			names, _ := python.ReadSubKeyNames(-1)
			for _, name := range names {
				key, err := registry.OpenKey(python, filepath.Join(name, "InstallPath"), registry.READ|view)
				if err != nil {
					continue
				}
				path, _, _ := key.GetStringValue("")
				key.Close()
				if path != "" {
					roots = append(roots, SearchRoot{path, "Python", 6})
				}
			}
			python.Close()
		}
	}
	return roots
}
