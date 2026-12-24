package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/exec"
)

// JSON folding in the viewer. The viewer shows pretty-printed JSON, where an
// object or array opens at the end of one line and closes at the start of a
// later one, so folding works on whole lines and never re-highlights the body.
// Lines are wrapped once per width; a fold only selects which of them to show.

// jsonFolds is the fold state of the body in the viewer.
type jsonFolds struct {
	lines  []string // highlighted lines of the whole body
	plain  []string // the same lines without color
	end    []int32  // for a line that opens a node, the line that closes it; else 0
	parent []int32  // line that opens the node around this line, or -1
	size   []int32  // for a line that opens a node, its number of members
	folded []bool
	roots  int
	note   lipgloss.Style // style of the member count on a folded line

	cursor int // line the fold key acts on
	// base is folded as the user left it before find opened nodes to show a
	// match, or nil while find has not.
	base []bool

	width   int
	wrapped map[int32][]string // lines that need more than one row at width
	rows    []string           // visible rows at width, or nil when out of date
	rowLine []int32            // the line each row belongs to
}

// newJSONFolds returns the fold state for content, or nil when it is not
// pretty-printed JSON with an object or array to fold. trusted skips the check
// for text that is known to be pretty-printed JSON values.
func newJSONFolds(content string, trusted bool, note lipgloss.Style) *jsonFolds {
	lines := strings.Split(content, "\n")
	d := &jsonFolds{
		lines:  lines,
		plain:  make([]string, len(lines)),
		end:    make([]int32, len(lines)),
		parent: make([]int32, len(lines)),
		size:   make([]int32, len(lines)),
		folded: make([]bool, len(lines)),
		note:   note,
	}
	for i, line := range lines {
		d.plain[i] = strings.TrimRight(stripSGR(line), " ")
	}
	if !trusted {
		text := []byte(strings.Join(d.plain, "\n"))
		var pretty bytes.Buffer
		if json.Indent(&pretty, text, "", "  ") != nil || !bytes.Equal(pretty.Bytes(), text) {
			return nil
		}
	}

	open := int32(-1)
	nodes := 0
	for i, line := range d.plain {
		text := strings.TrimLeft(line, " ")
		if text == "" {
			d.parent[i] = open
			continue
		}
		// Strings are quoted and hold no line break, so a bracket at these
		// positions is always structure.
		if text[0] == '}' || text[0] == ']' {
			if open < 0 {
				return nil
			}
			d.end[open] = int32(i) //nolint:gosec // line count is far below 2^31
			d.parent[i] = open
			open = d.parent[open]
			continue
		}
		d.parent[i] = open
		if open >= 0 {
			d.size[open]++
		} else {
			d.roots++
		}
		if last := text[len(text)-1]; last == '{' || last == '[' {
			open = int32(i) //nolint:gosec // line count is far below 2^31
			nodes++
		}
	}
	if open >= 0 || nodes == 0 {
		return nil
	}
	return d
}

// stripSGR removes color sequences, the only escapes in highlighted text. It
// is much faster than stripANSI, which matters for bodies of several MB.
func stripSGR(s string) string {
	if strings.IndexByte(s, '\x1b') < 0 {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:i])
		s = s[i+2:]
		end := strings.IndexByte(s, 'm')
		if end < 0 {
			return out.String()
		}
		s = s[end+1:]
	}
}

// node returns the line that opens the node a line belongs to, or -1: the line
// itself when it opens one, else the line of the node around it.
func (d *jsonFolds) node(line int) int {
	if d.end[line] > 0 {
		return line
	}
	return int(d.parent[line])
}

// setFolded folds or unfolds one node, as a choice of the user.
func (d *jsonFolds) setFolded(node int, folded bool) {
	d.keepReveal()
	d.folded[node] = folded
	d.rows = nil
}

// anyFolded reports whether a node is folded.
func (d *jsonFolds) anyFolded() bool { return slices.Contains(d.folded, true) }

