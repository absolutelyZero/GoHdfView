package view

// 会话内逻辑虚拟数据集：把多个现有数据集沿一个轴惰性拼接，
// 不写源文件、不持久化。实现见 design.md 决策 1/3/7/8/9/10。

import (
	"fmt"
	"math"
	"sort"
	"strings"

	h5 "gohdfview/internal/hdf5"
)

// virtualNodeFile 是虚拟节点专用的 File 标识，确保与真实文件路径不串扰。
const virtualNodeFile = "@virtual"

// virtualNodeAddress 是每个虚拟节点在会话内递增的伪地址。
var virtualNodeAddress uint64 = 0x56000000

// AxisSlice 是成员在某一轴上的半开区间切片 [Start, Start+Count)。
type AxisSlice struct {
	Start uint64
	Count uint64
}

// VirtualMember 是虚拟数据集的一个成员：来源节点、完整描述、
// 可选的每轴源切片（nil/空表示整集）与转置开关（仅二维有效，切片后转置）。
type VirtualMember struct {
	Node      *h5.Node
	Info      *h5.DatasetInfo
	Slice     []AxisSlice
	Transpose bool
	// SliceText 是对话框中该成员的切片输入（格式 "start:count,start:count"，空表示整集）。
	SliceText string
}

// VirtualDataset 是会话内的逻辑虚拟数据集模型。
type VirtualDataset struct {
	Name    string
	Axis    int
	Members []VirtualMember
	Shape   []uint64
	// offsets[k] 是第 k 个成员在拼接轴上的起始偏移（基于投影长度），长度为 len(Members)+1。
	offsets     []uint64
	Datatype    h5.DatatypeInfo
	FillValue   float64
	Node        *h5.Node
	Invalidated bool

	// readMember / readMemberStrided 是可注入的成员读取实现（测试用）；
	// 为 nil 时走 Node.Document() 的真实读取路径。
	readMember        func(*VirtualMember, []uint64, []uint64) (*h5.Slice, error)
	readMemberStrided func(*VirtualMember, uint64, uint64, uint64, uint64, uint64, uint64) (*h5.Slice, error)
}

// 校验错误文本，供 UI 显示与测试断言。
var (
	errVDSAtLeastTwo = fmt.Errorf("至少需要两个数据集")
	errVDSRank       = fmt.Errorf("成员的秩必须一致")
	errVDSAxis       = fmt.Errorf("拼接轴超出范围")
	errVDSDims       = fmt.Errorf("非拼接轴维度必须一致")
	errVDSType       = fmt.Errorf("虚拟数据集仅支持数值类型成员")
	errVDSOverflow   = fmt.Errorf("拼接轴长度之和溢出")
	errVDSName       = fmt.Errorf("名称不能为空")
	errVDSSlice      = fmt.Errorf("成员切片越界")
	errVDSTranspose  = fmt.Errorf("转置仅适用于二维成员")
)

func memberLabel(m *VirtualMember) string {
	if m.Node != nil {
		return m.Node.Path
	}
	return "?"
}

// fullSlice 返回覆盖整个源形状的切片（默认整集）。
func fullSlice(shape []uint64) []AxisSlice {
	out := make([]AxisSlice, len(shape))
	for i, d := range shape {
		out[i] = AxisSlice{Start: 0, Count: d}
	}
	return out
}

// memberSlice 返回成员生效的切片；未设置或维度不符时默认整集。
func memberSlice(m *VirtualMember) []AxisSlice {
	if len(m.Slice) == len(m.Info.Shape) {
		return m.Slice
	}
	return fullSlice(m.Info.Shape)
}

// swap2 交换二维向量的两轴。
func swap2(v []uint64) []uint64 {
	return []uint64{v[1], v[0]}
}

// memberProjectedShape 返回成员「先切片、再按需转置」后的投影形状。
// 切片越界时返回 errVDSSlice。
func memberProjectedShape(m *VirtualMember) ([]uint64, error) {
	sl := memberSlice(m)
	shape := make([]uint64, len(sl))
	for i, s := range sl {
		src := m.Info.Shape[i]
		if s.Count == 0 || s.Start > src || s.Count > src-s.Start {
			return nil, fmt.Errorf("%w：成员 %s 第 %d 轴切片 %d:%d 超出源维度 %d",
				errVDSSlice, memberLabel(m), i, s.Start, s.Count, src)
		}
		shape[i] = s.Count
	}
	if m.Transpose && len(shape) == 2 {
		shape = swap2(shape)
	}
	return shape, nil
}

