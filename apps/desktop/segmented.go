package main

import (
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
)

// Use Lobe's native block Segmented control defaults while keeping full-width
// radio selection, keyboard navigation and accessibility semantics intact.
func segmentedFill(c *ui.Context, selected *int, labels ...string) ui.Element {
	return lobeAction.Segmented(c, selected, labels, lobeAction.SegmentedProps{Block: true})
}
