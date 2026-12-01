package view

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gohdfview/internal/hdf5"
)

// CSVExportScope 选择导出的范围。
type CSVExportScope int

const (
	// CSVScopePage 只导出表格当前页。
	CSVScopePage CSVExportScope = iota
	// CSVScopeAll 分块导出整个数据集。
	CSVScopeAll
)

// CSVProgressStage 标识导出当前所处的阶段。
type CSVProgressStage int

const (
	// CSVStageRead 正在从 HDF5 读取数据块。
	CSVStageRead CSVProgressStage = iota
	// CSVStageWrite 正在把数据写出为 CSV 单元格。
	CSVStageWrite
)

// CSVProgress 是一次导出进度回报。Done/Total 按行计。
type CSVProgress struct {
	Done  int
	Total int
	Stage CSVProgressStage
}

// CSVWriteFunc 把一个快照的 CSV 内容写到 w。
// report 按块回报进度（可为 nil）；由 view 提供、由注入的导出处理器调用。
type CSVWriteFunc func(w io.Writer, report func(CSVProgress)) error

// WriteCSVTo 用无进度的方式执行 write，供测试及无 UI 环境使用。
func WriteCSVTo(w io.Writer, write CSVWriteFunc) error {
	return write(w, nil)
}

// sliceRequest 按 requestFor 的规则构造任意行/列块的读取请求。
func sliceRequest(l TableLayout, rs, cs, rc, cc int) (start, count []uint64) {
	if l.Scalar {
		return nil, nil
	}
	if l.Rank == 1 {
		return []uint64{uint64(rs)}, []uint64{uint64(rc)}
	}
	start = append([]uint64(nil), l.Leading...)
	count = make([]uint64, len(l.Leading))
	for i := range count {
		count[i] = 1
	}
	start = append(start, uint64(rs), uint64(cs))
	count = append(count, uint64(rc), uint64(cc))
	return
}

