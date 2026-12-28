package main

import (
	"fmt"
	"image"
	"math"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSmartSplitToolsStartCollapsedAndExpandInToolbar(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{320, 800, 1800} {
				t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
					a := storeApp(t, subtitle.Cue{ID: "long", Text: "这是一条足够长的字幕，用来核对智能拆分的入口、下拉菜单和前后定位按钮。", EndMs: 15000})
					tt := settled(t, a.subtitlesView, width, 800)
					button, found := tt.Find(locales.ReadingTools())
					glyph, iconFound := tt.Find(locales.A11yIconOf(locales.ReadingTools()))
					if !found || !iconFound || button.W <= button.H || glyph.W <= 0 || button.X+button.W > float32(width) {
						t.Fatal("collapsed smart split must show its full label and icon", button, glyph)
					}
					for _, label := range []string{locales.ReadingSplitCount(1), locales.ReadingIssueType(), locales.ReadingPrevious(), locales.ReadingNext()} {
						if _, shown := tt.Find(label); shown {
							t.Fatal("reading tool is visible before expansion", label)
						}
					}
					if err := tt.Click(locales.ReadingTools()); err != nil {
						t.Fatal(err)
					}
					for _, label := range []string{locales.ReadingSplitCount(1), locales.ReadingIssueType(), locales.ReadingPrevious(), locales.ReadingNext(), locales.ReadingToolsCollapse()} {
						box, shown := tt.Find(label)
						if !shown || box.X < 0 || box.X+box.W > float32(width)+1 {
							t.Fatal("expanded tool is missing or clipped", label, box)
						}
					}
					// Native accessibility treats the menu button as a leaf. Check
					// its real render children here, including the trailing chevron.
					label, labelFound := tt.Find(locales.ReadingLongCues())
					arrow, arrowFound := tt.Find(locales.A11yIconOf(locales.ReadingLongCues()))
					if width == 1800 && !labelFound || !arrowFound || arrow.W <= 0 || labelFound && arrow.X < label.X+label.W {
						t.Fatal("reading category lost its trailing native chevron", label, arrow)
					}
					if err := tt.Click(locales.ReadingIssueType()); err != nil {
						t.Fatal(err)
					}
					if err := choosePopup(tt, locales.ReadingViewLong(1)); err != nil {
						t.Fatal("expanded category menu is unavailable", err)
					}
					if err := tt.Click(locales.ReadingToolsCollapse()); err != nil {
						t.Fatal(err)
					}
					if _, shown := tt.Find(locales.ReadingTools()); !shown {
						t.Fatal("cannot collapse the tools again")
					}
					if _, shown := tt.Find(locales.ReadingNext()); shown {
						t.Fatal("navigation remained after collapse")
					}
					tt.SetPreferences(ui.Preferences{TextScale: 2, ReduceMotion: true})
					button, found = tt.Find(locales.ReadingTools())
					if !found || button.W <= button.H || button.X < 0 || button.X+button.W > float32(width)+1 {
						t.Fatal("large text clipped the folded label and icon", button)
					}
				})
			}
		})
	}
}

// Empty tracks keep import and track navigation, without presenting disabled
// editing commands as useful next actions. Existing source data stays intact.
func TestSubtitleEmptyTrackShowsImportAndTrackNavigation(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		for _, state := range []string{"workbench", "empty-project", "optimized-mirror"} {
			for _, width := range []int{320, 640} {
				t.Run(fmt.Sprintf("%s/%s/%d", language, state, width), func(t *testing.T) {
					inLocale(t, language, func() {
						a := nativeForTest(t)
						switch state {
						case "empty-project":
							a = storeApp(t)
						case "optimized-mirror":
							a = storeApp(t, subtitle.Cue{ID: "a", Text: "Original subtitle", StartMs: 0, EndMs: 3000})
							a.changeSubtitleTab(1)
						}
						tt := settled(t, a.subtitlesView, width, 800)
						tools := []string{locales.SubtitleActionsMenu(), locales.ListLocate(), locales.TextReplacePeriods(), locales.TextStripTrailing(), locales.FindReplace(), locales.ListSearch(), locales.ReadingSplitCount(0), locales.ReadingIssueType(), locales.ReadingPrevious(), locales.ReadingNext(), locales.TranslationResults(), locales.ListSave(), locales.ListSaveAs()}
						for _, label := range []string{locales.ListImport(), locales.A11ySubtitleTabs()} {
							r, ok := tt.Find(label)
							if !ok || r.X < 0 || r.X+r.W > float32(width) || r.H <= 0 {
								t.Fatal("empty-track navigation clipped", label, r)
							}
						}
						for _, label := range tools {
							if _, ok := tt.Find(label); ok {
								t.Fatal("empty track presents an unavailable edit", label)
							}
						}
						captureRedesign(t, tt, "empty-toolbar-"+language+"-"+state)
					})
				})
			}
		}
	}
}

