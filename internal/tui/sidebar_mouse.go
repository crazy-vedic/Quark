package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// Columns of the expand/collapse icon, from the left edge of the pane content.
const (
	sidebarDisclosureStartX = 2
	sidebarDisclosureEndX   = 3
)

type sidebarListHitKind int

const (
	sidebarListHitTitle sidebarListHitKind = iota
	sidebarListHitMoreAbove
	sidebarListHitMoreBelow
	sidebarListHitCollection
	sidebarListHitCollectionDisclosure
	sidebarListHitRequest
)

type sidebarListHit struct {
	kind     sidebarListHitKind
	row      sidebarRow
	rowIndex int
}

func (m Model) handleSidebarWheel(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		return m.sidebarDown()
	case tea.MouseButtonWheelUp:
		return m.sidebarUp()
	default:
		return m, nil
	}
}

func (m Model) handleSidebarClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	layout := m.currentLayout()
	if !layout.sidebarRect().contains(msg.X, msg.Y) {
		return m, nil
	}

	m.focus = sidebarPane
	m.editor.field = noneField

	hit, ok := m.sidebarListHitAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}

	switch hit.kind {
	case sidebarListHitTitle:
		return m, nil
	case sidebarListHitMoreAbove:
		m.sidebar = m.sidebar.scrollBy(-1, m.sidebarVisible())
		return m, nil
	case sidebarListHitMoreBelow:
		m.sidebar = m.sidebar.scrollBy(1, m.sidebarVisible())
		return m, nil
	case sidebarListHitCollection:
		if m.sidebar.colCursor == hit.row.colIndex {
			return m.toggleSidebarCollectionExpand(hit.row.colIndex)
		}
		return m.selectSidebarCollection(hit.row.colIndex), nil
	case sidebarListHitCollectionDisclosure:
		return m.toggleSidebarCollectionExpand(hit.row.colIndex)
	case sidebarListHitRequest:
		return m.selectSidebarRequest(hit.row.colIndex, hit.row.reqIndex)
	default:
		return m, nil
	}
}

func (m Model) selectSidebarCollection(colIndex int) Model {
	if colIndex < 0 || colIndex > len(m.sidebar.collections) {
		return m
	}
	m.sidebar.colCursor = colIndex
	m.sidebar.reqCursor = -1
	m = m.ensureSidebarCollectionVisible()
	if colID, _ := m.sidebar.collection(colIndex); m.sidebar.expanded[colID] {
		m.sidebar.requests = m.sidebar.collectionRequests[colID]
	}
	return m
}

func (m Model) toggleSidebarCollectionExpand(colIndex int) (Model, tea.Cmd) {
	if colIndex < 0 || colIndex > len(m.sidebar.collections) {
		return m, nil
	}
	m.sidebar.colCursor = colIndex
	m.sidebar.reqCursor = -1
	m = m.ensureSidebarCollectionVisible()

	colID, _ := m.sidebar.collection(colIndex)
	if m.sidebar.expanded[colID] {
		m.sidebar.collapseSubtree(colID)
		m, _ = m.selectRequest(nil)
		return m, nil
	}

	m.sidebar.expanded[colID] = true
	if m.reader != nil {
		return m, loadRequestsCmd(m.ctx, m.reader, colID)
	}
	return m, nil
}

func (m Model) selectSidebarRequest(colIndex, reqIndex int) (Model, tea.Cmd) {
	if colIndex < 0 || colIndex > len(m.sidebar.collections) {
		return m, nil
	}
	colID, _ := m.sidebar.collection(colIndex)
	reqs := m.sidebar.collectionRequests[colID]
	if reqIndex < 0 || reqIndex >= len(reqs) {
		return m, nil
	}

	m.sidebar.colCursor = colIndex
	m.sidebar.reqCursor = reqIndex
	m = m.ensureSidebarCollectionVisible()
	m.sidebar.requests = reqs
	m.focus = requestPane
	return m.selectRequest(reqs[reqIndex])
}

