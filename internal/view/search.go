package view

// 数据集内容搜索的匹配引擎与会话状态。
// 所有匹配都基于单元格的显示文本，与表格里画出来的文本保持一致。

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gohdfview/internal/hdf5"
)

// SearchHit 是命中（或用户选中）的单元格坐标。Col 是数据列下标，不含行号列。
type SearchHit struct {
	Row uint64
	Col uint64
}

// SearchState 保存查找面板的全部会话状态；关闭面板不清空这些配置与命中。
type SearchState struct {
	Open          bool
	Text          string
	Backward      bool
	ScopeSelected bool
	CaseSensitive bool
	MultiLine     bool
	WholeWord     bool
	Regex         bool
	FirstColumn   bool
	Decrement     bool
	Feedback      string
	HitIndex      int
	HitTotal      int
	Hit           *SearchHit
	// scrollHit 标记本次查找新产生的命中，渲染该单元格时请求视口滚动。
	scrollHit bool
	// pendingFocus 标记快捷键刚打开面板，本帧渲染输入框时请求聚焦。
	pendingFocus bool
	// Selected 是用「选择」范围时用户点选的单元格。
	Selected []SearchHit
	// lastText 记录上次查找的输入；变化时从开头重新查找。
	lastText string
}

// newSearchState 返回默认查找状态：多行搜索默认启用（与截图一致）。
func newSearchState() SearchState { return SearchState{MultiLine: true} }

// searchMatcher 把查找输入编译成一个可复用的匹配器。
type searchMatcher struct {
	re    *regexp.Regexp
	text  string
	whole bool
	fold  bool
}

// buildSearchMatcher 校验输入并编译匹配器；空输入与非法正则返回错误供面板提示。
func buildSearchMatcher(s SearchState) (*searchMatcher, error) {
	if strings.TrimSpace(s.Text) == "" {
		return nil, errors.New("请输入查找内容")
	}
	flags := ""
	if s.MultiLine {
		flags += "s"
	}
	if !s.CaseSensitive {
		flags += "i"
	}
	pattern := s.Text
	if s.Regex {
		if s.WholeWord {
			pattern = "\\b(?:" + s.Text + ")\\b"
		}
	} else {
		pattern = regexp.QuoteMeta(s.Text)
		if s.WholeWord {
			pattern = "\\b" + pattern + "\\b"
		}
	}
	if flags != "" {
		pattern = "(?" + flags + ")" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("正则表达式无效：%v", err)
	}
	return &searchMatcher{re: re, text: s.Text, whole: s.WholeWord, fold: !s.CaseSensitive}, nil
}

// Match 报告一个显示文本是否命中。全字匹配时整格相等也算命中，
// 这对没有 ASCII 词边界的中文文本尤其重要。
func (m *searchMatcher) Match(display string) bool {
	if m.whole && (display == m.text || (m.fold && strings.EqualFold(display, m.text))) {
		return true
	}
	return m.re.MatchString(display)
}

// searchCandidate 是候选单元格及其线性序号（行优先）。
type searchCandidate struct {
	Row   uint64
	Col   uint64
	Text  string
	Index int
}

// pageWindowAt 返回指定行、列页的范围，与 pageWindow 使用同一分页尺寸。
func pageWindowAt(l TableLayout, rp, cp int) (rs, rc, cs, cc int) {
	rs = rp * defaultPageRows
	cs = cp * defaultPageCols
	rc = min(defaultPageRows, l.Rows-rs)
	cc = min(defaultPageCols, l.Cols-cs)
	if rc < 0 {
		rc = 0
	}
	if cc < 0 {
		cc = 0
	}
	return
}

// searchKey 构造读取指定页的键；复用 tableKey.id() 使分页缓存对搜索同样有效。
func (a *App) searchKey(l TableLayout, rp, cp int) tableKey {
	k := tableKey{node: a.Current.ID, gen: a.gen, kind: l.Kind}
	if l.Scalar || l.Kind != readNumeric {
		// 字符串与复合数据集没有切片接口，整份读取。
		return k
	}
	rs, rc, cs, cc := pageWindowAt(l, rp, cp)
	if l.Rank == 1 {
		k.start = []uint64{uint64(rs)}
		k.count = []uint64{uint64(rc)}
		return k
	}
	k.start = append(append([]uint64{}, l.Leading...), uint64(rs), uint64(cs))
	k.count = make([]uint64, len(l.Leading))
	for i := range k.count {
		k.count[i] = 1
	}
	k.count = append(k.count, uint64(rc), uint64(cc))
	return k
}

