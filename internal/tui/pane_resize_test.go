package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// paneFixture is jumpFixture (a request and a response are open) at w x h with
// a config directory, so sizes can be saved.
func paneFixture(t *testing.T, w, h int, sizes config.PaneSizes) Model {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.UI.SidebarWidth = sizes.SidebarWidth
	cfg.UI.SidebarShare = sizes.SidebarShare
	cfg.UI.RequestShare = sizes.RequestShare
	m := jumpFixtureWith(t, New(Deps{
		Config: cfg, ConfigDir: dir, Resolver: keybindings.NewResolver(cfg.Keybindings),
	}))
	return paneResizeTo(t, m, w, h)
}

func paneResizeTo(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return requireModel(t, updated)
}

func paneMouse(
	t *testing.T, m Model, action tea.MouseAction, button tea.MouseButton, x, y int,
) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: action, Button: button})
	return requireModel(t, updated), cmd
}

// borderCell returns a cell on border as laid out now.
func borderCell(m Model, border paneBorder) (x, y int) {
	l := m.currentLayout()
	switch border {
	case borderSidebarMain:
		return l.sidebarRect().right, 5
	case borderSidebarRequest:
		return 5, l.sidebarRect().bottom
	default:
		return l.requestRect().left + 5, l.requestRect().bottom
	}
}

func savedSizes(t *testing.T, m Model) config.PaneSizes {
	t.Helper()
	cfg, err := config.Load(m.configDir)
	require.NoError(t, err)
	return cfg.UI.PaneSizes()
}

func TestApplyPaneSizesZeroKeepsDefaultLayout(t *testing.T) {
	for w := 24; w <= 200; w += 7 {
		for h := 8; h <= 60; h++ {
			l := layoutFor(w, h, DimAuto, requestPane)
			assert.Equal(t, l, applyPaneSizes(l, config.PaneSizes{}))
		}
	}
}

// Any preference must give panes that still add up to the default layout's
// area, and must not go below a minimum the default layout respects.
func TestApplyPaneSizesClampsToMinimums(t *testing.T) {
	prefs := []config.PaneSizes{
		{SidebarWidth: 1, SidebarShare: 0.001, RequestShare: 0.001},
		{SidebarWidth: 9999, SidebarShare: 0.999, RequestShare: 0.999},
		{SidebarWidth: 40, SidebarShare: 0.5, RequestShare: 0.3},
		{SidebarShare: 0.4},
		{RequestShare: 0.7},
	}
	for w := 24; w <= 200; w += 7 {
		for h := 8; h <= 60; h++ {
			for _, mode := range []DimMode{DimWide, DimNarrow} {
				def := layoutFor(w, h, mode, sidebarPane)
				for _, p := range prefs {
					got := applyPaneSizes(def, p)
					at := fmt.Sprintf("%dx%d %s %+v", w, h, mode, p)
					require.GreaterOrEqual(t, got.requestH, min(minUserPaneRows, def.requestH), at)
					require.GreaterOrEqual(
						t,
						got.responseH,
						min(minUserPaneRows, def.responseH),
						at,
					)
					if mode == DimNarrow {
						require.Equal(t, def.stackedRows(), got.stackedRows(), at)
						require.GreaterOrEqual(
							t,
							got.sidebarInnerH,
							min(minUserPaneRows, def.sidebarInnerH),
							at,
						)
						require.Equal(t, def.sidebarW, got.sidebarW, "width is fixed when stacked")
						continue
					}
					require.Equal(t, def.requestH+def.responseH, got.requestH+got.responseH, at)
					require.Equal(t, def.sidebarW+def.mainW, got.sidebarW+got.mainW, at)
					require.GreaterOrEqual(t, got.sidebarW, min(minUserSidebarW, def.sidebarW), at)
					require.GreaterOrEqual(t, got.mainW, min(minUserMainW, def.mainW), at)
				}
			}
		}
	}
}

func TestShareRoundTripsEveryRowCount(t *testing.T) {
	for total := 2; total <= 300; total++ {
		for rows := 1; rows < total; rows++ {
			share := shareFrom(rows, total)
			require.Equal(t, rows, shareOf(share, total))
			require.True(t, share > 0 && share < 1)
		}
	}
}

