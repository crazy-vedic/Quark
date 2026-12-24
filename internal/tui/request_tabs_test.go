package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/store"
)

func tabRequest(id string) *domain.Request {
	return &domain.Request{
		ID: id, Name: id, CollectionID: "col", Method: "GET",
		URL: "https://example.com/" + id, Body: "body of " + id,
	}
}

// twoTabs returns a model with the requests "a" and "b" open, showing "b".
func twoTabs(t *testing.T) Model {
	t.Helper()
	m := editorTestModel(t, tabRequest("a"))
	m, _ = m.openRequestTab(tabRequest("b"))
	require.Len(t, m.tabs.items, 2)
	require.Equal(t, "b", m.activeRequest.ID)
	return m
}

func updateModel(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return requireModel(t, next), cmd
}

func press1(t *testing.T, m Model, key string) Model {
	t.Helper()
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return m
}

// fileResult returns a response whose body is in a temporary file.
func fileResult(t *testing.T) *exec.ExecuteResult {
	t.Helper()
	path := filepath.Join(t.TempDir(), "body")
	require.NoError(t, os.WriteFile(path, []byte("data"), 0o600))
	return &exec.ExecuteResult{StatusCode: 200, Status: "200 OK", TempPath: path}
}

func TestTabs_MessagesReachTheTabThatStartedThem(t *testing.T) {
	m := twoTabs(t)
	first := tabTag{tab: m.tabs.items[0].id}
	past := &domain.Execution{ID: "x1", RequestID: "a"}

	m, _ = updateModel(t, m, executionHistoryLoadedMsg{
		tabTag: first, requestID: "a", executions: []*domain.Execution{past},
	})
	full := &domain.Execution{ID: "x1", RequestID: "a", ResponseBody: "full"}
	m, _ = updateModel(t, m, executionBodyLoadedMsg{
		tabTag: first, requestID: "a", execution: full,
	})
	m, _ = updateModel(t, m, httpErrMsg{tabTag: first, requestID: "a", err: errors.New("refused")})
	assert.Empty(t, m.response.executions)
	require.NoError(t, m.err)
	assert.Equal(t, requestPane, m.focus, "a background result must not move the focus")

	m, _ = m.switchTab(0)
	require.Len(t, m.response.executions, 1)
	assert.Equal(t, "full", m.response.executions[0].ResponseBody)
	assert.ErrorContains(t, m.err, "refused")
}

func TestTabs_StreamGoesOnInTheBackground(t *testing.T) {
	m := twoTabs(t)
	m, _ = m.switchTab(0)
	m.loading = true
	m.response.streamSeq = 1
	// The other tab has sent as many requests, so its numbers are the same.
	m.tabs.items[1].response.streamSeq = 1
	tag := tabTag{tab: m.activeTabID()}
	m, _ = m.switchTab(1)

	ch := make(chan streamItem, 1)
	result := fileResult(t)
	ch <- streamItem{done: httpResponseMsg{requestID: "a", result: result}}
	m, cmd := updateModel(t, m, streamBatchMsg{
		tabTag: tag, seq: 1, requestID: "a", ch: ch,
		items: []streamItem{
			{open: &exec.ExecuteResult{StatusCode: 200}},
			{event: &exec.SSEEvent{Data: "one"}},
		},
	})
	assert.False(t, m.response.streaming)
	assert.Nil(t, m.response.result)
	require.NotNil(t, cmd)
	last := cmd()
	require.Equal(t, tag.tab, messageTab(last), "the next batch belongs to the same tab")
	m, _ = updateModel(t, m, last)
	assert.Nil(t, m.response.result)
	assert.True(t, m.tabs.items[0].unseen)

	m, _ = m.switchTab(0)
	assert.Same(t, result, m.response.result)
	assert.False(t, m.loading)
	assert.False(t, m.tabs.items[0].unseen)
}

