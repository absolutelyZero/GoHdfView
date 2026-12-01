package main

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"gohdfview/internal/view"
)

// exportProgress 保存一次整集导出的就地进度状态。worker 用 report 写入，
// UI 线程只读快照。report 间隔约 100ms 才触发一次重绘，避免每个数据块都刷新。
type exportProgress struct {
	mu        sync.Mutex
	started   time.Time
	done      int
	total     int
	interval  time.Duration
	lastDraw  time.Time
	committed bool

	// reportCount / reportDone 记录原始回调次数，供节流逻辑单测。
	reportCount int
	reportDone  int
}

func newExportProgress() *exportProgress {
	return &exportProgress{started: time.Now(), interval: 100 * time.Millisecond}
}

// report 接收按块进度回报，返回是否应刷新 UI（约每 100ms 一次）。
func (p *exportProgress) report(pg view.CSVProgress) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reportCount++
	p.done = pg.Done
	p.reportDone = pg.Done
	if pg.Total > 0 {
		p.total = pg.Total
	}
	now := time.Now()
	if p.lastDraw.IsZero() || now.Sub(p.lastDraw) >= p.interval {
		p.lastDraw = now
		p.committed = true
		return true
	}
	return false
}

// snapshot 返回供 UI 绘制的一致性快照。
func (p *exportProgress) snapshot() (done, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done, p.total
}

// fraction 返回 0..1 的完成比例；总数未知时返回 -1 表示活动指示。
func (p *exportProgress) fraction() float64 {
	done, total := p.snapshot()
	if total <= 0 {
		return -1
	}
	f := float64(done) / float64(total)
	if f < 0 {
		return -1
	}
	if f > 1 {
		return 1
	}
	return f
}

// publish 把当前进度发布给 view.App，让导出按钮置灰并显示百分比。
func (p *exportProgress) publish(state *view.App) {
	done, total := p.snapshot()
	state.SetExportProgress(&view.CSVExportProgress{Done: done, Total: total, Active: true})
}

// stageText 保留给测试/诊断使用：把阶段翻译成中文文字。
func stageText(s view.CSVProgressStage) string {
	if s == view.CSVStageWrite {
		return "写出"
	}
	return "读取"
}

// uiTextMuted 返回当前主题的次要文字色。
func uiTextMuted() ui.Color { return view.Theme().TextMuted }