// Center the visible ink, not just the line box: the system font reserves
// unequal space above and below the glyphs even in a centered native row.
func TestLabeledToolbarButtonCentersVisibleIconAndText(t *testing.T) {
	nativeForTest(t) // load the production icon resources
	for _, label := range []string{"字幕列表操作", "Subtitle actions"} {
		for _, scale := range []float32{1, 1.5, 2} {
			t.Run(fmt.Sprintf("%s/%g", label, scale), func(t *testing.T) {
				tt := newViewTester(t, func() {
					ui.Toolbar(func() { iconButton(label, "ellipsis") }).Style(s.Padding(0))
				}, 600, 100)
				tt.SetPreferences(ui.Preferences{TextScale: scale})
				tt.Frame()
				button, _ := tt.Find(label)
				glyph, _ := tt.Find(locales.A11yIconOf(label))
				frame := tt.Image()
				inkCenter := func(r image.Rectangle) float64 {
					low, high := r.Max.Y, r.Min.Y
					for y := r.Min.Y; y < r.Max.Y; y++ {
						for x := r.Min.X; x < r.Max.X; x++ {
							pixel := frame.RGBAAt(x, y)
							if pixel.R < 128 && pixel.G < 128 && pixel.B < 128 {
								low, high = min(low, y), max(high, y)
							}
						}
					}
					if low > high {
						t.Fatal("button content was not rendered", r)
					}
					return float64(low+high) / 2
				}
				iconCenter := inkCenter(image.Rect(int(glyph.X), int(button.Y), int(math.Ceil(float64(glyph.X+glyph.W))), int(button.Y+button.H)))
				textCenter := inkCenter(image.Rect(int(math.Ceil(float64(glyph.X+glyph.W)))+1, int(button.Y), int(button.X+button.W), int(button.Y+button.H)))
				t.Logf("icon/text ink centers: %.1f / %.1f", iconCenter, textCenter)
				if math.Abs(iconCenter-textCenter) > 1 {
					t.Fatal("icon and label ink are not vertically centered", iconCenter, textCenter)
				}
			})
		}
	}
}

// Once subtitles exist, all edits are available through the compact menu.
func TestSubtitleToolbarFindReplaceBecomesAvailable(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "First subtitle", StartMs: 0, EndMs: 3000})
	tt := settled(t, a.subtitlesView, 640, 800)
	if err := tt.Click(locales.SubtitleActionsMenu()); err != nil {
		t.Fatal(err)
	}
	if err := choosePopup(tt, locales.FindReplace()); err != nil {
		t.Fatal(err)
	}
	if !a.findReplace.open {
		t.Fatal("Find and replace stayed disabled after loading subtitles")
	}
	// Translation checks stay visible and activate only when checks exist.
	a.translationCandidate = &translationCandidate{}
	publishTestEdit(tt)
	tt.Frame()
	if err := tt.Click(locales.TranslationResults()); err != nil || !a.translationReview {
		t.Fatal("translation checks stayed disabled after results arrived", err)
	}
}

