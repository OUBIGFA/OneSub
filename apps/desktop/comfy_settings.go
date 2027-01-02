package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const comfyTab = 8
const defaultComfyURL = "http://127.0.0.1:8188"

type comfyForm struct {
	draft   comfyInstallation
	loaded  bool
	mode    int
	message string
	err     error
	cancel  context.CancelFunc
}

func comfyFile(data string) string {
	return filepath.Join(data, "models", "comfyui", "engine.json")
}

func readComfy(data string) (comfyInstallation, error) {
	conf := comfyInstallation{URL: defaultComfyURL, Mode: "local"}
	raw, err := os.ReadFile(comfyFile(data))
	if os.IsNotExist(err) {
		conf.Mode = "server"
		return conf, nil
	}
	if err != nil {
		return conf, err
	}
	err = json.Unmarshal(raw, &conf)
	if conf.Dir == "" && conf.Main != "" {
		conf.Dir = filepath.Dir(conf.Main)
	}
	return conf, err
}

func (v *comfyInstallation) detect() {
	dir := strings.TrimSpace(v.Dir)
	if !filepath.IsAbs(dir) {
		return
	}
	first := func(names ...string) string {
		for _, name := range names {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
				return path
			}
		}
		return ""
	}
	v.Main = first("main.py", "ComfyUI/main.py", "resources/ComfyUI/main.py", "APP/resources/ComfyUI/main.py")
	v.Python = first(".venv/Scripts/python.exe", "venv/Scripts/python.exe", "python_embeded/python.exe", "_data/.venv/Scripts/python.exe", "../python_embeded/python.exe", "../_data/.venv/Scripts/python.exe", "../../../_data/.venv/Scripts/python.exe")
}

func (v *comfyInstallation) validate() error {
	for _, path := range []*string{&v.Dir, &v.Python, &v.Main, &v.Models, &v.Nodes, &v.Templates} {
		*path = strings.Trim(strings.TrimSpace(*path), `"`)
	}
	if v.Mode == "server" {
		v.URL = strings.TrimRight(strings.TrimSpace(v.URL), "/")
		u, err := url.Parse(v.URL)
		if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !net.ParseIP(u.Hostname()).IsLoopback() {
			return errors.New(locales.ComfyURLInvalid())
		}
	} else if v.Mode == "local" {
		for _, path := range []string{v.Main, v.Python} {
			info, err := os.Stat(path)
			if !filepath.IsAbs(path) || err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("%s: %s", locales.ComfyRuntimeMissing(), path)
			}
		}
	} else {
		return errors.New(locales.ComfyRuntimeMissing())
	}
	dirs := []string{v.Templates}
	if v.Mode == "local" {
		dirs = append(dirs, v.Dir, v.Models, v.Nodes)
	}
	for _, path := range dirs {
		if path == "" {
			continue
		}
		st, err := os.Stat(path)
		if !filepath.IsAbs(path) || err != nil || !st.IsDir() || strings.ContainsAny(path, "\r\n") {
			return fmt.Errorf("%s: %s", locales.ComfyFolderMissing(), path)
		}
	}
	return nil
}

func (v comfyInstallation) save(data string) error {
	if err := v.validate(); err != nil {
		return err
	}
	path := comfyFile(data)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return subtitle.Replace(path, raw)
}

func (a *NativeApp) testComfy(v comfyInstallation) {
	f := &a.comfy
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	f.cancel, f.err, f.message = cancel, nil, locales.ComfyChecking()
	data := a.dataRoot
	go func() {
		defer cancel()
		engine := comfySpeech{dataRoot: data}
		err := engine.connect(ctx, v)
		if engine.stop != nil {
			engine.stop()
		}
		a.update(func() {
			f.cancel, f.err, f.message = nil, err, ""
			if err == nil {
				f.message = fmt.Sprintf("%s · %d", locales.ComfyDetected(), len(engine.nodes))
				for _, name := range []string{"AILab_Qwen3TTSCustomVoice_Advanced", "SaveAudio"} {
					if node, ok := engine.nodes[name]; !ok || node.API {
						f.err = fmt.Errorf("%s: %s", locales.ComfyMissingNode(), name)
						break
					}
				}
			}
		})
	}()
}

