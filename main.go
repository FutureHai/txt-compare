package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/singleinstance"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"txt-compare/internal/core"
)

//go:embed assets/window.png
var pngIcon []byte

const appVersion = "0.1.3"

func init() { runtime.LockOSThread() }
func (m *model) applyTheme() {
	m.colors(m.theme == 2 || m.theme == 0 && app.SystemAppearance() == app.AppearanceDark)
	app.SetNativeAppearance([]app.Appearance{app.AppearanceUnknown, app.AppearanceLight, app.AppearanceDark}[m.theme])
	m.wake.Invalidate()
}
func (m *model) setTheme(v int) {
	m.theme = v
	m.applyTheme()
	if m.writePreference("appearance", []byte(strconv.Itoa(v))) != nil {
		m.note = "无法保存主题偏好"
	}
}

// 菜单和窗口共用可用条件。macOS 只在条件变化时重建系统菜单。
type commandState struct {
	wrap                                                                                                                           bool
	canExport, canRefresh, ready, hasDiff, navigate, reading, stop, reload, restart, inline, writing, empty, canZoomIn, canZoomOut bool
	filtered                                                                                                                       [2]bool
	side, block                                                                                                                    [2]bool
}

func (m *model) commandState() commandState {
	s := commandState{wrap: m.wrap, ready: m.result != nil, hasDiff: m.hasOverview(), navigate: m.canNavigate(), stop: m.cancelCompare != nil, inline: m.inlineRow() >= 0, writing: m.writingCopy, empty: m.empty(), canZoomIn: m.font < maxFont, canZoomOut: m.font > minFont}
	s.canExport = s.ready && m.exporting == nil
	s.restart = true
	for i, d := range m.docs {
		s.side[i] = !d.empty()
		s.canRefresh = s.canRefresh || d.stale && d.path != "" && !d.busy
		s.reading = s.reading || d.doc != nil
		s.reload = s.reload || d.path != ""
		s.restart = s.restart && d.doc != nil && !d.stale && !d.busy
	}
	s.reload = s.reload && !m.docs[0].busy && !m.docs[1].busy
	if s.hasDiff && !s.writing && (m.mode == 1 || m.mode == 2) {
		for k := core.Edit; k <= core.End; k++ {
			if m.kindMask.Includes(k) && m.result.Counts[k] > 0 {
				s.filtered[0] = s.filtered[0] || k != core.Add
				s.filtered[1] = s.filtered[1] || k != core.Remove
			}
		}
	}
	if s.hasDiff && m.current >= 0 {
		r := m.row(m.result.Blocks[m.current])
		s.block = [2]bool{r.Line[0] > 0, r.Line[1] > 0}
	}
	return s
}
func (m *model) refreshMenu() {
	if m.native == nil {
		return
	}
	state := m.commandState()
	if state == m.menuState {
		return
	}
	m.menuState = state
	ui.After(func() {
		if err := m.native.SetMenuBar(m.commands()); err != nil {
			m.note = "无法更新系统菜单"
		}
	})
}

