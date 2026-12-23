package tui_test

import (
	"context"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/search"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
	"github.com/crazy-vedic/quark/internal/tuitest"
)

func TestRequestEditors_HeaderKeyOpensHeaderEditor(t *testing.T) {
	dir := t.TempDir()
	st, err := store.New(filepath.Join(dir, "test.db"), store.WithCacheSize(100))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	col := &domain.Collection{ID: uuid.New().String(), Name: "API"}
	req := &domain.Request{
		ID:           uuid.New().String(),
		CollectionID: col.ID,
		Name:         "Create",
		Method:       "POST",
		URL:          "https://example.com",
		Headers:      "{}",
	}
	ctx := context.Background()
	require.NoError(t, st.SaveCollection(ctx, col))
	require.NoError(t, st.SaveRequest(ctx, req))

	m := tui.New(tui.Deps{
		Lister:   st,
		Reader:   st,
		Writer:   st,
		Executor: &exec.Executor{},
		Searcher: &search.Searcher{},
		Importer: curl.NewImporter(),
		Config:   config.Default(t.TempDir()),
		Ctx:      ctx,
	})

	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	m = m.WithActiveRequest(req).WithFocus(tui.RequestPane)

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	assert.Equal(t, tui.HeadersField, m.ActiveField())

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	assert.Len(t, m.HeaderPairs(), 1)
}

func selectAllKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyCtrlA} }

func TestHeaderKeyCopyCutPaste(t *testing.T) {
	restore := tui.StubClipboardForTest(func() (string, error) { return "PASTE", nil })
	t.Cleanup(restore)

	m := newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithHeaderPairEdit("Accept", "json")

	m = callUpdate(t, m, selectAllKey())
	m2, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	assert.NotNil(t, cmd, "copy writes the selected key")
	assert.Equal(t, "Accept", m2.HeaderKeyValue())

	m3, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
	assert.NotNil(t, cmd, "cut writes the selected key")
	assert.Equal(t, "", m3.HeaderKeyValue())

	m4 := callPaste(t, m, tea.KeyMsg{Type: tea.KeyCtrlV})
	assert.Equal(t, "PASTE", m4.HeaderKeyValue(), "paste replaces the selected key")
}

func TestHeaderValueTypeOverSelection(t *testing.T) {
	m := newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithHeaderPairEdit("Zzz-Custom", "old")
	// Tab moves focus to the value input (no suggestion for this key).
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = callUpdate(t, m, selectAllKey())
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("new")})
	assert.Equal(t, "new", m.HeaderValueValue())
	assert.Equal(t, "Zzz-Custom", m.HeaderKeyValue(), "the key is untouched")
}

func TestAuthTokenCopyCutPaste(t *testing.T) {
	restore := tui.StubClipboardForTest(func() (string, error) { return "NEW", nil })
	t.Cleanup(restore)

	m := newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithAuthFieldEdit(domain.AuthTypeBearer, 1, "secret")

	m = callUpdate(t, m, selectAllKey())
	assert.True(t, m.AuthTokenSelection().Active())
	m2, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
	assert.NotNil(t, cmd)
	assert.Equal(t, "", m2.AuthTokenValue())

	m3 := callPaste(t, m2, tea.KeyMsg{Type: tea.KeyCtrlV})
	assert.Equal(t, "NEW", m3.AuthTokenValue())
}

func TestAuthBasicPasswordSelectionAndCopy(t *testing.T) {
	m := newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithAuthFieldEdit(domain.AuthTypeBasic, 2, "hunter2")

	m = callUpdate(t, m, selectAllKey())
	assert.Equal(t, textedit.Selection{Anchor: 0, Cursor: 7}, m.AuthPasswordSelection())
	m2, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	assert.NotNil(t, cmd)
	assert.Equal(t, "hunter2", m2.AuthPasswordValue(), "copy keeps the value")
}

func TestAuthAPIKeyValueTypeOverSelection(t *testing.T) {
	m := newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithAuthFieldEdit(domain.AuthTypeAPIKey, 3, "old")

	m = callUpdate(t, m, selectAllKey())
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("new")})
	assert.Equal(t, "new", m.AuthAPIKeyValueValue())
}

