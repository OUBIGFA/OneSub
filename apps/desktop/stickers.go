package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

// A sticker is an emoji or a Lucide icon drawn once to a transparent picture
// and placed on V2 as a still clip, so it moves, scales, fades and animates
// with the clip controls and exports with the picture.
type stickerItem struct {
	key, name, keywords string
	emoji               string
	icon                func() *ui.SVG
}

var stickerEmojis = []stickerItem{
	{emoji: "😀", keywords: "smile happy grin 笑 开心"}, {emoji: "😂", keywords: "laugh tears lol 笑哭 哈哈"}, {emoji: "😍", keywords: "love eyes 喜欢 爱"},
	{emoji: "🤔", keywords: "think hmm 思考 疑问"}, {emoji: "😮", keywords: "wow surprise 惊讶 哇"}, {emoji: "😎", keywords: "cool sunglasses 酷"},
	{emoji: "😭", keywords: "cry sad 哭 难过"}, {emoji: "😡", keywords: "angry mad 生气"}, {emoji: "🥳", keywords: "party celebrate 庆祝"},
	{emoji: "👍", keywords: "thumbs up like good 赞 好"}, {emoji: "👎", keywords: "thumbs down bad 差 踩"}, {emoji: "👏", keywords: "clap applause 鼓掌"},
	{emoji: "🙏", keywords: "thanks please pray 谢谢 拜托"}, {emoji: "👉", keywords: "point right 指向 右"}, {emoji: "👇", keywords: "point down 指向 下"},
	{emoji: "✅", keywords: "check done yes 完成 对"}, {emoji: "❌", keywords: "cross no wrong 错 否"}, {emoji: "⚠️", keywords: "warning caution 警告 注意"},
	{emoji: "❗", keywords: "exclamation important 重要 感叹"}, {emoji: "❓", keywords: "question 问号 问题"}, {emoji: "💡", keywords: "idea tip bulb 灵感 提示"},
	{emoji: "🔥", keywords: "fire hot 火 热门"}, {emoji: "✨", keywords: "sparkles magic 闪光"}, {emoji: "⭐", keywords: "star 星 收藏"},
	{emoji: "❤️", keywords: "heart love 爱心"}, {emoji: "💯", keywords: "hundred perfect 满分"}, {emoji: "🎉", keywords: "tada party 庆祝 礼花"},
	{emoji: "🚀", keywords: "rocket launch fast 火箭 上线"}, {emoji: "📌", keywords: "pin note 置顶 图钉"}, {emoji: "🎯", keywords: "target goal 目标"},
	{emoji: "⏰", keywords: "clock time alarm 时间 闹钟"}, {emoji: "📈", keywords: "chart growth up 增长 上涨"}, {emoji: "💰", keywords: "money 钱 收益"},
	{emoji: "🎵", keywords: "music note 音乐"}, {emoji: "📷", keywords: "camera photo 相机 拍照"}, {emoji: "💻", keywords: "laptop computer 电脑"},
}

