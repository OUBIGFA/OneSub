package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// startupRecoveryView makes the startup sentinel actionable. The guard only
// catches an exit before the first healthy frame, so the dialog stays small
// and offers the two useful next steps without changing the workbench state.
func (a *NativeApp) startupRecoveryView() {
	if !a.startup.dialogOpen {
		return
	}
	fixedDialogShell(&a.startup.dialogOpen, locales.StartupRecoveryTitle(), 600, 0, false, func() {
		ui.Text(locales.StartupRecoveryBody()).Style(s.LineHeight(1.5))
	}, func() {
		lobeButton(locales.StartupRecoveryLogs()).OnClick(viewAction(func() {
			_ = mygo.Shell.OpenPath(a.startup.logDir)
			a.startup.dialogOpen = false
			a.startup.previousCrash = false
		}))
		lobePrimaryButton(locales.StartupRecoveryContinue()).OnClick(viewAction(func() {
			a.startup.dialogOpen = false
			a.startup.previousCrash = false
		}))
	})
}