func TestHeaderEditorRendersHeaderNotURL(t *testing.T) {
	m := newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithActiveRequest(&domain.Request{ID: "r1", Name: "r", Method: "GET", URL: "https://url.example.test"}).
		WithHeaderPairEdit("Zzz-Custom", "value-here")
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	out := m.View()
	assert.Contains(t, out, "Zzz-Custom", "header key shows in the header editor")
	assert.Contains(t, out, "value-here", "header value shows in the header editor")
}

func TestScratchRequests_CreateFromSidebarSection(t *testing.T) {
	col := &domain.Collection{Name: "API"}
	st := tuitest.SetupStore(t, col)
	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	assert.Contains(t, m.View(), "Scratch", "the scratch section is listed in the sidebar")

	m = m.WithFocus(tui.SidebarPane).WithColCursor(1)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	require.Equal(t, tui.PromptAddRequest, m.PromptMode())
	m = m.WithPromptInputValue("loose")
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	_ = callUpdate(t, m, cmd())

	list, err := st.ListRequests(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "loose", list[0].Name)
	assert.Empty(t, list[0].CollectionID)
}

func TestScratchRequests_MoveToAndFromCollection(t *testing.T) {
	col := &domain.Collection{Name: "API"}
	st := tuitest.SetupStore(t, col)
	req := &domain.Request{Name: "Ping", Method: "GET", URL: "https://example.com"}
	tuitest.SeedRequests(t, st, col.ID, req)
	ctx := context.Background()

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	m = m.WithActiveRequest(req).WithFocus(tui.RequestPane)

	// Blank input moves the request out of its collection.
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")})
	require.Equal(t, tui.PromptMoveRequest, m.PromptMode())
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	m = callUpdate(t, m, cmd())
	assert.Equal(t, tui.NormalMode, m.Mode(), "the prompt closes after the move")
	assert.Contains(t, m.StatusSuccess(), `Moved "Ping" to no collection`)
	got, err := st.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.Empty(t, got.CollectionID)
	inCol, err := st.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	assert.Empty(t, inCol)

	// A collection name files the request back into that collection.
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")})
	m = m.WithPromptInputValue("API")
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	m = callUpdate(t, m, cmd())
	assert.Contains(t, m.StatusSuccess(), `Moved "Ping" to "API"`)
	got, err = st.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.Equal(t, col.ID, got.CollectionID)
}

func TestScratchRequests_MoveRejectsUnknownCollection(t *testing.T) {
	req := &domain.Request{ID: "r1", Name: "Ping", Method: "GET", URL: "https://example.com"}
	m := newModel(defaultConfig()).WithFocus(tui.RequestPane).WithActiveRequest(req)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")})
	m = m.WithPromptInputValue("Nope")
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.Equal(t, `No collection named "Nope"`, m.StatusErr())
}

// A scratch request has no collection ID. Deleting it must still delete the
// request, not look for a collection with the request's ID.
func TestScratchRequests_Delete(t *testing.T) {
	st := tuitest.SetupStore(t)
	req := &domain.Request{Name: "loose", Method: "GET", URL: "https://example.com"}
	tuitest.SeedRequests(t, st, "", req)

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.RequestsLoadedMsg("", []*domain.Request{req}))
	m = m.WithActiveRequest(req).WithFocus(tui.RequestPane)

	deleteKey := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")}
	m = callUpdate(t, m, deleteKey)
	require.Equal(t, tui.PromptDeleteTiny, m.PromptMode())
	assert.Contains(t, m.View(), "Delete Request")
	m, cmd := callUpdateWithCmd(t, m, deleteKey)
	require.NotNil(t, cmd)
	m = callUpdate(t, m, cmd())

	list, err := st.ListRequests(context.Background(), "")
	require.NoError(t, err)
	assert.Empty(t, list, "the scratch request is deleted")
	assert.Empty(t, m.StatusErr())
	assert.Equal(t, tui.NormalMode, m.Mode(), "the prompt closes after the delete")
}