func TestTabs_MessagesOfAClosedTabAreReleased(t *testing.T) {
	m := twoTabs(t)
	gone := tabTag{tab: m.activeTabID()}
	cancelled := false
	m.cancel = func() { cancelled = true }
	shown := fileResult(t)
	m.response = m.response.setResult(shown)
	m, _ = m.closeTab(1)
	assert.True(t, cancelled, "closing a tab cancels its request")
	assert.NoFileExists(t, shown.TempPath)
	require.Equal(t, "a", m.activeRequest.ID)

	late := fileResult(t)
	m, _ = updateModel(t, m, httpResponseMsg{tabTag: gone, requestID: "b", result: late})
	assert.NoFileExists(t, late.TempPath)

	// A stream is drained, so that its sender can finish.
	ch := make(chan streamItem, 1)
	final := fileResult(t)
	ch <- streamItem{done: httpResponseMsg{requestID: "b", result: final}}
	m, cmd := updateModel(t, m, streamBatchMsg{
		tabTag: gone, ch: ch, items: []streamItem{{event: &exec.SSEEvent{Data: "x"}}},
	})
	require.NotNil(t, cmd)
	m, cmd = updateModel(t, m, cmd())
	assert.Nil(t, cmd)
	assert.NoFileExists(t, final.TempPath)

	edited := filepath.Join(t.TempDir(), "edited")
	require.NoError(t, os.WriteFile(edited, []byte("x"), 0o600))
	m, _ = updateModel(t, m, externalEditorDoneMsg{tabTag: gone, requestID: "b", path: edited})
	assert.NoFileExists(t, edited)

	assert.Nil(t, m.response.result)
	assert.False(t, m.response.streaming)
	assert.NoError(t, m.err)
}

func TestTabs_ExternalEditorResultGoesToItsTab(t *testing.T) {
	m := twoTabs(t)
	m = m.WithActiveField(bodyField).WithBodyEdit()
	tag := tabTag{tab: m.activeTabID()}
	m, _ = m.switchTab(0)
	m = m.WithActiveField(bodyField).WithBodyEdit()

	path := filepath.Join(t.TempDir(), "body")
	require.NoError(t, os.WriteFile(path, []byte("from the editor\n"), 0o600))
	m, _ = updateModel(t, m, externalEditorDoneMsg{tabTag: tag, requestID: "b", path: path})
	assert.Equal(t, "body of a", m.BodyValue())
	assert.True(t, m.tabUnsaved(1), "the edited body is not saved yet")
	m, _ = m.switchTab(1)
	assert.Equal(t, "from the editor", m.BodyValue())
}

func TestTabs_WebSocketStaysWithItsTab(t *testing.T) {
	srv := wsEchoServer(t)
	m, ex := wsTestModel(t)
	m = m.WithActiveRequest(&domain.Request{ID: "r1", Method: "GET", URL: wsTestURL(srv)})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m.wsDialCtx, m.loading = ctx, true
	tag := m.activeTabID()
	opened := dispatchRequest(ctx, ex, m.activeRequest, 0)
	m, _ = m.openRequestTab(tabRequest("b"))

	m, cmd := updateModel(t, m, tagTabMsg(opened, tag))
	assert.Equal(t, normalMode, m.mode, "the dialog must not cover another tab")
	assert.Nil(t, m.ws.session)
	require.NotNil(t, cmd)
	greeting := cmd()
	require.Equal(t, tag, messageTab(greeting))
	m, _ = updateModel(t, m, greeting)

	m, _ = m.switchTab(0)
	assert.Equal(t, wsMode, m.mode)
	assert.Contains(t, logTexts(m), "← hello")

	// The session closes with its tab.
	session := m.ws.session
	m, release := m.closeTab(0)
	require.NotNil(t, release)
	assert.Equal(t, normalMode, m.mode)
	runAll(release)
	assert.Error(t, session.SendText(context.Background(), "x"))
	assert.NotPanics(t, func() { _ = discardTabMessage(wsOpenedMsg{session: session}) })
}

// runAll runs a command and the commands of a batch.
func runAll(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			runAll(c)
		}
	}
}

func TestTabs_HistoryDiffOfAnotherTabDoesNotOpen(t *testing.T) {
	m := twoTabs(t)
	m, _ = updateModel(t, m, historyDiffLoadedMsg{tabTag: tabTag{tab: m.tabs.items[0].id}})
	assert.Equal(t, normalMode, m.mode)
}

func TestTabs_PasteDoesNotFollowASwitch(t *testing.T) {
	m := twoTabs(t)
	m = m.WithActiveField(bodyField).WithBodyEdit()
	before := m.pasteTargetOf()
	m, _ = m.switchTab(0)
	m = m.WithActiveField(bodyField).WithBodyEdit()
	assert.NotEqual(t, before, m.pasteTargetOf())
}

