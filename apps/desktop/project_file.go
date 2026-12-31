package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// A project is everything the workbench holds: the media, both subtitle
// tracks with their history, and the studio's timeline, titles, dub and
// node graph. Subtitle edits reach it as they are made; the studio's graph
// is saved a moment after it changes, so reopening a project from the
// project menu continues where the work stopped.

type recentProject struct {
	path, name string
	modified   time.Time
}

// recentProjects lists the projects in the data folder and those saved
// elsewhere, newest first, without the one open now.
func (a *NativeApp) recentProjects() []recentProject {
	var paths []string
	if entries, err := os.ReadDir(filepath.Join(a.dataRoot, "projects")); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".onesub") {
				paths = append(paths, filepath.Join(a.dataRoot, "projects", e.Name()))
			}
		}
	}
	paths = append(paths, a.settings.RecentProjects...)
	var out []recentProject
	seen := map[string]bool{}
	for _, path := range paths {
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] || a.snapshot != nil && strings.EqualFold(filepath.Clean(a.snapshot.Path), filepath.Clean(path)) {
			continue
		}
		seen[key] = true
		m, err := project.ReadManifest(path)
		info, statErr := os.Stat(filepath.Join(path, "project.sqlite"))
		if err != nil || statErr != nil {
			continue
		}
		name := m.Name
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
		out = append(out, recentProject{path: path, name: name, modified: info.ModTime()})
	}
	slices.SortFunc(out, func(x, y recentProject) int { return y.modified.Compare(x.modified) })
	return out[:min(len(out), 8)]
}

// projectCommands is the project menu: open, the recent projects, then
// save and save as.
func (a *NativeApp) projectCommands() []menuCommand {
	commands := []menuCommand{{Label: locales.ProjectOpen(), Icon: "folder-open", Hotkey: "Ctrl+Shift+O", Disabled: a.workbenchBusy(), Run: a.openProjectDialog}}
	recent := a.recentProjects()
	if len(recent) > 0 {
		commands = append(commands, menuCommand{Divider: true})
		for _, r := range recent {
			commands = append(commands, menuCommand{Key: "recent:" + r.path, Label: r.name + "  ·  " + r.modified.Format("2006-01-02 15:04"), Disabled: a.workbenchBusy(), Run: func() { a.openProject(r.path) }})
		}
	}
	commands = append(commands, menuCommand{Divider: true},
		menuCommand{Label: locales.ProjectSave(), Icon: "save", Hotkey: "Ctrl+Alt+S", Disabled: a.store == nil, Run: func() { a.saveProject(true) }},
		menuCommand{Label: locales.ProjectSaveAs(), Disabled: a.workbenchBusy() || a.store == nil, Run: a.saveProjectAs},
	)
	if a.studioPage == 3 {
		commands = append(commands, menuCommand{Divider: true},
			menuCommand{Label: locales.StudioImport(), Icon: "arrow-down-to-line", Disabled: a.nodeActionBusy(), Run: func() { a.workflowFile("import") }},
			menuCommand{Label: locales.StudioExport(), Icon: "arrow-up-to-line", Disabled: a.nodeActionBusy(), Run: func() { a.workflowFile("export") }},
		)
	}
	return commands
}

// workflowJSON is the studio's graph as the project stores it, or nil
// when the studio was never opened.
func (a *NativeApp) workflowJSON() []byte {
	p := &a.production
	if p.graph.Targets == nil {
		return nil
	}
	p.commitSequence()
	raw, err := json.Marshal(p.snapshotGraph())
	if err != nil {
		return nil
	}
	return raw
}

// flushWorkflow writes the studio's graph to the project when it changed.
func (a *NativeApp) flushWorkflow() error {
	p := &a.production
	raw := a.workflowJSON()
	if a.store == nil || raw == nil || string(raw) == p.savedGraph {
		return nil
	}
	next, err := a.store.SaveWorkflow(p.revision, raw)
	if err != nil {
		return err
	}
	p.revision, p.savedGraph = next, string(raw)
	return nil
}

// autosaveWorkflow saves the graph a moment after it changes. The save is
// silent; only a failure is shown, and it clears once a save succeeds.
func (a *NativeApp) autosaveWorkflow() {
	c := ui.Current()
	now := c.Now()
	p := &a.production
	if a.store == nil || p.graph.Targets == nil || p.edit.Dragging() {
		return
	}
	if now.Before(p.workflowCheck) {
		// Replacing the view cancels its timer. Re-arm the same deadline
		// on each replacement, without delaying the save as edits arrive.
		restartViewAfter(p.workflowCheck.Sub(now))
		return
	}
	p.workflowCheck = now.Add(1500 * time.Millisecond)
	if err := a.flushWorkflow(); err != nil {
		a.showError("project-save", err.Error())
		return
	}
	a.clearError("project-save")
}