// The view must draw each pane's corners where the mouse geometry says they
// are, without overflow, for extreme sizes and with editors open.
func TestResizedPanesDrawWhereTheMouseExpectsThem(t *testing.T) {
	prefs := []config.PaneSizes{
		{},
		{SidebarWidth: 1, SidebarShare: 0.001, RequestShare: 0.001},
		{SidebarWidth: 9999, SidebarShare: 0.999, RequestShare: 0.999},
		{SidebarWidth: 9999, SidebarShare: 0.001, RequestShare: 0.001},
		{SidebarWidth: 45, SidebarShare: 0.4, RequestShare: 0.6},
	}
	sizes := [][2]int{
		{200, 60},
		{120, 40},
		{84, 20},
		{80, 18},
		{79, 24},
		{60, 20},
		{48, 14},
		{40, 12},
		{24, 8},
	}
	editors := map[string]func(Model) Model{
		"none":    func(m Model) Model { return m },
		"body":    func(m Model) Model { return m.beginBodyEdit() },
		"headers": func(m Model) Model { return m.beginHeadersEdit() },
		"options": func(m Model) Model { return m.beginOptionsEdit() },
	}
	for _, p := range prefs {
		for name, open := range editors {
			for _, sz := range sizes {
				m := paneFixture(t, sz[0], sz[1], p)
				m.focus = requestPane
				m = open(m)
				at := fmt.Sprintf("%v %+v editor=%s", sz, p, name)
				require.False(t, frameOverflows(m.View(), m.width, m.height), at)

				lines := strings.Split(ansi.Strip(m.View()), "\n")
				l := m.currentLayout()
				for _, r := range []layoutRect{l.sidebarRect(), l.requestRect(), l.responseRect()} {
					if !jumpRectVisible(r) {
						continue
					}
					assert.Equal(t, "╭", ansi.Cut(lines[r.top], r.left, r.left+1), at)
					assert.Equal(t, "╯", ansi.Cut(lines[r.bottom], r.right, r.right+1), at)
				}
			}
		}
	}
}

func TestPreferenceSurvivesShrinkingTheTerminal(t *testing.T) {
	pref := config.PaneSizes{SidebarWidth: 60, RequestShare: 0.8}
	m := paneFixture(t, 160, 50, pref)
	before := m.currentLayout()
	require.Equal(t, 60, before.sidebarW)

	m = paneResizeTo(t, m, 90, 20)
	require.Less(t, m.currentLayout().sidebarW, 60)

	// A key that cannot change the clamped size must not replace the preference.
	m = pressRune(t, m, '>')
	assert.Contains(t, m.statusErr, "cannot get any wider")
	assert.Equal(t, pref, m.panes.sizes)

	m = paneResizeTo(t, m, 40, 12) // tiny
	m = paneResizeTo(t, m, 160, 50)
	assert.Equal(t, before, m.currentLayout())
}

func TestPaneSizeKeysResizeTheFocusedPane(t *testing.T) {
	type delta struct{ sidebarW, sidebarH, request int }
	tests := []struct {
		name  string
		w, h  int
		focus paneID
		key   rune
		want  delta
	}{
		{"wide sidebar wider", 120, 40, sidebarPane, '>', delta{sidebarW: 2}},
		{"wide sidebar narrower", 120, 40, sidebarPane, '<', delta{sidebarW: -2}},
		{"wide request wider", 120, 40, requestPane, '>', delta{sidebarW: -2}},
		{"wide response narrower", 120, 40, responsePane, '<', delta{sidebarW: 2}},
		{"wide request taller", 120, 40, requestPane, '+', delta{request: 1}},
		{"wide request shorter", 120, 40, requestPane, '-', delta{request: -1}},
		{"wide response taller", 120, 40, responsePane, '+', delta{request: -1}},
		{"wide response shorter", 120, 40, responsePane, '-', delta{request: 1}},
		{"narrow request taller", 60, 30, requestPane, '+', delta{request: 1}},
		{"narrow response taller", 60, 30, responsePane, '+', delta{request: -1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := paneFixture(t, tt.w, tt.h, config.PaneSizes{})
			m.focus = tt.focus
			before := m.currentLayout()
			m = pressRune(t, m, tt.key)
			after := m.currentLayout()
			assert.Equal(t, tt.want, delta{
				after.sidebarW - before.sidebarW,
				after.sidebarInnerH - before.sidebarInnerH,
				after.requestH - before.requestH,
			})
			assert.Equal(t, tt.focus, m.focus)
		})
	}

	t.Run("narrow sidebar taller", func(t *testing.T) {
		m := paneFixture(t, 60, 30, config.PaneSizes{})
		before := m.currentLayout().sidebarInnerH
		m = pressRune(t, m, '+')
		assert.Equal(t, before+1, m.currentLayout().sidebarInnerH)
		m = pressRune(t, m, '-')
		assert.Equal(t, before, m.currentLayout().sidebarInnerH)
	})
}