// foldAll folds every object and array inside the top-level value, so its
// members stay visible. The top level itself is folded when nothing is inside
// it or when there are several values, as a jq filter can print.
func (d *jsonFolds) foldAll() {
	d.keepReveal()
	nested := false
	for i := range d.folded {
		d.folded[i] = d.end[i] > 0 && (d.parent[i] >= 0 || d.roots > 1)
		nested = nested || d.folded[i]
	}
	if !nested {
		for i := range d.folded {
			d.folded[i] = d.end[i] > 0
		}
	}
	d.rows = nil
	d.cursor = d.visibleLine(d.cursor)
}

func (d *jsonFolds) unfoldAll() {
	d.keepReveal()
	clear(d.folded)
	d.rows = nil
}

// visibleLine returns line, or the folded line that hides it.
func (d *jsonFolds) visibleLine(line int) int {
	shown := line
	for p := d.parent[line]; p >= 0; p = d.parent[p] {
		if d.folded[p] {
			shown = int(p)
		}
	}
	return shown
}

// reveal unfolds only what hides line, on top of the user's own folds, so that
// stepping through matches does not leave every visited node open.
func (d *jsonFolds) reveal(line int) {
	if d.base == nil {
		if d.visibleLine(line) == line {
			return
		}
		d.base = slices.Clone(d.folded)
	} else {
		copy(d.folded, d.base)
	}
	for p := d.parent[line]; p >= 0; p = d.parent[p] {
		d.folded[p] = false
	}
	d.rows = nil
}

// endReveal restores the folds that reveal opened.
func (d *jsonFolds) endReveal() {
	if d.base == nil {
		return
	}
	d.folded, d.base = d.base, nil
	d.rows = nil
	d.cursor = d.visibleLine(d.cursor)
}

// keepReveal makes the nodes that reveal opened the user's own state.
func (d *jsonFolds) keepReveal() { d.base = nil }

// fits reports whether text needs only one row at width.
func fits(text string, width int) bool {
	return len(text) <= width || lipgloss.Width(text) <= width
}

// lineRows returns the rows of an unfolded line at the current width.
func (d *jsonFolds) lineRows(i int32) []string {
	if rows, ok := d.wrapped[i]; ok {
		return rows
	}
	if fits(d.plain[i], d.width) {
		return d.lines[i : i+1]
	}
	rows := wrappedTextLines(d.lines[i], d.width)
	d.wrapped[i] = rows
	return rows
}

// foldedLine renders a folded node on one line, such as `"tags": [ … 3 items ],`.
func (d *jsonFolds) foldedLine(i int32) string {
	unit := "items"
	if strings.HasSuffix(d.plain[i], "{") {
		unit = "keys"
	}
	if d.size[i] == 1 {
		unit = strings.TrimSuffix(unit, "s")
	}
	closing := strings.TrimLeft(d.plain[d.end[i]], " ")
	return d.lines[i] + d.note.Render(fmt.Sprintf(" … %d %s ", d.size[i], unit)) + closing
}

// rowsAt returns the visible rows at width.
func (d *jsonFolds) rowsAt(width int) []string {
	if d.width != width {
		d.width = width
		d.wrapped = make(map[int32][]string)
		d.rows = nil
	}
	if d.rows != nil {
		return d.rows
	}
	d.rowLine = d.rowLine[:0]
	rows := make([]string, 0, len(d.lines))
	for i := int32(0); int(i) < len(d.lines); i++ {
		line := i
		if d.folded[i] {
			text := d.foldedLine(i)
			if fits(stripSGR(text), width) {
				rows = append(rows, text)
			} else {
				rows = append(rows, wrappedTextLines(text, width)...)
			}
			i = d.end[i]
		} else {
			rows = append(rows, d.lineRows(i)...)
		}
		for len(d.rowLine) < len(rows) {
			d.rowLine = append(d.rowLine, line)
		}
	}
	d.rows = rows
	return rows
}