// csvFieldNeedsQuotes 复制 encoding/csv 的字段转义判定，保证与当前页导出一致。
func csvFieldNeedsQuotes(s string) bool {
	if s == "" {
		return false
	}
	if strings.ContainsAny(s, ",\"\r\n") {
		return true
	}
	if !utf8.ValidString(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsSpace(r)
}

// writeCSVField 流式写一个字段（不构造整行切片）。
func writeCSVField(w *bufio.Writer, s string) error {
	if !csvFieldNeedsQuotes(s) {
		_, err := w.WriteString(s)
		return err
	}
	if err := w.WriteByte('"'); err != nil {
		return err
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '"' {
			if err := w.WriteByte('"'); err != nil {
				return err
			}
		}
		if err := w.WriteByte(s[i]); err != nil {
			return err
		}
	}
	return w.WriteByte('"')
}

// writeCSVRegion 写一个矩形区域的 CSV：可选列号表头，随后每行以行号开头。
func writeCSVRegion(cw *csv.Writer, l TableLayout, node *hdf5.Node, rd Reader, dt hdf5.DatatypeInfo, rs, cs, rc, cc int, header bool) error {
	if header && cc > 0 {
		h := make([]string, 0, cc+1)
		h = append(h, "#")
		for j := 0; j < cc; j++ {
			h = append(h, strconv.Itoa(cs+j))
		}
		if err := cw.Write(h); err != nil {
			return err
		}
	}
	if rc <= 0 || cc <= 0 {
		return nil
	}
	start, count := sliceRequest(l, rs, cs, rc, cc)
	slice, err := rd.ReadSlice(node, start, count)
	if err != nil {
		return err
	}
	if slice == nil {
		return fmt.Errorf("读取结果为空")
	}
	for i := 0; i < rc; i++ {
		row := make([]string, 0, cc+1)
		row = append(row, strconv.Itoa(rs+i))
		for j := 0; j < cc; j++ {
			idx := i*cc + j
			if idx < 0 || idx >= len(slice.Values) {
				row = append(row, "—")
				continue
			}
			row = append(row, formatNumber(dt, slice.Values[idx]))
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// allColumnBlock 根据 HDF5 存储块形状决定整集导出的列块宽度。
// 连续存储（无 chunk 信息）时退化为一次读完整行；同时受单次读取元素上限约束。
func allColumnBlock(l TableLayout) int {
	block := l.Cols
	if len(l.Chunk) > 0 {
		last := l.Chunk[len(l.Chunk)-1]
		if last > 0 {
			block = int(last)
		}
	}
	if block < 1 {
		block = l.Cols
	}
	if block > l.Cols {
		block = l.Cols
	}
	// Document.ReadSlice 的上限按元素数计，块不能大到触发 ErrTooLarge。
	maxElems := int(hdf5.DefaultReadLimit / 8)
	if block > maxElems {
		block = maxElems
	}
	if block < 1 {
		block = 1
	}
	return block
}

// writeCSVAll 按存储块边界对齐读取，逐行流式写出整个数据集。
//
// 逐行推进、列方向按 chunk 列宽（或其整数倍）跳转：每行每块恰好覆盖若干
// 完整存储块，读取次数与存储块数量同量级，而不是与「列数/页宽」同量级。
// 单行输出直接写进缓冲 writer，内存占用与列数、行数均无关。
func writeCSVAll(w *bufio.Writer, l TableLayout, node *hdf5.Node, rd Reader, dt hdf5.DatatypeInfo, report func(CSVProgress)) error {
	block := allColumnBlock(l)
	total := l.Rows

	// 表头流式写出，不构造 Cols+1 长度的字符串切片。
	if err := writeCSVField(w, "#"); err != nil {
		return err
	}
	for cs := 0; cs < l.Cols; cs += block {
		cc := min(block, l.Cols-cs)
		for j := 0; j < cc; j++ {
			if err := w.WriteByte(','); err != nil {
				return err
			}
			if err := writeCSVField(w, strconv.Itoa(cs+j)); err != nil {
				return err
			}
		}
	}
	if err := w.WriteByte('\n'); err != nil {
		return err
	}

	if report != nil {
		report(CSVProgress{Done: 0, Total: total, Stage: CSVStageRead})
	}
	for rs := 0; rs < total; rs++ {
		if report != nil {
			report(CSVProgress{Done: rs, Total: total, Stage: CSVStageRead})
		}
		if err := writeCSVField(w, strconv.Itoa(rs)); err != nil {
			return err
		}
		for cs := 0; cs < l.Cols; cs += block {
			cc := min(block, l.Cols-cs)
			start, count := sliceRequest(l, rs, cs, 1, cc)
			slice, err := rd.ReadSlice(node, start, count)
			if err != nil {
				return err
			}
			if slice == nil {
				return fmt.Errorf("读取结果为空")
			}
			for j := 0; j < cc; j++ {
				if err := w.WriteByte(','); err != nil {
					return err
				}
				v := "—"
				if j < len(slice.Values) {
					v = formatNumber(dt, slice.Values[j])
				}
				if err := writeCSVField(w, v); err != nil {
					return err
				}
			}
		}
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
		if report != nil {
			report(CSVProgress{Done: rs + 1, Total: total, Stage: CSVStageWrite})
		}
	}
	return nil
}

// csvWrite 在用户点击导出时对当前状态拍快照，返回可稍后执行的写入函数。
func (a *App) csvWrite(l TableLayout, scope CSVExportScope) CSVWriteFunc {
	sl := l
	sl.Leading = append([]uint64(nil), l.Leading...)
	sl.Chunk = append([]uint64(nil), l.Chunk...)
	node := a.Current
	rd := a.reader()
	dt := a.datatype()
	rs, rc, cs, cc := a.pageWindow(l)
	return func(w io.Writer, report func(CSVProgress)) error {
		bw := bufio.NewWriterSize(w, 64<<10)
		var err error
		if scope == CSVScopeAll {
			err = writeCSVAll(bw, sl, node, rd, dt, report)
		} else {
			cw := csv.NewWriter(bw)
			err = writeCSVRegion(cw, sl, node, rd, dt, rs, cs, rc, cc, true)
			if err == nil {
				cw.Flush()
				err = cw.Error()
			}
		}
		if err == nil {
			err = bw.Flush()
		}
		return err
	}
}