func TestPaneSizeKeysExplainWhenNothingCanChange(t *testing.T) {
	tests := []struct {
		w, h int
		key  rune
		want string
	}{
		{120, 40, '+', "always has full height"},
		{60, 30, '>', "only their height can change"},
		{40, 12, '+', "Only one pane is shown"},
		{40, 12, '<', "Only one pane is shown"},
	}
	for _, tt := range tests {
		m := pressRune(t, paneFixture(t, tt.w, tt.h, config.PaneSizes{}), tt.key)
		assert.Contains(t, m.statusErr, tt.want)
		assert.Equal(t, config.PaneSizes{}, m.panes.sizes)
		assert.False(t, m.panes.unsaved)
	}
}

func TestPaneSizeKeysStopAtTheMinimumAndComeBack(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {60, 30}, {48, 15}} {
		m := paneFixture(t, sz[0], sz[1], config.PaneSizes{})
		m.focus = requestPane
		start := m.currentLayout().requestH
		steps := 0
		for !strings.Contains(m.statusErr, "cannot get any taller") {
			m = pressRune(t, m, '+')
			steps++
			require.Less(t, steps, 100)
		}
		for range steps - 1 {
			m = pressRune(t, m, '-')
		}
		assert.Equal(t, start, m.currentLayout().requestH, "%v", sz)
		assert.Empty(t, m.statusErr, "a resize clears the old message")
	}
}

func TestPaneSizeKeysTypeTextInAnEditor(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	m.focus = requestPane
	m, _ = m.beginURLEdit()
	for _, r := range "<>+-=" {
		m = pressRune(t, m, r)
	}
	assert.Contains(t, m.editor.url.Value(), "<>+-=")
	assert.Equal(t, config.PaneSizes{}, m.panes.sizes)
}

func TestPaneSizeKeysSaveOnceAfterTheySettle(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	path := filepath.Join(m.configDir, "config.toml")
	for range 3 {
		m = pressRune(t, m, '>')
	}
	require.NoFileExists(t, path)

	// The timers of the first two presses do nothing.
	updated, cmd := m.Update(paneSizesSettledMsg{seq: m.panes.saveSeq - 1})
	require.Nil(t, cmd)
	m = requireModel(t, updated)

	updated, cmd = m.Update(paneSizesSettledMsg{seq: m.panes.saveSeq})
	require.NotNil(t, cmd)
	m = requireModel(t, updated)
	require.True(t, m.configSaving)
	updated, _ = m.Update(cmd())
	m = requireModel(t, updated)
	assert.False(t, m.panes.unsaved)
	assert.Equal(t, config.PaneSizes{SidebarWidth: 32}, savedSizes(t, m))
}

func TestPaneSizeSaveWaitsForAnotherConfigWrite(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	m = pressRune(t, m, '>')
	m.configSaving = true
	seq := m.panes.saveSeq
	updated, cmd := m.Update(paneSizesSettledMsg{seq: seq})
	m = requireModel(t, updated)
	require.NotNil(t, cmd, "the save is tried again later")
	assert.Equal(t, seq+1, m.panes.saveSeq)
	assert.True(t, m.panes.unsaved)
}

func TestPaneSizeSaveFailureIsReportedAndRetriedAtExit(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	path := filepath.Join(m.configDir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte("not toml ["), 0o600))
	m = pressRune(t, m, '>')
	updated, cmd := m.Update(paneSizesSettledMsg{seq: m.panes.saveSeq})
	m = requireModel(t, updated)
	updated, _ = m.Update(cmd())
	m = requireModel(t, updated)
	assert.Contains(t, m.statusErr, "Save pane sizes")
	assert.Equal(t, 28, m.currentLayout().sidebarW, "the size stays for this session")
	require.Error(t, m.FlushPaneSizes())

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "not toml [", string(raw), "a broken file is not overwritten")

	require.NoError(t, os.Remove(path))
	require.NoError(t, m.FlushPaneSizes())
	assert.Equal(t, 28, savedSizes(t, m).SidebarWidth)
}

