package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const repositoryURL = "https://github.com/OUBIGFA/OneSub"

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	updateChecking
	updateCurrent
	updateAvailable
	updateInstallerAvailable
	updateInstalling
	updateInstalled
	updateMissing
	updateFailed
	updateCancelled
)

// MyGo owns downloading, signature verification and replacement. This state
// only coordinates the native settings page with the workbench task owner.
type appUpdates struct {
	phase          updatePhase
	productVersion string
	enabled        bool
	release        *mygo.Update
	installer      *installerRelease
	failure        string
	downloaded     int64
	total          int64
	automatic      bool
	ctx            context.Context
	stop           context.CancelFunc
}

// Product and installer versions stay stable between releases. MyGo's
// numeric version comparison uses a fourth component to order signed builds.
// A +build suffix is ignored and would strand same-product-version updates.
func orderedUpdateVersion(product, build string) string {
	if len(build) == 14 {
		if _, err := strconv.ParseUint(build, 10, 64); err == nil {
			return product + "." + build
		}
	}
	return product
}

func (a *NativeApp) applyNetworkProxy() {
	client, err := a.settings.NetworkProxy.HTTPClient(0)
	if err != nil {
		client = settings.ErrorClient(err)
	}
	updater.SetHTTPClient(client)
}

func (a *NativeApp) startUpdates() {
	a.applyNetworkProxy()
	a.updates.productVersion = mygo.App.Version()
	mygo.App.SetVersion(orderedUpdateVersion(a.updates.productVersion, BuildNumber))
	a.updates.enabled = mygo.Updater.Enabled()
	a.updates.ctx, a.updates.stop = context.WithCancel(context.Background())
	mygo.App.OnQuit(a.updates.stop)
	if !a.updates.enabled {
		return
	}
	// Only the UI thread reads preferences. Closing to tray keeps this timer;
	// an actual exit cancels it, without a persistent updater or restart job.
	go scheduleUpdateChecks(a.updates.ctx, 10*time.Second, 24*time.Hour, func() {
		a.update(func() {
			if a.settings.AutoUpdate && !a.settingsError {
				a.checkUpdates()
			}
		})
	})
}

func scheduleUpdateChecks(ctx context.Context, delay, interval time.Duration, check func()) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if ctx.Err() != nil {
				return
			}
			check()
			timer.Reset(interval)
		}
	}
}

func (a *NativeApp) checkUpdates() {
	if !a.updates.enabled || a.settingsError {
		return
	}
	if a.updates.phase == updateChecking || a.updates.phase == updateInstalling || a.updates.phase == updateInstalled {
		return
	}
	a.updates.phase, a.updates.failure = updateChecking, ""
	a.updates.release = nil
	a.updates.installer = nil
	product := a.updates.productVersion
	proxySettings := a.settings.NetworkProxy
	ctx, cancel := context.WithTimeout(a.updates.ctx, 45*time.Second)
	go func() {
		defer cancel()
		release, err := mygo.Updater.Check(ctx)
		// Public releases currently contain only the installer. A missing
		// signed feed must not hide a newer, manually installable version.
		if missingUpdateFeed(err) {
			client, clientErr := proxySettings.HTTPClient(30 * time.Second)
			if clientErr != nil {
				a.update(func() { a.completeInstallerCheck(nil, clientErr) })
				return
			}
			installer, checkErr := checkInstallerRelease(ctx, client, product)
			a.update(func() { a.completeInstallerCheck(installer, checkErr) })
			return
		}
		a.update(func() { a.completeUpdateCheck(release, err) })
	}()
}

func missingUpdateFeed(err error) bool {
	// MyGo exposes HTTP status in its error text, not a typed error.
	return err != nil && strings.HasSuffix(err.Error(), ": 404 Not Found")
}

func (a *NativeApp) completeInstallerCheck(installer *installerRelease, err error) {
	a.completeUpdateCheck(nil, err)
	if errors.Is(err, errNoPublishedInstaller) {
		a.updates.phase = updateMissing
	} else if err == nil && installer != nil {
		a.updates.installer, a.updates.phase = installer, updateInstallerAvailable
	}
}

