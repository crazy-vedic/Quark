package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/keybindings"
)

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

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.mode == viewerMode {
		return m.handleViewerMouse(msg), nil
	}
	if m.mode == envMode {
		return m.handleEnvMouse(msg), nil
	}
	if m.mode != normalMode {
		return m, nil
	}
	if m.effectiveDim() == DimAbsurd {
		return m, nil
	}
	// Shift+click extends the selection in the URL line and the body editor.
	// Everywhere else shift-clicks are ignored so terminals that support the
	// modifier-key native selection escape hatch can handle them themselves.
	if msg.Shift {
		return m.handleShiftClick(msg)
	}

	layout := m.currentLayout()

	if isMouseWheel(msg) {
		pane, ok := layout.paneAt(msg.X, msg.Y)
		if !ok {
			return m, nil
		}
		switch pane {
		case sidebarPane:
			return m.handleSidebarWheel(msg)
		case requestPane:
			if m.activeField == bodyField && m.requestBodyTextRect(layout).contains(msg.X, msg.Y) {
				var cmd tea.Cmd
				m.bodyTextarea, cmd = m.bodyTextarea.Update(msg)
				return m, cmd
			}
			if m.activeField == noneField &&
				m.requestBodyPreviewRect(layout).contains(msg.X, msg.Y) {
				timingSpan := m.timing.Track("tui.handle_request_wheel")
				defer timingSpan.Done()
				m.requestText.SetDebugLog(m.debugLog, "request")
				m.requestText.SetTiming(m.timing)
				m.setRequestTextContent(timingSpan)
				r := m.requestBodyPreviewRect(layout)
				delta := 0
				switch msg.Button {
				case tea.MouseButtonWheelDown:
					delta = 3
				case tea.MouseButtonWheelUp:
					delta = -3
				}
				if delta != 0 {
					m.requestText.Scroll(
						delta,
						max(1, r.right-r.left+1),
						max(1, r.bottom-r.top+1),
						timingSpan,
					)
				}
				return m, nil
			}
		case responsePane:
			return m.handleResponseWheel(msg)
		}
		return m, nil
	}

	// Dragging with the left button held extends the selection like a
	// shift+click, from where the press placed the cursor.
	// The release carries the pointer's final cell, which may have been held
	// back by the motion throttle, so it extends the selection as well.
	if (msg.Action == tea.MouseActionMotion || msg.Action == tea.MouseActionRelease) &&
		msg.Button == tea.MouseButtonLeft {
		msg.Shift = true
		return m.handleShiftClick(msg)
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	pane, ok := layout.paneAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	// The URL line handles its own double-click word selection, so keep the
	// click sequence intact instead of resetting it here.
	textClick := pane == requestPane &&
		m.requestPaneChromeRects(layout).urlLine.contains(msg.X, msg.Y)
	if pane == requestPane && m.activeField == noneField {
		r := m.requestBodyPreviewRect(layout)
		if r.contains(msg.X, msg.Y) {
			textClick = true
			if m.isDoubleTextClick(msg, "request") {
				return m.openViewerForRequest(), nil
			}
		}
	}
	if pane == responsePane {
		r := m.responseTextRect(layout)
		if r.contains(msg.X, msg.Y) {
			textClick = true
			if m.isDoubleTextClick(msg, "response") {
				return m.openViewerForResponse(), nil
			}
		}
	}
	if !textClick {
		m.lastTextClickSource = ""
	}

	switch pane {
	case sidebarPane:
		return m.handleSidebarClick(msg)
	case requestPane:
		return m.handleRequestClick(msg)
	case responsePane:
		return m.handleResponseClick(msg)
	}
	return m, nil
}

// handleShiftClick extends the active text selection to the clicked position.
// A left-button drag arrives here too, as motion events.
// It only acts on a request input that is being edited (URL, headers, auth,
// body); any other shift-click is ignored.
func (m Model) handleShiftClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	layout := m.currentLayout()
	if pane, ok := layout.paneAt(msg.X, msg.Y); !ok || pane != requestPane {
		return m, nil
	}
	switch m.activeField {
	case urlField:
		if m.requestPaneChromeRects(layout).urlLine.contains(msg.X, msg.Y) {
			return m.handleURLLineClick(msg)
		}
	case headersField, paramsField, pathField, bodyFormField:
		if m.headerEditing {
			return m.handleHeaderEditClick(msg)
		}
	case authField:
		if m.authEditor.editing {
			return m.handleAuthEditClick(msg)
		}
	case bodyField:
		ll := m.requestPaneLineLayout(layout)
		if msg.Y >= ll.editorContentY && msg.Y < ll.editorContentY+m.bodyTextarea.Height() {
			return m.handleBodyTextareaClick(msg), nil
		}
	}
	return m, nil
}