func TestFlushPaneSizesWritesNothingWithoutAChange(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{SidebarWidth: 40})
	require.NoError(t, m.FlushPaneSizes())
	assert.NoFileExists(t, filepath.Join(m.configDir, "config.toml"))
}

func TestResetPaneSizes(t *testing.T) {
	m := paneFixture(
		t,
		120,
		40,
		config.PaneSizes{SidebarWidth: 50, SidebarShare: 0.5, RequestShare: 0.2},
	)
	m = pressRune(t, m, '=')
	assert.Equal(t, layoutFor(120, 40, DimWide, sidebarPane), m.currentLayout())
	assert.Equal(t, "Pane sizes reset", m.statusSuccess)
	require.NoError(t, m.FlushPaneSizes())
	assert.Equal(t, config.PaneSizes{}, savedSizes(t, m))

	m = pressRune(t, m, '=')
	assert.Contains(t, m.statusSuccess, "already the default")
}

func TestDragBorderFollowsThePointerAndSavesAtTheEnd(t *testing.T) {
	tests := []struct {
		name   string
		w, h   int
		border paneBorder
		dx, dy int
	}{
		{"wide sidebar", 120, 40, borderSidebarMain, 12, 0},
		{"wide split", 120, 40, borderRequestResponse, 0, -6},
		{"narrow sidebar", 60, 40, borderSidebarRequest, 0, 5},
		{"narrow split", 60, 40, borderRequestResponse, 0, 4},
	}
	for _, tt := range tests {
		// Both cells of the border can be grabbed.
		for _, facing := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s cell %d", tt.name, facing), func(t *testing.T) {
				m := paneFixture(t, tt.w, tt.h, config.PaneSizes{})
				start := m.currentLayout().borderSize(tt.border)
				x, y := borderCell(m, tt.border)
				if tt.border == borderSidebarMain {
					x += facing
				} else {
					y += facing
				}
				focus, cursor := m.focus, m.sidebar.colCursor

				m, cmd := paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, x, y)
				require.Nil(t, cmd)
				m, cmd = paneMouse(
					t,
					m,
					tea.MouseActionMotion,
					tea.MouseButtonLeft,
					x+tt.dx/2,
					y+tt.dy/2,
				)
				require.Nil(t, cmd, "motion must not write config.toml")
				assert.Equal(t, start+(tt.dx+tt.dy)/2, m.currentLayout().borderSize(tt.border))

				// The release carries the last position.
				m, cmd = paneMouse(
					t,
					m,
					tea.MouseActionRelease,
					tea.MouseButtonLeft,
					x+tt.dx,
					y+tt.dy,
				)
				require.NotNil(t, cmd)
				assert.Equal(t, start+tt.dx+tt.dy, m.currentLayout().borderSize(tt.border))
				updated, _ := m.Update(cmd())
				m = requireModel(t, updated)
				assert.Equal(t, m.panes.sizes, savedSizes(t, m))

				assert.Equal(t, focus, m.focus)
				assert.Equal(t, cursor, m.sidebar.colCursor)
				assert.Zero(t, m.panes.drag)
			})
		}
	}
}

func TestDragBorderKeepsAnOpenEditorAndItsSelection(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	m.focus = requestPane
	m = m.beginBodyEdit()
	m.editor.body.SetValue("some body text")
	selection, width := m.editor.bodySelection, m.editor.body.Width()

	x, y := borderCell(m, borderSidebarMain)
	m, _ = paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, x, y)
	// Drag into the request pane, over the text being edited.
	m, _ = paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonLeft, x+20, 8)
	assert.Equal(t, width-20, m.editor.body.Width(), "the editor is refitted while dragging")
	m, _ = paneMouse(t, m, tea.MouseActionRelease, tea.MouseButtonLeft, x+20, 8)

	assert.Equal(t, bodyField, m.editor.field)
	assert.Equal(t, "some body text", m.editor.body.Value())
	assert.Equal(t, selection, m.editor.bodySelection)
}