// saveProject commits the open edit and the studio's graph now.
func (a *NativeApp) saveProject(report bool) {
	if a.store == nil || !a.commitEdit(true) {
		return
	}
	if err := a.flushWorkflow(); err != nil {
		a.showError("project-save", err.Error())
		return
	}
	a.clearError("project-save")
	if report {
		a.status = locales.ProjectSaved(a.projectName())
	}
}

// saveProjectAs copies the project to a folder the user names and goes on
// working in the copy.
func (a *NativeApp) saveProjectAs() {
	if a.store == nil || !a.commitEdit(true) {
		return
	}
	if err := a.flushWorkflow(); err != nil {
		a.showError("project-save", err.Error())
		return
	}
	a.clearError("project-save")
	store := a.store
	name := a.projectName()
	a.run(locales.ProjectSaveAs(), func(ctx context.Context) (func(), error) {
		path, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: locales.ProjectSaveAs(), DefaultPath: name + ".onesub"})
		if err != nil || path == "" {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(path), ".onesub") {
			path += ".onesub"
		}
		title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if err = store.SaveAs(path, title); err != nil {
			return nil, err
		}
		return func() { a.openProject(path) }, nil
	})
}

func (a *NativeApp) openProjectDialog() {
	if a.workbenchBusy() {
		return
	}
	a.run(locales.ProjectOpen(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.ProjectOpen(), Directory: true})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(paths[0]), ".onesub") {
			return nil, errors.New(locales.ErrProjectExtension())
		}
		return func() { a.openProject(paths[0]) }, nil
	})
}

// openProject replaces the workbench with a saved project: its media,
// both tracks and the studio as it was saved. Unsaved subtitle files are
// asked about first, as when clearing the workbench.
func (a *NativeApp) openProject(path string) {
	if a.workbenchBusy() || a.guardUnsaved(func() { a.openProject(path) }) {
		return
	}
	if err := a.flushWorkflow(); err != nil {
		a.showError("project-save", err.Error())
		return
	}
	a.clearError("project-save")
	if a.snapshot != nil && strings.EqualFold(filepath.Clean(a.snapshot.Path), filepath.Clean(path)) {
		return
	}
	probe := a.probe
	// The open project's lock is released first, so a project saved as a
	// copy and the original can each be reopened.
	a.run(locales.ProjectOpen(), func(ctx context.Context) (func(), error) {
		store, err := project.Open(path)
		if err != nil {
			return nil, err
		}
		state, err := store.Snapshot()
		if err != nil {
			store.Close()
			return nil, err
		}
		var info media.Info
		if m := state.Manifest.MediaPath; m != "" {
			if info, err = media.Probe(ctx, probe, m); err != nil {
				store.Close()
				return nil, err
			}
		}
		rev, raw, err := store.Workflow(0)
		if err != nil {
			store.Close()
			return nil, err
		}
		var graph *workflowInput
		if len(raw) > 0 {
			var in workflowInput
			if err = json.Unmarshal(raw, &in); err == nil && in.validateDraft() == nil {
				graph = &in
			}
		}
		return func() {
			a.replaceProject(store, state, state.Manifest.MediaPath)
			a.duration, a.frameAspect = float64(info.DurationMs())/1000, info.FrameAspect()
			if graph != nil {
				p := &a.production
				p.graph, p.revision, p.savedGraph = *graph, rev, string(raw)
				p.kind = "media"
				p.assets = map[string]*studioAsset{}
				p.selectNode(graph.Targets[0])
			}
			a.hydrateTimelineUndo()
			if a.studioPage == soundPage && a.win != nil {
				a.soundConnect(false)
			}
			a.refreshCheckpoints()
			if a.liveIPC != nil {
				a.liveIPC.UpdateProject(path, a.production.sequence)
			}
			a.rememberProject(path)
			a.status = locales.ProjectOpened(a.projectName())
		}, nil
	})
}

// rememberProject keeps a project outside the data folder in the recent list.
func (a *NativeApp) rememberProject(path string) {
	if strings.HasPrefix(strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Join(a.dataRoot, "projects"))+string(filepath.Separator)) {
		return
	}
	list := slices.DeleteFunc(slices.Clone(a.settings.RecentProjects), func(p string) bool { return strings.EqualFold(filepath.Clean(p), filepath.Clean(path)) })
	a.settings.RecentProjects = append([]string{path}, list[:min(len(list), 15)]...)
	a.saveSettings()
}