func (a *NativeApp) completeUpdateCheck(release *mygo.Update, err error) {
	a.updates.release, a.updates.failure = release, ""
	a.updates.installer = nil
	switch {
	case errors.Is(err, context.Canceled):
		a.updates.phase = updateCancelled
	case err != nil:
		a.updates.phase, a.updates.failure = updateFailed, err.Error()
		// A missing release/manifest is not evidence of being up to date.
		if missingUpdateFeed(err) {
			a.updates.phase = updateMissing
		}
	case release == nil:
		a.updates.phase = updateCurrent
	default:
		a.updates.phase = updateAvailable
		a.installAutomaticUpdate()
	}
}

func (a *NativeApp) automaticUpdateReady() bool {
	return a.updates.enabled && a.updates.phase == updateAvailable && a.updates.release != nil &&
		a.settings.AutoUpdate && !a.settingsError && !a.anyTaskRunning() && !a.quitAfterTask && !a.hasActiveModelDownloads()
}

func (a *NativeApp) installAutomaticUpdate() {
	if a.automaticUpdateReady() {
		a.installUpdate(true)
	}
}

func (a *NativeApp) installUpdate(automatic bool) {
	if a.anyTaskRunning() || a.updates.release == nil || a.updates.phase == updateInstalling || a.updates.phase == updateInstalled || a.settingsError {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	release := a.updates.release
	a.updates.phase, a.updates.automatic = updateInstalling, automatic
	a.updates.downloaded, a.updates.total, a.updates.failure = 0, 0, ""
	// Use the existing cancellable task owner: no worker starts against
	// resources while MyGo replaces them, and pending work finishes first.
	a.run(locales.AboutInstallUpdate(), func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
		defer cancel()
		err := release.Install(ctx, func(done, total int64) {
			a.update(func() { a.updates.downloaded, a.updates.total = done, total })
		})
		if err != nil {
			a.update(func() {
				a.updates.phase, a.updates.failure = updateFailed, err.Error()
				if errors.Is(err, context.Canceled) {
					a.updates.phase = updateCancelled
				}
			})
			if errors.Is(err, context.Canceled) {
				return nil, err
			}
			return nil, fmt.Errorf("%s: %w", locales.AboutInstallFailed(), err)
		}
		return func() {
			a.updates.phase = updateInstalled
			a.status = locales.AboutUpdateInstalled()
			// Do not relaunch: the current project, unsaved subtitles and
			// normal exit guards remain under the user's control.
		}, nil
	})
}

func (a *NativeApp) automaticUpdatesChanged() {
	a.saveSettings()
	if !a.settings.AutoUpdate {
		if a.updates.phase == updateInstalling && a.updates.automatic && a.cancel != nil {
			a.cancel()
		}
		return
	}
	if a.updates.phase == updateAvailable {
		a.installAutomaticUpdate()
	} else {
		a.checkUpdates()
	}
}

func (a *NativeApp) updateStatus() string {
	if !a.updates.enabled {
		return locales.AboutUpdatesUnavailable()
	}
	switch a.updates.phase {
	case updateChecking:
		return locales.AboutChecking()
	case updateCurrent:
		return locales.AboutUpToDate()
	case updateAvailable:
		if a.settings.AutoUpdate && a.anyTaskRunning() {
			return locales.AboutUpdateWaiting()
		}
		return locales.AboutUpdateAvailable()
	case updateInstallerAvailable:
		return locales.AboutInstallerAvailable(a.updates.installer.Version)
	case updateInstalling:
		if a.updates.total > 0 && a.updates.downloaded >= a.updates.total {
			return locales.AboutVerifyingUpdate()
		}
		return locales.AboutDownloadingUpdate()
	case updateInstalled:
		return locales.AboutUpdateInstalled()
	case updateMissing:
		return locales.AboutNoUpdatePackage()
	case updateFailed:
		if a.updates.release != nil {
			return locales.AboutInstallFailed()
		}
		return locales.AboutCheckFailed()
	case updateCancelled:
		return locales.AboutUpdateCancelled()
	}
	return ""
}