// A text drag that crosses a border stays a text drag.
func TestTextDragAcrossABorderDoesNotResize(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	m.focus = requestPane
	m, _ = m.beginURLEdit()
	url := m.requestPaneChromeRects(m.currentLayout()).urlLine
	m, _ = paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, url.left+4, url.top)
	x, y := borderCell(m, borderSidebarMain)
	m, _ = paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonLeft, x, y)
	m, _ = paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonLeft, x-6, y)
	assert.Equal(t, config.PaneSizes{}, m.panes.sizes)
	assert.Equal(t, urlField, m.editor.field)
}

func TestClickOnBorderWithoutMovingFocusesThePane(t *testing.T) {
	tests := []struct {
		border paneBorder
		facing int
		want   paneID
	}{
		{borderSidebarMain, 0, sidebarPane},
		{borderSidebarMain, 1, requestPane},
		{borderRequestResponse, 1, responsePane},
	}
	for _, tt := range tests {
		m := paneFixture(t, 120, 40, config.PaneSizes{})
		m.focus = (tt.want + 1) % 3
		x, y := borderCell(m, tt.border)
		if tt.border == borderSidebarMain {
			x += tt.facing
		} else {
			y += tt.facing
		}
		m, _ = paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, x, y)
		m, cmd := paneMouse(t, m, tea.MouseActionRelease, tea.MouseButtonLeft, x, y)
		assert.Nil(t, cmd)
		assert.Equal(t, tt.want, m.focus)
		assert.Equal(t, config.PaneSizes{}, m.panes.sizes)
	}
}

func TestDragEndsWithoutARelease(t *testing.T) {
	dragging := func(t *testing.T) (Model, int, int) {
		m := paneFixture(t, 120, 40, config.PaneSizes{})
		x, y := borderCell(m, borderSidebarMain)
		m, _ = paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, x, y)
		m, _ = paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonLeft, x+10, y)
		require.Equal(t, 36, m.currentLayout().sidebarW)
		return m, x, y
	}
	// ended checks that the drag is over, that its size is written by cmd, and
	// that later motion does not move the border.
	ended := func(t *testing.T, m Model, cmd tea.Cmd, x, y int) Model {
		require.NotNil(t, cmd)
		assert.Zero(t, m.panes.drag)
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			msg = batch[0]()
		}
		updated, _ := m.Update(msg)
		m = requireModel(t, updated)
		assert.Equal(t, 36, savedSizes(t, m).SidebarWidth)
		m, _ = paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonLeft, x+30, y)
		assert.Equal(t, 36, m.panes.sizes.SidebarWidth)
		return m
	}

	t.Run("motion without the button", func(t *testing.T) {
		m, x, y := dragging(t)
		m, cmd := paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonNone, x+20, y)
		ended(t, m, cmd, x, y)
	})
	t.Run("new press elsewhere acts as a normal click", func(t *testing.T) {
		m, x, y := dragging(t)
		r := m.currentLayout().responseContentRect()
		m, cmd := paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, r.left+3, r.bottom)
		assert.Equal(t, responsePane, m.focus)
		ended(t, m, cmd, x, y)
	})
	t.Run("key opens a modal", func(t *testing.T) {
		m, x, y := dragging(t)
		updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		m = requireModel(t, updated)
		require.Equal(t, helpMode, m.mode)
		ended(t, m, cmd, x, y)
	})
	t.Run("modal opened by a message", func(t *testing.T) {
		m, x, y := dragging(t)
		m = m.openHelp()
		m, cmd := paneMouse(t, m, tea.MouseActionMotion, tea.MouseButtonLeft, x+20, y)
		require.Equal(t, helpMode, m.mode)
		ended(t, m, cmd, x, y)
	})
	t.Run("terminal resize", func(t *testing.T) {
		m, x, y := dragging(t)
		updated, cmd := m.Update(tea.WindowSizeMsg{Width: 130, Height: 40})
		ended(t, requireModel(t, updated), cmd, x, y)
	})
	t.Run("soft terminal resize", func(t *testing.T) {
		m, x, y := dragging(t)
		updated, cmd := m.Update(softWindowSizeMsg{Width: 110, Height: 40})
		ended(t, requireModel(t, updated), cmd, x, y)
	})
}

func TestWheelDuringADragIsIgnored(t *testing.T) {
	m := paneFixture(t, 120, 40, config.PaneSizes{})
	x, y := borderCell(m, borderSidebarMain)
	m, _ = paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, x, y)
	cursor := m.sidebar.colCursor
	m, cmd := paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonWheelDown, x, y)
	assert.Nil(t, cmd)
	assert.Equal(t, borderSidebarMain, m.panes.drag.border)
	assert.Equal(t, cursor, m.sidebar.colCursor)
}