func TestScratchRequests_SendUsesGlobalOnly(t *testing.T) {
	st := tuitest.SetupStore(t)
	ctx := context.Background()
	req := &domain.Request{Name: "loose", Method: "GET", URL: "https://example.com/ping"}
	require.NoError(t, st.SaveRequest(ctx, req))

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = m.WithActiveRequest(req).WithFocus(tui.RequestPane)
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	require.NotNil(t, cmd, "a scratch request can be sent")
	m = callUpdate(t, m, cmd())
	assert.Empty(t, m.StatusErr(), "sending does not fail on the missing collection")
	require.NotNil(t, m.Response())
}

func typeRunes(t *testing.T, m tui.Model, s string) tui.Model {
	t.Helper()
	for _, r := range s {
		m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

func extractTestModel() tui.Model {
	return newModel(defaultConfig()).
		WithFocus(tui.RequestPane).
		WithActiveRequest(&domain.Request{
			ID: "r1", Name: "login", Method: "POST", URL: "https://api.example.test/login",
		})
}

func TestExtractEditorAddsRuleAndSaves(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
	require.Equal(t, tui.ExtractField, m.ActiveField())

	m = typeRunes(t, m, "a") // add a row
	require.True(t, m.ExtractEditing())
	m = typeRunes(t, m, "token")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = typeRunes(t, m, "$.session.token")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.False(t, m.ExtractEditing())
	require.Len(t, m.ExtractRules(), 1)
	assert.Equal(t, "token", m.ExtractRules()[0].Variable)
	assert.Equal(t, domain.ExtractFromBody, m.ExtractRules()[0].Source)

	m2, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.NotNil(t, cmd, "saving the list persists the request")
	assert.Equal(t, tui.NoneField, m2.ActiveField())
	require.NotNil(t, m2.ActiveRequest())
	assert.Equal(t, domain.EncodeExtractions([]domain.Extraction{
		{Variable: "token", Source: domain.ExtractFromBody, Path: "$.session.token"},
	}), m2.ActiveRequest().Extractions)
}

func TestExtractEditorRejectsInvalidRowAndKeepsItOpen(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
	m = typeRunes(t, m, "a")
	m = typeRunes(t, m, "tok")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = typeRunes(t, m, "$[")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	assert.True(t, m.ExtractEditing(), "an invalid row stays open")
	assert.NotEmpty(t, m.ExtractError())
}

func TestExtractEditorEscRemovesNewRow(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
	m = typeRunes(t, m, "a")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})

	assert.False(t, m.ExtractEditing())
	assert.Empty(t, m.ExtractRules(), "cancelling a new row removes it")
	assert.Equal(t, tui.ExtractField, m.ActiveField(), "the list stays open")
}

func TestExtractEditorEscInListDiscardsChanges(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("V")})
	m = typeRunes(t, m, "a")
	m = typeRunes(t, m, "tok")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = typeRunes(t, m, "$.tok")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Len(t, m.ExtractRules(), 1)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})

	assert.Equal(t, tui.NoneField, m.ActiveField())
	assert.Empty(t, m.ExtractRules())
	assert.Empty(t, m.ActiveRequest().Extractions, "nothing was saved")
}

func TestRequestEditors_ToggleRequestPersistsAndMarksDisabled(t *testing.T) {
	col := &domain.Collection{Name: "API"}
	st := tuitest.SetupStore(t, col)
	req := &domain.Request{
		Name: "Create", Method: "POST", URL: "https://example.com", Headers: "{}",
	}
	tuitest.SeedRequests(t, st, col.ID, req)
	ctx := context.Background()

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	m = m.WithActiveRequest(req).WithFocus(tui.RequestPane)

	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	require.NotNil(t, cmd, "toggling saves the request")
	assert.Equal(t, `Request "Create" disabled`, m.StatusSuccess())
	assert.True(t, m.ActiveRequest().Disabled)
	assert.Contains(t, m.View(), "(disabled)")
	m = callUpdate(t, m, cmd())

	got, err := st.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.True(t, got.Disabled, "the disabled state is stored")

	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	require.NotNil(t, cmd)
	assert.Equal(t, `Request "Create" enabled`, m.StatusSuccess())
	assert.NotContains(t, m.View(), "(disabled)")
	_ = callUpdate(t, m, cmd())

	got, err = st.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.False(t, got.Disabled)
}

