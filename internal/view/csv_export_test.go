package view

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gohdfview/internal/hdf5"
)

// csvFixedReader 按固定值返回切片，用于精确断言格式化结果。
type csvFixedReader struct {
	value float64
	calls []sliceCall
}

func (r *csvFixedReader) ReadSlice(_ *hdf5.Node, start, count []uint64) (*hdf5.Slice, error) {
	r.calls = append(r.calls, sliceCall{Start: append([]uint64(nil), start...), Count: append([]uint64(nil), count...)})
	total := 1
	for _, c := range count {
		total *= int(c)
	}
	vals := make([]float64, total)
	for i := range vals {
		vals[i] = r.value
	}
	return &hdf5.Slice{Start: start, Count: count, Values: vals}, nil
}

func (r *csvFixedReader) ReadStrings(_ *hdf5.Node) (*hdf5.Strings, error)   { return nil, nil }
func (r *csvFixedReader) ReadCompound(_ *hdf5.Node) (*hdf5.Compound, error) { return nil, nil }
func (r *csvFixedReader) ReadStrided(_ *hdf5.Node, _, _, _, _, _, _ uint64) (*hdf5.Slice, error) {
	return nil, fmt.Errorf("not used")
}

func intInfo(shape []uint64) *hdf5.DatasetInfo {
	total := uint64(1)
	for _, d := range shape {
		total *= d
	}
	return &hdf5.DatasetInfo{Rank: len(shape), Shape: shape, MaxShape: append([]uint64(nil), shape...), ElemCount: total,
		Datatype: hdf5.DatatypeInfo{Class: 0, Size: 8, Signed: true}}
}

// TestCSVWriteCurrentPage 覆盖任务 1.1：当前页 CSV 含列号表头、行号与表格一致的格式化文本。
func TestCSVWriteCurrentPage(t *testing.T) {
	rd := &csvFixedReader{value: 9007199254740994} // 超过 2^53，应带 ≈
	app := tableApp(t, []uint64{2, 3}, &fakeReader{})
	app.SetReader(rd)
	app.SetMeta(&fakeMeta{info: intInfo([]uint64{2, 3})})
	l := app.Layout()
	write := app.csvWrite(l, CSVScopePage)
	var buf bytes.Buffer
	if err := WriteCSVTo(&buf, write); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "#,0,1,2\n") {
		t.Fatalf("列号表头应为 #,0,1,2，实际 %q", got)
	}
	wantCell := formatNumber(hdf5.DatatypeInfo{Class: 0, Size: 8, Signed: true}, 9007199254740994)
	if !strings.Contains(wantCell, "≈") {
		t.Fatalf("测试前提：formatNumber 应给大整数加 ≈，实际 %q", wantCell)
	}
	for _, row := range []string{"0", "1"} {
		if !strings.Contains(got, row+","+wantCell+","+wantCell+","+wantCell) {
			t.Errorf("行 %s 应含行号与一致格式化值，实际 %q", row, got)
		}
	}
}

// TestCSVExporterInjection 覆盖任务 1.2：注入的回调在点击导出入口时被调用一次。
func TestCSVExporterInjection(t *testing.T) {
	app := tableApp(t, []uint64{10, 5}, &fakeReader{})
	calls := 0
	app.SetCSVExporter(func(CSVExportScope, CSVWriteFunc) { calls++ })
	tt := ui.NewTester(tableView(app), 900, 600)
	tt.Frame()
	if err := tt.Click("导出 CSV"); err != nil {
		t.Fatalf("Click 导出 CSV: %v", err)
	}
	if err := tt.Click("当前页"); err != nil {
		t.Fatalf("Click 当前页: %v", err)
	}
	if calls != 1 {
		t.Fatalf("导出回调应调用一次，实际 %d", calls)
	}
}