// validateVirtualMembers 校验成员组合能否组成虚拟数据集，返回拼接后的最终形状与类型。
// 校验在投影形状（切片后、按需转置后）上进行。
func validateVirtualMembers(members []VirtualMember, axis int) (shape []uint64, dt h5.DatatypeInfo, err error) {
	if len(members) < 2 {
		return nil, dt, errVDSAtLeastTwo
	}
	rank := members[0].Info.Rank
	if rank < 1 {
		return nil, dt, errVDSRank
	}
	if axis < 0 || axis >= rank {
		return nil, dt, errVDSAxis
	}
	var base []uint64
	var sum uint64
	for i := range members {
		m := &members[i]
		if m.Info == nil || m.Info.Rank != rank {
			return nil, dt, errVDSRank
		}
		if len(m.Slice) != 0 && len(m.Slice) != rank {
			return nil, dt, fmt.Errorf("%w：成员 %s 切片维度不符", errVDSSlice, memberLabel(m))
		}
		if m.Transpose && rank != 2 {
			return nil, dt, fmt.Errorf("%w：成员 %s 为 %d 维", errVDSTranspose, memberLabel(m), rank)
		}
		if !m.Info.Datatype.IsNumeric() {
			return nil, dt, errVDSType
		}
		ps, pe := memberProjectedShape(m)
		if pe != nil {
			return nil, dt, pe
		}
		if i == 0 {
			base = append([]uint64(nil), ps...)
		} else {
			for d := 0; d < rank; d++ {
				if d != axis && ps[d] != base[d] {
					return nil, dt, errVDSDims
				}
			}
		}
		lenAxis := ps[axis]
		if sum > math.MaxUint64-lenAxis {
			return nil, dt, errVDSOverflow
		}
		sum += lenAxis
	}
	shape = append([]uint64(nil), base...)
	shape[axis] = sum
	dt = widestNumericType(members)
	return shape, dt, nil
}

// widestNumericType 返回成员中最宽的数值类型规格，供自动类型推断。
func widestNumericType(members []VirtualMember) h5.DatatypeInfo {
	var best h5.DatatypeInfo
	found := false
	for _, m := range members {
		d := m.Info.Datatype
		if !found {
			if d.IsNumeric() {
				best, found = d, true
			}
			continue
		}
		if d.IsFloat() {
			if !best.IsFloat() || d.Size > best.Size {
				best = d
			}
		} else if d.IsInteger() && !best.IsFloat() && d.Size > best.Size {
			best = d
		}
	}
	return best
}

// validateTypeChoice 校验手动指定的类型是否为合法数值类型。
func validateTypeChoice(dt h5.DatatypeInfo) error {
	if !dt.IsNumeric() {
		return errVDSType
	}
	if dt.Size == 0 || dt.Size > 8 {
		return fmt.Errorf("%w：元素大小须在 1..8 字节", errVDSType)
	}
	return nil
}

// NewVirtualDataset 用已校验的成员构造虚拟数据集，并生成合成节点。
func NewVirtualDataset(name string, members []VirtualMember, axis int, dt h5.DatatypeInfo, fill float64) (*VirtualDataset, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errVDSName
	}
	shape, inferred, err := validateVirtualMembers(members, axis)
	if err != nil {
		return nil, err
	}
	if !dt.IsNumeric() || dt.Size == 0 {
		dt = inferred
	}
	if err := validateTypeChoice(dt); err != nil {
		return nil, err
	}
	v := &VirtualDataset{
		Name: name, Axis: axis, Members: append([]VirtualMember(nil), members...),
		Shape: shape, Datatype: dt, FillValue: fill,
	}
	v.offsets = make([]uint64, len(members)+1)
	for i := range members {
		ps, _ := memberProjectedShape(&members[i])
		v.offsets[i+1] = v.offsets[i] + ps[v.Axis]
	}
	virtualNodeAddress++
	v.Node = &h5.Node{
		ID: h5.NodeID{
			File: virtualNodeFile, Address: virtualNodeAddress,
			Kind: h5.KindDataset, Path: "/" + name,
		},
		Name: name, Path: "/" + name, Kind: h5.KindDataset,
		ShapeText: h5.FormatShape(shape), Rank: len(shape),
	}
	return v, nil
}