func (m Model) sidebarContentRect(layout normalLayout) layoutRect {
	r := layout.sidebarRect()
	return layoutRect{
		left:   r.left + 1,
		top:    r.top + 1,
		right:  r.right - 1,
		bottom: r.bottom - 1,
	}
}

func (m Model) sidebarListWindow() (rows []sidebarRow, start, end int) {
	return m.sidebar.window(m.sidebarVisible())
}

// sidebarListHitAt returns what is drawn at terminal position x, y.
func (m Model) sidebarListHitAt(x, y int) (sidebarListHit, bool) {
	if m.width <= 0 || m.height <= 0 {
		return sidebarListHit{}, false
	}
	content := m.sidebarContentRect(m.currentLayout())
	if !content.contains(x, y) {
		return sidebarListHit{}, false
	}
	return m.sidebar.hitAt(x-content.left, y-content.top, m.sidebarVisible())
}

// sidebarTreeRowScreenPos returns a terminal position on the text of a row. ok is
// false when the row is scrolled out of view.
func (m Model) sidebarTreeRowScreenPos(rowIndex int) (x, y int, ok bool) {
	x, y, ok = m.sidebar.rowPos(rowIndex, m.sidebarVisible())
	if !ok {
		return 0, 0, false
	}
	content := m.sidebarContentRect(m.currentLayout())
	return content.left + x, content.top + y, true
}

func (m Model) sidebarRowIndexForCollection(colIndex int) (int, bool) {
	return m.sidebar.rowIndex(sidebarCollectionRow, colIndex, -1)
}

func (m Model) sidebarRowIndexForRequest(colIndex, reqIndex int) (int, bool) {
	return m.sidebar.rowIndex(sidebarRequestRow, colIndex, reqIndex)
}

// scrollBy scrolls the list by delta rows without moving the cursor, and stops
// at either end.
func (s sidebarState) scrollBy(delta, visible int) sidebarState {
	rows, _ := s.buildRows()
	target := s.offset + delta
	if target < 0 || (delta > 0 && target > max(0, len(rows)-visible)) {
		return s
	}
	s.offset = target
	return s
}

// hitAt returns what is drawn at x, y inside the pane content, where line 0 is
// the title. It must match the lines that view writes.
func (s sidebarState) hitAt(x, y, visible int) (sidebarListHit, bool) {
	if y == 0 {
		return sidebarListHit{kind: sidebarListHitTitle}, true
	}
	rows, start, end := s.window(visible)
	line := y - 1
	if start > 0 {
		if line == 0 {
			return sidebarListHit{kind: sidebarListHitMoreAbove}, true
		}
		line--
	}
	idx := start + line
	if idx >= end {
		if idx == end && end < len(rows) {
			return sidebarListHit{kind: sidebarListHitMoreBelow}, true
		}
		return sidebarListHit{}, false
	}
	row := rows[idx]
	kind := sidebarListHitCollection
	switch {
	case row.kind == sidebarRequestRow:
		kind = sidebarListHitRequest
	case x >= sidebarDisclosureStartX && x <= sidebarDisclosureEndX:
		kind = sidebarListHitCollectionDisclosure
	}
	return sidebarListHit{kind: kind, row: row, rowIndex: idx}, true
}

// rowPos is the inverse of hitAt: a position inside the pane content on the text
// of the row at rowIndex.
func (s sidebarState) rowPos(rowIndex, visible int) (x, y int, ok bool) {
	rows, start, end := s.window(visible)
	if rowIndex < start || rowIndex >= end {
		return 0, 0, false
	}
	y = 1 + rowIndex - start
	if start > 0 {
		y++
	}
	x = 5
	if rows[rowIndex].kind == sidebarRequestRow {
		x = 6
	}
	return x, y, true
}

// rowIndex returns the position of a row in the visible tree. reqIndex is -1 for
// a collection row.
func (s sidebarState) rowIndex(kind sidebarRowKind, colIndex, reqIndex int) (int, bool) {
	rows, _ := s.buildRows()
	for i, row := range rows {
		if row.kind == kind && row.colIndex == colIndex && row.reqIndex == reqIndex {
			return i, true
		}
	}
	return 0, false
}
