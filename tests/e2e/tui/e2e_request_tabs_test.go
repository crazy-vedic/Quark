//go:build e2e

package tui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui"
	"github.com/crazy-vedic/quark/internal/tuitest"
)

// tabJourney drives a TUI over a real store, an HTTP server and a config
// directory, so that a second start sees what the first one saved.
type tabJourney struct {
	t    *testing.T
	st   *store.Store
	dir  string
	m    tui.Model
	exec *exec.Executor
}

// newTabJourney starts the TUI with the requests "Alpha", "Beta" and "Gamma" in
// one collection. The server answers each with its path.
func newTabJourney(t *testing.T, width, height int) *tabJourney {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"answer": "from " + r.URL.Path})
	}))
	t.Cleanup(srv.Close)
	st := setupStore(t, &domain.Collection{ID: "tab-col", Name: "Tabs"})
	var reqs []*domain.Request
	for i, name := range []string{"Alpha", "Beta", "Gamma"} {
		reqs = append(reqs, &domain.Request{
			ID:     fmt.Sprintf("tab-%d", i),
			Name:   name,
			Method: "POST",
			URL:    srv.URL + "/" + strings.ToLower(name),
			Body:   "body of " + name,
		})
	}
	seedRequests(t, st, "tab-col", reqs...)
	j := &tabJourney{
		t: t, st: st, dir: t.TempDir(),
		exec: exec.New(
			http.DefaultTransport,
			exec.WithExecutionWriter(st),
			exec.WithMaxResponseSize(1<<20),
		),
	}
	j.start(width, height)
	return j
}

// start launches the TUI again with the saved configuration.
func (j *tabJourney) start(width, height int) {
	j.t.Helper()
	cfg, err := config.Load(j.dir)
	require.NoError(j.t, err)
	j.m = tuitest.NewModelWithConfigDir(j.t, j.st, j.exec, cfg, j.dir)
	init := j.m.Init()
	j.send(tea.WindowSizeMsg{Width: width, Height: height})
	j.settle(init)
}

// send delivers a message and everything that follows from it.
func (j *tabJourney) send(msg tea.Msg) {
	j.t.Helper()
	j.settle(j.hold(msg))
}

// hold delivers a message and returns its command without running it.
func (j *tabJourney) hold(msg tea.Msg) tea.Cmd {
	j.t.Helper()
	var cmd tea.Cmd
	j.m, cmd = callUpdateWithCmd(j.t, j.m, msg)
	return cmd
}

// settle runs a command and delivers its results. Timers are given up on.
func (j *tabJourney) settle(cmd tea.Cmd) {
	j.t.Helper()
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(700 * time.Millisecond):
		return
	}
	switch msg := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			j.settle(c)
		}
	default:
		if strings.Contains(fmt.Sprintf("%T", msg), "link") {
			return // cursor blinking never ends
		}
		j.send(msg)
	}
}

func (j *tabJourney) keys(s string) {
	j.t.Helper()
	for _, r := range s {
		j.send(tuitestKey(r))
	}
}

func (j *tabJourney) key(k tea.KeyType) {
	j.t.Helper()
	j.send(tea.KeyMsg{Type: k})
}

// view is the frame without styling.
func (j *tabJourney) view() string { return ansi.Strip(j.m.View()) }

func (j *tabJourney) bar() string {
	first, _, _ := strings.Cut(j.view(), "\n")
	return first
}

// barColumn returns the screen column of text in the tab bar.
func (j *tabJourney) barColumn(text string) int {
	j.t.Helper()
	before, _, found := strings.Cut(j.bar(), text)
	require.True(j.t, found, "tab bar %q must show %q", j.bar(), text)
	return ansi.StringWidth(before)
}

func (j *tabJourney) active() string {
	if j.m.ActiveRequest() == nil {
		return ""
	}
	return j.m.ActiveRequest().Name
}

// openInNewTab opens the sidebar request below the cursor in a new tab.
func (j *tabJourney) openInNewTab(name string) {
	j.t.Helper()
	x, y := j.sidebarPos(name)
	j.send(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonMiddle})
	require.Equal(j.t, name, j.active())
}