// Info 返回虚拟数据集的描述。Meta 实现。
func (v *VirtualDataset) Info(n *h5.Node) (*h5.DatasetInfo, error) {
	if v.Invalidated {
		return nil, fmt.Errorf("%w：虚拟数据集已失效", h5.ErrClosed)
	}
	count := uint64(1)
	overflow := false
	for _, d := range v.Shape {
		if d != 0 && count > math.MaxUint64/d {
			overflow = true
			count = math.MaxUint64
			break
		}
		count *= d
	}
	return &h5.DatasetInfo{
		Rank: len(v.Shape), Shape: append([]uint64(nil), v.Shape...),
		MaxShape: append([]uint64(nil), v.Shape...), ElemCount: count, Overflow: overflow,
		Datatype: v.Datatype,
	}, nil
}

// memberAt 用二分找到覆盖虚拟拼接轴坐标 c 的成员，返回成员下标与成员内投影坐标。
func (v *VirtualDataset) memberAt(c uint64) (int, uint64) {
	k := sort.Search(len(v.offsets)-1, func(i int) bool { return v.offsets[i+1] > c })
	if k >= len(v.Members) {
		return -1, 0
	}
	return k, c - v.offsets[k]
}

// memberSourceRange 把成员的投影坐标逆变换为源坐标：
// 转置成员先交换两轴，再对各轴叠加切片 start。与投影（切片+转置）严格互逆。
func (v *VirtualDataset) memberSourceRange(m *VirtualMember, projStart, projCount []uint64) ([]uint64, []uint64) {
	sl := memberSlice(m)
	rank := len(sl)
	ss := make([]uint64, rank)
	sc := make([]uint64, rank)
	transposed := m.Transpose && rank == 2
	for d := 0; d < rank; d++ {
		pd := d
		if transposed {
			if d == 0 {
				pd = 1
			} else {
				pd = 0
			}
		}
		ss[d] = sl[d].Start + projStart[pd]
		sc[d] = projCount[pd]
	}
	return ss, sc
}

// transposeValues 把 rows×cols 的行主序切片转成 cols×rows 的行主序切片。
// 用于已转置成员：源块按源顺序返回，投影需要交换两轴的元素顺序。
func transposeValues(vals []float64, rows, cols uint64) []float64 {
	out := make([]float64, len(vals))
	for r := uint64(0); r < rows; r++ {
		for c := uint64(0); c < cols; c++ {
			si, di := r*cols+c, c*rows+r
			if si < uint64(len(vals)) && di < uint64(len(out)) {
				out[di] = vals[si]
			}
		}
	}
	return out
}

// segment 是一次向成员发出的连续读取段（坐标处于成员的投影空间）。
type segment struct {
	member   int
	start    []uint64
	count    []uint64
	vAxisPos uint64
}

// splitSegments 把虚拟 [start, count) 按成员边界拆成多段，
// 并对超过 DefaultReadLimit/8 的段沿拼接轴继续切分。
func (v *VirtualDataset) splitSegments(start, count []uint64) ([]segment, error) {
	rank := len(v.Shape)
	if len(start) != rank || len(count) != rank {
		return nil, fmt.Errorf("%w：请求 %d 维，虚拟数据集 %d 维", h5.ErrOutOfBounds, len(start), rank)
	}
	for i := 0; i < rank; i++ {
		if count[i] > v.Shape[i] || start[i] > v.Shape[i]-count[i] {
			return nil, fmt.Errorf("%w：第 %d 维 start=%d count=%d 超出 %d",
				h5.ErrOutOfBounds, i, start[i], count[i], v.Shape[i])
		}
	}
	axis := v.Axis
	first, last := start[axis], start[axis]+count[axis]
	maxElems := h5.DefaultReadLimit / 8
	var out []segment
	for c := first; c < last; {
		k, inner := v.memberAt(c)
		if k < 0 {
			return nil, fmt.Errorf("%w：虚拟坐标 %d 无成员覆盖", h5.ErrOutOfBounds, c)
		}
		available := v.offsets[k+1] - c
		n := min(last-c, available)
		other := uint64(1)
		for d, cnt := range count {
			if d != axis && cnt > 0 {
				if other > maxElems/cnt {
					other = maxElems + 1
					break
				}
				other *= cnt
			}
		}
		if other > 0 && n > maxElems/other {
			n = maxElems / other
		}
		if n == 0 {
			return nil, fmt.Errorf("%w：单次读取元素数超过上限", h5.ErrTooLarge)
		}
		ms := append([]uint64(nil), start...)
		mc := append([]uint64(nil), count...)
		ms[axis] = inner
		mc[axis] = n
		out = append(out, segment{member: k, start: ms, count: mc, vAxisPos: c})
		c += n
	}
	return out, nil
}