func TestRequestEditors_ToggleFromSidebarMarksListedRequest(t *testing.T) {
	col := &domain.Collection{Name: "API"}
	st := tuitest.SetupStore(t, col)
	req := &domain.Request{
		Name: "Create", Method: "POST", URL: "https://example.com", Headers: "{}",
	}
	tuitest.SeedRequests(t, st, col.ID, req)
	ctx := context.Background()

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{req}))
	require.True(t, m.IsExpanded(col.ID), "the first collection opens on load")
	// Loading the collection selects its first request, so j would move past it.
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	require.Equal(t, 0, m.ReqCursor(), "the first request is selected in the sidebar")

	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	require.NotNil(t, cmd)
	m = callUpdate(t, m, cmd())

	got, err := st.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	assert.True(t, got.Disabled)
	assert.Contains(t, m.View(), "(off)", "the disabled request is marked in the sidebar")
}

func TestRequestEditors_ToggleRequestNeedsSelectionAndStore(t *testing.T) {
	m := newModel(defaultConfig()).WithFocus(tui.RequestPane)
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	assert.Nil(t, cmd)
	assert.Equal(t, "Select a saved request first", m.StatusErr())

	req := &domain.Request{ID: "r1", Name: "keep", Method: "GET", URL: "https://example.com"}
	m = newModel(defaultConfig()).WithFocus(tui.RequestPane).WithActiveRequest(req)
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	assert.Nil(t, cmd)
	assert.Equal(t, "Cannot save: no store is open", m.StatusErr())
	assert.False(t, req.Disabled, "nothing changes when the request cannot be saved")
}

func TestRequestEditors_ScheduleRefusesDisabledRequest(t *testing.T) {
	req := &domain.Request{
		ID: "r1", Name: "off", Method: "GET", URL: "https://example.com", Disabled: true,
	}
	m := newModel(defaultConfig()).WithFocus(tui.RequestPane).WithActiveRequest(req)

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("S")})
	assert.Equal(t, tui.NormalMode, m.Mode(), "the schedule prompt does not open")
	assert.Contains(t, m.StatusErr(), "disabled")
}

func TestRequestEditors_DuplicateRequestCopiesFieldsWithUniqueNames(t *testing.T) {
	col := &domain.Collection{Name: "API"}
	st := tuitest.SetupStore(t, col)
	src := &domain.Request{
		Name: "List", Method: "PUT", URL: "https://example.com/items",
		Headers:  `{"X-Trace":"1"}`,
		AuthType: "bearer", AuthConfig: `{"bearer":{"token":"t"}}`,
		Body:   `{"a":1}`,
		Params: `{"disabled_headers":[{"key":"X-Off","value":"1"}]}`,
	}
	tuitest.SeedRequests(t, st, col.ID, src)
	ctx := context.Background()

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{src}))
	m = m.WithActiveRequest(src).WithFocus(tui.RequestPane)

	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	require.NotNil(t, cmd, "duplicating saves the copy")
	assert.Equal(t, `Duplicated as "List copy"`, m.StatusSuccess())
	first := m.ActiveRequest()
	require.NotEqual(t, src.ID, first.ID, "the copy has its own ID")
	m = callUpdate(t, m, cmd())

	got, err := st.GetRequest(ctx, first.ID)
	require.NoError(t, err)
	assert.Equal(t, "List copy", got.Name)
	assert.Equal(t, src.Method, got.Method)
	assert.Equal(t, src.URL, got.URL)
	assert.Equal(t, src.Headers, got.Headers)
	assert.Equal(t, src.AuthType, got.AuthType)
	assert.Equal(t, src.AuthConfig, got.AuthConfig)
	assert.Equal(t, src.Body, got.Body)
	assert.Equal(t, src.Params, got.Params)

	// A second duplicate of the source takes the next free name.
	m = m.WithActiveRequest(src)
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	require.NotNil(t, cmd)
	assert.Equal(t, `Duplicated as "List copy 2"`, m.StatusSuccess())
	_ = callUpdate(t, m, cmd())

	list, err := st.ListRequests(ctx, col.ID)
	require.NoError(t, err)
	names := make([]string, 0, len(list))
	for _, r := range list {
		names = append(names, r.Name)
	}
	assert.ElementsMatch(t, []string{"List", "List copy", "List copy 2"}, names)
}

