package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// startupRecoveryView makes the startup sentinel actionable. The guard only
// catches an exit before the first healthy frame, so the dialog stays small
// and offers the two useful next steps without changing the workbench state.
func (a *NativeApp) startupRecoveryView(c *ui.Context) {
	if !a.startup.dialogOpen {
		return
	}
	fixedDialogShell(c, &a.startup.dialogOpen, locales.StartupRecoveryTitle(), 600, 0, false, func() {
		ui.Text(c, locales.StartupRecoveryBody()).LineHeight(1.5)
	}, func() {
		if lobeButton(c, locales.StartupRecoveryLogs()).Clicked() {
			_ = mygo.Shell.OpenPath(a.startup.logDir)
			a.startup.dialogOpen = false
			a.startup.previousCrash = false
		}
		if lobePrimaryButton(c, locales.StartupRecoveryContinue()).Clicked() {
			a.startup.dialogOpen = false
			a.startup.previousCrash = false
		}
	})
}