func (j *tabJourney) sidebarPos(name string) (x, y int) {
	j.t.Helper()
	for i, line := range strings.Split(j.view(), "\n") {
		if i == 0 && strings.Contains(line, "×") {
			continue
		}
		if before, _, ok := strings.Cut(line, name); ok && ansi.StringWidth(before) < 30 {
			return ansi.StringWidth(before), i
		}
	}
	j.t.Fatalf("sidebar must show %q in:\n%s", name, j.view())
	return 0, 0
}

func TestE2E_RequestTabs_SingleTabLooksAsBefore(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	require.Equal(t, "Alpha", j.active())
	assert.NotContains(t, j.view(), "×", "a single tab has no tab bar")
	before := j.view()

	j.openInNewTab("Beta")
	assert.Contains(t, j.bar(), "Alpha ×")
	assert.Contains(t, j.bar(), "[Beta ×]")

	j.keys("W")
	assert.Equal(t, "Alpha", j.active())
	j.keys("1")
	assert.Equal(t, before, j.view(), "closing the second tab gives its row back")
}

func TestE2E_RequestTabs_OpenSwitchAndCloseByKeyboard(t *testing.T) {
	j := newTabJourney(t, 120, 40)

	// ctrl+t on a sidebar request opens it in a new tab.
	j.keys("1j")
	j.key(tea.KeyCtrlT)
	second := j.active()
	require.NotEqual(t, "Alpha", second)
	require.Contains(t, j.bar(), "["+second+" ×]")

	j.keys("[")
	assert.Equal(t, "Alpha", j.active())
	j.keys("]")
	assert.Equal(t, second, j.active())
	j.keys("]")
	assert.Equal(t, "Alpha", j.active(), "next wraps around")

	// From the request pane ctrl+t opens an empty tab, once.
	j.keys("2")
	j.key(tea.KeyCtrlT)
	assert.Empty(t, j.active())
	assert.Contains(t, j.bar(), "[New tab ×]")
	j.key(tea.KeyCtrlT)
	assert.Equal(t, 1, strings.Count(j.bar(), "New tab"))

	j.keys("W")
	assert.Equal(t, second, j.active(), "closing shows the neighbour")
	assert.NotContains(t, j.bar(), "New tab")
	j.keys("W")
	assert.Equal(t, "Alpha", j.active())
	j.keys("W")
	assert.Equal(t, "Alpha", j.active(), "the last tab stays")
	assertViewContains(t, j.m, "Only one tab is open")
}

func TestE2E_RequestTabs_Mouse(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	j.openInNewTab("Gamma")

	j.send(click(j.barColumn("Alpha"), 0))
	assert.Equal(t, "Alpha", j.active())

	// Panes below the bar still take clicks on the row that is drawn.
	x, y := j.sidebarPos("Beta")
	j.send(click(x, y))
	assert.Equal(t, "Beta", j.active(), "a plain click goes to the tab that has the request")
	assert.Equal(t, 1, strings.Count(j.bar(), "Beta"))

	// The × closes its tab without showing it.
	j.send(click(j.barColumn("Alpha ×")+len("Alpha "), 0))
	assert.Equal(t, "Beta", j.active())
	assert.NotContains(t, j.bar(), "Alpha")
	j.send(tea.MouseMsg{
		X: j.barColumn("Gamma"), Action: tea.MouseActionPress, Button: tea.MouseButtonMiddle,
	})
	assert.NotContains(t, j.view(), "×", "one tab is left")
	assert.Equal(t, "Beta", j.active())

	j.openInNewTab("Gamma")
	j.send(click(j.barColumn(" + ")+1, 0))
	assert.Contains(t, j.bar(), "[New tab ×]")
}

func TestE2E_RequestTabs_PlainSelectionStaysInCurrentTab(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	x, y := j.sidebarPos("Gamma")
	j.send(click(x, y))
	assert.Equal(t, "Gamma", j.active())
	assert.Contains(t, j.bar(), "Alpha ×")
	assert.Contains(t, j.bar(), "[Gamma ×]")
	assert.NotContains(t, j.bar(), "Beta")
}

