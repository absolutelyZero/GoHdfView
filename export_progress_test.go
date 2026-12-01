package main

import (
	"io"
	"os"
	"testing"
	"time"

	"gohdfview/internal/view"
)

// TestExportProgressThrottle 覆盖任务 3.3：按块回报，UI 刷新节流约 100ms。
func TestExportProgressThrottle(t *testing.T) {
	p := newExportProgress()
	p.interval = time.Hour // 放大间隔，便于确定性地断言节流
	if !p.report(view.CSVProgress{Done: 1, Total: 10, Stage: view.CSVStageRead}) {
		t.Fatal("首次回报应刷新 UI")
	}
	if p.report(view.CSVProgress{Done: 2, Total: 10, Stage: view.CSVStageRead}) {
		t.Fatal("节流窗口内的回报不应刷新 UI")
	}
	if p.reportCount != 2 || p.reportDone != 2 {
		t.Fatalf("应记录 2 次回报、最新 Done=2，实际 count=%d done=%d", p.reportCount, p.reportDone)
	}
	if done, total := p.snapshot(); done != 2 || total != 10 {
		t.Fatalf("快照不符：done=%d total=%d", done, total)
	}
}

// TestExportProgressFraction 覆盖任务 3.3：无总数时返回 -1 显示不确定进度动画。
func TestExportProgressFraction(t *testing.T) {
	p := newExportProgress()
	if f := p.fraction(); f >= 0 {
		t.Fatalf("总数 0 时应返回负进度值，实际 %v", f)
	}
	p.report(view.CSVProgress{Done: 5, Total: 10, Stage: view.CSVStageWrite})
	if f := p.fraction(); f != 0.5 {
		t.Fatalf("进度应为 0.5，实际 %v", f)
	}
}

// TestExportProgressPublish 覆盖任务 3.4：进度可发布给 view.App，按钮据此置灰。
func TestExportProgressPublish(t *testing.T) {
	st := view.NewApp()
	p := newExportProgress()
	p.report(view.CSVProgress{Done: 3, Total: 12, Stage: view.CSVStageRead})
	p.publish(st)
	got := st.ExportProgress()
	if got == nil || !got.Active || got.Done != 3 || got.Total != 12 {
		t.Fatalf("发布进度不符：%+v", got)
	}
	st.SetExportProgress(nil)
	if st.ExportProgress() != nil {
		t.Fatal("结束后应清除进度")
	}
}

// TestWriteCSVFileFailureCleansTemp 覆盖任务 3.2：读取失败清理临时文件、不产生目标文件。
func TestWriteCSVFileFailureCleansTemp(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/failed.csv"
	err := writeCSVFile(path, func(w io.Writer, _ func(view.CSVProgress)) error {
		w.Write([]byte("#,0\n"))
		return os.ErrInvalid
	}, nil)
	if err == nil {
		t.Fatal("应返回写入错误")
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatalf("失败不应产生目标文件，stat=%v", e)
	}
	if _, e := os.Stat(path + ".tmp"); !os.IsNotExist(e) {
		t.Fatalf("失败应清理临时文件，stat=%v", e)
	}
}
