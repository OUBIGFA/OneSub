package main

import (
	"github.com/egoist/mygo/ui"
	lobeAction "github.com/lobehub/lobe-mygo/pkg/action"
)

// GoCut-inspired recessed segmented track with crisp elevated selection surface.
func segmentedFill(c *ui.Context, selected *int, labels ...string) ui.Element {
	look := studioColors(c)
	return lobeAction.Segmented(c, selected, labels, lobeAction.SegmentedProps{Block: true}).
		Padding(em(c, 3)).Radius(em(c, 8)).Background(look.well).Border(1, look.hairline)
}