func TestE2E_RequestTabs_KeepTheirEditsAndResponses(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.keys("2s")
	require.NotNil(t, j.m.Response())
	assertViewContains(t, j.m, "from /alpha")

	j.openInNewTab("Beta")
	assert.Nil(t, j.m.Response())
	assert.NotContains(t, j.view(), "from /alpha")

	// Edit Beta's body, leave with the body editor open, and come back.
	j.keys("b")
	require.Equal(t, "body of Beta", j.m.BodyValue())
	j.keys("X[]W")
	edited := j.m.BodyValue()
	assert.Contains(t, edited, "X[]W", "tab keys are text while typing")
	j.key(tea.KeyCtrlPgUp)
	require.Equal(t, "Alpha", j.active())
	assertViewContains(t, j.m, "from /alpha")
	assert.Contains(t, j.bar(), "● Beta", "the bar marks unsaved edits")

	j.keys("b")
	assert.Equal(t, "body of Alpha", j.m.BodyValue())
	j.keys("Y")
	j.key(tea.KeyCtrlPgDown)
	require.Equal(t, "Beta", j.active())
	assert.Equal(t, edited, j.m.BodyValue())
	j.keys("Z")
	assert.Contains(t, j.m.BodyValue(), "Z", "typing goes on where it stopped")

	// Saving Beta stores Beta only.
	j.key(tea.KeyEnter)
	stored, err := j.st.GetRequest(context.Background(), "tab-1")
	require.NoError(t, err)
	assert.Contains(t, stored.Body, "X[]W")
	stored, err = j.st.GetRequest(context.Background(), "tab-0")
	require.NoError(t, err)
	assert.Equal(t, "body of Alpha", stored.Body)
}

func TestE2E_RequestTabs_LateResponseGoesToItsTab(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.keys("2")
	alpha := j.hold(tuitestKey('s'))
	require.True(t, j.m.Loading())

	j.openInNewTab("Beta")
	assert.Contains(t, j.bar(), "… Alpha")
	assert.False(t, j.m.Loading())
	beta := j.hold(tuitestKey('s'))

	j.settle(alpha)
	assert.Equal(t, "Beta", j.active())
	assert.Nil(t, j.m.Response(), "Alpha's response must not show in Beta")
	assert.True(t, j.m.Loading(), "Beta is still running")
	assert.Contains(t, j.bar(), "✓ Alpha")

	j.keys("[")
	assertViewContains(t, j.m, "from /alpha")
	assert.NotContains(t, j.bar(), "✓")
	j.settle(beta)
	assertViewContains(t, j.m, "from /alpha")
	j.keys("]")
	assertViewContains(t, j.m, "from /beta")

	// The response of a closed tab is dropped.
	j.keys("2")
	late := j.hold(tuitestKey('s'))
	require.True(t, j.m.Loading())
	j.keys("W")
	require.Equal(t, "Alpha", j.active())
	j.settle(late)
	assertViewContains(t, j.m, "from /alpha")
	assert.NotContains(t, j.view(), "from /beta")
	assert.NoError(t, j.m.Err())
}

func TestE2E_RequestTabs_ClosingAndQuittingAskAboutUnsavedEdits(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	j.keys("bX")
	j.send(click(j.barColumn("Beta ×")+len("Beta "), 0))
	assertViewContains(t, j.m, "Close tab?")
	assertViewContains(t, j.m, "Unsaved edits will be lost")

	j.key(tea.KeyEsc)
	require.Equal(t, "Beta", j.active())
	assert.Contains(t, j.m.BodyValue(), "X")

	// Quitting from a clean tab warns about the other one.
	j.key(tea.KeyCtrlPgUp)
	require.Equal(t, "Alpha", j.active())
	j.keys("q")
	assertViewContains(t, j.m, "Quit Quark?")
	assertViewContains(t, j.m, "Beta")
	j.key(tea.KeyEsc)
	assert.Equal(t, "Alpha", j.active())
	j.keys("q")
	cmd := j.hold(tea.KeyMsg{Type: tea.KeyEnter})
	assert.IsType(t, tea.QuitMsg{}, runCmd(t, cmd))

	// Confirming a close drops the edit but not the saved request.
	j.send(click(j.barColumn("Beta ×")+len("Beta "), 0))
	j.key(tea.KeyEnter)
	assert.NotContains(t, j.view(), "×")
	stored, err := j.st.GetRequest(context.Background(), "tab-1")
	require.NoError(t, err)
	assert.Equal(t, "body of Beta", stored.Body)

	assert.IsType(t, tea.QuitMsg{}, runCmd(t, j.hold(tuitestKey('q'))), "nothing unsaved is left")
}