func TestSubtitleActionsMenuIsIconOnly(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := storeApp(t, subtitle.Cue{ID: "a", Text: "First subtitle", StartMs: 0, EndMs: 3000})
			a.readingExpanded = true
			a.translationCandidate = &translationCandidate{}
			tt := settled(t, a.subtitlesView, 1800, 800)
			menu, ok := tt.Find(locales.SubtitleActionsMenu())
			if !ok || menu.W > menu.H+2 {
				t.Fatal("subtitle actions menu still shows its label", menu)
			}
			if _, ok := tt.Find(locales.A11yIconOf(locales.SubtitleActionsMenu())); !ok {
				t.Fatal("subtitle actions menu has no icon")
			}
			for _, label := range []string{locales.TextReplacePeriods(), locales.TextStripTrailing(), locales.FindReplace(), locales.RetranslateSelect(), locales.RetranslateCheckAll(), locales.ReadingSplitCount(0), locales.ReadingLongCues(), locales.TranslationResults()} {
				if box, ok := tt.Find(label); !ok || box.W < box.H*1.5 {
					t.Fatal("wide toolbar does not allocate space for the label", label, box)
				}
				if _, ok := tt.Find(locales.A11yIconOf(label)); !ok {
					t.Fatal("wide toolbar has no icon", label)
				}
			}
			for _, label := range []string{locales.ReadingPrevious(), locales.ReadingNext()} {
				if box, ok := tt.Find(label); !ok || box.W > box.H+2 {
					t.Fatal("navigation must remain icon-only", label)
				}
			}
			captureRedesign(t, tt, "subtitle-tools-wide-"+language)
			tt.Resize(320, 800)
			tt.Frame()
			for _, label := range []string{locales.SubtitleActionsMenu(), locales.FindReplace(), locales.RetranslateSelect(), locales.RetranslateCheckAll(), locales.TranslationResults()} {
				if box, ok := tt.Find(label); !ok || box.W > box.H+2 {
					t.Fatal("narrow toolbar must retain icon-only actions", label)
				}
			}
			captureRedesign(t, tt, "subtitle-tools-narrow-"+language)
		})
	}
}

// A normal middle pane must retain the most-used labels even when review
// and punctuation actions no longer fit with text. Check rendered geometry,
// because an icon's accessible name alone does not prove its label is visible.
func TestSubtitleToolbarKeepsPrimaryLabelsInNormalPanes(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, scale := range []float32{1, 1.5, 2} {
				for _, checked := range []bool{false, true} {
					for _, width := range []int{640, 900, 1100} {
						t.Run(fmt.Sprintf("%s/%g/%t/%d", language, scale, checked, width), func(t *testing.T) {
							a := draftApp(t)
							if checked {
								a.checkAllSubtitles()
								a.retranslation = &retranslationState{}
							}
							tt := newViewTester(t, func() {
								c := ui.Current()
								applyStudioTheme()
								cw := c.Size().Get().Width
								a.subtitleToolbar(cw, true)
							}, float32(float32(width)*scale), float32(180*scale))
							tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
							tt.SetDark(true)
							firstFrameSettled(t, tt, "toolbar-normal", func() {})
							for _, label := range []string{locales.FindReplace(), locales.ReadingTools()} {
								box, ok := tt.Find(label)
								// Bulk selection adds several controls. The new folded
								// entry keeps its requested full name; Find can use its
								// existing named icon in the smallest normal pane.
								mustShowText := label != locales.FindReplace() || !checked || width >= 900
								if !ok || mustShowText && box.W <= 32*scale {
									t.Fatal("primary action became icon-only too early", label, box)
								}
								if _, ok := tt.Find(locales.A11yIconOf(label)); !ok {
									t.Fatal("primary action lost its icon", label)
								}
							}
							edit, _ := tt.Find(locales.FindReplace())
							for _, control := range auditControls(tt) {
								r := control.Bounds
								if r.X < 0 || r.X+r.W > float32(width)*scale+.5 || r.Y+r.H/2 > edit.Y+edit.H/2+1 {
									t.Fatal("toolbar wrapped or clipped", control.Name, r, edit)
								}
							}
							captureRedesign(t, tt, fmt.Sprintf("toolbar-normal-%s-%g-%t-%d", language, scale, checked, width))
						})
					}
				}
			}
		})
	}
}

// The same production toolbar must spend its spare padding before hiding
// labels, including after selection adds controls and at larger text scales.
func TestSubtitleToolbarKeepsLabelsWhileTightening(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, scale := range []float32{1, 1.5, 2} {
				for _, checked := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%g/checked=%t", language, scale, checked), func(t *testing.T) {
						a := draftApp(t)
						a.readingExpanded = true
						a.translationCandidate = &translationCandidate{}
						if checked {
							a.checkAllSubtitles()
							a.retranslation = &retranslationState{}
						}
						labels := []string{locales.FindReplace(), locales.TranslationResults(), locales.ReadingSplitCount(0), locales.ReadingIssueType()}
						width := 1120
						if language == "en" {
							width = 1400
						}
						// Full-label density includes three menus; checked rows
						// also expose deletion. Narrow-pane tests cover icon fallback.
						width += 400
						if checked {
							width += 500
						}
						var previousWidth float32
						for _, w := range []int{width + 350, width} {
							tt := newViewTester(t, func() {
								c := ui.Current()
								applyStudioTheme()
								cw := c.Size().Get().Width
								a.subtitleToolbar(cw, true)
							}, float32(float32(w)*scale), float32(180*scale))
							tt.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
							firstFrameSettled(t, tt, "toolbar", func() {})
							edit, _ := tt.Find(locales.FindReplace())
							for _, label := range labels {
								r, ok := tt.Find(label)
								if !ok || r.W <= 32*scale {
									t.Fatalf("hid %q before using compact spacing at width %d", label, w)
								}
								if !ok || r.X+r.W > float32(w)*scale || math.Abs(float64(r.Y+r.H/2-edit.Y-edit.H/2)) > 1 {
									t.Fatal("second row wrapped or clipped", label, r, edit)
								}
							}
							find, _ := tt.Find(locales.FindReplace())
							if previousWidth != 0 && find.W >= previousWidth {
								t.Fatal("buttons did not tighten before hiding labels", previousWidth, find.W)
							}
							previousWidth = find.W
							captureRedesign(t, tt, fmt.Sprintf("toolbar-%s-%d-%g-%t", language, w, scale, checked))
						}
					})
				}
			}
		})
	}
}

