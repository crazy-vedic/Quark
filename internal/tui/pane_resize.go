package tui

import (
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// Pane resizing. The user's sizes are a preference: applyPaneSizes clamps them
// to the terminal each time the geometry is computed, and never writes the
// clamped value back. Shrinking the terminal and growing it again therefore
// restores the preference. View and mouse both read the result through
// currentLayout.

const (
	// Smallest sizes a user can give a pane. A pane that the default layout
	// already draws smaller keeps its default size as the minimum.
	minUserSidebarW = 12 // the pane title fits on one line
	minUserMainW    = 40 // the response tabs fit on one line
	minUserPaneRows = 3

	paneWidthStep  = 2
	paneHeightStep = 1

	// paneSaveDelay is how long the size keys must rest before config.toml is
	// written, so holding a key down writes once.
	paneSaveDelay = 400 * time.Millisecond
)

// paneBorder is a border between two panes that can be dragged.
type paneBorder int

const (
	// borderSidebarMain is the vertical border right of the sidebar (wide).
	borderSidebarMain paneBorder = iota + 1
	// borderSidebarRequest is the horizontal border below the sidebar (narrow).
	borderSidebarRequest
	// borderRequestResponse is the horizontal border between those two panes.
	borderRequestResponse
)

// paneDrag is a border drag in progress. border is 0 when there is none.
type paneDrag struct {
	border paneBorder
	press  tea.MouseMsg // relative to the panes: without the tab bar row
	// start is the size the border controlled at the press.
	start int
	moved bool
}

// paneResize is the resizing state of the model.
type paneResize struct {
	sizes config.PaneSizes
	drag  paneDrag
	// unsaved is true while sizes differ from what was last written.
	unsaved bool
	// saveSeq identifies the latest delayed save; older ones are ignored.
	saveSeq int
}

// paneSizesSettledMsg fires paneSaveDelay after a size key was pressed.
type paneSizesSettledMsg struct{ seq int }

// --- Geometry ---

// applyPaneSizes returns l with the user's sizes applied as far as they fit.
// Zero sizes leave l unchanged.
func applyPaneSizes(l normalLayout, s config.PaneSizes) normalLayout {
	switch l.mode {
	case DimWide:
		if s.SidebarWidth > 0 {
			lo, hi := l.sidebarWidthRange()
			total := l.sidebarW + l.mainW
			l.sidebarW = clampInt(s.SidebarWidth, lo, hi)
			l.mainW = total - l.sidebarW
		}
	case DimNarrow:
		if s.SidebarShare > 0 {
			lo, hi := l.sidebarRowsRange()
			total := l.stackedRows()
			sidebar := clampInt(shareOf(s.SidebarShare, total), lo, hi)
			if sidebar != l.sidebarOuterH() {
				// The rest is split evenly unless RequestShare says otherwise.
				rest := total - sidebar - 4
				l.sidebarInnerH = sidebar - 2
				l.rightInnerTotal = rest
				l.requestH = rest / 2
				l.responseH = rest - l.requestH
			}
		}
	default:
		return l
	}
	if s.RequestShare > 0 {
		lo, hi := l.requestRowsRange()
		total := l.requestH + l.responseH
		l.requestH = clampInt(shareOf(s.RequestShare, total), lo, hi)
		l.responseH = total - l.requestH
	}
	return l
}

// The ranges below are computed from the default sizes in l, which are always
// inside the range: a pane drawn below the minimum by default may stay there.

func (l normalLayout) sidebarWidthRange() (lo, hi int) {
	return min(minUserSidebarW, l.sidebarW),
		max(l.sidebarW, l.sidebarW+l.mainW-minUserMainW)
}

// sidebarRowsRange is the range of the sidebar's outer height when stacked.
func (l normalLayout) sidebarRowsRange() (lo, hi int) {
	const minOuter = minUserPaneRows + 2
	return min(minOuter, l.sidebarOuterH()),
		l.stackedRows() - min(minOuter, l.requestOuterH()) - min(minOuter, l.responseOuterH())
}

// requestRowsRange is the range of the request pane's inner height.
func (l normalLayout) requestRowsRange() (lo, hi int) {
	return min(minUserPaneRows, l.requestH),
		l.requestH + l.responseH - min(minUserPaneRows, l.responseH)
}

// stackedRows is the height of the three stacked panes, borders included.
func (l normalLayout) stackedRows() int {
	return l.sidebarOuterH() + l.requestOuterH() + l.responseOuterH()
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

func shareOf(share float64, total int) int {
	return int(math.Round(share * float64(total)))
}

// shareFrom is the inverse of shareOf. Three decimals keep config.toml readable
// and still give back the same row count for any terminal under 1000 rows.
func shareFrom(rows, total int) float64 {
	rows = min(rows, total-1) // a share is always below 1
	return math.Round(1000*float64(rows)/float64(max(1, total))) / 1000
}

// borderAt returns the draggable border at x, y. A border is two cells thick:
// the facing edges of both panes.
func (l normalLayout) borderAt(x, y int) (paneBorder, bool) {
	sidebar, request := l.sidebarRect(), l.requestRect()
	switch l.mode {
	case DimWide:
		if y >= sidebar.top && y <= sidebar.bottom &&
			(x == sidebar.right || x == sidebar.right+1) {
			return borderSidebarMain, true
		}
	case DimNarrow:
		if x >= sidebar.left && x <= sidebar.right &&
			(y == sidebar.bottom || y == sidebar.bottom+1) {
			return borderSidebarRequest, true
		}
	default:
		return 0, false
	}
	if x >= request.left && x <= request.right &&
		(y == request.bottom || y == request.bottom+1) {
		return borderRequestResponse, true
	}
	return 0, false
}

// borderSize is the size, in cells, that dragging border changes.
func (l normalLayout) borderSize(border paneBorder) int {
	switch border {
	case borderSidebarMain:
		return l.sidebarW
	case borderSidebarRequest:
		return l.sidebarOuterH()
	default:
		return l.requestH
	}
}

// --- Changing sizes ---

// setBorderSize moves border so that the pane before it has the given size, as
// far as the minimum sizes allow. ok is false when nothing moved; the stored
// preference is then kept, even if the terminal is too small to show it.
func (m Model) setBorderSize(border paneBorder, size int) (Model, bool) {
	sizes, fitted := m.fitBorderSize(border, size)
	if fitted == m.currentLayout().borderSize(border) {
		return m, false
	}
	m.panes.sizes = sizes
	return m.paneSizesChanged(), true
}

// fitBorderSize returns the preference that gives border the wanted size, and
// the size it gets within the limits.
func (m Model) fitBorderSize(border paneBorder, size int) (config.PaneSizes, int) {
	l := m.currentLayout()
	sizes := m.panes.sizes
	set := func(size int) {
		switch border {
		case borderSidebarMain:
			sizes.SidebarWidth = size
		case borderSidebarRequest:
			sizes.SidebarShare = shareFrom(size, l.stackedRows())
		default:
			sizes.RequestShare = shareFrom(size, l.requestH+l.responseH)
		}
	}
	// 0 would mean "not set", so the smallest size to ask for is 1.
	set(max(1, size))
	fitted := applyPaneSizes(m.defaultLayout(), sizes).borderSize(border)
	set(fitted) // store what is shown, not how far past the limit it was pulled
	return sizes, fitted
}

// paneSizesChanged refits what depends on the pane geometry.
func (m Model) paneSizesChanged() Model {
	m.panes.unsaved = true
	if m.editor.field == bodyField {
		m = m.resizeBodyTextarea()
	}
	return m.ensureSidebarCollectionVisible()
}

// handlePaneSizeAction runs a pane size key. ok is false when action is not one.
func (m Model) handlePaneSizeAction(action string) (next Model, cmd tea.Cmd, ok bool) {
	// delta is the change as seen by the pane before the border; the pane
	// after it grows when that one shrinks.
	delta := paneHeightStep
	limit := ""
	switch action {
	case keybindings.ActionPaneReset:
		m, cmd = m.resetPaneSizes()
		return m, cmd, true
	case keybindings.ActionPaneWider:
		delta, limit = paneWidthStep, "wider"
	case keybindings.ActionPaneNarrower:
		delta, limit = -paneWidthStep, "narrower"
	case keybindings.ActionPaneTaller:
		limit = "taller"
	case keybindings.ActionPaneShorter:
		delta, limit = -paneHeightStep, "shorter"
	default:
		return m, nil, false
	}
	width := action == keybindings.ActionPaneWider || action == keybindings.ActionPaneNarrower

	switch dim := m.effectiveDim(); {
	case dim != DimWide && dim != DimNarrow:
		return m.status("warn", "Only one pane is shown, nothing to resize"), nil, true
	case dim == DimNarrow && width:
		return m.status("warn", "Panes are stacked, only their height can change"), nil, true
	case dim == DimWide && !width && m.focus == sidebarPane:
		return m.status("warn", "The sidebar always has full height here"), nil, true
	}
	border := m.paneSizeBorder(width)
	if (width && m.focus != sidebarPane) || (!width && m.focus == responsePane) {
		delta = -delta
	}

	m, changed := m.setBorderSize(border, m.currentLayout().borderSize(border)+delta)
	if !changed {
		return m.status("warn", "This pane cannot get any "+limit), nil, true
	}
	m, cmd = m.clearStatus().savePaneSizesLater()
	return m, cmd, true
}

// paneSizeBorder returns the border that the width or height keys move for the
// focused pane, or 0 when the current layout has none.
func (m Model) paneSizeBorder(width bool) paneBorder {
	switch dim := m.effectiveDim(); {
	case dim == DimWide && width:
		return borderSidebarMain
	case dim == DimNarrow && !width && m.focus == sidebarPane:
		return borderSidebarRequest
	case (dim == DimWide || dim == DimNarrow) && !width && m.focus != sidebarPane:
		return borderRequestResponse
	}
	return 0
}

func (m Model) canResizeWidth() bool { return m.canMoveBorder(m.paneSizeBorder(true)) }

func (m Model) canResizeHeight() bool { return m.canMoveBorder(m.paneSizeBorder(false)) }

// canMoveBorder reports whether the terminal leaves room to move border.
func (m Model) canMoveBorder(border paneBorder) bool {
	if border == 0 {
		return false
	}
	size := m.currentLayout().borderSize(border)
	for _, to := range []int{size - paneWidthStep, size + paneWidthStep} {
		if _, fitted := m.fitBorderSize(border, to); fitted != size {
			return true
		}
	}
	return false
}

func (m Model) hasPaneSizes() bool { return m.panes.sizes != config.PaneSizes{} }

func (m Model) resetPaneSizes() (Model, tea.Cmd) {
	if m.panes.sizes == (config.PaneSizes{}) {
		return m.status("success", "Pane sizes are already the default"), nil
	}
	m.panes.sizes = config.PaneSizes{}
	return m.paneSizesChanged().status("success", "Pane sizes reset").savePaneSizesLater()
}

// --- Dragging a border ---

// startPaneDrag begins a drag when a left press is on a border.
func (m Model) startPaneDrag(msg tea.MouseMsg) (Model, bool) {
	l := m.currentLayout()
	border, ok := l.borderAt(msg.X, msg.Y)
	if !ok {
		return m, false
	}
	m.panes.drag = paneDrag{border: border, press: msg, start: l.borderSize(border)}
	return m, true
}

// handlePaneDrag consumes mouse events while a border is held, so the drag
// never selects text or rows.
func (m Model) handlePaneDrag(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.mode != normalMode,
		msg.Action == tea.MouseActionMotion && msg.Button != tea.MouseButtonLeft,
		msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		// A modal opened, or the button was released where the terminal could
		// not report it. End the drag, then treat the event as usual.
		m, saveCmd := m.endPaneDrag()
		next, cmd := m.handleMouse(msg)
		return next, tea.Batch(saveCmd, cmd)
	case msg.Action == tea.MouseActionMotion:
		return m.movePaneDrag(msg), nil
	case msg.Action == tea.MouseActionRelease:
		// The release carries the final position, as motion is throttled.
		m = m.movePaneDrag(msg)
		drag := m.panes.drag
		m, saveCmd := m.endPaneDrag()
		if drag.moved {
			return m, saveCmd
		}
		next, cmd := m.clickPaneBorder(drag.press)
		return next, tea.Batch(saveCmd, cmd)
	}
	return m, nil // wheel or another button
}

func (m Model) movePaneDrag(msg tea.MouseMsg) Model {
	drag := m.panes.drag
	// press is relative to the panes, msg to the screen.
	delta := msg.Y - m.tabBarRows() - drag.press.Y
	if drag.border == borderSidebarMain {
		delta = msg.X - drag.press.X
	}
	if delta == 0 && !drag.moved {
		return m
	}
	m.panes.drag.moved = true
	m, _ = m.setBorderSize(drag.border, drag.start+delta)
	return m
}

// endPaneDrag stops a drag, if there is one, and writes the new sizes.
func (m Model) endPaneDrag() (Model, tea.Cmd) {
	if m.panes.drag.border == 0 {
		return m, nil
	}
	m.panes.drag = paneDrag{}
	return m.savePaneSizes()
}

// clickPaneBorder does what a click on a border did before it could be dragged:
// it focuses the pane that owns the clicked cell.
func (m Model) clickPaneBorder(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	pane, ok := m.currentLayout().paneAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	m.lastTextClickSource = ""
	switch pane {
	case sidebarPane:
		return m.handleSidebarClick(msg)
	case requestPane:
		return m.handleRequestClick(msg)
	default:
		return m.handleResponseClick(msg)
	}
}

// --- Saving ---

func (m Model) savePaneSizesLater() (Model, tea.Cmd) {
	m.panes.saveSeq++
	seq := m.panes.saveSeq
	return m, tea.Tick(paneSaveDelay, func(time.Time) tea.Msg {
		return paneSizesSettledMsg{seq: seq}
	})
}

func (m Model) handlePaneSizesSettled(msg paneSizesSettledMsg) (Model, tea.Cmd) {
	// During a drag the end of the drag saves.
	if msg.seq != m.panes.saveSeq || m.panes.drag.border != 0 {
		return m, nil
	}
	return m.savePaneSizes()
}

func (m Model) savePaneSizes() (Model, tea.Cmd) {
	if !m.panes.unsaved {
		return m, nil
	}
	if m.configDir == "" {
		m.panes.unsaved = false
		return m, nil
	}
	if m.configSaving {
		return m.savePaneSizesLater()
	}
	dir, sizes := m.configDir, m.panes.sizes
	m.configSaving = true
	return m, saveConfigCmd(
		func() error { return config.SavePaneSizes(dir, sizes) },
		func(m Model, err error) (Model, tea.Cmd) {
			if err != nil {
				return m.status("error", "Save pane sizes: "+err.Error()), nil
			}
			if m.panes.sizes == sizes {
				m.panes.unsaved = false
			}
			return m, nil
		},
	)
}

// FlushPaneSizes writes pane sizes that were changed but not saved yet, for
// example when the user quits right after resizing. Call it after the program
// has ended.
func (m Model) FlushPaneSizes() error {
	if !m.panes.unsaved || m.configDir == "" {
		return nil
	}
	return config.SavePaneSizes(m.configDir, m.panes.sizes)
}