func TestRequestEditors_DuplicateRequestNeedsSelectionAndStore(t *testing.T) {
	m := newModel(defaultConfig()).WithFocus(tui.RequestPane)
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	assert.Nil(t, cmd)
	assert.Equal(t, "Select a saved request first", m.StatusErr())

	req := &domain.Request{ID: "r1", Name: "keep", Method: "GET", URL: "https://example.com"}
	m = newModel(defaultConfig()).WithFocus(tui.RequestPane).WithActiveRequest(req)
	m, cmd = callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	assert.Nil(t, cmd)
	assert.Equal(t, "Cannot save: no store is open", m.StatusErr())
}

func TestRequestEditors_DuplicateFromSidebarCopiesSelectedRequest(t *testing.T) {
	col := &domain.Collection{Name: "API"}
	st := tuitest.SetupStore(t, col)
	src := &domain.Request{Name: "Ping", Method: "GET", URL: "https://example.com/ping"}
	tuitest.SeedRequests(t, st, col.ID, src)

	m := tuitest.NewModel(t, st, &tuitest.MockExecutor{})
	m = callUpdate(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{col}))
	m = callUpdate(t, m, tui.RequestsLoadedMsg(col.ID, []*domain.Request{src}))
	// Loading the collection selects its first request, so j would move past it.
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	require.Equal(t, 0, m.ReqCursor(), "the first request is selected in the sidebar")

	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	require.NotNil(t, cmd)
	assert.Equal(t, `Duplicated as "Ping copy"`, m.StatusSuccess())
	m = callUpdate(t, m, cmd())

	list, err := st.ListRequests(context.Background(), col.ID)
	require.NoError(t, err)
	assert.Len(t, list, 2)
	assert.Contains(t, m.View(), "Ping copy")
}

func TestAssertEditorAddsRuleAndSaves(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	require.Equal(t, tui.AssertField, m.ActiveField())

	m = typeRunes(t, m, "a")
	require.True(t, m.AssertEditing())
	m = typeRunes(t, m, "status = 200")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.False(t, m.AssertEditing())
	require.Len(t, m.AssertRules(), 1)
	assert.Equal(t, domain.AssertStatus, m.AssertRules()[0].Kind)

	m2, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assert.NotNil(t, cmd, "saving the list persists the request")
	assert.Equal(t, tui.NoneField, m2.ActiveField())
	assert.Equal(t, domain.EncodeAssertions([]domain.Assertion{
		{Kind: domain.AssertStatus, Op: "=", Value: "200"},
	}), m2.ActiveRequest().Assertions)
}

func TestAssertEditorRejectsInvalidRowAndKeepsItOpen(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	m = typeRunes(t, m, "a")
	m = typeRunes(t, m, "status = 99")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	assert.True(t, m.AssertEditing(), "an invalid row stays open")
	assert.NotEmpty(t, m.AssertError())
}

func TestAssertEditorEscRemovesNewRow(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	m = typeRunes(t, m, "a")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})

	assert.False(t, m.AssertEditing())
	assert.Empty(t, m.AssertRules())
	assert.Equal(t, tui.AssertField, m.ActiveField())
}

func TestAssertEditorEscInListDiscardsChanges(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	m = typeRunes(t, m, "a")
	m = typeRunes(t, m, "time < 1s")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Len(t, m.AssertRules(), 1)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})

	assert.Equal(t, tui.NoneField, m.ActiveField())
	assert.Empty(t, m.ActiveRequest().Assertions, "nothing was saved")
}

