package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/keybindings"
)

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.panes.drag.border != 0 {
		return m.handlePaneDrag(msg)
	}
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
	// The pane geometry starts below the tab bar.
	if rows := m.tabBarRows(); rows > 0 {
		if msg.Y < rows && msg.Action == tea.MouseActionPress {
			return m.handleTabBarMouse(msg)
		}
		// A drag that reaches the bar goes on as if at the top of the panes.
		msg.Y = max(0, msg.Y-rows)
	}
	return m.handlePaneMouse(msg)
}

// handlePaneMouse handles a mouse event over the panes. Its position is
// relative to them, without the tab bar row.
func (m Model) handlePaneMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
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
			if m.editor.field == bodyField && m.requestBodyTextRect(layout).contains(msg.X, msg.Y) {
				var cmd tea.Cmd
				m.editor.body, cmd = m.editor.body.Update(msg)
				return m, cmd
			}
			if m.editor.field == noneField &&
				m.requestBodyPreviewRect(layout).contains(msg.X, msg.Y) {
				timingSpan := m.timing.Track("tui.handle_request_wheel")
				defer timingSpan.Done()
				m.editor.preview.SetDebugLog(m.debugLog, "request")
				m.editor.preview.SetTiming(m.timing)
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
					m.editor.preview.Scroll(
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

	if req, ok := m.newTabClickRequest(msg); ok {
		return m.openRequestTab(req)
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	if dragging, ok := m.startPaneDrag(msg); ok {
		return dragging, nil
	}

	pane, ok := layout.paneAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	// The URL line handles its own double-click word selection, so keep the
	// click sequence intact instead of resetting it here.
	textClick := pane == requestPane &&
		m.requestPaneChromeRects(layout).urlLine.contains(msg.X, msg.Y)
	if pane == requestPane && m.editor.field == noneField {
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
				m = m.openViewerForResponse()
				return m.loadFullViewerBody(nil)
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
	switch m.editor.field {
	case urlField:
		if m.requestPaneChromeRects(layout).urlLine.contains(msg.X, msg.Y) {
			return m.handleURLLineClick(msg)
		}
	case headersField, paramsField, pathField, bodyFormField:
		if m.pairs.editing {
			return m.handleHeaderEditClick(msg)
		}
	case authField:
		if m.editor.auth.editing {
			return m.handleAuthEditClick(msg)
		}
	case bodyField:
		ll := m.requestPaneLineLayout(layout)
		if msg.Y >= ll.editorContentY && msg.Y < ll.editorContentY+m.editor.body.Height() {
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
	if msg.Y >= m.height-1 {
		return m
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		if m.viewer.findOpen || m.viewer.filter.open {
			return m
		}
		m.viewer.notice = ""
		return m.clickFoldLine(msg.Y)
	}
	if !isMouseWheel(msg) {
		return m
	}
	width := max(1, m.width)
	height := max(1, m.height-1)
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		m.viewer.text.Scroll(3, width, height)
	case tea.MouseButtonWheelUp:
		m.viewer.text.Scroll(-3, width, height)
	}
	m.viewer.pullFoldCursor(width, height)
	return m
}

func (m Model) requestBodyTextRect(layout normalLayout) layoutRect {
	if m.editor.field != bodyField {
		return layoutRect{left: 1, top: 1, right: 0, bottom: 0}
	}
	ll := m.requestPaneLineLayout(layout)
	left := m.bodyTextareaTextLeft(layout)
	return layoutRect{
		left:   left,
		top:    ll.editorContentY,
		right:  left + max(1, m.editor.body.Width()) - 1,
		bottom: ll.editorContentY + max(1, m.editor.body.Height()) - 1,
	}
}

func (m Model) requestBodyPreviewRect(layout normalLayout) layoutRect {
	if m.editor.field != noneField || m.activeRequest == nil {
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
	m.editor.field = noneField

	if m.selectedExecution() == nil && m.response.result == nil {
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
		m.response.execCursor = idx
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
	m.editor.field = noneField
	layout := m.currentLayout()
	textRect := m.responseTextRect(layout)
	if !textRect.contains(msg.X, msg.Y) && len(m.response.executions) > 1 {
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
	m.response.text.SetDebugLog(m.debugLog, "response")
	m.response.text.SetTiming(m.timing)
	m.setResponseTextContent(timingSpan)
	width := max(1, textRect.right-textRect.left+1)
	height := max(1, textRect.bottom-textRect.top+1)
	switch msg.Button {
	case tea.MouseButtonWheelDown:
		m.response.text.Scroll(3, width, height, timingSpan)
	case tea.MouseButtonWheelUp:
		m.response.text.Scroll(-3, width, height, timingSpan)
	}
	return m, nil
}

// responseTextRect mirrors the response pane's body placement. The text
// component is intentionally passive: mouse ownership is decided here so
// scrolling over the surrounding pane can remain a history gesture.
func (m Model) responseTextRect(layout normalLayout) layoutRect {
	if m.selectedExecution() == nil && m.response.result == nil {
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
	if !m.response.historyPopupVisible() {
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
	indices, _, _ := m.response.historyWindow(maxVisible)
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
	if m.editor.field == methodField {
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

	switch m.editor.field {
	case headersField, paramsField, pathField, bodyFormField:
		if m.pairs.editing {
			return m.handleHeaderEditClick(msg)
		}
		return m.handleHeaderListClick(msg)
	case authField:
		return m.handleAuthEditClick(msg)
	case bodyField:
		ll := m.requestPaneLineLayout(layout)
		if msg.Y >= ll.editorContentY && msg.Y < ll.editorContentY+m.editor.body.Height() {
			return m.handleBodyTextareaClick(msg), nil
		}
	}

	return m, nil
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