// TestCSVExportEntryVisibility 覆盖任务 2.1：仅数值表显示导出入口。
func TestCSVExportEntryVisibility(t *testing.T) {
	app := tableApp(t, []uint64{10, 5}, &fakeReader{})
	app.SetCSVExporter(func(CSVExportScope, CSVWriteFunc) {})
	tt := ui.NewTester(tableView(app), 900, 600)
	tt.Frame()
	if !tt.HasText("导出 CSV") {
		t.Fatalf("数值表应显示导出入口，texts %q", tt.Texts())
	}
	if err := tt.Click("导出 CSV"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	for _, label := range []string{"当前页", "整个数据集"} {
		if !tt.HasText(label) {
			t.Errorf("菜单应含 %q，texts %q", label, tt.Texts())
		}
	}

	// 换成字符串表后入口消失。
	strApp := tableApp(t, []uint64{3}, &fakeReader{strs: []string{"a", "b", "c"}})
	strApp.SetCSVExporter(func(CSVExportScope, CSVWriteFunc) {})
	strApp.SetMeta(&fakeMeta{info: &hdf5.DatasetInfo{Rank: 1, Shape: []uint64{3}, ElemCount: 3,
		Datatype: hdf5.DatatypeInfo{Class: 3, Size: 16}}})
	tt2 := ui.NewTester(tableView(strApp), 900, 600)
	tt2.Frame()
	if tt2.HasText("导出 CSV") {
		t.Fatalf("字符串表不应显示导出入口，texts %q", tt2.Texts())
	}
}

// TestCSVExportCurrentPageClick 覆盖任务 2.2：点击当前页后假回调收到正确范围与内容。
func TestCSVExportCurrentPageClick(t *testing.T) {
	app := tableApp(t, []uint64{3, 4}, &fakeReader{})
	var gotScope CSVExportScope = -1
	var gotCSV string
	app.SetCSVExporter(func(scope CSVExportScope, write CSVWriteFunc) {
		gotScope = scope
		var buf bytes.Buffer
		if err := WriteCSVTo(&buf, write); err == nil {
			gotCSV = buf.String()
		}
	})
	tt := ui.NewTester(tableView(app), 900, 600)
	tt.Frame()
	if err := tt.Click("导出 CSV"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("当前页"); err != nil {
		t.Fatal(err)
	}
	if gotScope != CSVScopePage {
		t.Fatalf("范围应为当前页，实际 %v", gotScope)
	}
	if !strings.HasPrefix(gotCSV, "#,0,1,2,3\n") {
		t.Fatalf("CSV 应含当前页列号 0–3，实际 %q", gotCSV)
	}
	if strings.Contains(gotCSV, "\n4,") {
		t.Fatalf("不应含第 4 行（数据集仅 3 行），实际 %q", gotCSV)
	}
}

// chunkedApp 构造一个带 chunk 形状的数值数据集（模拟 gzip 的 (1,65536) 布局）。
func chunkedApp(t *testing.T, shape []uint64, chunk []uint64, rd *fakeReader) *App {
	t.Helper()
	app := tableApp(t, shape, rd)
	info := numberInfo(shape)
	info.Layout = hdf5.LayoutInfo{ChunkDims: append([]uint64(nil), chunk...)}
	app.SetMeta(&fakeMeta{info: info})
	return app
}

// TestCSVWriteAllChunkAligned 覆盖任务 1.1/1.2：超宽数据集按 chunk 列宽对齐读取，
// 读取次数与存储块数量同量级，而非与「列数/页宽」同量级。
func TestCSVWriteAllChunkAligned(t *testing.T) {
	rd := &fakeReader{}
	app := chunkedApp(t, []uint64{2, 110}, []uint64{1, 50}, rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)
	var buf bytes.Buffer
	if err := WriteCSVTo(&buf, write); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	// 2 行合并为一个行块，列方向仍按 chunk 列宽分 3 块（50+50+10）。
	if len(rd.slices) != 3 {
		t.Fatalf("应按 chunk 列宽分 1×3=3 块读取，实际 %d 次：%v", len(rd.slices), rd.slices)
	}
	want := []struct{ start, count string }{
		{"[0 0]", "[2 50]"}, {"[0 50]", "[2 50]"}, {"[0 100]", "[2 10]"},
	}
	for i, w := range want {
		got := rd.slices[i]
		if fmt.Sprint(got.Start) != w.start || fmt.Sprint(got.Count) != w.count {
			t.Errorf("块 %d 应为 start=%s count=%s，实际 %v %v", i, w.start, w.count, got.Start, got.Count)
		}
	}
	// 表头 + 2 行。
	if got := strings.Count(buf.String(), "\n"); got != 3 {
		t.Errorf("应有表头 + 2 行 = 3 行，实际 %d", got)
	}
	// 表头列号正确，流式写出不应漏列。
	if !strings.HasPrefix(buf.String(), "#,0,1,2,3,4,5,6,7,8,9,") {
		t.Errorf("表头应从 0 开始连续，实际 %q", buf.String()[:40])
	}
}

// TestCSVWriteAllNoChunkWholeRow 覆盖任务 1.2：连续存储（无 chunk）退化为整行大块读取。
func TestCSVWriteAllNoChunkWholeRow(t *testing.T) {
	rd := &fakeReader{}
	app := tableApp(t, []uint64{3, 120}, rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)
	if err := WriteCSVTo(&bytes.Buffer{}, write); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	if len(rd.slices) != 1 {
		t.Fatalf("无 chunk 且仅 3 行时应合并为一次读取，实际 %d", len(rd.slices))
	}
	if fmt.Sprint(rd.slices[0].Count) != "[3 120]" {
		t.Errorf("应一次读完整行块，实际 %v", rd.slices[0].Count)
	}
}

// TestCSVWriteAllHugeDataset 覆盖任务 1.2：模拟 37×3,057,384、chunk=(1,65536)，
// 断言读取次数与存储块数同量级（37×47），而非 61,148 次。
func TestCSVWriteAllHugeDataset(t *testing.T) {
	rd := &fakeReader{}
	app := chunkedApp(t, []uint64{37, 3057384}, []uint64{1, 65536}, rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)
	var buf bytes.Buffer
	if err := WriteCSVTo(&buf, write); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	// 行块：单次读取不超过 8,388,608 元素，chunk 列宽 65536 → 每块 128 行；
	// 37 行分为 19 个行块（18×128 + 1×1），列方向每块 47 列块。
	const wantBlocks = 19 * 47
	if len(rd.slices) != wantBlocks {
		t.Fatalf("读取次数应为 19 行块×47 列块=%d，实际 %d", wantBlocks, len(rd.slices))
	}
	for _, c := range rd.slices {
		if got := c.Count[1]; got != 65536 && got != 3057384%65536 {
			t.Fatalf("列块宽度应为 65536 或末块余数，实际 %d", got)
		}
	}
	if got := strings.Count(buf.String(), "\n"); got != 38 {
		t.Errorf("应有表头 + 37 行 = 38 行，实际 %d", got)
	}
}

// TestCSVWriteAllStreamingHeader 覆盖任务 2.1：百万级列时表头列号正确且不随列数分配大切片。
func TestCSVWriteAllStreamingHeader(t *testing.T) {
	rd := &fakeReader{}
	app := chunkedApp(t, []uint64{1, 200000}, []uint64{1, 65536}, rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)
	var buf bytes.Buffer
	if err := WriteCSVTo(&buf, write); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "#,0,1,2,3,") {
		t.Errorf("表头应从 0 开始，实际 %q", got[:30])
	}
	if !strings.Contains(got, ",199999\n") {
		t.Errorf("表头应含末列 199999，实际长度 %d", len(got))
	}
	if got := strings.Count(got, "\n"); got != 2 {
		t.Errorf("应有表头 + 1 行 = 2 行，实际 %d", got)
	}
}

// TestCSVWriteAllProgress 覆盖任务 3.1：按块回报进度，供按钮态进度显示使用。
func TestCSVWriteAllProgress(t *testing.T) {
	rd := &fakeReader{}
	app := chunkedApp(t, []uint64{4, 10}, []uint64{1, 5}, rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)

	var reports []CSVProgress
	var buf bytes.Buffer
	if err := write(&buf, func(p CSVProgress) { reports = append(reports, p) }); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	if len(reports) == 0 {
		t.Fatal("应有进度回报")
	}
	if reports[0].Total != 4 || reports[0].Stage != CSVStageRead {
		t.Errorf("首个进度应为读取阶段、总数 4，实际 %+v", reports[0])
	}
	if reports[len(reports)-1].Done != 4 {
		t.Errorf("最终进度 Done 应为 4，实际 %+v", reports[len(reports)-1])
	}
	for i := 1; i < len(reports); i++ {
		if reports[i].Done < reports[i-1].Done {
			t.Fatalf("进度 Done 必须单调不减：第 %d 个 %d < 前一个 %d", i, reports[i].Done, reports[i-1].Done)
		}
	}
}

// TestCSVWriteAllRowBlockFewColumns 覆盖行多列少的虚拟数据集场景：
// 5 行 × 3 列应合并为一次 [5 3] 读取，而不是 5 次单行读取。
func TestCSVWriteAllRowBlockFewColumns(t *testing.T) {
	rd := &csvFixedReader{value: 7}
	app := chunkedApp(t, []uint64{5, 3}, []uint64{1, 3}, &fakeReader{})
	app.SetReader(rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)
	var buf bytes.Buffer
	if err := WriteCSVTo(&buf, write); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	if len(rd.calls) != 1 {
		t.Fatalf("5×3 应合并为 1 次读取，实际 %d 次: %+v", len(rd.calls), rd.calls)
	}
	got := rd.calls[0]
	if len(got.Count) != 2 || got.Count[0] != 5 || got.Count[1] != 3 {
		t.Fatalf("读取应为 count=[5 3]，实际 %+v", got)
	}
	if lines := strings.Count(buf.String(), "\n"); lines != 6 {
		t.Errorf("应有表头 + 5 行 = 6 行，实际 %d", lines)
	}
}

// TestCSVWriteAllRowBlockLargeRows 覆盖 1000×2 的行块读取：
// 一次读取 1000 行 × 2 列，CSV 行数与进度正确。
func TestCSVWriteAllRowBlockLargeRows(t *testing.T) {
	rd := &csvFixedReader{value: 1}
	app := chunkedApp(t, []uint64{1000, 2}, []uint64{1, 2}, &fakeReader{})
	app.SetReader(rd)
	write := app.csvWrite(app.Layout(), CSVScopeAll)
	var reports []CSVProgress
	var buf bytes.Buffer
	if err := write(&buf, func(p CSVProgress) { reports = append(reports, p) }); err != nil {
		t.Fatalf("写 CSV: %v", err)
	}
	if len(rd.calls) != 1 {
		t.Fatalf("1000×2 应合并为 1 次读取，实际 %d 次", len(rd.calls))
	}
	if len(rd.calls[0].Count) != 2 || rd.calls[0].Count[0] != 1000 || rd.calls[0].Count[1] != 2 {
		t.Fatalf("读取应为 count=[1000 2]，实际 %+v", rd.calls[0])
	}
	if lines := strings.Count(buf.String(), "\n"); lines != 1001 {
		t.Errorf("应有表头 + 1000 行 = 1001 行，实际 %d", lines)
	}
	if len(reports) == 0 || reports[len(reports)-1].Done != 1000 {
		t.Errorf("最终进度 Done 应为 1000，实际 %+v", reports)
	}
}

// TestLayoutExposesChunk 覆盖任务 1.1：Layout 暴露数据集的 chunk 形状供整集导出对齐读取。
func TestLayoutExposesChunk(t *testing.T) {
	app := chunkedApp(t, []uint64{37, 128}, []uint64{1, 64}, &fakeReader{})
	l := app.Layout()
	if len(l.Chunk) != 2 || l.Chunk[0] != 1 || l.Chunk[1] != 64 {
		t.Fatalf("Layout 应暴露 chunk [1 64]，实际 %v", l.Chunk)
	}
}

// TestCSVWriteFailure 覆盖任务 4.2：读取失败时写入函数返回错误，不产出完整内容。
func TestCSVWriteFailure(t *testing.T) {
	app := tableApp(t, []uint64{10, 5}, &fakeReader{err: fmt.Errorf("损坏的分块")})
	write := app.csvWrite(app.Layout(), CSVScopePage)
	var buf bytes.Buffer
	if err := WriteCSVTo(&buf, write); err == nil {
		t.Fatal("读取失败时应返回错误")
	}
	if buf.Len() != 0 {
		t.Fatalf("失败时不应写出内容，实际 %q", buf.String())
	}
}

// TestCSVExportButtonProgressState 覆盖任务 3.3：导出期间按钮置灰禁用并显示百分比，结束后恢复。
func TestCSVExportButtonProgressState(t *testing.T) {
	app := tableApp(t, []uint64{10, 5}, &fakeReader{})
	calls := 0
	app.SetCSVExporter(func(CSVExportScope, CSVWriteFunc) { calls++ })
	tt := ui.NewTester(tableView(app), 900, 600)
	tt.Frame()
	if err := tt.Click("导出 CSV"); err != nil {
		t.Fatalf("正常态应能点击导出按钮: %v", err)
	}
	if err := tt.Click("当前页"); err != nil {
		t.Fatalf("正常态应能选择当前页: %v", err)
	}
	if calls != 1 {
		t.Fatalf("正常态导出回调应调用一次，实际 %d", calls)
	}

	// 置灰期间：按钮文字仍在、显示百分比、点击不会触发导出。
	app.SetExportProgress(&CSVExportProgress{Done: 3, Total: 10, Active: true})
	tt.Frame()
	if !tt.HasText("导出 CSV") || !tt.HasText("30%") {
		t.Fatalf("应显示按钮文字与百分比，texts %q", tt.Texts())
	}
	// Tester.Click 只定位文字，无法直接读 disabled 标志；关键是点击不触发导出回调。
	_ = tt.Click("导出 CSV")
	if calls != 1 {
		t.Fatalf("置灰期间不应触发导出，实际调用 %d 次", calls)
	}

	// 导出结束：清除进度后按钮恢复。
	app.SetExportProgress(nil)
	tt.Frame()
	if err := tt.Click("导出 CSV"); err != nil {
		t.Fatalf("结束后按钮应恢复可点击: %v", err)
	}
	if err := tt.Click("当前页"); err != nil {
		t.Fatalf("结束后应能再次导出: %v", err)
	}
	if calls != 2 {
		t.Fatalf("恢复后导出回调应再调用一次，实际 %d", calls)
	}
}