func TestScriptEditorSavesBothPhasesAndSwitches(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("J")})
	require.Equal(t, tui.ScriptField, m.ActiveField())
	require.Equal(t, 0, m.ScriptPhase())

	m = typeRunes(t, m, "req.method = 'PUT';")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	require.Equal(t, 1, m.ScriptPhase())
	assert.Equal(t, "", m.ScriptText(), "the post-response script starts empty")
	m = typeRunes(t, m, "assert(res.status === 200, 'ok');")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyTab})
	assert.Equal(
		t,
		"req.method = 'PUT';",
		m.ScriptText(),
		"switching back shows the pre-request text",
	)

	m2, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlS})
	assert.NotNil(t, cmd, "saving persists the request")
	assert.Equal(t, tui.NoneField, m2.ActiveField())
	require.NotNil(t, m2.ActiveRequest())
	assert.Equal(t, "req.method = 'PUT';", m2.ActiveRequest().PreScript)
	assert.Equal(t, "assert(res.status === 200, 'ok');", m2.ActiveRequest().PostScript)
}

func TestScriptEditorEscDiscardsChanges(t *testing.T) {
	m := extractTestModel()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("J")})
	m = typeRunes(t, m, "console.log('x');")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})

	assert.Equal(t, tui.NoneField, m.ActiveField())
	assert.Empty(t, m.ActiveRequest().PreScript)
	assert.Empty(t, m.ActiveRequest().PostScript)
}

func graphQLStored(t *testing.T, query, variables string) string {
	t.Helper()
	stored, err := domain.MarshalGraphQLBody(domain.GraphQLBody{Query: query, Variables: variables})
	require.NoError(t, err)
	return stored
}

func TestGraphQLBody_EditorShowsQueryAndVariablesAndSaves(t *testing.T) {
	req := &domain.Request{
		URL:      "https://api.test/graphql",
		Body:     graphQLStored(t, "{ user { id } }", `{"id":"1"}`),
		BodyType: domain.BodyTypeGraphQL,
	}
	m, st := bodyFormTestModel(t, req)

	assert.Contains(t, m.View(), "{ user { id } }")
	assert.Contains(t, m.View(), domain.GraphQLVariablesSeparator)

	m = callUpdate(t, m, bodyFormKey('b'))
	require.Equal(t, tui.BodyField, m.ActiveField())
	m = bodyFormType(t, m, "Z")
	_, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	cmd()

	body, err := domain.ParseGraphQLBody(savedRequest(t, st, req.ID).Body)
	require.NoError(t, err)
	assert.Equal(t, "{ user { id } }", body.Query)
	assert.Equal(t, `{"id":"1"}Z`, body.Variables)
}

func TestGraphQLBody_EscDiscardsAndQueryOnlyHasNoSeparator(t *testing.T) {
	req := &domain.Request{
		URL:      "https://api.test/graphql",
		Body:     graphQLStored(t, "{ me { id } }", ""),
		BodyType: domain.BodyTypeGraphQL,
	}
	m, st := bodyFormTestModel(t, req)

	m = callUpdate(t, m, bodyFormKey('b'))
	assert.NotContains(t, m.View(), domain.GraphQLVariablesSeparator)
	m = bodyFormType(t, m, "QQ")
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, tui.NoneField, m.ActiveField())
	assert.Equal(t, graphQLStored(t, "{ me { id } }", ""), savedRequest(t, st, req.ID).Body)
}

func TestGraphQLBody_InvalidStoredBodyRefused(t *testing.T) {
	req := &domain.Request{
		URL:      "https://api.test/graphql",
		Body:     "{bad",
		BodyType: domain.BodyTypeGraphQL,
	}
	m, _ := bodyFormTestModel(t, req)

	m = callUpdate(t, m, bodyFormKey('b'))
	assert.Equal(t, tui.NoneField, m.ActiveField())
	assert.Contains(t, m.StatusErr(), "GraphQL body is not valid")
}