// wantFor 返回某段请求期望的元素数。
func wantFor(count []uint64) uint64 {
	n := uint64(1)
	for _, c := range count {
		n *= c
	}
	return n
}

// ReadSlice 实现 Reader：按段读取成员切片并拼回虚拟顺序。
func (v *VirtualDataset) ReadSlice(node *h5.Node, start, count []uint64) (*h5.Slice, error) {
	if v.Invalidated {
		return nil, fmt.Errorf("%w：虚拟数据集已失效", h5.ErrClosed)
	}
	if start == nil && count == nil {
		start, count = make([]uint64, len(v.Shape)), make([]uint64, len(v.Shape))
		count[len(count)-1] = 1
	}
	segs, err := v.splitSegments(start, count)
	if err != nil {
		return nil, err
	}
	total := wantFor(count)
	// 按虚拟行主序放置元素：拼接轴偏移决定每段在每行/每列中的位置。
	// 不能按成员整块追加，否则沿列轴（轴 1）拼接时列会错位。
	out := make([]float64, total)
	for _, seg := range segs {
		m := &v.Members[seg.member]
		ss, sc := v.memberSourceRange(m, seg.start, seg.count)
		var sl *h5.Slice
		var err error
		if v.readMember != nil {
			sl, err = v.readMember(m, ss, sc)
		} else {
			if m.Node == nil || m.Node.Document() == nil {
				return nil, fmt.Errorf("%w：成员源文件已关闭", h5.ErrClosed)
			}
			sl, err = m.Node.Document().ReadSlice(m.Node, ss, sc)
		}
		if err != nil {
			return nil, fmt.Errorf("成员 %s 读取失败：%w", memberLabel(m), err)
		}
		// 源读取的元素总数（源块维度可能与投影维度互换）。
		swant := uint64(1)
		for _, c := range sc {
			swant *= c
		}
		vals := append([]float64(nil), sl.Values...)
		for uint64(len(vals)) < swant {
			vals = append(vals, v.FillValue)
		}
		if m.Transpose && len(sc) == 2 {
			vals = transposeValues(vals, sc[0], sc[1])
		}
		// 按虚拟行主序把段数据散布到输出缓冲区：
		// vals 是按 seg.count 的行主序返回的，out 是按 count 的行主序排列的窗口。
		// 用各自的行主序 stride 解码坐标，并把拼接轴坐标加上段在窗口内的偏移。
		rank := len(count)
		axis := v.Axis
		segStride := make([]uint64, rank)
		outStride := make([]uint64, rank)
		segStride[rank-1], outStride[rank-1] = 1, 1
		for d := rank - 2; d >= 0; d-- {
			segStride[d] = segStride[d+1] * seg.count[d+1]
			outStride[d] = outStride[d+1] * count[d+1]
		}
		axisOffset := seg.vAxisPos - start[axis]
		segTotal := wantFor(seg.count)
		for i := uint64(0); i < segTotal; i++ {
			rem := i
			var outIdx uint64
			for d := 0; d < rank; d++ {
				a := rem / segStride[d]
				rem %= segStride[d]
				coord := a
				if d == axis {
					coord = axisOffset + a
				}
				outIdx += coord * outStride[d]
			}
			if i < uint64(len(vals)) && outIdx < total {
				out[outIdx] = vals[i]
			}
		}
	}
	return &h5.Slice{
		Start: append([]uint64(nil), start...),
		Count: append([]uint64(nil), count...),
		Shape: append([]uint64(nil), v.Shape...),
		Values: out,
	}, nil
}

