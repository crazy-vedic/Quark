package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// sidebarViewOptions is what the sidebar needs from Model to draw itself.
type sidebarViewOptions struct {
	width, height int // inner size, without the border
	visible       int // list rows that fit, see Model.sidebarVisible
	focused       bool
	styles        styleSet
	addKeys       string // key hint for adding a collection, shown when there are none
}

func (m Model) viewSidebar(w, h int) string {
	opts := sidebarViewOptions{
		width:   w,
		height:  h,
		visible: m.sidebarVisible(),
		focused: m.focus == sidebarPane,
		styles:  m.styles,
	}
	if len(m.sidebar.collections) == 0 {
		opts.addKeys = m.renderHintKeys([]string{"sidebar_add"}, false)
	}
	return m.sidebar.view(opts)
}

// view renders the sidebar pane, border included.
func (s sidebarState) view(o sidebarViewOptions) string {
	border := o.styles.inactiveBorder
	if o.focused {
		border = o.styles.activeBorder
	}

	var sb strings.Builder
	sb.WriteString(o.styles.titleStyle.Render("Collections"))
	sb.WriteString("\n")

	rows, start, end := s.window(o.visible)
	if start > 0 {
		sb.WriteString(o.styles.mutedStyle.Render("  ↑ more above"))
		sb.WriteString("\n")
	}
	for _, row := range rows[start:end] {
		switch row.kind {
		case sidebarCollectionRow:
			sb.WriteString(s.viewCollectionRow(row, o))
		case sidebarRequestRow:
			sb.WriteString(s.viewRequestRow(row, o))
		}
		sb.WriteString("\n")
	}
	if end < len(rows) {
		sb.WriteString(o.styles.mutedStyle.Render("  ↓ more below"))
		sb.WriteString("\n")
	}

	if len(s.collections) == 0 {
		sb.WriteString("\n")
		sb.WriteString(o.styles.mutedStyle.Render(
			"  No collections.\n  Press " + o.addKeys + " to add.",
		))
	}

	// Clip the text, not the frame, so a short pane keeps its bottom border.
	content := clipToRows(strings.TrimSuffix(sb.String(), "\n"), o.width, o.height)
	return border.Width(o.width).Height(o.height).MaxHeight(o.height + 2).Render(content)
}

func (s sidebarState) viewCollectionRow(row sidebarRow, o sidebarViewOptions) string {
	colID, colName := s.collection(row.colIndex)
	isSelected := row.colIndex == s.colCursor && s.reqCursor == -1
	cursor := strings.Repeat("  ", row.depth) + "  "
	if isSelected && o.focused {
		cursor = strings.Repeat("  ", row.depth) + "▸ "
	}
	branch := ""
	if row.depth > 0 {
		branch = "└─ "
	}
	icon := "▶ "
	if s.expanded[colID] {
		icon = "▼ "
	}
	innerW := max(1, o.width-2)
	line := cursor + branch + icon + truncate(colName, innerW-4)
	if isSelected {
		return lipgloss.NewStyle().Foreground(o.styles.accent).Bold(true).Render(line)
	}
	return lipgloss.NewStyle().Foreground(o.styles.foreground).Render(line)
}

func (s sidebarState) viewRequestRow(row sidebarRow, o sidebarViewOptions) string {
	colID, _ := s.collection(row.colIndex)
	req := s.collectionRequests[colID][row.reqIndex]
	isSelected := row.colIndex == s.colCursor && row.reqIndex == s.reqCursor
	cursor := strings.Repeat("  ", row.depth) + "  "
	if isSelected {
		cursor = strings.Repeat("  ", row.depth) + "▸ "
	}
	innerW := max(1, o.width-2)
	badge := o.styles.methodBadge(req.Method)
	nameWidth := innerW - lipgloss.Width(cursor) - lipgloss.Width(badge) - 1
	label := req.Name
	if req.Disabled {
		label += " (off)"
	}
	line := cursor + badge + " " + truncate(label, nameWidth)
	switch {
	case isSelected && req.Disabled:
		return lipgloss.NewStyle().Foreground(o.styles.info).Faint(true).Render(line)
	case isSelected:
		return lipgloss.NewStyle().Foreground(o.styles.info).Render(line)
	case req.Disabled:
		return o.styles.mutedStyle.Faint(true).Render(line)
	default:
		return o.styles.mutedStyle.Render(line)
	}
}