func TestTabs_DoNotShareState(t *testing.T) {
	m := twoTabs(t)
	m = m.WithActiveField(bodyField).WithBodyEdit()
	m.editor.body.SetValue("edited b")
	older := m
	m, _ = m.switchTab(0)
	m = m.WithActiveField(bodyField).WithBodyEdit()
	m.editor.body.SetValue("edited a")
	m.editor.preview.cache.content = "a"

	m, _ = m.switchTab(1)
	assert.Equal(t, "edited b", m.BodyValue())
	assert.NotEqual(t, "a", m.editor.preview.cache.content)
	assert.Equal(t, 1, older.tabs.active, "an older model keeps its own tab list")
	assert.Equal(t, "a", older.tabs.items[0].request.ID)
	assert.Nil(t, older.tabs.items[1].request)
}

func TestTabs_SameRequestIsShownOnce(t *testing.T) {
	m := twoTabs(t)
	m, _ = m.openRequestTab(tabRequest("a"))
	assert.Len(t, m.tabs.items, 2)
	assert.Equal(t, 0, m.tabs.active)
	m, _ = m.openRequestTab(tabRequest("a"))
	assert.Len(t, m.tabs.items, 2)
	assert.Contains(t, m.statusSuccess, "already open")
	m, _ = m.selectRequest(tabRequest("b"))
	assert.Equal(t, 1, m.tabs.active)

	// An empty tab is filled instead of adding one.
	m, _ = m.openBlankTab()
	require.Len(t, m.tabs.items, 3)
	m, _ = m.openRequestTab(tabRequest("c"))
	assert.Len(t, m.tabs.items, 3)
	assert.Equal(t, "c", m.activeRequest.ID)
}

func TestTabs_DeletedRequestClosesItsTab(t *testing.T) {
	m := twoTabs(t)
	m.sidebar.collections = []*domain.Collection{{ID: "col", Name: "Col"}}
	m, _ = updateModel(t, m, requestsLoadedMsg{
		collectionID: "col", requests: []*domain.Request{tabRequest("b")}, deletedID: "a",
	})
	require.Len(t, m.tabs.items, 1)
	assert.Equal(t, "b", m.activeRequest.ID)

	// The last tab is emptied.
	m, _ = updateModel(t, m, requestsLoadedMsg{collectionID: "col", deletedID: "b"})
	assert.Len(t, m.tabs.items, 1)
	assert.Nil(t, m.activeRequest)
}

func TestTabs_RenameAndMoveReachEveryTab(t *testing.T) {
	m := twoTabs(t)
	renamed := tabRequest("a")
	renamed.Name, renamed.Disabled, renamed.Body = "renamed", true, "changed elsewhere"
	original := m.tabs.items[0].request
	m, _ = updateModel(t, m, requestsLoadedMsg{
		collectionID: "col", requests: []*domain.Request{renamed, tabRequest("b")},
	})
	m, _ = updateModel(t, m, requestMovedMsg{requestID: "a", from: "col", to: "other"})
	m, _ = updateModel(t, m, requestMovedMsg{requestID: "b", from: "col", to: "other"})
	assert.Equal(t, "other", m.activeRequest.CollectionID)

	assert.Equal(t, "a", original.Name, "the request is shared with the sidebar: copy it")
	m, _ = m.switchTab(0)
	assert.Equal(t, "renamed", m.activeRequest.Name)
	assert.True(t, m.activeRequest.Disabled)
	assert.Equal(t, "other", m.activeRequest.CollectionID)
	assert.Equal(t, "body of a", m.activeRequest.Body)
}

func TestTabs_ListOfAnotherCollectionKeepsTheRequest(t *testing.T) {
	m := editorTestModel(t, tabRequest("a"))
	m.sidebar.collections = []*domain.Collection{{ID: "other", Name: "Other"}}
	m, _ = updateModel(t, m, requestsLoadedMsg{collectionID: "other"})
	require.NotNil(t, m.activeRequest)
}

func TestTabs_DeletedCollectionClosesItsTabs(t *testing.T) {
	col, other := &domain.Collection{ID: "col"}, &domain.Collection{ID: "other"}
	m := twoTabs(t)
	m.sidebar.collections = []*domain.Collection{col, other}
	kept := tabRequest("c")
	kept.CollectionID = "other"
	m, _ = m.openRequestTab(kept)
	m, _ = updateModel(t, m, collectionsLoadedMsg{collections: []*domain.Collection{other}})
	assert.Len(t, m.tabs.items, 1)
	assert.Equal(t, "c", m.activeRequest.ID)

	m, _ = updateModel(t, m, collectionsLoadedMsg{})
	assert.Len(t, m.tabs.items, 1)
	assert.Nil(t, m.activeRequest)
}