func (m *model) commands() []app.Menu {
	state := m.commandState()
	enabled := func(ok bool, name string, fn func(), char ...byte) app.MenuBarItem {
		it := app.MenuBarItem{Title: name, Disabled: !ok, OnSelect: func() gfx.EventResult {
			if ok && !m.overlay() {
				fn()
			}
			return handled
		}}
		if len(char) > 0 {
			it.Shortcut = keymap.Chord{Modifiers: gfx.ModifierMeta, Char: char[0]}
		}
		return it
	}
	item := func(name string, fn func(), char ...byte) app.MenuBarItem {
		return enabled(true, name, fn, char...)
	}
	view := app.Menu{Title: "视图"}
	for i, v := range modes {
		view.Items = append(view.Items, enabled(state.ready, v, func() { m.filter(i) }))
	}
	wrap := item("自动换行", m.toggleWrap)
	wrap.Checked = m.wrap
	view.Items = append(view.Items, enabled(state.ready, "差异类型…", m.editKinds), item("上下文行数…", m.editContextLines), wrap, item("显示空白与行结束符", func() { m.white = !m.white; m.saveReading() }), enabled(state.canZoomIn, "放大", func() { m.setFont(m.font + 1) }), enabled(state.canZoomOut, "缩小", func() { m.setFont(m.font - 1) }), item("重置正文大小", func() { m.setFont(defaultFont) }), item("恢复默认偏好", m.restorePreferences))
	return []app.Menu{
		{Title: "文件", Items: []app.MenuBarItem{
			item("打开文件…", func() { m.pick(-1) }, 'o'), item("打开左侧文件…", func() { m.pick(0) }), item("打开右侧文件…", func() { m.pick(1) }),
			enabled(state.canExport, "导出差异报告…", m.openReport),
			item("最近记录…", m.showHistory), item("重新打开上次比较", m.reopenLast),
			enabled(state.canRefresh, "重载已变化文件", m.reloadChanged), enabled(state.reload, "重载两侧", m.reloadBoth, 'r'), enabled(state.side[0], "清空左侧", func() { m.clearSide(0) }), enabled(state.side[1], "清空右侧", func() { m.clearSide(1) }), enabled(!state.empty, "清空全部", func() { m.clearSide(-1) }),
		}},
		{Title: "编辑", Items: []app.MenuBarItem{
			item("粘贴到左侧", func() { m.paste(0) }), item("粘贴到右侧", func() { m.paste(1) }),
			item("聚焦左侧原文", func() { m.focus = 0 }), item("聚焦右侧原文", func() { m.focus = 1 }), enabled(state.reading, "查找…", func() { m.startSearch(false) }, 'f'), enabled(state.reading, "定位到行…", func() { m.startSearch(true) }, 'g'),
		}},
		view,
		{Title: "比较", Items: []app.MenuBarItem{
			enabled(state.navigate, "上一个差异    Shift+F7", func() { m.next(-1) }),
			enabled(state.navigate, "下一个差异    F7", func() { m.next(1) }),
			enabled(state.navigate, "第一处差异", func() {
				if m.canNavigate() {
					m.jump(m.result.NextBlock(m.kindMask, -1, 1))
				}
			}),
			enabled(state.navigate, "最后一处差异", func() {
				if m.canNavigate() {
					m.jump(m.result.NextBlock(m.kindMask, -1, -1))
				}
			}),
			enabled(state.inline, "上一个行内差异    Shift+F8", func() { m.moveInline(m.inlineRow(), -1) }),
			enabled(state.inline, "下一个行内差异    F8", func() { m.moveInline(m.inlineRow(), 1) }),
			{Separator: true},
			enabled(!state.writing && state.block[0], copyNames[copyLeft], func() { m.copyDifference(m.current, copyLeft) }),
			enabled(!state.writing && state.block[1], copyNames[copyRight], func() { m.copyDifference(m.current, copyRight) }),
			enabled(!state.writing && (state.block[0] || state.block[1]), copyNames[copyBoth], func() { m.copyDifference(m.current, copyBoth) }),
			enabled(!state.writing && state.hasDiff, copyNames[copySummary], func() { m.copyDifference(m.current, copySummary) }),
			enabled(state.filtered[0], copyNames[copyFilteredLeft], func() { m.copyDifference(-1, copyFilteredLeft) }),
			enabled(state.filtered[1], copyNames[copyFilteredRight], func() { m.copyDifference(-1, copyFilteredRight) }),
			enabled(state.filtered[0] || state.filtered[1], copyNames[copyFilteredSummary], func() { m.copyDifference(-1, copyFilteredSummary) }),
			{Separator: true},
			enabled(state.stop, "停止比较", m.stopComparison), enabled(state.restart && !state.stop, "重新比较", m.compare),
		}},
		{Title: "工具", Items: []app.MenuBarItem{enabled(!state.empty, "交换左右文件", m.swap), item("忽略规则", func() { m.ruleOpen = true })}},
		{Title: "帮助", Items: []app.MenuBarItem{item("键盘快捷键", func() {
			m.infoTitle = "键盘快捷键"
			mod := "Ctrl"
			if runtime.GOOS == "darwin" {
				mod = "⌘"
			}
			m.info = strings.ReplaceAll("打开  @O     查找  @F     定位行  @G\n查找下一个  Enter     上一个  Shift+Enter\n查找结果翻页  Page Up / Page Down\n粘贴文本  @V     重载两侧  @R\n全选  @A     复制  @C     扩选  Shift + 方向键\n选到行首或行尾  Shift + Home / End\n展开菜单  ↓     选择  ↑ / ↓ 和 Enter\n正文展开折叠  Enter\n上一个差异  Shift+F7     下一个差异  F7\n行内差异  Shift+F8 / F8     正文菜单  Shift+F10\n切换焦点  Tab / Shift+Tab     关闭或停止比较  Esc\n缩放  @+ / @−     重置  @0", "@", mod)
		}), item("关于 Txt Compare", func() {
			m.infoTitle = "关于 Txt Compare"
			m.info = "Txt Compare  " + appVersion + "\n本地只读文本比较 · Go + ViVa"
		})}},
	}
}
func (m *model) menubar() {
	_, trailing := ui.TitlebarInsets()
	ui.Row().Height(32).FillWidth().PadX(8).PadRight(trailing).MovesWindow().Children(func() {
		for i, menu := range m.commands() {
			b := ui.Button(menu.Title).Ghost().Small()
			if m.menuFocus == i {
				b.RequestFocus()
				m.menuFocus = -1
			}
			if b.State().Focused {
				m.opener = &m.menus[i]
			}
			if b.Clicked() {
				m.menus[i] = !m.menus[i]
			}
			ui.Menu(b, &m.menus[i], func(list *ui.MenuItems) {
				for _, it := range menu.Items {
					if it.Separator {
						list.Separator()
						continue
					}
					if list.Item(it.Title).Checked(it.Checked).Disabled(it.Disabled).Clicked() {
						ui.After(func() { it.OnSelect() })
					}
				}
			})
		}
	})
}
func (m *model) config() app.Config {
	icon, e := png.Decode(bytes.NewReader(pngIcon))
	if e != nil {
		panic("图标损坏")
	}
	img := image.NewNRGBA(icon.Bounds())
	draw.Draw(img, img.Bounds(), icon, image.Point{}, draw.Src)
	// 窗口图标接收直通 RGBA，画布使用预乘 BGRA。
	mark := image.NewRGBA(img.Bounds())
	draw.Draw(mark, mark.Bounds(), img, image.Point{}, draw.Src)
	for j := 0; j < len(mark.Pix); j += 4 {
		mark.Pix[j], mark.Pix[j+2] = mark.Pix[j+2], mark.Pix[j]
	}
	m.logo = gfx.Bitmap{Pix: mark.Pix, Stride: img.Stride, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), ID: 1}
	cfg := app.Config{Title: "Txt Compare", Width: 1440, Height: 900, MinWidth: 720, MinHeight: 600, WindowMode: app.WindowCustomTitlebar, TitlebarHeight: 48, Icon: app.WindowIcon{Size: m.logo.Width, RGBA: img.Pix}, Invalidator: &m.wake, OnWake: m.drain, OnActivate: m.check, OnDeactivate: func() gfx.EventResult { m.stopDrag(); return gfx.EventResult{} }, OnShortcut: m.shortcut, OnKey: m.shortcut,
		OnFileDrop: func(e gfx.FileDropEvent) gfx.EventResult {
			if len(e.Paths) > 0 {
				m.accept(e.Paths)
			}
			return handled
		}}
	if runtime.GOOS == "linux" {
		cfg.WindowMode = app.WindowTitled
	}
	if runtime.GOOS == "windows" {
		cfg.TitlebarHeight = 32
	}
	cfg = desktop.Configure(ui.NewPage(ui.PageConfig{View: m.page, Theme: &m.palette}), cfg)
	// 原生输入框复制、剪切不经过窗口快捷键。只在确有选区时让旧摘要失效。
	provide := cfg.TextInput
	cfg.TextInput = func(ctx app.TextInputContext) *app.TextInput {
		field := provide(ctx)
		if field == nil || ctx.Secure || field.CopyOverride {
			return field
		}
		input := *field
		input.CopyOverride = true
		input.CopyText = func() string {
			if m.writingCopy {
				return ""
			}
			value, sel := field.State.Value, field.State.Selection
			if field.Editor != nil {
				value, sel = field.Editor.String(), app.TextRange(field.Editor.Selection())
			}
			if sel.Start == sel.End {
				return ""
			}
			runes := []rune(value)
			a, b := min(sel.Start, sel.End), max(sel.Start, sel.End)
			if a < 0 || b > len(runes) {
				return ""
			}
			m.cancelDifferenceCopy()
			return string(runes[a:b])
		}
		return &input
	}
	return cfg
}
func main() {
	if e := start(); e != nil {
		fmt.Fprintln(os.Stderr, "Txt Compare 无法启动，请检查桌面环境和单实例服务")
		os.Exit(1)
	}
}

