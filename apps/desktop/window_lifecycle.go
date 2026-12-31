package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
)

func (a *NativeApp) requestExit() {
	if a.anyTaskRunning() || a.hasActiveModelDownloads() {
		go func() {
			result, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Title: locales.ExitTitle(), Message: locales.ExitTaskRunning(), Buttons: []string{locales.ExitWait(), locales.ExitCancelTask(), locales.ExitBack()}, CancelButton: 2})
			if err != nil {
				return
			}
			a.update(func() {
				switch result.Button {
				case 0:
					a.quitAfterTask = true
				case 1:
					a.quitAfterTask = true
					a.cancelAllWorkspaceTasks()
					a.cancelAllModelDownloads()
				}
			})
		}()
		return
	}
	a.commitProviderModelInput()
	if a.guardUnsaved(a.requestExit) {
		return
	}
	if err := a.flushWorkflow(); err != nil {
		a.showError("project-save", err.Error())
		return
	}
	a.stopOneBot()
	a.syncActiveOneBotSession()
	if a.oneBot.historyError != "" {
		a.showError("onebot", a.oneBot.historyError)
		return
	}
	if a.store != nil {
		if err := a.store.Close(); err != nil {
			a.showError("project", err.Error())
			return
		}
		a.store = nil
	}
	a.saveSettings()
	if a.updates.stop != nil {
		a.updates.stop()
	}
	if a.previewCancel != nil {
		a.previewCancel()
	}
	a.closePlayer()
	a.sound.midi.stopInputs()
	a.sound.engine.Close()
	a.production.closeProjectPreview()
	if a.liveIPC != nil {
		a.liveIPC.Close()
		a.liveIPC = nil
	}
	if a.renderQueue != nil {
		a.renderQueue.CancelAll()
	}
	a.startup.markHealthy()
	a.cancelAllModelDownloads()
	if a.tray != nil {
		a.tray.Destroy()
	}
	a.win.Destroy()
}
func (a *NativeApp) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: locales.TrayOpen(), Click: func(*mygo.MenuItem, *mygo.Window) { a.activate() }},
		mygo.Separator(),
		{Label: locales.TrayExit(), Click: func(*mygo.MenuItem, *mygo.Window) { a.requestExit(); a.refresh() }},
	})
}
func (a *NativeApp) makeTray() error {
	image, err := trayLogo(mygo.Screen.PrimaryDisplay().ScaleFactor)
	if err != nil {
		return err
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "onesub-main", Icon: image, ToolTip: "OneSub", Menu: a.trayMenu()})
	if err != nil {
		return err
	}
	a.tray = tray
	// Windows reports every left-button release, so a double click opens the
	// window as a single click does; the right button keeps the menu.
	tray.OnClick(a.activate)
	return nil
}

// activate is shared by second launches and the tray, including minimized windows.
func (a *NativeApp) activate() {
	if a.win == nil {
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	a.win.Focus()
}