func TestTabs_CollapseKeepsTheRequestWithSeveralTabs(t *testing.T) {
	m := twoTabs(t)
	assert.Equal(t, "b", m.deselectOnCollapse().activeRequest.ID)
	m, _ = m.closeTab(1)
	assert.Nil(t, m.deselectOnCollapse().activeRequest)
}

func TestTabs_ScheduledRunShowsInItsTab(t *testing.T) {
	m := twoTabs(t)
	result := fileResult(t)
	m, _ = m.applyScheduledRunBackgroundResult(scheduledRunBackgroundResultMsg{
		sent: []scheduledRunSuccess{{requestID: "a", name: "a", result: result}},
	})
	assert.Nil(t, m.response.result)
	assert.FileExists(t, result.TempPath)
	assert.True(t, m.tabs.items[0].unseen)
	m, _ = m.switchTab(0)
	assert.Same(t, result, m.response.result)
}

func TestTabs_ClosingATabKeepsAnOpenDialog(t *testing.T) {
	m := twoTabs(t)
	m = m.openHelp()
	m, _ = m.closeTab(1)
	assert.Equal(t, helpMode, m.mode)
}

// Every field editor must notice a change, also in a row that is being typed.
func TestTabs_UnsavedEditsInEveryField(t *testing.T) {
	cases := map[string]struct {
		open string
		edit func(Model) Model
	}{
		"url":    {"u", func(m Model) Model { m.editor.url.SetValue("x"); return m }},
		"method": {"t", func(m Model) Model { m.editor.methodInput.SetValue("X"); return m }},
		"body":   {"b", func(m Model) Model { m.editor.body.SetValue("x"); return m }},
		"headers": {"h", func(m Model) Model {
			m.pairs.items = append(m.pairs.items, headerPair{Key: "K"})
			return m
		}},
		"header row": {"h", func(m Model) Model {
			m = press1(t, m, "a")
			m.pairs.key.SetValue("K")
			return m
		}},
		"auth": {"a", func(m Model) Model {
			m.editor.auth.authType = domain.AuthTypeBearer
			m.editor.auth.tokenInput.SetValue("secret")
			return m
		}},
		"options": {"O", func(m Model) Model { return m.WithOptionsFieldEdit(0, "9s") }},
		"extract": {"V", func(m Model) Model { return m.WithExtractRowEdit("v", "body.id") }},
		"assert":  {"A", func(m Model) Model { return m.WithAssertRowEdit("status == 200") }},
		"script":  {"", func(m Model) Model { return m.WithScriptEdit("console.log(1)") }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m := twoTabs(t)
			if tc.open != "" {
				m = press1(t, m, tc.open)
				require.NotEqual(t, noneField, m.editor.field, "key %q opens a field", tc.open)
				assert.False(t, m.tabUnsaved(1), "opening a field is not an edit")
			}
			m = tc.edit(m)
			assert.True(t, m.tabUnsaved(1))
			m, _ = m.switchTab(0)
			assert.True(t, m.tabUnsaved(1))
			assert.False(t, m.tabUnsaved(0))
			m, _ = m.requestCloseTab(1)
			assert.Equal(t, tabConfirmMode, m.mode)
			assert.Len(t, m.tabs.items, 2)
		})
	}
}

func TestTabs_KeysInListEditorsAndTextInputs(t *testing.T) {
	m := twoTabs(t)
	m = press1(t, m, "h")
	require.Equal(t, headersField, m.editor.field)
	m = press1(t, m, "[")
	assert.Equal(t, "a", m.activeRequest.ID, "a list has no text to type into")
	m = press1(t, m, "]")
	require.Equal(t, headersField, m.editor.field, "the list is still open")

	// While a header is typed, "[" is text and ctrl+page keys switch.
	m = m.WithHeaderPairEdit("", "")
	m = press1(t, m, "[")
	assert.Equal(t, "b", m.activeRequest.ID)
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	assert.Equal(t, "a", m.activeRequest.ID)
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlPgUp})
	assert.Equal(t, "b", m.activeRequest.ID)
	assert.True(t, m.pairs.editing)

	for _, f := range []requestField{authField, optionsField, extractField, assertField} {
		m.editor.field = f
		_, typing := m.fieldKeyMode()
		assert.False(t, typing, "field %d", f)
	}
	m.editor.field = scriptField
	_, typing := m.fieldKeyMode()
	assert.True(t, typing)
}

