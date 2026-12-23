package tui

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// The tab bar is one row above the panes, shown only with several tabs. The
// panes are laid out as if the terminal were one row shorter (paneHeight);
// View puts the bar on top and handleMouse takes its row off again.

// tabBarRows is the height of the tab bar.
func (m Model) tabBarRows() int {
	if len(m.tabs.items) < 2 || m.effectiveDim() == DimAbsurd {
		return 0
	}
	return 1
}

// paneHeight is the height left for the panes and the status bar.
func (m Model) paneHeight() int { return m.height - m.tabBarRows() }

// withTabBar puts the tab bar above a normal-mode frame.
func (m Model) withTabBar(frame string) string {
	if m.tabBarRows() == 0 {
		return frame
	}
	return m.viewTabStrip() + "\n" + frame
}

// tabTitle names a tab after its request, or after its URL if it has none.
func (m Model) tabTitle(idx int) string {
	req, url := m.tabs.items[idx].request, m.tabs.items[idx].editor.url
	if idx == m.tabs.active {
		req, url = m.activeRequest, m.editor.url
	}
	title := url.Value()
	if req != nil {
		title = req.Name
		if strings.TrimSpace(title) == "" {
			title = req.URL
		}
	}
	title = strings.Join(strings.Fields(stripANSI(title)), " ")
	if title == "" {
		return "New tab"
	}
	return title
}

// tabMark is the sign before a tab's title: unsaved edits, a running request,
// or a response that was not looked at yet.
func (m Model) tabMark(idx int) string {
	t := m.tabs.items[idx]
	loading := t.loading
	if idx == m.tabs.active {
		loading = m.loading
	}
	switch {
	case m.tabUnsaved(idx):
		return "● "
	case loading:
		return "… "
	case t.unseen:
		return "✓ "
	}
	return ""
}

type tabCellKind int

const (
	tabCellTab tabCellKind = iota
	tabCellPrev
	tabCellNext
	tabCellNew
)

// tabCell is one clickable part of the tab bar, at columns [left, right].
type tabCell struct {
	kind        tabCellKind
	index       int // the tab, for tabCellTab
	text        string
	left, right int
}

const (
	tabTitleMax = 24
	tabTitleMin = 6
	// tabCellChrome is the width of " title × " without the title.
	tabCellChrome = 4
	tabNewLabel   = " + "
)

// tabCells lays the bar out in width columns. Titles shrink first. When the tabs
// still do not fit, only those around the shown one are drawn, with arrows that
// count the hidden ones.
func (m Model) tabCells(width int) []tabCell {
	titles := make([]string, len(m.tabs.items))
	longest := 0
	for i := range titles {
		titles[i] = m.tabMark(i) + m.tabTitle(i)
		longest = max(longest, lipgloss.Width(titles[i]))
	}
	limit := min(longest, tabTitleMax)
	total := func(limit int) int {
		sum := len(tabNewLabel)
		for _, title := range titles {
			sum += min(lipgloss.Width(title), limit) + tabCellChrome
		}
		return sum
	}
	for limit > tabTitleMin && total(limit) > width {
		limit--
	}
	if total(limit) <= width {
		return placeTabCells(m.tabWindow(titles, 0, len(titles), limit, true))
	}

	// Each arrow is a sign, a count and a space.
	arrow := len(strconv.Itoa(len(titles))) + 2
	room := width - 2*arrow
	limit = max(1, min(tabTitleMax, room-tabCellChrome))
	size := func(i int) int { return min(lipgloss.Width(titles[i]), limit) + tabCellChrome }
	start, end := m.tabs.active, m.tabs.active+1
	used := size(m.tabs.active)
	for grown := true; grown; {
		grown = false
		if end < len(titles) && used+size(end) <= room {
			used += size(end)
			end++
			grown = true
		}
		if start > 0 && used+size(start-1) <= room {
			start--
			used += size(start)
			grown = true
		}
	}
	return placeTabCells(m.tabWindow(titles, start, end, limit, false))
}