func (m *Model) isDoubleTextClick(msg tea.MouseMsg, source string) bool {
	now := m.now()
	withinTime := m.lastTextClickSource == source && !m.lastTextClick.IsZero() &&
		now.Sub(m.lastTextClick) <= viewerDoubleClickWindow*time.Millisecond
	withinCell := viewerAbs(msg.X-m.lastTextClickX) <= 1 && viewerAbs(msg.Y-m.lastTextClickY) <= 1
	m.lastTextClick = now
	m.lastTextClickX = msg.X
	m.lastTextClickY = msg.Y
	m.lastTextClickSource = source
	return withinTime && withinCell
}

func (m Model) handleViewerMouse(msg tea.MouseMsg) Model {
	if msg.Shift {
		return m
	}
	if !isMouseWheel(msg) || msg.Y >= m.height-1 {
		return m
	}
	width := max(1, m.width)
	height := max(1, m.height-1)
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		m.viewerText.Scroll(3, width, height)
	case tea.MouseButtonWheelUp:
		m.viewerText.Scroll(-3, width, height)
	}
	return m
}

func (m Model) requestBodyTextRect(layout normalLayout) layoutRect {
	if m.activeField != bodyField {
		return layoutRect{left: 1, top: 1, right: 0, bottom: 0}
	}
	ll := m.requestPaneLineLayout(layout)
	left := m.bodyTextareaTextLeft(layout)
	return layoutRect{
		left:   left,
		top:    ll.editorContentY,
		right:  left + max(1, m.bodyTextarea.Width()) - 1,
		bottom: ll.editorContentY + max(1, m.bodyTextarea.Height()) - 1,
	}
}

func (m Model) requestBodyPreviewRect(layout normalLayout) layoutRect {
	if m.activeField != noneField || m.activeRequest == nil {
		return layoutRect{left: 1, top: 1, right: 0, bottom: 0}
	}
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()
	return layoutRect{
		left:   content.left,
		top:    ll.editorContentY,
		right:  content.right,
		bottom: ll.contentBottom,
	}
}

func (m Model) handleResponseClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	layout := m.currentLayout()
	m.focus = responsePane
	m.activeField = noneField

	if m.selectedExecution() == nil && m.response == nil {
		return m, nil
	}

	tabs := m.responsePaneTabRects(layout)
	switch {
	case tabs.body.contains(msg.X, msg.Y):
		return m.handleResponseAction(actionTabBody)
	case tabs.headers.contains(msg.X, msg.Y):
		return m.handleResponseAction(actionTabHeaders)
	case tabs.raw.contains(msg.X, msg.Y):
		return m.handleResponseAction(actionTabRaw)
	}

	if idx, ok := m.responseHistoryHitAt(msg.X, msg.Y, layout); ok {
		m.execCursor = idx
		return m, m.loadSelectedExecutionBodyCmd()
	}
	return m, nil
}

func (m Model) handleResponseWheel(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	timingSpan := m.timing.Track("tui.handle_response_wheel")
	defer timingSpan.Done()
	started := time.Now()
	defer func() {
		logDebugTiming(m.debugLog, "handle_response_wheel", started,
			fmt.Sprintf("x=%d y=%d button=%d", msg.X, msg.Y, msg.Button))
	}()
	m.focus = responsePane
	m.activeField = noneField
	layout := m.currentLayout()
	textRect := m.responseTextRect(layout)
	if !textRect.contains(msg.X, msg.Y) && len(m.executions) > 1 {
		if msg.Button == tea.MouseButtonWheelDown {
			return m.handleResponseAction("history_next", timingSpan)
		}
		if msg.Button == tea.MouseButtonWheelUp {
			return m.handleResponseAction("history_prev", timingSpan)
		}
	}
	if !textRect.contains(msg.X, msg.Y) {
		return m, nil
	}
	m.responseText.SetDebugLog(m.debugLog, "response")
	m.responseText.SetTiming(m.timing)
	m.setResponseTextContent(timingSpan)
	width := max(1, textRect.right-textRect.left+1)
	height := max(1, textRect.bottom-textRect.top+1)
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		m.responseText.Scroll(3, width, height, timingSpan)
	case tea.MouseButtonWheelUp:
		m.responseText.Scroll(-3, width, height, timingSpan)
	}
	return m, nil
}