// lineSpan returns the first row of a visible line and the row after it.
func (d *jsonFolds) lineSpan(line, width int) (start, end int) {
	d.rowsAt(width)
	find := func(line int) int {
		return sort.Search(len(d.rowLine), func(r int) bool { return int(d.rowLine[r]) >= line })
	}
	return find(line), find(line + 1)
}

// lineAt returns the line shown on a row; rows outside the text are clamped.
func (d *jsonFolds) lineAt(row, width int) int {
	d.rowsAt(width)
	return int(d.rowLine[min(max(row, 0), len(d.rowLine)-1)])
}

// matches returns the line of each match of query (lower case) in the whole
// body, folded parts included, and the row of the match within its line.
func (d *jsonFolds) matches(query string, width int) (lines, rows []int) {
	d.rowsAt(width)
	for i, text := range d.plain {
		if fits(text, width) {
			for range countMatches(text, query) {
				lines, rows = append(lines, i), append(rows, 0)
			}
			continue
		}
		for r, row := range d.lineRows(int32(i)) { //nolint:gosec // line count is far below 2^31
			for range countMatches(stripSGR(row), query) {
				lines, rows = append(lines, i), append(rows, r)
			}
		}
	}
	return lines, rows
}

// countMatches is countFoldMatches with a fast path for ASCII text. query must
// be lower case.
func countMatches(text, query string) int {
	if query == "" {
		return 0
	}
	if isASCII(text) && isASCII(query) {
		return strings.Count(strings.ToLower(text), query)
	}
	return countFoldMatches(text, query)
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// --- Viewer integration ---

// canFold reports whether the fold keys do anything. It does not build the fold
// state, because the hints ask on every frame.
func (v *viewerState) canFold() bool {
	if v.foldsBuilt {
		return v.folds != nil
	}
	return v.mayFold
}

// looksFoldable guesses whether newJSONFolds accepts content. For a jq result,
// which can be several values, any line that opens an object or array will do;
// otherwise the first two lines and the last one tell pretty-printed JSON.
func looksFoldable(content string, filtered bool) bool {
	first, rest, more := strings.Cut(content, "\n")
	if !filtered {
		first = stripSGR(first)
		second, _, _ := strings.Cut(rest, "\n")
		second = stripSGR(second)
		last := stripSGR(rest[strings.LastIndexByte(rest, '\n')+1:])
		indented := strings.HasPrefix(second, "  ") && !strings.HasPrefix(second, "   ")
		return indented && (first == "{" && last == "}" || first == "[" && last == "]")
	}
	for more {
		if line := stripSGR(first); strings.HasSuffix(line, "{") || strings.HasSuffix(line, "[") {
			return true
		}
		first, rest, more = strings.Cut(rest, "\n")
	}
	return false
}

// foldState returns the fold state of the body, building it on first use, or
// nil when the body cannot be folded.
func (v *viewerState) foldState(note lipgloss.Style) *jsonFolds {
	if v.foldsBuilt {
		return v.folds
	}
	v.foldsBuilt = true
	v.folds = newJSONFolds(v.content, v.filter.active, note)
	if v.folds != nil {
		v.useFolds()
	}
	return v.folds
}

// useFolds makes the text component show the rows the fold state selects.
func (v *viewerState) useFolds() {
	v.text.cache = &scrollableTextCache{content: v.content, wrap: v.folds.rowsAt}
}

// dropFolds forgets the fold state, for when the body changes.
func (v *viewerState) dropFolds() {
	if v.folds != nil {
		v.text.cache = &scrollableTextCache{}
	}
	v.folds = nil
	v.foldsBuilt = false
	v.foldCursor = false
}

// showFoldCursor scrolls just enough to have the cursor line on screen.
func (v *viewerState) showFoldCursor(width, height int) {
	start, end := v.folds.lineSpan(v.folds.cursor, width)
	if end-v.text.offset > height {
		v.text.offset = end - height
	}
	if start < v.text.offset {
		v.text.offset = start
	}
	v.text.Scroll(0, width, height)
}

// pullFoldCursor moves the cursor onto the screen after the text was scrolled.
func (v *viewerState) pullFoldCursor(width, height int) {
	if v.folds == nil || !v.foldCursor {
		return
	}
	start, end := v.folds.lineSpan(v.folds.cursor, width)
	switch {
	case end <= v.text.offset:
		v.folds.cursor = v.folds.lineAt(v.text.offset, width)
	case start >= v.text.offset+height:
		v.folds.cursor = v.folds.lineAt(v.text.offset+height-1, width)
	}
}

// viewerTextSize is the size of the viewer's text area.
func (m Model) viewerTextSize() (width, height int) {
	return max(1, m.width), max(1, m.height-1)
}

// startFoldCursor shows the cursor on the first node on screen below the top
// level, so that the first fold does not collapse the whole body. It reports
// false, with a notice, when the body cannot be folded.
func (m Model) startFoldCursor() (Model, bool) {
	d := m.viewer.foldState(m.styles.mutedStyle)
	if d == nil {
		m.viewer.notice = "Nothing to fold: only pretty-printed JSON can be folded"
		return m, false
	}
	if m.viewer.foldCursor {
		return m, true
	}
	m.viewer.foldCursor = true
	width, height := m.viewerTextSize()
	m.viewer.text.Scroll(0, width, height)
	top := m.viewer.text.offset
	d.cursor = d.lineAt(top, width)
	for row := top; row < min(top+height, len(d.rowsAt(width))); row++ {
		if line := d.lineAt(row, width); d.end[line] > 0 && d.parent[line] >= 0 {
			d.cursor = line
			break
		}
	}
	return m, true
}

// toggleFold folds or unfolds the node at the cursor. On a line inside a node,
// that node is folded.
func (m Model) toggleFold() Model {
	m, ok := m.startFoldCursor()
	if !ok {
		return m
	}
	d := m.viewer.folds
	node := d.node(d.cursor)
	if node < 0 {
		m.viewer.notice = "Nothing to fold on this line"
		return m
	}
	d.setFolded(node, !d.folded[node])
	d.cursor = node
	m.viewer.showFoldCursor(m.viewerTextSize())
	return m
}

// toggleFoldAll unfolds everything when something is folded, and otherwise
// folds everything below the top level.
func (m Model) toggleFoldAll() Model {
	m, ok := m.startFoldCursor()
	if !ok {
		return m
	}
	d := m.viewer.folds
	if d.anyFolded() {
		d.unfoldAll()
		m.viewer.notice = "Unfolded all"
	} else {
		d.foldAll()
		m.viewer.notice = "Folded all"
	}
	m.viewer.showFoldCursor(m.viewerTextSize())
	return m
}

// moveFoldCursor moves the cursor by one visible line.
func (m Model) moveFoldCursor(delta int) Model {
	shown := m.viewer.foldCursor
	m, ok := m.startFoldCursor()
	if !ok || !shown {
		return m
	}
	d := m.viewer.folds
	width, height := m.viewerTextSize()
	start, end := d.lineSpan(d.cursor, width)
	if delta > 0 {
		d.cursor = d.lineAt(end, width)
	} else {
		d.cursor = d.lineAt(start-1, width)
	}
	m.viewer.showFoldCursor(width, height)
	return m
}

// clickFoldLine moves the cursor to the clicked row. A click on the cursor line
// folds or unfolds it.
func (m Model) clickFoldLine(y int) Model {
	d := m.viewer.foldState(m.styles.mutedStyle)
	if d == nil {
		return m
	}
	width, height := m.viewerTextSize()
	m.viewer.text.Scroll(0, width, height)
	row := m.viewer.text.offset + y
	if row >= len(d.rowsAt(width)) {
		return m
	}
	line := d.lineAt(row, width)
	if m.viewer.foldCursor && line == d.cursor {
		return m.toggleFold()
	}
	m.viewer.foldCursor = true
	d.cursor = line
	return m
}

// openFoldViewer opens the response body in the viewer, ready to fold.
func (m Model) openFoldViewer(all bool) (Model, tea.Cmd) {
	if _, err := m.shownResponseBody(); err != nil {
		return m.status("error", "Fold: "+err.Error()), nil
	}
	m.response.tab = bodyTab
	m = m.openViewerForResponse()
	fold := func(m Model) Model {
		if all {
			return m.toggleFoldAll()
		}
		m, _ = m.startFoldCursor()
		return m
	}
	m, cmd := m.loadFullViewerBody(fold)
	if cmd == nil {
		m = fold(m)
	}
	return m, cmd
}

// viewerFullBodyMsg carries the formatted full body for a viewer that opened
// on the truncated copy in history.
type viewerFullBodyMsg struct {
	body    *responseBody
	content string
	folds   *jsonFolds
}

// loadFullViewerBody replaces a truncated history body in the viewer with the
// full one when the live response still holds it in memory. Cut JSON can be
// neither formatted nor folded. Formatting several MB takes a while, so it runs
// in the returned command; afterLoad, if set, runs when it is shown. The
// command is nil when the viewer already shows all there is.
func (m Model) loadFullViewerBody(afterLoad func(Model) Model) (Model, tea.Cmd) {
	ex, body := m.selectedExecution(), m.viewer.body
	if ex == nil || !ex.ResponseBodyTruncated || m.response.tab != bodyTab ||
		body == nil || body.truncated() || body.path != "" || isBinaryBody(body.data) {
		return m, nil
	}
	m.viewer.notice = "Loading the full body…"
	m.viewer.afterLoad = afterLoad
	width, _ := m.viewerTextSize()
	// Render the body of the viewer. The model's response can be another one by
	// now: a new run finished, or the tab under the viewer was closed.
	shown := m
	shown.response.result = &exec.ExecuteResult{Body: body.data}
	return m, func() tea.Msg {
		content := shown.viewResponseBody()
		folds := newJSONFolds(content, false, m.styles.mutedStyle)
		if folds != nil {
			folds.rowsAt(width)
		}
		return viewerFullBodyMsg{body: body, content: content, folds: folds}
	}
}

func (m Model) showFullViewerBody(msg viewerFullBodyMsg) (Model, tea.Cmd) {
	if m.viewer.body != msg.body {
		return m, nil // the viewer was closed or shows something else
	}
	copyText := stripANSI(string(msg.body.data))
	v := &m.viewer
	v.notice = ""
	v.filter.baseContent, v.filter.baseCopy = msg.content, copyText
	v.filter.source = &viewerFilterSource{raw: copyText}
	if strings.TrimSpace(v.filter.input.Value()) != "" {
		return m.startViewerFilter()
	}
	v.setFoldableBody(msg.content, copyText, msg.folds, max(1, m.width))
	if after := v.afterLoad; after != nil {
		v.afterLoad = nil
		m = after(m)
	}
	return m, nil
}

// highlightFoldCursor paints the rows of the cursor line in body, the visible
// rows of the viewer, without dropping their syntax colors.
func (m Model) highlightFoldCursor(body string) string {
	if m.viewer.folds == nil || !m.viewer.foldCursor {
		return body
	}
	width, height := m.viewerTextSize()
	start, end := m.viewer.folds.lineSpan(m.viewer.folds.cursor, width)
	// View clamps the offset in the same way.
	offset := max(0, min(m.viewer.text.offset, len(m.viewer.folds.rowsAt(width))-height))
	mark := sgrPrefix(m.styles.selectionStyle)
	if mark == "" {
		mark = "\x1b[7m" // no color support
	}
	rows := strings.Split(body, "\n")
	for r := max(start, offset); r < end && r-offset < len(rows); r++ {
		row := rows[r-offset]
		pad := strings.Repeat(" ", max(0, width-lipgloss.Width(row)))
		rows[r-offset] = mark + strings.ReplaceAll(row, "\x1b[0m", "\x1b[0m"+mark) + pad + "\x1b[0m"
	}
	return strings.Join(rows, "\n")
}