func TestE2E_RequestTabs_RestoredOnNextStart(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.keys("2s")
	j.openInNewTab("Beta")
	j.openInNewTab("Gamma")
	j.keys("[")
	require.Equal(t, "Beta", j.active())
	bar := j.bar()

	j.start(120, 40)
	assert.Equal(t, "Beta", j.active())
	assert.Equal(t, bar, j.bar())
	j.keys("[")
	assert.Equal(t, "Alpha", j.active())
	assert.Len(t, j.m.Executions(), 1, "a restored tab loads its history when shown")

	// A request deleted outside the TUI is skipped without a message.
	require.NoError(t, j.st.DeleteRequest(context.Background(), "tab-1"))
	j.start(120, 40)
	assert.Equal(t, "Alpha", j.active())
	assert.NotContains(t, j.bar(), "Beta")
	assert.Contains(t, j.bar(), "Gamma")
	assert.Empty(t, j.m.StatusErr())

	j.keys("]W")
	cfg, err := config.Load(j.dir)
	require.NoError(t, err)
	assert.Empty(t, cfg.UI.OpenTabs)
	assert.Equal(t, "tab-0", cfg.UI.LastRequestID)
	j.start(120, 40)
	assert.NotContains(t, j.view(), "×")
	assert.Equal(t, "Alpha", j.active())
}

func TestE2E_RequestTabs_DeleteMoveAndCollectionDelete(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	ctx := context.Background()
	require.NoError(t, j.st.SaveCollection(ctx, &domain.Collection{ID: "other", Name: "Other"}))
	j.start(120, 40)
	j.openInNewTab("Beta")
	j.openInNewTab("Gamma")

	// Move Gamma, then save it: it must stay in its new collection.
	j.keys("v")
	j.send(tuitestRunes("Other"))
	j.key(tea.KeyEnter)
	require.Equal(t, "other", j.m.ActiveRequest().CollectionID, j.m.StatusErr())

	// Deleting a request that is open in another tab closes that tab.
	j.keys("[")
	j.keys("[")
	require.Equal(t, "Alpha", j.active())
	require.NoError(t, j.st.DeleteCollection(ctx, "other"))
	cols, err := j.st.ListCollections(ctx)
	require.NoError(t, err)
	j.send(tui.CollectionsLoadedMsg(cols))
	assert.NotContains(t, j.bar(), "Gamma")
	assert.Contains(t, j.bar(), "Beta")
	assert.Equal(t, "Alpha", j.active())
}

func TestE2E_RequestTabs_SearchResultInNewTab(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.keys("/")
	j.send(tuitestRunes("Gamma"))
	require.NotEmpty(t, j.m.SearchResults())
	j.key(tea.KeyCtrlT)
	assert.Equal(t, "Gamma", j.active())
	assert.Contains(t, j.bar(), "Alpha ×")
}

func TestE2E_RequestTabs_CommandPalette(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	j.keys("/")
	j.send(tuitestRunes("> Close request tab"))
	j.key(tea.KeyEnter)
	assert.Equal(t, "Alpha", j.active())
	assert.NotContains(t, j.view(), "×")
}

// Every layout must keep the bar, the shown tab and its panes on screen; the
// harness fails any frame that is larger than the terminal.
func TestE2E_RequestTabs_NarrowAndTinyLayouts(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	j.openInNewTab("Gamma")
	for _, size := range [][2]int{{120, 40}, {70, 30}, {45, 20}, {30, 10}, {24, 10}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			j.t = t
			j.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if j.m.EffectiveDim() == tui.DimAbsurd {
				t.Skip("no tier fits this size")
			}
			for range 3 {
				j.keys("]")
				assert.Contains(t, j.bar(), "["+j.active()+" ×]")
				for _, pane := range []string{"1", "2", "3"} {
					j.keys(pane)
				}
			}
			// The shown tab's neighbour is reachable by mouse at any width.
			was := j.active()
			if strings.Contains(j.bar(), "›") {
				j.send(click(j.barColumn("›"), 0))
			} else {
				j.send(click(0, 0))
			}
			assert.True(t, was != j.active() || strings.HasPrefix(j.bar(), "["+was), j.bar())

			j.keys("2b")
			j.keys("X")
			j.key(tea.KeyCtrlPgDown)
			j.key(tea.KeyCtrlPgUp)
			j.key(tea.KeyEsc)
			assert.Equal(t, was != "", j.active() != "")
		})
	}
}

