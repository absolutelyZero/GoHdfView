package view

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// exportProgressRing 在按钮文字右侧画一个进度圈：
// 已完成部分用琥珀色，未完成部分用暗色轨道；pct<0 时画旋转的活动指示。
type exportProgressRing struct {
	pct float64
}

func (r exportProgressRing) view(c *ui.Context) ui.Element {
	return ui.Box(c).Shrink(0).Size(16, 16).Draw(func(p *ui.Painter, rect ui.Rect) {
		side := min(rect.W, rect.H)
		cx := rect.X + rect.W/2
		cy := rect.Y + rect.H/2
		radius := side/2 - 2
		if radius < 1 {
			return
		}
		track := CirclePath(cx, cy, radius)
		p.StrokePath(track, 2.5, ColFaint)
		if r.pct < 0 {
			// 不确定进度：一段琥珀色圆弧随时间旋转，提示仍在读取。
			p.AnimationFrameRate(12)
			angle := float64(p.Now().UnixMilli()%1200) / 1200 * 2 * math.Pi
			p.StrokePath(arcPath(cx, cy, radius, angle, angle+1.2), 2.5, ColAccent)
			return
		}
		if r.pct <= 0 {
			return
		}
		if r.pct >= 1 {
			p.StrokePath(track, 2.5, ColAccent)
			return
		}
		p.StrokePath(arcPath(cx, cy, radius, -math.Pi/2, -math.Pi/2+2*math.Pi*r.pct), 2.5, ColAccent)
	})
}

// CirclePath 用四段三次贝塞尔近似一个整圆（mygo 的 Path 无圆弧指令）。
func CirclePath(cx, cy, r float32) *ui.Path {
	k := float32(0.5522847498) * r
	p := &ui.Path{}
	p.MoveTo(cx, cy-r)
	p.CubeTo(cx+k, cy-r, cx+r, cy-k, cx+r, cy)
	p.CubeTo(cx+r, cy+k, cx+k, cy+r, cx, cy+r)
	p.CubeTo(cx-k, cy+r, cx-r, cy+k, cx-r, cy)
	p.CubeTo(cx-r, cy-k, cx-k, cy-r, cx, cy-r)
	p.Close()
	return p
}

// arcPath 用若干短线段近似圆弧，angles 单位为弧度，0 指向右侧、顺时针增大。
func arcPath(cx, cy, r float32, from, to float64) *ui.Path {
	const steps = 20
	p := &ui.Path{}
	point := func(a float64) (float32, float32) {
		return cx + r*float32(math.Cos(a)), cy + r*float32(math.Sin(a))
	}
	x, y := point(from)
	p.MoveTo(x, y)
	for i := 1; i <= steps; i++ {
		a := from + (to-from)*float64(i)/steps
		x, y = point(a)
		p.LineTo(x, y)
	}
	return p
}

// exportProgressLabel 返回按钮上显示的进度文本：百分比或活动指示省略号。
func exportProgressLabel(p *CSVExportProgress) string {
	if p == nil || p.Total <= 0 {
		return "…"
	}
	return fmt.Sprintf("%d%%", int(float64(p.Done)/float64(p.Total)*100))
}