// Decode the embedded product artwork once; About uses the same logo as the
// installer and tray rather than introducing a separate decorative mark.
var aboutLogo = sync.OnceValue(func() *ui.Bitmap {
	logo, err := ui.DecodeBitmap(appLogo)
	if err != nil {
		panic(err)
	}
	return logo
})

// About uses the flat groups and full-width rows of every other settings
// page: labels on the left, actions on the right, hairlines between rows and
// no bordered cards. Update states share geometry.
func (a *NativeApp) aboutSettingsView() {
	c := ui.Current()
	ui.Column().Style(s.Gap(em(sectionGap))).Children(func() {
		settingsSurface(func() {
			ui.Row().Style(s.Gap(em(16)), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Image(aboutLogo()).Fit(ui.Contain).Label("OneSub").Style(s.Width(em(48)), s.Height(em(48)))
				ui.Row().Style(s.Gap(em(12)), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
					designHeading("OneSub", titleSize, 2)
					if version := a.updates.productVersion; version != "" {
						metaPill(version, pillNeutral).Label(locales.AboutVersion(version)).Tooltip(locales.AboutVersion(version))
					}
				})
				ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					icon("github").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Link(repositoryURL, repositoryURL).Style(s.SingleLine(true), s.MinWidth(0))
				})
			})
		})
		settingsGroup(locales.AboutUpdates(), func() {
			settingsListSurface(func() {
				ui.Row().Style(s.Gap(em(24)), s.Padding(em(8), 0), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(em(48)), s.Gap(em(8)), s.Justify(s.Center)).Label(locales.AboutUpdateStatus()).Children(func() {
						muted(a.updateStatus()).Tooltip(a.updates.failure)
						if a.updates.phase == updateInstalling && a.updates.total > 0 && a.updates.downloaded < a.updates.total {
							ui.Row().Style(s.Gap(em(12)), s.Align(s.Center)).Children(func() {
								fraction := float64(a.updates.downloaded) / float64(a.updates.total)
								lobeProgress(fraction).Style(s.Grow(1)).Label(locales.AboutUpdateProgress())
								ui.Text(locales.Percent(100*fraction)).Style(s.FontFeatures("tnum"), s.NoShrink(true))
							})
						}
					})
					selected := 0
					if a.updates.release != nil && a.updates.phase != updateInstalling && a.updates.phase != updateInstalled {
						selected = 1
					}
					if a.updates.phase == updateInstallerAvailable {
						selected = 2
					}
					stableVariants(selected, func() {
						iconButton(locales.AboutCheckUpdates(), "rotate-cw").Style(s.AlignSelf(s.End)).Disabled(!a.updates.enabled || a.settingsError || a.updates.phase == updateChecking || a.updates.phase == updateInstalling || a.updates.phase == updateInstalled).OnClick(viewAction(a.checkUpdates))
					}, func() {
						stylePrimaryDisabled(primaryIconButton(locales.AboutInstallUpdate(), "download").Style(s.AlignSelf(s.End)), a.busy || a.settingsError).OnClick(viewAction(func() { a.installUpdate(false) }))
					}, func() {
						primaryIconButton(locales.AboutDownloadInstaller(), "download").Style(s.AlignSelf(s.End)).OnClick(viewAction(func() {
							c.OpenURL(a.updates.installer.URL)
						}))
					}).Style(s.NoShrink(true))
				})
				separator()
				ui.Field(locales.AboutAutoUpdate(), func() {
					switchControl(&a.settings.AutoUpdate).Label(locales.AboutAutoUpdate()).Disabled(a.settingsError).OnChange(viewAction(a.automaticUpdatesChanged))
				}).Style(s.Direction(s.Horizontal), s.Justify(s.SpaceBetween), s.Gap(em(24)), s.Padding(em(8), 0), s.MinHeight(em(48)), s.Align(s.Center))
			})
		})
	})
}
