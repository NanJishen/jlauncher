package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// promptState 是窗口内的输入浮层：右键菜单里重命名、设参数、改快捷键、改图标、新建菜单 / 分类都用它。
// 不用系统对话框：mygo 没有文字输入的对话框，而且窗口内的浮层不会抢走启动器的焦点。
type promptState struct {
	title    string
	hint     string                  // 输入框下面的灰色说明
	value    string                  // 输入框里的内容（初始值）
	err      string                  // 校验失败的提示
	validate func(string) string     // 返回错误提示；空串表示通过
	onOK     func(string)            // 确认后调用（已校验）
	tryOK    func(string) string     // 可选：代替 onOK，返回非空串表示失败（输入浮层保持打开并显示它）
	browse   func(set func(string)) // 可选：“浏览”按钮；选好后调用 set 填入输入框
	focus    bool                    // 第一帧让输入框获得焦点
	id       int                     // 输入框的 key，每次打开不同，避免沿用上一次的编辑状态
}

// openPrompt 显示输入浮层。
func (a *launcher) openPrompt(p *promptState) {
	a.promptSeq++
	p.id, p.focus = a.promptSeq, true
	a.prompt = p
}

// confirmPrompt 校验并确认输入。放到 Update 里执行：确认动作会改动条目列表，不能在构建界面的过程中做。
func (a *launcher) confirmPrompt() {
	a.panel.Update(func() {
		p := a.prompt
		if p == nil {
			return
		}
		if p.validate != nil {
			if msg := p.validate(p.value); msg != "" {
				p.err = msg
				return
			}
		}
		if p.tryOK != nil {
			if msg := p.tryOK(p.value); msg != "" {
				p.err = msg
				return
			}
			a.prompt = nil
			return
		}
		a.prompt = nil
		p.onOK(p.value)
	})
}

// cancelPrompt 放弃输入。
func (a *launcher) cancelPrompt() { a.prompt = nil }

// promptKey 是输入框的按键处理：回车确认，Esc 取消，Tab 不让它把焦点移走。
func (a *launcher) promptKey(k ui.TextKey) bool {
	switch {
	case k.Mods == 0 && k.Key == ui.KeyEnter:
		a.confirmPrompt()
		return true
	case k.Mods == 0 && k.Key == ui.KeyEscape:
		a.cancelPrompt()
		return true
	case k.Key == ui.KeyTab:
		return true
	}
	return false
}

// nonEmpty 是“不能为空”的校验。
func nonEmpty(what string) func(string) string {
	return func(v string) string {
		if strings.TrimSpace(v) == "" {
			return what + "不能为空"
		}
		return ""
	}
}

var colError = ui.RGB(240, 98, 98) // 校验失败的提示色

// promptOverlay 把输入浮层画在最上层：整个窗口盖一层遮罩（点遮罩 = 取消），中间一张卡片。
func (a *launcher) promptOverlay(c *ui.Context) {
	p := a.prompt

	scrim := ui.Box(c).Absolute().Top(0).Left(0).Width(float32(a.winW)).Height(float32(a.winH)).
		Radius(14).Background(colScrim)
	if scrim.Clicked() { // 遮罩接收指针：点它取消，也不会点到下面的图标
		a.cancelPrompt()
		return
	}

	const edge, cardH = 10, 150
	cardW := min(a.winW-2*edge, 380)
	x := (a.winW - cardW) / 2
	y := max(edge, (a.winH-cardH)/2)

	card := ui.Column(c).Absolute().Top(float32(y)).Left(float32(x)).Width(float32(cardW)).
		Padding(16).Gap(10).Radius(14).Background(colWindow).Border(1, colMenuBorder).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.45))
	_ = card.Clicked() // 卡片接收指针：点卡片空白处不会算作点了遮罩
	card.Children(func() {
		ui.Text(c, p.title).FontSize(14).Bold().TextColor(colText)

		ui.Row(c).Height(36).AlignItems(ui.Center).Padding(0, 12).Radius(10).Background(colField).Children(func() {
			in := ui.TextInputBase(c.Key(p.id), &p.value).OnTextKey(a.promptKey)
			in.Grow(1).TextColor(colText).PlaceholderColor(colMuted)
			if p.focus { // 只有第一帧聚焦，其余时候不抢焦点
				in.AutoFocus()
				p.focus = false
			}
			if in.Changed() {
				p.err = ""
			}
		})

		switch {
		case p.err != "":
			ui.Text(c, p.err).FontSize(12).TextColor(colError)
		case p.hint != "":
			ui.Text(c, p.hint).FontSize(12).TextColor(colMuted)
		}

		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			if p.browse != nil {
				if a.promptButton(c, "浏览", false) {
					p.browse(func(v string) { p.value, p.err, p.id, p.focus = v, "", a.nextPromptID(), true })
				}
			}
			ui.Box(c).Grow(1)
			if a.promptButton(c, "取消", false) {
				a.cancelPrompt()
			}
			if a.promptButton(c, "确定", true) {
				a.confirmPrompt()
			}
		})
	})
}

// nextPromptID 换一个输入框 key：让输入框按新的 value 重建（浏览选好文件后把路径填进去）。
func (a *launcher) nextPromptID() int {
	a.promptSeq++
	return a.promptSeq
}

// promptButton 画一个文字按钮；被点击时返回 true。primary 的按钮文字是橙色。
func (a *launcher) promptButton(c *ui.Context, label string, primary bool) bool {
	b := ui.Row(c).Padding(6, 14).Radius(8).Background(colField).Center()
	col := colMuted
	if primary {
		col = colOrange
	}
	if b.Hovered() {
		col = colText
		if primary {
			col = colOrange
		}
	}
	b.TextColor(col)
	b.Children(func() { ui.Text(c, label).FontSize(13) })
	return b.Clicked()
}