func TestNoBorderToDragInTinyLayout(t *testing.T) {
	m := paneFixture(t, 40, 12, config.PaneSizes{})
	for y := range 12 {
		for x := range 40 {
			_, ok := m.currentLayout().borderAt(x, y)
			require.False(t, ok, "%d,%d", x, y)
		}
	}
}

func TestShrinkingTheStackedSidebarKeepsItsSelectionVisible(t *testing.T) {
	m := paneFixture(t, 60, 40, config.PaneSizes{SidebarShare: 0.5})
	m.sidebar.colCursor = 1
	m.sidebar.reqCursor = -1
	x, y := borderCell(m, borderSidebarRequest)
	m, _ = paneMouse(t, m, tea.MouseActionPress, tea.MouseButtonLeft, x, y)
	m, _ = paneMouse(t, m, tea.MouseActionRelease, tea.MouseButtonLeft, x, 0)
	require.Equal(t, minUserPaneRows, m.currentLayout().sidebarInnerH)
	rowIndex, ok := m.sidebarRowIndexForCollection(1)
	require.True(t, ok)
	_, _, ok = m.sidebarTreeRowScreenPos(rowIndex)
	assert.True(t, ok)
}

func TestPaneSizeHintsUseTheConfiguredKeys(t *testing.T) {
	m := paneFixture(t, 160, 40, config.PaneSizes{})
	m.focus = requestPane
	assert.Contains(t, ansi.Strip(m.viewStatusBar("")), "[</>] width  [-/+] height")
	m.focus = sidebarPane
	assert.NotContains(t, ansi.Strip(m.viewStatusBar("")), "height")
}

// With several tabs open the panes start one row lower on the screen. Sizes are
// shared by all tabs.
func TestDragBorderBelowTheTabBar(t *testing.T) {
	for _, tc := range []struct {
		border paneBorder
		w, h   int
	}{
		{borderSidebarMain, 120, 40},
		{borderRequestResponse, 120, 40},
		{borderSidebarRequest, 60, 40},
		{borderRequestResponse, 60, 40},
	} {
		m := paneFixture(t, tc.w, tc.h, config.PaneSizes{})
		m, _ = m.openRequestTab(tabRequest("other"))
		require.Equal(t, 1, m.tabBarRows())
		size := func(m Model) int { return m.currentLayout().borderSize(tc.border) }
		start := size(m)
		x, y := borderCell(m, tc.border)
		y++ // the bar
		dx, dy := 0, 2
		if tc.border == borderSidebarMain {
			dx, dy = 4, 0
		}

		// A press and release without moving only focuses the pane.
		left := tea.MouseButtonLeft
		m, _ = paneMouse(t, m, tea.MouseActionPress, left, x, y)
		require.Equal(t, tc.border, m.panes.drag.border)
		m, _ = paneMouse(t, m, tea.MouseActionRelease, left, x, y)
		require.Equal(t, start, size(m))
		require.False(t, m.panes.unsaved)

		m, _ = paneMouse(t, m, tea.MouseActionPress, left, x, y)
		m, _ = paneMouse(t, m, tea.MouseActionMotion, left, x+dx, y+dy)
		assert.Equal(t, start+dx+dy, size(m))
		m, _ = paneMouse(t, m, tea.MouseActionRelease, left, x+dx, y+dy)
		assert.Equal(t, start+dx+dy, size(m))
		assert.Zero(t, m.panes.drag.border)

		shown := m.activeTabID()
		m = pressRune(t, m, ']')
		require.NotEqual(t, shown, m.activeTabID())
		assert.Equal(t, start+dx+dy, size(m), "sizes belong to the program")

		// A press on a tab while a drag was never released acts on the bar.
		m, _ = paneMouse(t, m, tea.MouseActionPress, left, x+dx, y+dy)
		require.NotZero(t, m.panes.drag.border)
		var column int
		for _, cell := range m.tabCells(m.width) {
			if cell.kind == tabCellTab && cell.index != m.tabs.active {
				column = cell.left
			}
		}
		m, _ = paneMouse(t, m, tea.MouseActionPress, left, column, 0)
		assert.Zero(t, m.panes.drag.border)
		assert.Equal(t, shown, m.activeTabID())
	}
}