// tabWindow returns the cells for the tabs [start, end).
func (m Model) tabWindow(titles []string, start, end, limit int, withNew bool) []tabCell {
	var cells []tabCell
	if start > 0 {
		cells = append(cells, tabCell{kind: tabCellPrev, text: "‹" + strconv.Itoa(start) + " "})
	}
	for i := start; i < end; i++ {
		text := " " + truncate(titles[i], limit) + " × "
		if i == m.tabs.active {
			// Brackets show the current tab on terminals without color.
			text = "[" + truncate(titles[i], limit) + " ×]"
		}
		cells = append(cells, tabCell{index: i, text: text})
	}
	if hidden := len(titles) - end; hidden > 0 {
		cells = append(cells, tabCell{
			kind: tabCellNext, text: " " + strconv.Itoa(hidden) + "›",
		})
	}
	if withNew {
		cells = append(cells, tabCell{kind: tabCellNew, text: tabNewLabel})
	}
	return cells
}

// placeTabCells sets the columns of cells drawn from the left edge.
func placeTabCells(cells []tabCell) []tabCell {
	x := 0
	for i := range cells {
		cells[i].left = x
		x += lipgloss.Width(cells[i].text)
		cells[i].right = x - 1
	}
	return cells
}

func (m Model) viewTabStrip() string {
	var sb strings.Builder
	for _, cell := range m.tabCells(m.width) {
		style := m.styles.mutedStyle
		if cell.kind == tabCellTab && cell.index == m.tabs.active {
			style = m.styles.titleStyle
		}
		sb.WriteString(style.Render(cell.text))
	}
	return sb.String()
}

// handleTabBarMouse handles the mouse on the tab bar row: a click shows a tab, a
// click on its × or a middle click closes it.
func (m Model) handleTabBarMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress ||
		msg.Button != tea.MouseButtonLeft && msg.Button != tea.MouseButtonMiddle {
		return m, nil
	}
	for _, cell := range m.tabCells(m.width) {
		if msg.X < cell.left || msg.X > cell.right {
			continue
		}
		switch cell.kind {
		case tabCellPrev:
			return m.switchTab(m.tabs.active - 1)
		case tabCellNext:
			return m.switchTab(m.tabs.active + 1)
		case tabCellNew:
			return m.openBlankTab()
		}
		// The × is the last but one column.
		if msg.Button == tea.MouseButtonMiddle || msg.X == cell.right-1 {
			return m.requestCloseTab(cell.index)
		}
		return m.switchTab(cell.index)
	}
	return m, nil
}

// newTabClickRequest returns the sidebar request under a middle click or a
// ctrl+click, which open it in a new tab.
func (m Model) newTabClickRequest(msg tea.MouseMsg) (*domain.Request, bool) {
	if msg.Action != tea.MouseActionPress ||
		msg.Button != tea.MouseButtonMiddle && (msg.Button != tea.MouseButtonLeft || !msg.Ctrl) {
		return nil, false
	}
	hit, ok := m.sidebarListHitAt(msg.X, msg.Y)
	if !ok || hit.kind != sidebarListHitRequest {
		return nil, false
	}
	colID, _ := m.sidebar.collection(hit.row.colIndex)
	reqs := m.sidebar.collectionRequests[colID]
	if hit.row.reqIndex >= len(reqs) || reqs[hit.row.reqIndex] == nil {
		return nil, false
	}
	return reqs[hit.row.reqIndex], true
}

// viewTabConfirm asks whether to drop unsaved edits.
func (m Model) viewTabConfirm() string {
	title, verb := "Quit Quark?", "quit"
	names := m.unsavedTabTitles()
	if !m.tabs.confirm.quit {
		title, verb = "Close tab?", "close"
		names = nil
		if idx, ok := m.tabs.index(m.tabs.confirm.tab); ok {
			names = []string{m.tabTitle(idx)}
		}
	}
	width := max(10, min(m.width-4, 60))
	// Small terminals have no room for padding and blank lines.
	gap, padding := "\n\n", 1
	if m.height < 16 {
		gap, padding = "\n", 0
	}
	hints := m.renderHints([]hintItem{
		{Label: verb, Actions: []string{keybindings.ActionImportConfirm}},
		{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}},
	})
	inner := width - 4
	text := m.styles.titleStyle.Render(title) + gap +
		m.styles.warnStyle.Render("Unsaved edits will be lost:") + "\n" +
		truncate(strings.Join(names, ", "), inner) + gap +
		m.styles.mutedStyle.Render(hints)
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.warning).
		Padding(padding, 2).
		Width(width).
		Render(text)
	return clipToRows(
		lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box),
		m.width, m.height,
	)
}