// tabReader finds the requests it holds and fails for the ID "broken".
type tabReader struct{ ids []string }

func (r tabReader) GetRequest(_ context.Context, id string) (*domain.Request, error) {
	if id == "broken" {
		return nil, errors.New("disk failure")
	}
	for _, known := range r.ids {
		if known == id {
			return tabRequest(id), nil
		}
	}
	return nil, store.ErrNotFound
}

func (r tabReader) ListRequests(context.Context, string) ([]*domain.Request, error) {
	var out []*domain.Request
	for _, id := range r.ids {
		out = append(out, tabRequest(id))
	}
	return out, nil
}

func restoredModel(t *testing.T, last string, open ...string) (Model, tea.Cmd) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.UI.OpenTabs, cfg.UI.LastRequestID = open, last
	m := New(Deps{Config: cfg, ConfigDir: dir, Reader: tabReader{ids: []string{"a", "b", "c"}}})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	return updateModel(t, m, collectionsLoadedMsg{
		collections: []*domain.Collection{{ID: "col", Name: "Col"}},
	})
}

func openIDs(m Model) []string { return m.openTabIDs() }

func TestTabs_Restore(t *testing.T) {
	m, load := restoredModel(t, "c", "a", "gone", "c", "a", "b")
	_, err := os.Stat(filepath.Join(m.configDir, "config.toml"))
	require.ErrorIs(t, err, os.ErrNotExist, "nothing is saved before the tabs are back")
	m, _ = updateModel(t, m, load())
	assert.Equal(t, []string{"a", "c", "b"}, openIDs(m))
	assert.Equal(t, "c", m.activeRequest.ID)
	assert.Empty(t, m.statusErr)
	saved, err := config.Load(m.configDir)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "c", "b"}, saved.UI.OpenTabs)
	assert.Equal(t, "c", saved.UI.LastRequestID)

	// The first tab is shown when the last request is gone.
	m, load = restoredModel(t, "gone", "b", "a")
	m, _ = updateModel(t, m, load())
	assert.Equal(t, "b", m.activeRequest.ID)

	// Any other failure is reported.
	m, load = restoredModel(t, "a", "a", "broken", "b")
	m, _ = updateModel(t, m, load())
	assert.Equal(t, []string{"a", "b"}, openIDs(m))
	assert.Contains(t, m.statusErr, "disk failure")

	// All of them gone: an ordinary start.
	m, load = restoredModel(t, "", "gone", "lost")
	m, cmd := updateModel(t, m, load())
	assert.Len(t, m.tabs.items, 1)
	assert.NotNil(t, cmd, "the first collection opens")
}

func TestTabs_RestoreKeepsWhatWasOpenedMeanwhile(t *testing.T) {
	m, load := restoredModel(t, "a", "a", "b")
	m, _ = m.selectRequest(tabRequest("c"))
	m, _ = updateModel(t, m, load())
	assert.Equal(t, []string{"a", "b", "c"}, openIDs(m))
	assert.Equal(t, "c", m.activeRequest.ID)

	m, load = restoredModel(t, "a", "a", "b")
	m, _ = m.selectRequest(tabRequest("b"))
	m, _ = updateModel(t, m, load())
	assert.Equal(t, []string{"a", "b"}, openIDs(m))
	assert.Equal(t, "b", m.activeRequest.ID)
}

func TestTabs_SaveFailureIsReported(t *testing.T) {
	m := editorTestModel(t, tabRequest("a"))
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	m.configDir = filepath.Join(file, "dir")
	m.sidebar.collections = []*domain.Collection{{ID: "col"}}
	m, _ = m.openRequestTab(tabRequest("b"))
	m = m.saveTabs()
	assert.Contains(t, m.statusErr, "Open tabs not saved")
}