// searchPage 读取一页数据用于匹配：先查分页缓存，未命中则同步读取并写回缓存。
// 搜索发生在 UI 线程，不能走异步调度器，否则无法保证按顺序拿到结果。
func (a *App) searchPage(l TableLayout, rp, cp int) (any, error) {
	k := a.searchKey(l, rp, cp)
	if e, ok := a.cacheGet(k.id()); ok {
		return e.data, e.err
	}
	rd := a.reader()
	if rd == nil {
		return nil, errors.New("没有可用的数据读取器")
	}
	var (
		data any
		err  error
	)
	total := l.Rows * l.Cols
	switch l.Kind {
	case readStrings:
		if total > stringElemLimit {
			err = tooLargeString(total)
		} else {
			data, err = rd.ReadStrings(a.Current)
		}
	case readCompound:
		if total > stringElemLimit {
			err = tooLargeString(total)
		} else {
			data, err = rd.ReadCompound(a.Current)
		}
	default:
		if l.Scalar {
			data, err = rd.ReadSlice(a.Current, nil, nil)
		} else {
			data, err = rd.ReadSlice(a.Current, k.start, k.count)
		}
	}
	a.cachePut(k.id(), pageEntry{data: data, err: err})
	return data, err
}

// searchCellText 返回一个单元格在界面上显示的文本。
// row/col 是数据坐标（不含行号列）；数值按格式化文本、字符串按截断文本、
// 复合按成员显示文本、读取失败按占位文本返回。
func (a *App) searchCellText(l TableLayout, row, col int) string {
	if row < 0 || col < 0 || row >= l.Rows || col >= l.Cols {
		return "—"
	}
	rp, cp := row/defaultPageRows, col/defaultPageCols
	data, err := a.searchPage(l, rp, cp)
	if err != nil {
		return failureCell
	}
	rs, _, cs, cc := pageWindowAt(l, rp, cp)
	switch d := data.(type) {
	case *hdf5.Slice:
		if d == nil {
			return failureCell
		}
		idx := (row-rs)*cc + (col - cs)
		if idx < 0 || idx >= len(d.Values) {
			return "—"
		}
		return formatNumber(a.datatype(), d.Values[idx])
	case *hdf5.Strings:
		if d == nil {
			return failureCell
		}
		if col != 0 || row >= len(d.Values) {
			return "—"
		}
		return truncateCell(d.Values[row])
	case *hdf5.Compound:
		if d == nil {
			return failureCell
		}
		if col >= len(d.Members) || row >= len(d.Rows) {
			return "—"
		}
		return formatAny(d.Rows[row][d.Members[col]])
	}
	return failureCell
}

// searchCandidates 按行优先顺序列出当前范围内的全部候选单元格。
func (a *App) searchCandidates(l TableLayout) []searchCandidate {
	if !l.OK || l.Scalar {
		return nil
	}
	selectedSet := make(map[uint64]bool)
	if a.Search.ScopeSelected {
		for _, h := range a.Search.Selected {
			if h.Row < uint64(l.Rows) && h.Col < uint64(l.Cols) {
				selectedSet[h.Row*uint64(l.Cols)+h.Col] = true
			}
		}
		if len(selectedSet) == 0 {
			a.Search.Feedback = "当前没有选中的单元格，已按全部范围搜索"
		}
	}
	var out []searchCandidate
	for r := 0; r < l.Rows; r++ {
		for c := 0; c < l.Cols; c++ {
			if a.Search.FirstColumn && c != 0 {
				continue
			}
			index := r*l.Cols + c
			if len(selectedSet) > 0 && !selectedSet[uint64(index)] {
				continue
			}
			out = append(out, searchCandidate{
				Row: uint64(r), Col: uint64(c), Text: a.searchCellText(l, r, c), Index: index,
			})
		}
	}
	if len(selectedSet) > 0 {
		sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	}
	return out
}

