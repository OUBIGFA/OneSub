package main

import (
	"fmt"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
	lobeFeedback "github.com/lobehub/lobe-mygo/pkg/feedback"
)

type pendingToast struct {
	ID, Title, Description string
	Type                   lobeFeedback.ToastType
	Timeout                time.Duration
	Action                 string
	OnAction               func()
}

func (a *NativeApp) notifyToast(t pendingToast) {
	a.toastSeq++
	if t.ID == "" {
		t.ID = fmt.Sprintf("onesub-toast-%d", a.toastSeq)
	}
	if t.Timeout == 0 {
		t.Timeout = 4 * time.Second
	}
	a.pendingToasts = append(a.pendingToasts, t)
}

func (a *NativeApp) notifyInfo(title string) {
	a.notifyToast(pendingToast{Title: title, Type: lobeFeedback.ToastInfo, Timeout: 3500 * time.Millisecond})
}

func (a *NativeApp) notifyUndo(title string, undo func()) {
	a.notifyToast(pendingToast{
		Title:    title,
		Type:     lobeFeedback.ToastInfo,
		Timeout:  6 * time.Second,
		Action:   locales.EditorUndo(),
		OnAction: undo,
	})
}

// notifyProjectUndo surfaces a reversible toast for a completed project mutation
// only while the project stays at the resulting revision.
func (a *NativeApp) notifyProjectUndo(title string) {
	if a.snapshot == nil {
		return
	}
	revision := a.snapshot.Revision
	a.notifyUndo(title, func() {
		if a.workbenchBusy() || a.store == nil || a.snapshot == nil || a.snapshot.Revision != revision {
			return
		}
		a.undo(false)
	})
}

func (a *NativeApp) toastHostView(c *ui.Context) {
	for _, t := range a.pendingToasts {
		lobeFeedback.ShowToast(c, lobeFeedback.ToastProps{
			ID:          t.ID,
			Title:       t.Title,
			Description: t.Description,
			Type:        t.Type,
			Timeout:     t.Timeout,
			Action:      t.Action,
			OnAction:    t.OnAction,
		})
	}
	a.pendingToasts = nil
	lobeFeedback.ToastHost(c, lobeFeedback.ToastHostProps{Placement: lobeFeedback.ToastBottomRight})
}
