package main

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type storageState struct {
	groups            map[string]storageGroup
	reading, cleaning bool
	confirm           string
	items             []storageItem
	message           string
}

func (a *NativeApp) protectedStorageProjects() []string {
	paths := []string{a.settings.TranslationRecovery}
	if a.snapshot != nil {
		paths = append(paths, a.snapshot.Path)
	}
	if a.settings.Processing != nil {
		paths = append(paths, a.settings.Processing.ProjectPath)
	}
	return paths
}

func (a *NativeApp) refreshStorage() {
	if a.storage.reading || a.storage.cleaning || a.win == nil {
		return
	}
	a.storage.reading = true
	root, paths, protected := a.dataRoot, maps.Clone(a.settings.ModelPaths), a.protectedStorageProjects()
	go func() {
		groups, err := scanStorage(context.Background(), root, paths, protected)
		a.update(func() {
			a.storage.groups, a.storage.reading = groups, false
			if err != nil {
				a.showError(locales.SettingsStorage(), err.Error())
			} else {
				a.clearError(locales.SettingsStorage())
			}
		})
	}()
}

func storageBytes(value int64) string {
	for _, unit := range []struct {
		size  int64
		label string
	}{{1 << 30, "GiB"}, {1 << 20, "MiB"}, {1 << 10, "KiB"}} {
		if value >= unit.size {
			return fmt.Sprintf("%.1f %s", float64(value)/float64(unit.size), unit.label)
		}
	}
	return fmt.Sprintf("%d B", value)
}

func (a *NativeApp) storageUnavailable() bool {
	return a.anyTaskRunning() || a.hasActiveModelDownloads() || a.storage.reading || a.storage.cleaning || a.previewRunning || a.fontCatalogLoading || a.updates.phase == updateInstalling
}

// Keep the controls in the existing settings grid. Sizes are data, never input
// to layout; loading and completed scans therefore use the same native rows.
func (a *NativeApp) storageSettingsView() {
	ui.Column().Style(s.MinWidth(0), s.Gap(em(12))).Role(ui.RoleGroup).Label(locales.SettingsStorage()).Children(func() {
		ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(em(4)), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
				// The sidebar names the page; the group says what it lists.
				designHeading(locales.StorageLocalData(), headingSize, 2)
				infoHint(locales.StoragePreserved() + "\n" + locales.StorageProjectProtection() + "\n" + locales.StorageRecycleNote())
			})
			lobeButton(locales.StorageRefresh()).Disabled(a.storageUnavailable()).OnClick(viewAction(a.refreshStorage))
		})
		settingsListSurface(func() {
			rows := []struct{ kind, title string }{
				{"worker", locales.StorageWorker()}, {"fonts", locales.StorageFonts()}, {"translation", locales.StorageTranslation()},
				{"downloads", locales.StorageDownloads()}, {"logs", locales.StorageLogs()}, {"projects", locales.StorageProjects()},
			}
			for _, row := range rows {
				group := a.storage.groups[row.kind]
				ui.Row().Style(s.Gap(em(16)), s.Padding(em(8), 0), s.MinHeight(em(48)), s.Align(s.Center)).Children(func() {
					ui.Text(row.title).Style(s.FontWeight(500), s.Grow(1), s.MinWidth(0))
					value := "—"
					if a.storage.groups != nil {
						value = storageBytes(group.Bytes)
					}
					muted(value).Style(s.FontFeatures("tnum"), s.NoWrap(true), s.NoShrink(true))
					lobeButton(locales.StorageClean()).Label(row.title + " / " + locales.StorageClean()).Style(s.NoShrink(true)).Disabled(a.storageUnavailable() || len(group.Items) == 0).OnClick(viewAction(func() {
						a.storage.confirm = row.kind
						a.storage.items = append([]storageItem(nil), group.Items...)
					}))
				})
				separator()
			}
			ui.Row().Style(s.Gap(em(16)), s.Padding(em(8), 0), s.MinHeight(em(48)), s.Align(s.Center)).Children(func() {
				ui.Text(locales.StoragePlayer()).Style(s.FontWeight(500), s.Grow(1), s.MinWidth(0))
				metaPill(locales.StorageManaged(), pillNeutral)
				lobeButton(locales.StorageClean()).Label(locales.StoragePlayer() + " / " + locales.StorageClean()).Style(s.NoShrink(true)).Disabled(a.storageUnavailable()).OnClick(viewAction(func() { a.storage.confirm = "player"; a.storage.items = nil }))
			})
		})
		stableDialogNote(a.storage.message, false, locales.StorageMoved("999", "999.9 GiB"), locales.StoragePlayerCleaned())
	})
}

func (a *NativeApp) storageConfirmView() {
	if a.storage.confirm == "" {
		return
	}
	kind := a.storage.confirm
	note := locales.StorageConfirmFiles()
	if kind == "projects" {
		note = locales.StorageConfirmProjects()
	}
	if kind == "translation" {
		note = locales.StorageConfirmTranslation()
	}
	if kind == "player" {
		note = locales.StorageConfirmPlayer()
	} else {
		var size int64
		for _, item := range a.storage.items {
			size += item.Bytes
		}
		note += "\n\n" + locales.StorageSelection(fmt.Sprint(len(a.storage.items)), storageBytes(size))
	}
	open := true
	confirmationDialog(func(choice int) {
		if !open {
			a.storage.confirm = ""
		}
		if choice == 1 && !a.storageUnavailable() {
			a.storage.confirm = ""
			a.cleanStorage(kind, append([]storageItem(nil), a.storage.items...))
		}
	}, &open, locales.StorageClean(), note, locales.ActionCancel(), locales.StorageClean())
}

func (a *NativeApp) cleanStorage(kind string, items []storageItem) {
	if a.storageUnavailable() || !a.commitEdit(true) {
		return
	}
	// An import can finish after a scan. Recheck the live protection list at
	// the action boundary instead of trusting the previously displayed total.
	for _, item := range items {
		if item.Project && storageProtected(item.Path, a.protectedStorageProjects()) {
			a.showError(locales.SettingsStorage(), locales.StorageProjectProtection())
			a.refreshStorage()
			return
		}
	}
	a.storage.cleaning = true
	a.run(locales.StorageClean(), func(ctx context.Context) (func(), error) {
		var result storageResult
		var err error
		if kind == "player" {
			err = mygo.DefaultSession().ClearData(mygo.SiteDataCaches)
		} else {
			var other bool
			other, err = storageOtherInstance()
			if err == nil && other {
				err = errors.New(locales.StorageOtherInstance())
			}
			if err == nil {
				result, err = recycleStorage(ctx, items, mygo.Shell.TrashItem)
			}
		}
		return func() {
			a.storage.cleaning = false
			if kind == "player" && err == nil {
				a.storage.message = locales.StoragePlayerCleaned()
			} else if kind != "player" {
				a.storage.message = locales.StorageMoved(fmt.Sprint(result.Count), storageBytes(result.Bytes))
			}
			if kind == "fonts" {
				a.previewRevision++
				a.previewPending = true
				a.reloadFonts()
			}
			a.refreshStorage()
		}, err
	})
}