// ReadStrided 实现 Reader：按虚拟行区间逐成员读取所需 stride 行再抽稀拼回。
// 沿第 0 轴按行定位成员；转置成员把虚拟列映射为源行、虚拟行映射为源列。
func (v *VirtualDataset) ReadStrided(node *h5.Node, rowStart, colStart, rowCount, colCount, rowStride, colStride uint64) (*h5.Slice, error) {
	if v.Invalidated {
		return nil, fmt.Errorf("%w：虚拟数据集已失效", h5.ErrClosed)
	}
	if len(v.Shape) != 2 {
		return nil, fmt.Errorf("%w：步长读取只支持二维虚拟数据集", h5.ErrOutOfBounds)
	}
	if rowCount == 0 || colCount == 0 {
		return &h5.Slice{Values: []float64{}}, nil
	}
	out := make([]float64, 0, rowCount*colCount)
	for r := uint64(0); r < rowCount; r++ {
		vrow := rowStart + r*rowStride
		if vrow >= v.Shape[0] {
			return nil, fmt.Errorf("%w：虚拟行 %d 越界", h5.ErrOutOfBounds, vrow)
		}
		k, inner := v.memberAt(vrow)
		if k < 0 {
			return nil, fmt.Errorf("%w：虚拟行 %d 无成员覆盖", h5.ErrOutOfBounds, vrow)
		}
		m := &v.Members[k]
		sl := memberSlice(m)
		transposed := m.Transpose && len(sl) == 2
		var rs, cs, rc, cc, rstep, cstep uint64
		if transposed {
			// 虚拟行（投影第 0 轴）→ 源第 1 轴；虚拟列（投影第 1 轴）→ 源第 0 轴。
			rs, cs = sl[0].Start+colStart, sl[1].Start+inner
			rc, cc = colCount, 1
			rstep, cstep = colStride, 1
		} else {
			rs, cs = sl[0].Start+inner, sl[1].Start+colStart
			rc, cc = 1, colCount
			rstep, cstep = 1, colStride
		}
		var sl2 *h5.Slice
		var err error
		if v.readMemberStrided != nil {
			sl2, err = v.readMemberStrided(m, rs, cs, rc, cc, rstep, cstep)
		} else {
			if m.Node == nil || m.Node.Document() == nil {
				return nil, fmt.Errorf("%w：成员源文件已关闭", h5.ErrClosed)
			}
			sl2, err = m.Node.Document().ReadStrided(m.Node, rs, cs, rc, cc, rstep, cstep)
		}
		if err != nil {
			return nil, fmt.Errorf("成员 %s 读取失败：%w", memberLabel(m), err)
		}
		vals := sl2.Values
		for uint64(len(vals)) < colCount {
			vals = append(vals, v.FillValue)
		}
		out = append(out, vals[:colCount]...)
	}
	return &h5.Slice{
		Start: []uint64{rowStart, colStart}, Count: []uint64{rowCount, colCount},
		Shape: append([]uint64(nil), v.Shape...), Values: out,
	}, nil
}

// ReadStrings 与 ReadCompound 对数值虚拟数据集不可用。
func (v *VirtualDataset) ReadStrings(*h5.Node) (*h5.Strings, error) {
	return nil, fmt.Errorf("%w：虚拟数据集只支持数值成员", h5.ErrUnsupported)
}

func (v *VirtualDataset) ReadCompound(*h5.Node) (*h5.Compound, error) {
	return nil, fmt.Errorf("%w：虚拟数据集只支持数值成员", h5.ErrUnsupported)
}

// RegisterVirtualDataset 把一个虚拟数据集注册到 App：节点进对象树，读取走 v 自身。
func RegisterVirtualDataset(app *App, v *VirtualDataset) error {
	if app == nil || v == nil || v.Node == nil {
		return fmt.Errorf("%w：无效的虚拟数据集", h5.ErrUnsupported)
	}
	if len(app.roots) == 0 {
		return fmt.Errorf("%w：没有打开的文档", h5.ErrNotFound)
	}
	rootID := app.roots[0]
	if app.nodes[rootID] == nil {
		return fmt.Errorf("%w：对象树根节点丢失", h5.ErrNotFound)
	}
	if app.virtual == nil {
		app.virtual = make(map[h5.NodeID]*VirtualDataset)
	}
	app.virtual[v.Node.ID] = v
	app.nodes[v.Node.ID] = v.Node
	app.kids[rootID] = append(app.kids[rootID], v.Node.ID)
	app.loaded[rootID] = true
	app.Tree.Generation++
	return nil
}

// RemoveVirtualDataset 从 App 注销一个虚拟数据集。
func RemoveVirtualDataset(app *App, id h5.NodeID) {
	if app == nil || app.virtual == nil {
		return
	}
	delete(app.virtual, id)
	delete(app.nodes, id)
	for k, ids := range app.kids {
		filtered := ids[:0]
		for _, x := range ids {
			if x != id {
				filtered = append(filtered, x)
			}
		}
		app.kids[k] = filtered
	}
	app.Tree.Generation++
	if app.Selected != nil && *app.Selected == id {
		app.Selected, app.Current = nil, nil
		app.TreeRow = -1
	}
}