func TestTabs_ConfirmIgnoresOtherKeys(t *testing.T) {
	m := twoTabs(t)
	m = press1(t, m, "u")
	m.editor.url.SetValue("changed")
	m, _ = m.requestCloseTab(1)
	m = press1(t, m, "x")
	assert.Equal(t, tabConfirmMode, m.mode)
	assert.Contains(t, m.View(), "Close tab?")
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Equal(t, normalMode, m.mode)
	assert.Equal(t, "a", m.activeRequest.ID)

	_, cmd := m.quit()
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd(), "one tab quits as before")
}

func TestTabs_ReboundKeyIsUsed(t *testing.T) {
	binds := keybindings.DefaultKeybindings()
	binds.RequestTabNext = "f5"
	m := New(Deps{Resolver: keybindings.NewResolver(binds)})
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = m.WithActiveRequest(tabRequest("a"))
	m, _ = m.openRequestTab(tabRequest("b"))
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyF5})
	assert.Equal(t, "a", m.activeRequest.ID)
}

func TestTabs_ToggledRowIsAnUnsavedEdit(t *testing.T) {
	for key, field := range map[string]requestField{"h": headersField, "p": paramsField} {
		m := twoTabs(t)
		m.activeRequest.Headers = `{"X-A":["1"]}`
		m.activeRequest.URL += "?q=1"
		m.editor.url.SetValue(m.activeRequest.URL)
		m = press1(t, m, key)
		require.Equal(t, field, m.editor.field)
		require.NotEmpty(t, m.pairs.items)
		assert.False(t, m.tabUnsaved(1))

		m = press1(t, m, "t")
		require.True(t, m.pairs.items[0].Disabled)
		assert.True(t, m.tabUnsaved(1), "key %s", key)
		m, _ = m.switchTab(0)
		assert.True(t, m.tabUnsaved(1), "key %s, parked", key)
		m, _ = m.switchTab(1)
		m = press1(t, m, "t")
		assert.False(t, m.tabUnsaved(1), "switched back on")
	}
}

func TestTabs_QuitChecksSavesAndEdits(t *testing.T) {
	quits := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	m := twoTabs(t)
	m.saving.running = 1
	warned, cmd := m.quit()
	assert.Nil(t, cmd)
	assert.Contains(t, warned.statusErr, "Still saving")
	_, cmd = warned.quit()
	assert.True(t, quits(cmd), "the second time abandons the save")

	m = press1(t, m, "u")
	m.editor.url.SetValue("changed")
	m, _ = m.switchTab(0)
	m, cmd = updateModel(t, m, runeKey('q'))
	assert.False(t, quits(cmd))
	require.Equal(t, tabConfirmMode, m.mode)
	assert.Contains(t, stripANSI(m.View()), "running save")

	finished, _ := updateModel(t, m, saveBodyDoneMsg{path: "out", body: &responseBody{}})
	assert.NotContains(t, stripANSI(finished.View()), "running save")

	back, _ := updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, normalMode, back.mode)
	_, cmd = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.True(t, quits(cmd), "one answer covers both")
}

// The question returns to the dialog it was asked from.
func TestTabs_QuitFromADialogReturnsThere(t *testing.T) {
	m := twoTabs(t)
	m = press1(t, m, "u")
	m.editor.url.SetValue("changed")
	m, _ = m.switchTab(0)
	m.mode = overdueRunsMode
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	require.Equal(t, tabConfirmMode, m.mode)
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, overdueRunsMode, m.mode)
}

func TestTabs_OpenHoldsKeepTheirFile(t *testing.T) {
	open := map[string]func(Model) Model{
		"viewer":      func(m Model) Model { return m.openViewerForResponse() },
		"save prompt": func(m Model) Model { m, _ = m.openSaveBody(); return m },
		"viewer and save prompt": func(m Model) Model {
			m, _ = m.openViewerForResponse().openSaveBody()
			return m
		},
	}
	for name, open := range open {
		t.Run(name, func(t *testing.T) {
			start := func() (Model, string) {
				m, result := twoTabs(t), fileResult(t)
				m.response = m.response.setResult(result)
				path := result.TempPath
				m = open(m)
				require.NotEqual(t, normalMode, m.mode)
				return m, path
			}

			// The shown tab goes away under the dialog.
			m, path := start()
			mode := m.mode
			m, _ = m.closeTab(1)
			assert.Equal(t, mode, m.mode)
			require.FileExists(t, path)
			for m.mode != normalMode {
				m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
			}
			assert.NoFileExists(t, path)

			// Its response is replaced while it is parked.
			m, path = start()
			tag := tabTag{tab: m.activeTabID()}
			m, _ = m.switchTab(0)
			m, _ = updateModel(t, m, httpResponseMsg{
				tabTag: tag, requestID: "b", result: &exec.ExecuteResult{Body: []byte("next")},
			})
			assert.Equal(t, mode, m.mode)
			require.FileExists(t, path)
			for m.mode != normalMode {
				m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
			}
			assert.NoFileExists(t, path)

			// The program ends with the dialog open.
			m, path = start()
			m.ReleaseResponses()
			assert.NoFileExists(t, path)
		})
	}
}