// A large response is kept in a temporary file, which must live as long as the
// tab shows it.
func TestE2E_RequestTabs_ResponseFilesFollowTheTab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("0123456789abcdef", 200_000))
	}))
	t.Cleanup(srv.Close)
	j := newTabJourney(t, 120, 40)
	for i := range 2 {
		req, err := j.st.GetRequest(context.Background(), fmt.Sprintf("tab-%d", i))
		require.NoError(t, err)
		req.URL = srv.URL
		require.NoError(t, j.st.SaveRequest(context.Background(), req))
	}
	j.start(120, 40)
	j.keys("2s")
	require.NotNil(t, j.m.Response())
	first := j.m.Response().TempPath
	require.FileExists(t, first)

	j.openInNewTab("Beta")
	j.keys("s")
	second := j.m.Response().TempPath
	require.FileExists(t, second)
	assert.FileExists(t, first, "a response in another tab keeps its file")

	j.keys("[2s")
	assert.NoFileExists(t, first, "a new response replaces the file")
	assert.FileExists(t, second)
	third := j.m.Response().TempPath

	j.keys("]2")
	late := j.hold(tuitestKey('s'))
	require.True(t, j.m.Loading())
	j.keys("W")
	assert.NoFileExists(t, second, "closing a tab removes its file")
	assert.FileExists(t, third)
	j.settle(late)

	j.m.ReleaseResponses()
	assert.NoFileExists(t, third)
}

// The "[" key works right after the mouse moved, and pieces of a split mouse
// report still do nothing.
func TestE2E_RequestTabs_BracketKeyAfterMouseMotion(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	motion := tea.MouseMsg{X: 5, Y: 5, Action: tea.MouseActionMotion}

	j.send(motion)
	j.keys("[")
	assert.Equal(t, "Alpha", j.active())

	j.send(motion)
	held := j.hold(tuitestKey('['))
	j.send(tuitestRunes("<35;4"))
	j.send(tuitestRunes("9;8M"))
	j.settle(held)
	assert.Equal(t, "Alpha", j.active(), "a mouse report is not the tab key")
}

// Borders are dragged where they are drawn, below the tab bar, and every tab
// has the same sizes.
func TestE2E_RequestTabs_DragPaneBorders(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.openInNewTab("Beta")
	corners := drawnCorners(j.m)
	require.Len(t, corners, 3)
	request, response := corners[1], corners[2]
	require.Equal(t, 1, request[1], "the panes start below the bar")

	j.m = dragPaneBorder(t, j.m, request[0], 10, 14, 0)
	j.m = dragPaneBorder(t, j.m, response[0]+20, response[1], 0, 6)
	want := [][2]int{{0, 1}, {request[0] + 14, 1}, {request[0] + 14, response[1] + 6}}
	assert.Equal(t, want, drawnCorners(j.m), "the borders follow the pointer")
	j.keys("[")
	require.Equal(t, "Alpha", j.active())
	assert.Equal(t, want, drawnCorners(j.m))

	j.start(120, 40)
	assert.Contains(t, j.bar(), "Beta")
	assert.Equal(t, want, drawnCorners(j.m), "tabs and sizes are both restored")
}

// Quitting asks once about unsaved edits and a save that still runs.
func TestE2E_RequestTabs_QuitWithSaveAndEdits(t *testing.T) {
	j := newTabJourney(t, 120, 40)
	j.keys("2s")
	target := filepath.Join(t.TempDir(), "out.json")
	j.keys("w")
	j.key(tea.KeyCtrlA)
	j.send(tuitestRunes(target))
	save := j.hold(tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, save)

	j.openInNewTab("Beta")
	j.keys("bX")
	j.key(tea.KeyCtrlPgUp)
	j.keys("q")
	assertViewContains(t, j.m, "Quit Quark?")
	assertViewContains(t, j.m, "Unsaved edits and a running save will be lost")
	assertViewContains(t, j.m, "[Enter] quit")
	j.key(tea.KeyEsc)

	j.settle(save)
	body, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Contains(t, string(body), "from /alpha")
	assertViewContains(t, j.m, "Saved ")
	j.keys("q")
	assert.NotContains(t, j.view(), "running save")
	assertViewContains(t, j.m, "Unsaved edits will be lost")
	assert.IsType(t, tea.QuitMsg{}, runCmd(t, j.hold(tea.KeyMsg{Type: tea.KeyEnter})))
	j.m.ReleaseResponses()
}