func (a *NativeApp) comfySettings() {

	if a.settingsTab != comfyTab {
		return
	}
	f := &a.comfy
	if !f.loaded {
		f.draft, f.err = readComfy(a.dataRoot)
		f.loaded = true
		if f.draft.Mode == "server" {
			f.mode = 1
		}
		if _, err := os.Stat(comfyFile(a.dataRoot)); os.IsNotExist(err) {
			f.mode, f.draft.Mode = 0, "local"
		}
	}
	v := &f.draft
	busy := a.busy || f.cancel != nil
	clear := func() { f.err, f.message = nil, "" }
	field := func(label string, value *string, folder bool) {
		ui.Row().Key(label).Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.Width(em(148)), s.NoShrink(true))
			changed := func() {
				clear()
				if value == &v.Dir {
					v.detect()
				}
			}
			lobeTextInput(value).Style(s.MinWidth(0), s.Grow(1)).Label(label).Disabled(busy).OnChange(viewAction(changed))
			if value != &v.URL {
				toolIcon(locales.StudioPick()+" · "+label, "folder-open").Disabled(busy).OnClick(viewAction(func() {
					a.run(label, func(context.Context) (func(), error) {
						paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: label, Directory: folder})
						if err != nil || len(paths) == 0 {
							return nil, err
						}
						return func() { *value = paths[0]; changed() }, nil
					})
				}))
			}
		})
	}
	// The sidebar names the page. The groups follow the setup in order:
	// how ComfyUI runs, where it is, then what it may reuse.
	a.settingsPage(func() {
		// How ComfyUI runs decides which fields follow, so the choice heads
		// the group of those fields.
		ui.Column().Style(s.MinWidth(0), s.Gap(em(8))).Role(ui.RoleGroup).Label(locales.ComfyLocation()).Children(func() {
			ui.Row().Style(s.Gap(em(16)), s.Align(s.Center)).Children(func() {
				designHeading(locales.ComfyLocation(), headingSize, 2).Style(s.Grow(1), s.MinWidth(0))
				// Both options keep their whole label in either language.
				widest := float32(0)
				for _, label := range []string{locales.ComfyLocal(), locales.ComfyServer()} {
					w, _ := textExtent(0, ui.Span{Text: label})
					widest = max(widest, w)
				}
				segmentedFill(&f.mode, locales.ComfyLocal(), locales.ComfyServer()).Label(locales.ComfyRunMode()).Style(s.Width(2*(widest+em(36))), s.NoShrink(true)).Disabled(busy).OnChange(viewAction(func() {
					v.Mode = []string{"local", "server"}[f.mode]
					clear()
				}))
			})
			settingsSurface(func() {
				if f.mode == 0 {
					field(locales.ComfyDir(), &v.Dir, true)
					field("main.py", &v.Main, false)
					field("Python", &v.Python, false)
				} else {
					field(locales.ComfyAddress(), &v.URL, false)
				}
			}).Style(s.Gap(em(8)), s.MinHeight(em(140)))
		})
		ui.Column().Style(s.MinWidth(0), s.Gap(em(8))).Role(ui.RoleGroup).Label(locales.ComfyReuse()).Children(func() {
			ui.Row().Style(s.Gap(em(8)), s.Align(s.Center)).Children(func() {
				designHeading(locales.ComfyReuse(), headingSize, 2)
				if f.mode == 0 {
					infoHint(locales.ComfyTrust())
				}
			})
			settingsSurface(func() {
				if f.mode == 0 {
					field(locales.ComfyModels(), &v.Models, true)
					field(locales.ComfyNodes(), &v.Nodes, true)
				}
				field(locales.ComfyTemplates(), &v.Templates, true)
			}).Style(s.Gap(em(8)), s.MinHeight(em(140)))
		})
		a.comfyActions(v, busy, clear)
	})
}

func (a *NativeApp) comfyActions(v *comfyInstallation, busy bool, clear func()) {
	f := &a.comfy
	ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
		status := f.message
		if status == "" {
			status = locales.ComfyIdle()
			if f.mode == 1 {
				status = locales.ComfyServerNote()
			}
		}
		if os.Getenv("ONESUB_COMFY_URL") != "" {
			status = locales.ComfyOverride()
		}
		if f.err != nil {
			status = f.err.Error()
		}
		text := elidedText(status).Style(s.MinWidth(0), s.Grow(1)).Tooltip(status)
		if f.err != nil {
			text.Style(s.TextColor(s.Palette.Danger))
		}
		if f.cancel != nil {
			lobeButton(locales.ActionCancel()).OnClick(viewAction(f.cancel))
		} else {
			lobeButton(locales.ComfyTest()).Disabled(busy).OnClick(viewAction(func() { a.testComfy(*v) }))
		}
		stylePrimaryDisabled(lobePrimaryButton(locales.ComfyApply()), busy).OnClick(viewAction(func() {
			clear()
			f.err = v.save(a.dataRoot)
			if f.err == nil {
				a.speechModels = localSpeechModels(a.dataRoot)
				f.message = locales.ComfySaved()
			}
		}))
	})
}
