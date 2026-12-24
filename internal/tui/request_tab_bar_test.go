package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The bar must fit any width, always show the current tab, and have clickable
// columns that match what is drawn.
func TestTabBar_FitsAndMatchesItsCells(t *testing.T) {
	m := editorTestModel(t, tabRequest("tab 0"))
	for i := 1; i < 12; i++ {
		m, _ = m.openRequestTab(tabRequest(fmt.Sprintf("tab %d 名前 with a long name", i)))
	}
	require.Len(t, m.tabs.items, 12)
	for width := 20; width <= 260; width += 7 {
		for active := range m.tabs.items {
			m, _ = m.switchTab(active)
			cells := m.tabCells(width)
			x, shown := 0, false
			var text strings.Builder
			for _, cell := range cells {
				require.Equal(t, x, cell.left)
				require.Equal(t, lipgloss.Width(cell.text), cell.right-cell.left+1)
				x = cell.right + 1
				shown = shown || cell.kind == tabCellTab && cell.index == active
				text.WriteString(cell.text)
			}
			require.LessOrEqual(t, x, width, "width %d: %q", width, text.String())
			require.True(t, shown, "width %d must show tab %d", width, active)
			m.width = width
			require.Equal(t, text.String(), stripANSI(m.viewTabStrip()))
		}
	}
}

func TestTabBar_ArrowsAndIgnoredMouse(t *testing.T) {
	m := editorTestModel(t, tabRequest("0"))
	for i := 1; i < 12; i++ {
		m, _ = m.openRequestTab(tabRequest(fmt.Sprintf("%d long request name", i)))
	}
	m, _ = m.switchTab(6)
	m.width = 40
	cells := m.tabCells(40)
	require.Equal(t, tabCellPrev, cells[0].kind)
	last := cells[len(cells)-1]
	require.Equal(t, tabCellNext, last.kind)

	next, _ := m.handleTabBarMouse(press(cells[0].left, 0))
	assert.Equal(t, 5, requireModel(t, next).tabs.active)
	next, _ = m.handleTabBarMouse(press(last.right, 0))
	assert.Equal(t, 7, requireModel(t, next).tabs.active)

	next, _ = m.handleTabBarMouse(press(39, 0))
	assert.Equal(t, 6, requireModel(t, next).tabs.active, "past the last tab")
	next, _ = m.handleTabBarMouse(tea.MouseMsg{
		Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown,
	})
	assert.Equal(t, 6, requireModel(t, next).tabs.active)
}

func TestTabBar_TitlesHaveNoControlCharacters(t *testing.T) {
	req := tabRequest("a")
	req.Name = "evil\x1b[31m\nname"
	m := editorTestModel(t, req)
	m, _ = m.openBlankTab()
	assert.Equal(t, "evil name", m.tabTitle(0))
	assert.Equal(t, "New tab", m.tabTitle(1))
	m.editor.url.SetValue("https://typed.example")
	assert.Equal(t, "https://typed.example", m.tabTitle(1))
	req.Name = " "
	assert.Equal(t, req.URL, m.tabTitle(0))
}

// A selection drag goes on after the pointer crossed the bar.
func TestTabBar_DragAcrossTheBar(t *testing.T) {
	m := editorTestModel(t, tabRequest("a"))
	m, _ = m.openRequestTab(tabRequest("b"))
	m = m.WithActiveField(bodyField).WithBodyEdit()
	layout := m.currentLayout()
	left, top := m.bodyTextareaTextLeft(layout), m.requestPaneLineLayout(layout).editorContentY
	m, _ = updateModel(t, m, press(left+3, top+1))
	require.Equal(t, bodyField, m.editor.field, "the click lands one row below the bar")
	m, _ = updateModel(t, m, dragTo(left, 0))
	assert.Equal(t, "b", m.activeRequest.ID, "a drag does not press a tab")
	m, _ = updateModel(t, m, dragTo(left, top+1))
	assert.True(t, m.editor.bodySelection.Active())
}

func TestTabBar_ConfirmFitsSmallTerminals(t *testing.T) {
	m := twoTabs(t)
	m = press1(t, m, "u")
	m.editor.url.SetValue("changed")
	closing, _ := m.requestCloseTab(1)
	quitting, _ := m.quit()
	quitting.saving.running = 1
	for _, size := range [][2]int{{120, 40}, {40, 12}, {dimTinyMinW, dimTinyMinH}} {
		for text, m := range map[string]Model{
			"Close tab? close": closing, "Quit Quark? running save quit": quitting,
		} {
			m.width, m.height = size[0], size[1]
			view := stripANSI(m.View())
			assert.LessOrEqual(t, lipgloss.Height(view), m.height)
			assert.LessOrEqual(t, lipgloss.Width(view), m.width)
			for _, word := range append(strings.Fields(text), "b", "Esc", "cancel") {
				assert.Contains(t, view, word, "%v", size)
			}
		}
	}
}