// virtualFallback 是虚拟读取分派器的兜底来源：直接读 App 的字段，避免递归。
type virtualFallback struct{ app *App }

func (f virtualFallback) ReadSlice(n *h5.Node, s, c []uint64) (*h5.Slice, error) {
	if f.app.rd != nil {
		return f.app.rd.ReadSlice(n, s, c)
	}
	if f.app.multiRd != nil {
		return f.app.multiRd.ReadSlice(n, s, c)
	}
	if f.app.doc != nil {
		return f.app.doc.ReadSlice(n, s, c)
	}
	return nil, fmt.Errorf("%w：没有可用的读取来源", h5.ErrUnsupported)
}

func (f virtualFallback) ReadStrings(n *h5.Node) (*h5.Strings, error) {
	if f.app.rd != nil {
		return f.app.rd.ReadStrings(n)
	}
	if f.app.multiRd != nil {
		return f.app.multiRd.ReadStrings(n)
	}
	if f.app.doc != nil {
		return f.app.doc.ReadStrings(n)
	}
	return nil, fmt.Errorf("%w：没有可用的读取来源", h5.ErrUnsupported)
}

func (f virtualFallback) ReadCompound(n *h5.Node) (*h5.Compound, error) {
	if f.app.rd != nil {
		return f.app.rd.ReadCompound(n)
	}
	if f.app.multiRd != nil {
		return f.app.multiRd.ReadCompound(n)
	}
	if f.app.doc != nil {
		return f.app.doc.ReadCompound(n)
	}
	return nil, fmt.Errorf("%w：没有可用的读取来源", h5.ErrUnsupported)
}

func (f virtualFallback) ReadStrided(n *h5.Node, rs, cs, rc, cc, rstride, cstride uint64) (*h5.Slice, error) {
	if f.app.rd != nil {
		return f.app.rd.ReadStrided(n, rs, cs, rc, cc, rstride, cstride)
	}
	if f.app.multiRd != nil {
		return f.app.multiRd.ReadStrided(n, rs, cs, rc, cc, rstride, cstride)
	}
	if f.app.doc != nil {
		return f.app.doc.ReadStrided(n, rs, cs, rc, cc, rstride, cstride)
	}
	return nil, fmt.Errorf("%w：没有可用的读取来源", h5.ErrUnsupported)
}

func (f virtualFallback) Info(n *h5.Node) (*h5.DatasetInfo, error) {
	if f.app.meta != nil {
		return f.app.meta.Info(n)
	}
	if f.app.multiMeta != nil {
		return f.app.multiMeta.Info(n)
	}
	return n.Info()
}

// virtualDispatcher 按节点把读取与描述分派给虚拟数据集或原有来源。
type virtualDispatcher struct {
	app      *App
	original Reader
	meta     Meta
}

func newVirtualDispatcher(app *App) virtualDispatcher {
	fb := virtualFallback{app: app}
	return virtualDispatcher{app: app, original: fb, meta: fb}
}

func (d virtualDispatcher) get(n *h5.Node) (*VirtualDataset, bool) {
	if n == nil {
		return nil, false
	}
	v, ok := d.app.virtual[n.ID]
	return v, ok
}

func (d virtualDispatcher) ReadSlice(n *h5.Node, s, c []uint64) (*h5.Slice, error) {
	if v, ok := d.get(n); ok {
		return v.ReadSlice(n, s, c)
	}
	return d.original.ReadSlice(n, s, c)
}

func (d virtualDispatcher) ReadStrings(n *h5.Node) (*h5.Strings, error) {
	if v, ok := d.get(n); ok {
		return v.ReadStrings(n)
	}
	return d.original.ReadStrings(n)
}

func (d virtualDispatcher) ReadCompound(n *h5.Node) (*h5.Compound, error) {
	if v, ok := d.get(n); ok {
		return v.ReadCompound(n)
	}
	return d.original.ReadCompound(n)
}

func (d virtualDispatcher) ReadStrided(n *h5.Node, rs, cs, rc, cc, rstride, cstride uint64) (*h5.Slice, error) {
	if v, ok := d.get(n); ok {
		return v.ReadStrided(n, rs, cs, rc, cc, rstride, cstride)
	}
	return d.original.ReadStrided(n, rs, cs, rc, cc, rstride, cstride)
}

func (d virtualDispatcher) Info(n *h5.Node) (*h5.DatasetInfo, error) {
	if v, ok := d.get(n); ok {
		return v.Info(n)
	}
	return d.meta.Info(n)
}