// setSearchFeedback 写入非模态提示并刷新界面；提示不清除已有命中与高亮。
func (a *App) setSearchFeedback(msg string) {
	a.Search.Feedback = msg
	a.Search.HitIndex = 0
	a.Search.HitTotal = 0
	a.Search.scrollHit = false
	a.invalidateUI()
}

// invalidateUI 在注入了重绘回调时请求下一帧。
func (a *App) invalidateUI() {
	if a.invalidate != nil {
		a.invalidate()
	}
}

// FindNext 按当前方向、范围与选项寻找下一个匹配并跳转到该单元格。
// 查找面板保持打开，高亮保留；无匹配、空输入与非法正则只更新提示。
func (a *App) FindNext(l TableLayout) {
	a.Search.Feedback = ""
	m, err := buildSearchMatcher(a.Search)
	if err != nil {
		a.setSearchFeedback(err.Error())
		return
	}
	if a.Search.lastText != a.Search.Text {
		a.Search.Hit = nil
		a.Search.scrollHit = false
		a.Search.lastText = a.Search.Text
	}
	cands := a.searchCandidates(l)
	scopeFeedback := a.Search.Feedback
	a.Search.Feedback = ""
	if len(cands) == 0 {
		a.setSearchFeedback("当前范围没有可搜索的单元格")
		return
	}
	matches := make([]searchCandidate, 0)
	for _, c := range cands {
		if m.Match(c.Text) {
			matches = append(matches, c)
		}
	}
	a.Search.HitTotal = len(matches)
	if len(matches) == 0 {
		a.setSearchFeedback("未找到匹配的单元格")
		return
	}

	// 当前位置取上次命中的线性序号；递减选项先回退一格，再按方向寻找。
	from := -1
	if a.Search.Hit != nil {
		for _, c := range cands {
			if c.Row == a.Search.Hit.Row && c.Col == a.Search.Hit.Col {
				from = c.Index
				break
			}
		}
	}
	if a.Search.Decrement {
		from--
	}
	pick := -1
	if a.Search.Backward {
		if from < 0 || from >= len(cands) {
			from = len(cands)
		}
		for i := len(matches) - 1; i >= 0; i-- {
			if matches[i].Index < from {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick = len(matches) - 1 // 边界回绕到另一端
		}
	} else {
		for i := 0; i < len(matches); i++ {
			if matches[i].Index > from {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick = 0 // 边界回绕到开头
		}
	}

	hit := matches[pick]
	a.Search.Hit = &SearchHit{Row: hit.Row, Col: hit.Col}
	a.Search.scrollHit = true
	a.Search.HitIndex = pick + 1
	a.Search.Feedback = scopeFeedback

	coords := make([]uint64, l.Rank)
	for i := 0; i < len(l.Leading) && i < l.Rank; i++ {
		coords[i] = a.Table.Fixed[i]
	}
	switch {
	case l.Rank >= 2:
		coords[l.Rank-2], coords[l.Rank-1] = hit.Row, hit.Col
	case l.Rank == 1:
		coords[0] = hit.Row
	}
	_ = a.Locate(l, coords)
	a.fillLocate(l)
	// ScrollIntoView 在渲染命中单元格时登记；下一帧不再滚动。
	a.invalidateUI()
}

// ToggleSearchSelection 在「选择」范围内加入或移出一个单元格。
func (a *App) ToggleSearchSelection(row, col uint64) {
	for i, h := range a.Search.Selected {
		if h.Row == row && h.Col == col {
			a.Search.Selected = append(a.Search.Selected[:i], a.Search.Selected[i+1:]...)
			a.invalidateUI()
			return
		}
	}
	a.Search.Selected = append(a.Search.Selected, SearchHit{Row: row, Col: col})
	a.invalidateUI()
}

// searchCellSelected 报告单元格是否已被用户选入「选择」范围。
func (a *App) searchCellSelected(row, col uint64) bool {
	for _, h := range a.Search.Selected {
		if h.Row == row && h.Col == col {
			return true
		}
	}
	return false
}