// 后续启动请求来自单实例服务的后台线程，窗口和文件队列只能在事件线程更新。
func (m *model) claimInstance(id string, args []string, show func()) (*singleinstance.Instance, bool, error) {
	return singleinstance.SingleInstance(id, args, func(files singleinstance.Launch) {
		m.post(func() {
			show()
			req, err := launchRequest(files.Args)
			if err != nil {
				m.note = err.Error()
				return
			}
			m.open(req)
		})
	})
}

func start() error {
	initial, err := launchRequest(os.Args[1:])
	if err != nil {
		return err
	}
	m := newModel()
	var w *app.Window
	claim, primary, e := m.claimInstance("com.futurehai.txt-compare", initial.arguments(), func() { w.Show() })
	// 先解除投递阻塞，再等待单实例监听退出，避免退出时事件队列已满。
	defer claim.Close()
	defer m.shutdown()
	if e != nil || !primary {
		return e
	}
	return app.RunApplication(func(a *app.Application) error {
		if dir, err := os.UserConfigDir(); err == nil {
			m.loadPreferences(filepath.Join(dir, "com.futurehai.txt-compare"))
		} else {
			m.note = "无法读取用户配置目录"
		}
		m.applyTheme()
		stop := app.WatchSystemAppearance(func() {
			m.post(func() {
				if m.theme == 0 {
					m.applyTheme()
				}
			})
		})
		cfg := m.config()
		closed := cfg.OnClosed
		cfg.OnClosed = func() {
			stop()
			if closed != nil {
				closed()
			}
		}
		if runtime.GOOS == "darwin" {
			m.native = a
			m.menuState = m.commandState()
			if e := a.SetMenuBar(m.commands()); e != nil {
				return e
			}
		}
		w, e = a.OpenWindow(cfg, new(gfx.Canvas))
		if e != nil {
			return e
		}
		m.listenForFiles(a, w, initial)
		go m.watch()
		return nil
	})
}
