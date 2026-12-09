package view

// 查找面板：非模态地悬浮在表格上方，打开时表格与其它控件仍可见可用。
// 主窗口与独立窗口共用 DataTable，因此两处的入口与面板完全一致。

import (
	"github.com/egoist/mygo/ui"
)

// searchButton 是工具栏里的查找入口，任何可显示为表格的数据集都可见。
func searchButton(c *ui.Context, app *App, l TableLayout) {
	b := ui.ButtonBase(c).Padding(4, 10).Radius(5).Border(1, ColLine)
	b.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
			ui.Icon(c, IconSearch).Size(12, 12).TextColor(ColAccent)
			ui.Text(c, "查找").FontSize(12).TextColor(ColDim).SingleLine()
		})
	})
	b.OnClick(func() {
		app.Search.Open = true
		app.invalidateUI()
	})
	_ = l
}

// searchPanel 画查找面板；它只占用自身高度，不遮挡分页与定位控件。
func searchPanel(c *ui.Context, app *App, l TableLayout) {
	if !app.Search.Open {
		return
	}
	box := ui.Column(c).Shrink(0).Padding(10, 20).Gap(8).Background(ColPanel2)
	box.Draw(func(p *ui.Painter, r ui.Rect) { Hairline(p, r, ColLine) })
	box.Children(func() {
		// 第一行：查找内容与查找/关闭按钮。
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "查找内容").FontSize(11.5).TextColor(ColDim).SingleLine()
			in := ui.TextInput(c, &app.Search.Text).Width(260).Font(FontMono).
				FontSize(12).Placeholder("输入要查找的文本").Label("查找内容输入")
			if app.Search.pendingFocus {
				in.Focus()
				app.Search.pendingFocus = false
			}
			in.OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyEnter:
					if k.Mods == 0 {
						app.Search.Text = k.Text()
						app.FindNext(l)
						return true
					}
				case ui.KeyEscape:
					if k.Mods == 0 {
						app.Search.Text = k.Text()
						app.Search.Open = false
						app.Search.pendingFocus = false
						app.invalidateUI()
						return true
					}
				}
				return false
			})
			searchRadio(c, app, "向前", !app.Search.Backward, func() { app.Search.Backward = false })
			searchRadio(c, app, "向后", app.Search.Backward, func() { app.Search.Backward = true })
			searchRadio(c, app, "全部", !app.Search.ScopeSelected, func() { app.Search.ScopeSelected = false })
			searchRadio(c, app, "选择", app.Search.ScopeSelected, func() { app.Search.ScopeSelected = true })
			ui.Spacer(c).Grow(1)
			AccentButton(c, "查找(N)", func() { app.FindNext(l) })
			GhostButton(c, "关闭(C)", func() {
				app.Search.Open = false
				app.Search.pendingFocus = false
				app.invalidateUI()
			})
		})
		// 第二行：匹配选项，五个复选框（多行搜索默认启用）。
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(14).Children(func() {
			ui.Checkbox(c, &app.Search.CaseSensitive, "区分大小写")
			ui.Checkbox(c, &app.Search.MultiLine, "多行搜索")
			ui.Checkbox(c, &app.Search.WholeWord, "全字匹配")
			ui.Checkbox(c, &app.Search.Regex, "正则表达式")
			ui.Checkbox(c, &app.Search.FirstColumn, "第一列")
			ui.Checkbox(c, &app.Search.Decrement, "递减")
			ui.Spacer(c).Grow(1)
			if app.Search.HitTotal > 0 {
				ui.Textf(c, "命中 %d / %d", app.Search.HitIndex, app.Search.HitTotal).
					Font(FontMono).FontSize(11).TextColor(ColAccent).SingleLine()
			}
		})
		// 非模态提示：无结果、空输入、非法正则、选择范围回退都显示在这里。
		if app.Search.Feedback != "" {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Icon(c, IconInfo).Size(11, 11).TextColor(ColAccent)
				ui.Text(c, app.Search.Feedback).FontSize(11).TextColor(ColAccent).SingleLine()
			})
		}
	})
}

// searchRadio 用一个描边小按钮表达单选组，选中时用琥珀色文字与边框。
func searchRadio(c *ui.Context, app *App, label string, on bool, onClick func()) {
	b := ui.ButtonBase(c).Padding(3, 8).Radius(5).Border(1, ColLine)
	if on {
		b.Border(1, ColAccent)
	}
	b.Children(func() {
		col := ColMute
		if on {
			col = ColAccent
		}
		ui.Text(c, label).FontSize(11.5).TextColor(col).SingleLine()
	})
	b.OnClick(func() {
		onClick()
		app.invalidateUI()
	})
}