func TestTabs_AbandonedSaveLeavesNoFile(t *testing.T) {
	m, result := twoTabs(t), fileResult(t)
	path := result.TempPath
	m.response = m.response.setResult(result)
	m, _ = m.openSaveBody()
	m, save := m.startSaveBody(filepath.Join(t.TempDir(), "out"), false)
	require.NotNil(t, save) // never runs
	m, _ = m.closeTab(1)
	require.FileExists(t, path)
	m.ReleaseResponses()
	assert.NoFileExists(t, path)
}

// Save, pager and import results belong to the program: they leave every tab's
// response alone and are reported in the shown tab.
func TestTabs_ProgramResultsAfterASwitch(t *testing.T) {
	m, result := twoTabs(t), fileResult(t)
	m.response = m.response.setResult(result)
	target := filepath.Join(t.TempDir(), "out")
	m, _ = m.openSaveBody()
	m, save := m.startSaveBody(target, false)
	m, _ = m.switchTab(0)
	m, _ = updateModel(t, m, save())
	assert.Contains(t, m.statusSuccess, "Saved 4 bytes")
	assert.Nil(t, m.response.result)
	assert.Zero(t, m.saving.running)
	got, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "data", string(got), "the body of the tab it was started in")

	m.pagerBusy = true
	m, _ = updateModel(t, m, pagerReadyMsg{err: errors.New("disk full")})
	assert.Contains(t, m.statusErr, "disk full")
	assert.False(t, m.pagerBusy)

	// A response for a parked tab does not disturb the import dialog.
	m = m.openOpenAPIImportModal()
	m.openAPI.busy = true
	m, _ = updateModel(t, m, httpErrMsg{
		tabTag: tabTag{tab: m.tabs.items[1].id}, requestID: "b", err: errors.New("refused"),
	})
	assert.True(t, m.openAPI.busy)
	m, _ = updateModel(t, m, openAPIImportResultMsg{err: errors.New("bad document")})
	assert.Equal(t, openAPIImportMode, m.mode)
	assert.Contains(t, m.openAPI.errMsg, "bad document")
	assert.Equal(t, "a", m.activeRequest.ID)
	require.NoError(t, m.err)
}

// The full body is rendered from what the viewer shows, not from the response
// of the tab that is shown when the command runs.
func TestTabs_FullViewerBodyIsTheOneInTheViewer(t *testing.T) {
	m := twoTabs(t)
	m.response = m.response.setResult(&exec.ExecuteResult{
		Body: []byte(`{"tab":"b"}`), ExecutionID: "run",
	})
	truncated := []*domain.Execution{{
		ID: "run", ResponseBody: `{"tab`, ResponseBodyTruncated: true, ResponseSize: 11,
	}}
	m.response.executions = truncated
	m = m.openViewerForResponse()
	m, _ = m.closeTab(1)
	m.response = m.response.setResult(&exec.ExecuteResult{
		Body: []byte(`{"tab":"a"}`), ExecutionID: "run",
	})
	m.response.executions = truncated

	m, cmd := m.loadFullViewerBody(nil)
	require.NotNil(t, cmd)
	m, _ = updateModel(t, m, cmd())
	assert.Contains(t, viewerText(m), `"b"`)
	assert.NotContains(t, viewerText(m), `"a"`)
	assert.JSONEq(t, `{"tab":"b"}`, m.viewer.copyText)
}

// The WebSocket dialog of the next tab waits until the open dialog is closed.
func TestTabs_WebSocketDialogWaitsForAnOpenDialog(t *testing.T) {
	m := twoTabs(t)
	m.tabs.items[0].wsOpen = true
	m = m.openViewer("text", "text")
	m, _ = m.closeTab(1)
	assert.Equal(t, viewerMode, m.mode)
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, wsMode, m.mode)
}