var stickerIcons = []stickerItem{
	{key: "star", icon: lucide.Star, keywords: "star 星"}, {key: "heart", icon: lucide.Heart, keywords: "heart love 爱心"}, {key: "thumbs-up", icon: lucide.ThumbsUp, keywords: "like good 赞"},
	{key: "check", icon: lucide.Check, keywords: "check done 对 完成"}, {key: "x", icon: lucide.X, keywords: "close no 错"}, {key: "circle-check", icon: lucide.CircleCheck, keywords: "check ok 完成"},
	{key: "circle-x", icon: lucide.CircleX, keywords: "error wrong 错误"}, {key: "circle-help", icon: lucide.CircleHelp, keywords: "question help 问题"}, {key: "info", icon: lucide.Info, keywords: "info 信息 提示"},
	{key: "triangle-alert", icon: lucide.TriangleAlert, keywords: "warning 警告 注意"}, {key: "arrow-right", icon: lucide.ArrowRight, keywords: "arrow right 箭头 右"}, {key: "arrow-left", icon: lucide.ArrowLeft, keywords: "arrow left 箭头 左"},
	{key: "arrow-up", icon: lucide.ArrowUp, keywords: "arrow up 箭头 上"}, {key: "arrow-down", icon: lucide.ArrowDown, keywords: "arrow down 箭头 下"}, {key: "mouse-pointer", icon: lucide.MousePointer2, keywords: "cursor pointer 鼠标 光标"},
	{key: "mouse-click", icon: lucide.MousePointerClick, keywords: "click 点击"}, {key: "hand", icon: lucide.Hand, keywords: "hand 手"}, {key: "sparkles", icon: lucide.Sparkles, keywords: "sparkles magic ai 闪光"},
	{key: "flame", icon: lucide.Flame, keywords: "fire hot 火 热门"}, {key: "zap", icon: lucide.Zap, keywords: "fast power 闪电 快速"}, {key: "lightbulb", icon: lucide.Lightbulb, keywords: "idea tip 灵感"},
	{key: "bell", icon: lucide.Bell, keywords: "notify subscribe 铃铛 订阅"}, {key: "message", icon: lucide.MessageCircle, keywords: "comment chat 评论 消息"}, {key: "megaphone", icon: lucide.Megaphone, keywords: "announce 公告 喇叭"},
	{key: "bookmark", icon: lucide.Bookmark, keywords: "save bookmark 收藏"}, {key: "flag", icon: lucide.Flag, keywords: "flag 旗帜"}, {key: "pin", icon: lucide.Pin, keywords: "pin 图钉 置顶"},
	{key: "map-pin", icon: lucide.MapPin, keywords: "location 位置 地点"}, {key: "target", icon: lucide.Target, keywords: "target goal 目标"}, {key: "trophy", icon: lucide.Trophy, keywords: "win award 奖杯"},
	{key: "crown", icon: lucide.Crown, keywords: "king vip 皇冠"}, {key: "rocket", icon: lucide.Rocket, keywords: "launch 火箭"}, {key: "gift", icon: lucide.Gift, keywords: "gift 礼物"},
	{key: "party", icon: lucide.PartyPopper, keywords: "party celebrate 庆祝"}, {key: "clock", icon: lucide.Clock, keywords: "time 时间"}, {key: "calendar", icon: lucide.Calendar, keywords: "date 日期 日历"},
	{key: "search", icon: lucide.Search, keywords: "search 搜索"}, {key: "settings", icon: lucide.Settings, keywords: "settings 设置"}, {key: "download", icon: lucide.Download, keywords: "download 下载"},
	{key: "share", icon: lucide.Share2, keywords: "share 分享"}, {key: "eye", icon: lucide.Eye, keywords: "view 查看 眼睛"}, {key: "lock", icon: lucide.Lock, keywords: "lock secure 锁 安全"},
	{key: "keyboard", icon: lucide.Keyboard, keywords: "keyboard 键盘"}, {key: "monitor", icon: lucide.Monitor, keywords: "screen 屏幕"}, {key: "smartphone", icon: lucide.Smartphone, keywords: "phone mobile 手机"},
	{key: "mic", icon: lucide.Mic, keywords: "mic voice 麦克风"}, {key: "play", icon: lucide.Play, keywords: "play 播放"}, {key: "code", icon: lucide.Code, keywords: "code 代码"},
}

var stickerInks = []string{"#FFFFFF", "#FFD60A", "#FB7185", "#38BDF8", "#4ADE80", "#111827"}

type stickerState struct {
	view  int // 0 titles, 1 stickers
	query string
	ink   string
}

func stickerMatches(item stickerItem, query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	return query == "" || strings.Contains(strings.ToLower(item.keywords+" "+item.key), query)
}

// addSticker draws the sticker, makes its still clip and places it on V2
// at the playhead: three seconds long, a quarter of the frame, upper right.
func (a *NativeApp) addSticker(item stickerItem) {
	p := &a.production
	if a.editActionBusy() || p.node(p.sequence) == nil || a.ffmpeg == "" {
		return
	}
	ink := a.production.stickers.ink
	if ink == "" {
		ink = stickerInks[0]
	}
	name, key := item.emoji, "emoji-"+item.emoji
	var img image.Image
	if item.icon != nil {
		c := style.Hex(ink)
		name, key = item.key, "icon-"+item.key+"-"+ink
		img = iconImage(item.icon(), 512, color.NRGBA{c.R, c.G, c.B, 255})
	} else {
		img = emojiImage(item.emoji, 512)
	}
	sum := sha256.Sum256([]byte(key))
	png := filepath.Join(a.dataRoot, "cache", "worker", "stickers", fmt.Sprintf("%x.png", sum[:10]))
	ff, probe, stills := a.ffmpeg, a.probe, filepath.Join(a.dataRoot, "cache", "worker", "stills")
	a.runEdit(locales.StudioAddSticker(), func(ctx context.Context) (func(), error) {
		if _, err := os.Stat(png); err != nil {
			if err = savePNG(png, img); err != nil {
				return nil, err
			}
		}
		return a.overlayWork(ctx, ff, probe, stills, png, name, 3*time.Second, 0.25, 0.32, -0.28)
	})
}