// responseTextRect mirrors the response pane's body placement. The text
// component is intentionally passive: mouse ownership is decided here so
// scrolling over the surrounding pane can remain a history gesture.
func (m Model) responseTextRect(layout normalLayout) layoutRect {
	if m.selectedExecution() == nil && m.response == nil {
		return layoutRect{left: 1, top: 1, right: 0, bottom: 0}
	}

	content := layout.responseContentRect()
	tabs := m.responsePaneTabRects(layout)
	top := tabs.tabBarY + 2
	bottom := content.bottom
	bodyLines := bottom - top + 1
	if bodyLines <= 0 {
		return layoutRect{left: 1, top: 1, right: 0, bottom: 0}
	}

	// In historical view the popup is rendered beside the text when there is
	// enough room, or below it when the pane is narrow. Keep both regions out
	// of the scrollable text hit target.
	popup := m.viewExecutionHistoryPopup(content.right-content.left+1, bodyLines)
	if popup != "" {
		popupWidth := lipgloss.Width(popup)
		bodyWidth := content.right - content.left + 1 - popupWidth - 4
		if bodyWidth >= 18 {
			return layoutRect{
				left:   content.left,
				top:    top,
				right:  content.left + bodyWidth - 1,
				bottom: bottom,
			}
		}
		popupRows := lipgloss.Height(popup)
		if popupRows < bodyLines {
			bodyLines -= popupRows + 1
			if bodyLines < 1 {
				return layoutRect{left: 1, top: 1, right: 0, bottom: 0}
			}
			bottom = top + bodyLines - 1
		}
	}

	return layoutRect{left: content.left, top: top, right: content.right, bottom: bottom}
}

// responseHistoryHitAt returns the execution index under (x,y) when the history
// popup is visible on the right side of the response pane.
func (m Model) responseHistoryHitAt(x, y int, layout normalLayout) (int, bool) {
	if !m.executionHistoryPopupVisible() {
		return 0, false
	}
	content := layout.responseContentRect()
	innerW := max(1, content.right-content.left+1)
	if innerW < 64 {
		return 0, false
	}

	tabs := m.responsePaneTabRects(layout)
	// Body region starts two rows after the tab bar (tab line + blank line).
	bodyTop := tabs.tabBarY + 2
	bodyBottom := content.bottom
	bodyLines := bodyBottom - bodyTop + 1
	if bodyLines < 6 {
		return 0, false
	}

	popup := m.viewExecutionHistoryPopup(innerW, bodyLines)
	if popup == "" {
		return 0, false
	}
	popupW := lipgloss.Width(popup)
	bodyWidth := innerW - popupW - 4
	if bodyWidth < 18 {
		return 0, false
	}

	popupLeft := content.left + bodyWidth + 2 // gap between body and popup
	popupRight := popupLeft + popupW - 1
	if x < popupLeft || x > popupRight || y < bodyTop {
		return 0, false
	}

	maxVisible := min(historyPopupVisibleRows, bodyLines-3)
	if maxVisible < 3 {
		return 0, false
	}
	indices, _, _ := m.visibleExecutionHistoryWindow(maxVisible)
	// Popup chrome: title row, then "more above"/blank row, then history lines.
	// Border adds 1 row/col of padding around the inner content.
	innerY := y - bodyTop - 1 // account for top border
	row := innerY - 2         // skip title + spacer
	if row < 0 || row >= len(indices) {
		return 0, false
	}
	return indices[row], true
}

func (m Model) handleRequestClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	layout := m.currentLayout()
	chrome := m.requestPaneChromeRects(layout)

	m.focus = requestPane

	// While the method is being typed, clicks on the badge keep the input open
	// and clicks anywhere else cancel the edit, as Esc does.
	if m.activeField == methodField {
		if chrome.methodBadge.contains(msg.X, msg.Y) {
			return m, nil
		}
		m = m.cancelActiveFieldEdit()
	}

	switch {
	case chrome.sendButton.contains(msg.X, msg.Y):
		return m.handleRequestAction(keybindings.ActionSendRequest)
	case chrome.methodBadge.contains(msg.X, msg.Y):
		return m.handleRequestAction(keybindings.ActionMethodNext)
	case chrome.urlLine.contains(msg.X, msg.Y):
		return m.handleURLLineClick(msg)
	}

	switch m.activeField {
	case headersField, paramsField, pathField, bodyFormField:
		if m.headerEditing {
			return m.handleHeaderEditClick(msg)
		}
		return m.handleHeaderListClick(msg)
	case authField:
		return m.handleAuthEditClick(msg)
	case bodyField:
		ll := m.requestPaneLineLayout(layout)
		if msg.Y >= ll.editorContentY && msg.Y < ll.editorContentY+m.bodyTextarea.Height() {
			return m.handleBodyTextareaClick(msg), nil
		}
	}

	return m, nil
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
	m.activeField = noneField

	hit, ok := m.sidebarListHitAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}

	switch hit.kind {
	case sidebarListHitTitle:
		return m, nil
	case sidebarListHitMoreAbove:
		if m.sidebar.offset > 0 {
			m.sidebar.offset--
		}
		return m, nil
	case sidebarListHitMoreBelow:
		rows, _ := m.sidebar.buildRows()
		maxScroll := max(0, len(rows)-m.sidebarVisible())
		if m.sidebar.offset < maxScroll {
			m.sidebar.offset++
		}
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
	if colIndex < 0 || colIndex >= len(m.sidebar.collections) {
		return m
	}
	m.sidebar.colCursor = colIndex
	m.sidebar.reqCursor = -1
	m = m.ensureSidebarCollectionVisible()
	if colID := m.sidebar.collections[colIndex].ID; m.sidebar.expanded[colID] {
		m.sidebar.requests = m.sidebar.collectionRequests[colID]
	}
	return m
}