func TestSubtitleToolbarGroupsDropdownsAndToolGroups(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, checked := range []bool{false, true} {
				for _, width := range []int{640, 900, 1800} {
					t.Run(fmt.Sprintf("%s/%t/%d", language, checked, width), func(t *testing.T) {
						a := draftApp(t)
						if checked {
							a.checkAllSubtitles()
						}
						tt := newViewTester(t, func() {
							c := ui.Current()
							applyStudioTheme()
							cw := c.Size().Get().Width
							a.subtitleToolbar(cw, true)
						}, float32(width), 200)
						firstFrameSettled(t, tt, "toolbar-groups", func() {})
						find, okFind := tt.Find(locales.FindReplace())
						space, okSpace := tt.Find(locales.TextAutoSpace())
						convert, okConvert := tt.Find(locales.ChineseConvert())
						short, okShort := tt.Find(locales.SubtitleSelectShort())
						selectAll, okSelectAll := tt.Find(locales.RetranslateCheckAll())
						split, okSplit := tt.Find(locales.ReadingTools())
						issues, okIssues := tt.Find(locales.SubtitleIssuesToggle())
						guide, okGuide := tt.Find(locales.SubtitleLengthGuideToggle())
						if !okFind || !okSpace || !okConvert || !okShort || !okSelectAll || !okSplit || !okIssues || !okGuide {
							t.Fatalf("missing toolbar control at width %d: find=%t space=%t convert=%t short=%t all=%t split=%t issues=%t guide=%t",
								width, okFind, okSpace, okConvert, okShort, okSelectAll, okSplit, okIssues, okGuide)
						}
						// Dropdown menus must stay adjacent between text-editing tools and batch selection.
						if !(find.X+find.W <= space.X && space.X+space.W <= convert.X && convert.X+convert.W <= short.X && short.X+short.W <= selectAll.X && selectAll.X+selectAll.W <= split.X && split.X+split.W <= issues.X && issues.X+issues.W <= guide.X) {
							t.Fatalf("unexpected tool group order at width %d: find=%v space=%v convert=%v short=%v all=%v split=%v issues=%v guide=%v",
								width, find, space, convert, short, selectAll, split, issues, guide)
						}
						for _, control := range auditControls(tt) {
							if control.Name == locales.ChineseConvert() || control.Name == locales.PunctuationWidth() || control.Name == locales.SubtitleSelectShort() {
								continue
							}
							r := control.Bounds
							if r.Y+r.H/2 >= convert.Y && r.Y+r.H/2 <= convert.Y+convert.H && r.X > convert.X && r.X < short.X {
								t.Fatalf("non-dropdown control %q sits between dropdown menus", control.Name)
							}
						}
					})
				}
			}
			// Row 1 must stay on a single horizontal row even in narrow English workbench panes.
			a := draftApp(t)
			tt := settled(t, func() {
				c := ui.Current()
				applyStudioTheme()
				cw := c.Size().Get().Width
				a.subtitleToolbar(cw, true)
			}, 460, 220)
			imp, _ := tt.Find(locales.ListImport())
			for _, label := range []string{locales.ProofreadingEnter(), locales.ListSearch(), locales.ListSave(), locales.ListSaveAs()} {
				r, ok := tt.Find(label)
				if !ok || math.Abs(float64(r.Y+r.H/2-imp.Y-imp.H/2)) > 1 {
					t.Fatalf("row 1 wrapped in %s at 460px: %s=%v import=%v", language, label, r, imp)
				}
			}
		})
	}
}