// overlayWork makes a still clip from a picture; its result places the clip
// on V2 at the playhead, scaled and moved, as one undo step.
func (a *NativeApp) overlayWork(ctx context.Context, ff, probe, stills, picture, name string, length time.Duration, scale, posX, posY float64) (func(), error) {
	clip, err := stillClip(ctx, ff, stills, picture)
	if err != nil {
		return nil, err
	}
	info, err := media.Probe(ctx, probe, clip)
	if err != nil {
		return nil, err
	}
	return func() { a.placeOverlay(clip, name, info, length, scale, posX, posY) }, nil
}

func (a *NativeApp) placeOverlay(path, name string, info media.Info, length time.Duration, scale, posX, posY float64) {
	p := &a.production
	id := p.mediaNodeFor(path)
	p.node(id).Name = name
	p.recordAsset(id, path, info)
	m := p.assets[id]
	m.markIn, m.markOut = 0, min(length.Milliseconds(), m.length)
	before, count := len(p.undo), len(p.clips)
	p.place(id, 1, p.playhead)
	if len(p.clips) == count {
		return
	}
	cl := &p.clips[len(p.clips)-1]
	extra := clipExtra(cl)
	extra.Scale, extra.PosX, extra.PosY = scale, posX, posY
	cl.Extra = extra
	p.commitSequence()
	// Placing and moving the picture is one step to undo.
	if len(p.undo) == before+2 {
		p.undo = p.undo[:before+1]
	}
	m.markIn, m.markOut = 0, 0
}

// mediaNodeFor is the media node of a file, made without changing the
// node graph's selection or targets when there is none.
func (p *productionState) mediaNodeFor(path string) string {
	for _, n := range p.graph.Nodes {
		if n.Kind == "media" && n.Path == path {
			return n.ID
		}
	}
	selected, targets := p.selected, p.graph.Targets
	p.add("media")
	id := p.selected
	p.node(id).Path = path
	p.selectNode(selected)
	p.graph.Targets = targets
	return id
}

func (a *NativeApp) stickerLibrary(look studio, panelW float32) {
	p := &a.production
	s := &p.stickers

	disabled := a.editActionBusy() || p.node(p.sequence) == nil
	ui.Column().Style(style.Padding(em(4), em(12), em(8), em(12)), style.Gap(em(8)), style.NoShrink(true)).Children(func() {
		lobeSearchField(&s.query, func() {}).Placeholder(locales.StudioSearchStickers()).Label(locales.StudioSearchStickers())
		ui.Row().Style(style.Gap(em(6)), style.Align(style.Center)).Children(func() {
			muted(locales.StudioStickerInk()).Style(style.FontSize(em(captionSize)), style.Grow(1), style.MinWidth(0))
			for _, hex := range stickerInks {
				chosen := strings.EqualFold(s.ink, hex) || s.ink == "" && hex == stickerInks[0]
				sw := ui.ButtonBase().Key("ink-"+hex).Style(style.Width(em(22)), style.Height(em(22)), style.Radius(em(6)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(hex).OnClick(viewAction(func() { s.ink = hex }))
				if chosen {
					sw.Style(style.BorderWidth(2), style.BorderColor(style.Palette.Accent))
				} else {
					sw.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
				}
				sw.Children(func() {
					ui.Box().Style(style.Width(em(12)), style.Height(em(12)), style.Radius(em(6)), style.Background(style.Hex(hex)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.6)))
				})
			}
		})
	})
	columns := []style.Track{}
	for range max(4, int(panelW/em(56))) {
		columns = append(columns, style.Fr(1))
	}
	ink := s.ink
	if ink == "" {
		ink = stickerInks[0]
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Box().Style(style.Columns(style.Tracks(columns...))).Style(style.Gap(em(6)), style.Padding(em(4), em(12)+scrollbarLane(), em(12), em(12))).Children(func() {
			tile := func(key, label string, face func(), item stickerItem) {
				// Faces sit on the dark stage the library cards use, so a white
				// icon shows as it will over footage.
				b := ui.ButtonBase().Key(key).Style(style.AspectRatio(1), style.Radius(em(8)), style.Background(style.RGB(28, 30, 36)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(locales.StudioAddStickerNamed(label)).Tooltip(label).Disabled(disabled).OnClick(viewAction(func() { a.addSticker(item) }))
				if !disabled {
					b.Style(style.Hover(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)))
				}
				b.Children(face)
			}
			for _, item := range stickerEmojis {
				if stickerMatches(item, s.query) {
					tile("e-"+item.emoji, item.emoji, func() { ui.Text(item.emoji).Style(style.FontSize(em(24)), style.SingleLine(true)) }, item)
				}
			}
			for _, item := range stickerIcons {
				if stickerMatches(item, s.query) {
					tile("i-"+item.key, item.key, func() {
						ui.Icon(item.icon()).Style(style.Width(em(24)), style.Height(em(24)), style.TextColor(style.Hex(ink)))
					}, item)
				}
			}
		})
	})
}