func (m Model) toggleSidebarCollectionExpand(colIndex int) (Model, tea.Cmd) {
	if colIndex < 0 || colIndex >= len(m.sidebar.collections) {
		return m, nil
	}
	m.sidebar.colCursor = colIndex
	m.sidebar.reqCursor = -1
	m = m.ensureSidebarCollectionVisible()

	colID := m.sidebar.collections[colIndex].ID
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
	if colIndex < 0 || colIndex >= len(m.sidebar.collections) {
		return m, nil
	}
	colID := m.sidebar.collections[colIndex].ID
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
	rows, _ = m.sidebar.buildRows()
	visible := m.sidebarVisible()
	start = min(m.sidebar.offset, max(0, len(rows)-visible))
	end = min(len(rows), start+visible)
	return rows, start, end
}

func (m Model) sidebarListHitAt(x, y int) (sidebarListHit, bool) {
	if m.width <= 0 || m.height <= 0 {
		return sidebarListHit{}, false
	}

	layout := m.currentLayout()
	content := m.sidebarContentRect(layout)
	if !content.contains(x, y) {
		return sidebarListHit{}, false
	}

	innerY := y - content.top
	if innerY == 0 {
		return sidebarListHit{kind: sidebarListHitTitle}, true
	}

	rows, start, end := m.sidebarListWindow()
	listLine := innerY - 1
	line := 0

	if start > 0 {
		if listLine == line {
			return sidebarListHit{kind: sidebarListHitMoreAbove}, true
		}
		line++
	}

	visibleRows := end - start
	if listLine-line < visibleRows {
		idx := start + (listLine - line)
		row := rows[idx]
		contentX := x - content.left
		kind := sidebarListHitCollection
		switch row.kind {
		case sidebarRequestRow:
			kind = sidebarListHitRequest
		case sidebarCollectionRow:
			if contentX >= sidebarDisclosureStartX && contentX <= sidebarDisclosureEndX {
				kind = sidebarListHitCollectionDisclosure
			}
		}
		return sidebarListHit{kind: kind, row: row, rowIndex: idx}, true
	}
	line += visibleRows

	if end < len(rows) && listLine == line {
		return sidebarListHit{kind: sidebarListHitMoreBelow}, true
	}

	return sidebarListHit{}, false
}

func (m Model) sidebarTreeRowScreenPos(rowIndex int) (x, y int, ok bool) {
	rows, start, end := m.sidebarListWindow()
	if rowIndex < start || rowIndex >= end {
		return 0, 0, false
	}

	layout := m.currentLayout()
	content := m.sidebarContentRect(layout)

	listLine := rowIndex - start
	if start > 0 {
		listLine++
	}
	y = content.top + 1 + listLine
	x = content.left + 5
	if rowIndex < len(rows) && rows[rowIndex].kind == sidebarRequestRow {
		x = content.left + 6
	}
	return x, y, true
}

func (m Model) sidebarRowIndexForCollection(colIndex int) (int, bool) {
	rows, _ := m.sidebar.buildRows()
	for i, row := range rows {
		if row.kind == sidebarCollectionRow && row.colIndex == colIndex {
			return i, true
		}
	}
	return 0, false
}

func (m Model) sidebarRowIndexForRequest(colIndex, reqIndex int) (int, bool) {
	rows, _ := m.sidebar.buildRows()
	for i, row := range rows {
		if row.kind == sidebarRequestRow && row.colIndex == colIndex && row.reqIndex == reqIndex {
			return i, true
		}
	}
	return 0, false
}

func isMouseWheel(msg tea.MouseMsg) bool {
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown,
		tea.MouseButtonWheelLeft, tea.MouseButtonWheelRight:
		return true
	default:
		return false
	}
}
