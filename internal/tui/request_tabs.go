package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/theme"
)

// Request tabs. Model's request, editor and response fields always hold the
// shown tab, so the rest of the package does not need to know about tabs. The
// other tabs are parked: parkTab moves the fields into tabsState and loadTab
// moves them back. State is moved, never copied, because the widgets share
// slices and pointers between Model copies.
//
// Commands outlive a tab switch, so every result that belongs to a tab carries
// its ID (tabTag). updateTabs runs such a message with its own tab loaded, or
// discards it when the tab is closed.

// requestTab is one open tab. All fields below unseen are parked state and are
// zero while the tab is shown.
type requestTab struct {
	id           uint64
	needsHistory bool // restored, and its history is not loaded yet
	unseen       bool // a response arrived while another tab was shown

	request       *domain.Request
	editor        requestEditor
	pairs         pairEditor
	baseline      string // see tabsState.baseline
	response      responseState
	cancel        context.CancelFunc
	loading       bool
	wsDialCtx     context.Context
	ws            wsState
	wsOpen        bool // the WebSocket dialog is open in this tab
	err           error
	statusErr     string
	statusSuccess string
	validationErr string      // of a request without an ID; others are keyed by ID
	theme         theme.Theme // the theme its widgets were styled with
}

// tabsState is the list of open tabs. Model holds one as m.tabs. Its slice is
// shared between Model copies, so it is cloned before every change.
type tabsState struct {
	items  []requestTab // empty means a single tab with firstTabID
	active int
	nextID uint64
	// baseline is the content of the open field when it was opened. The tab has
	// unsaved edits while the field differs from it.
	baseline string
	// wsWaiting is set while another dialog covers the WebSocket dialog of the
	// shown tab.
	wsWaiting bool
	// background is set while a message runs in a tab that is not shown.
	background bool
	// touched is set once a tab was switched to or closed, after which the shown
	// request is saved as the last one.
	touched bool

	restoreIDs []string // tabs of the last session, until their load starts
	restoring  bool
	restored   bool

	confirm tabConfirm
}

// tabConfirm is the question asked before unsaved edits are dropped.
type tabConfirm struct {
	quit bool
	tab  uint64 // the tab to close, when not quitting
	from modeID // where to go back to on cancel
}

const firstTabID uint64 = 1

func newTabsState(restoreIDs []string) tabsState {
	return tabsState{
		items:      []requestTab{{id: firstTabID}},
		nextID:     firstTabID + 1,
		restoreIDs: restoreIDs,
	}
}

func (s tabsState) index(id uint64) (int, bool) {
	if len(s.items) == 0 {
		return 0, id == firstTabID
	}
	idx := slices.IndexFunc(s.items, func(t requestTab) bool { return t.id == id })
	return idx, idx >= 0
}

func (m Model) activeTabID() uint64 {
	if m.tabs.active < len(m.tabs.items) {
		return m.tabs.items[m.tabs.active].id
	}
	return firstTabID
}

// --- Widgets of a new tab ---

// newRequestEditor returns an editor with its own widgets. Tabs must not start
// from a copy of another tab's editor: a textarea shares its viewport and text
// with its copies.
func newRequestEditor(method string) requestEditor {
	urlInput := textinput.New()
	urlInput.Placeholder = "https://..."
	urlInput.CharLimit = 2048

	methodInput := textinput.New()
	methodInput.Placeholder = "METHOD"
	methodInput.Prompt = ""
	methodInput.CharLimit = 32

	bodyTA := textarea.New()
	bodyTA.Placeholder = "Enter request body..."
	bodyTA.SetHeight(5)

	extractVarInput, extractSrcInput := newExtractInputs()
	return requestEditor{
		method:      method,
		url:         urlInput,
		methodInput: methodInput,
		body:        bodyTA,
		extract: extractEditor{
			varInput: extractVarInput,
			srcInput: extractSrcInput,
		},
		assert:   assertEditor{input: newAssertInput()},
		preview:  scrollableText{cache: &scrollableTextCache{}},
		bodyView: &bodyViewCache{},
		scripts:  scriptEditor{area: newScriptArea()},
	}
}

func newPairEditor() pairEditor {
	key := textinput.New()
	key.Placeholder = "Header key"
	key.CharLimit = 128

	value := textinput.New()
	value.Placeholder = "Header value"
	value.CharLimit = 2048
	return pairEditor{key: key, value: value}
}

func newResponseState() responseState {
	return responseState{text: scrollableText{cache: &scrollableTextCache{}}}
}

// newRequestTab returns a parked tab showing req, or an empty one for nil.
func (m Model) newRequestTab(id uint64, req *domain.Request) requestTab {
	t := requestTab{
		id:       id,
		request:  req,
		editor:   newRequestEditor(m.cfg.UI.DefaultMethod),
		pairs:    newPairEditor(),
		response: newResponseState(),
	}
	if req != nil {
		t.needsHistory = true
		t.editor.url.SetValue(req.URL)
		t.editor.method = req.Method
	}
	return t
}

// --- Parking and loading ---

// parkTab moves the shown tab's state into the tab list.
func (m Model) parkTab() Model {
	items := slices.Clone(m.tabs.items)
	t := &items[m.tabs.active]
	t.request = m.activeRequest
	t.editor = m.editor
	t.pairs = m.pairs
	t.baseline = m.tabs.baseline
	t.response = m.response
	t.cancel = m.cancel
	t.loading = m.loading
	t.wsDialCtx = m.wsDialCtx
	t.ws = m.ws
	t.wsOpen = m.mode == wsMode || m.tabs.wsWaiting
	t.err = m.err
	t.statusErr = m.statusErr
	t.statusSuccess = m.statusSuccess
	t.validationErr = m.requestValidationErrs[unsavedRequestKey]
	t.theme = m.theme
	m.tabs.items = items
	return m
}

// loadTab moves a parked tab's state into the Model fields. The tab shown
// before must have been parked.
func (m Model) loadTab(idx int) Model {
	items := slices.Clone(m.tabs.items)
	t := items[idx]
	items[idx] = requestTab{id: t.id, needsHistory: t.needsHistory, unseen: t.unseen}
	m.tabs.items = items
	m.tabs.active = idx
	m.tabs.baseline = t.baseline
	m.activeRequest = t.request
	m.editor = t.editor
	m.pairs = t.pairs
	m.response = t.response
	m.cancel = t.cancel
	m.loading = t.loading
	m.wsDialCtx = t.wsDialCtx
	m.ws = t.ws
	// The WebSocket dialog belongs to a tab. Any other dialog stays open, and
	// the WebSocket dialog waits until it is closed.
	if m.mode == wsMode {
		m.mode = normalMode
	}
	m.tabs.wsWaiting = t.wsOpen
	m = m.openWaitingWS()
	m.err = t.err
	m.statusErr = t.statusErr
	m.statusSuccess = t.statusSuccess
	m = m.setRequestValidationErr("", t.validationErr)
	if t.theme != m.theme {
		m.styleInputs()
		m.response.text.InvalidateFormatting()
	}
	return m
}

// openWaitingWS opens the WebSocket dialog of the shown tab once no other
// dialog is open.
func (m Model) openWaitingWS() Model {
	if m.tabs.wsWaiting && m.mode == normalMode {
		m.tabs.wsWaiting = false
		m.mode = wsMode
	}
	return m
}

// --- Switching, opening and closing ---

// switchTab shows another tab.
func (m Model) switchTab(idx int) (Model, tea.Cmd) {
	if idx == m.tabs.active || idx < 0 || idx >= len(m.tabs.items) {
		return m, nil
	}
	return m.clearStatus().parkTab().loadTab(idx).tabShown()
}

// tabShown finishes a change of the shown tab.
func (m Model) tabShown() (Model, tea.Cmd) {
	m.tabs.touched = true
	m.lastTextClickSource = ""
	items := slices.Clone(m.tabs.items)
	t := &items[m.tabs.active]
	needsHistory := t.needsHistory
	t.needsHistory, t.unseen = false, false
	m.tabs.items = items

	var cmds []tea.Cmd
	if m.editor.field != noneField {
		// Keys go to the open field, so its pane must have the focus.
		m.focus = requestPane
		cmds = append(cmds, textinput.Blink)
	}
	m = m.tabLayoutChanged()
	m = m.showInSidebar(m.activeRequest)
	if req := m.activeRequest; req != nil && req.CollectionID != "" && m.activeEnvStore != nil {
		// The collection of a restored tab may never have been expanded.
		if _, known := m.activeEnv[req.CollectionID]; !known {
			cmds = append(cmds, loadActiveEnvCmd(m.ctx, m.activeEnvStore, req.CollectionID))
		}
	}
	if needsHistory && m.activeRequest != nil {
		cmds = append(cmds, loadExecutionHistoryCmd(
			m.ctx, m.executionReader, m.activeRequest.ID,
		))
	}
	return m, tea.Batch(cmds...)
}

// tabLayoutChanged fits the panes after the tab bar appeared or went away.
func (m Model) tabLayoutChanged() Model {
	if m.editor.field == bodyField {
		m = m.resizeBodyTextarea()
	}
	return m.ensureSidebarCollectionVisible()
}

// showInSidebar puts the sidebar cursor on req, or on its collection when that
// is collapsed. The environment in the title follows the sidebar cursor.
func (m Model) showInSidebar(req *domain.Request) Model {
	if req == nil || req.ID == "" {
		return m
	}
	col, ok := m.sidebar.collectionIndex(req.CollectionID)
	if req.CollectionID == "" {
		col, ok = len(m.sidebar.collections), true
	}
	if !ok {
		return m
	}
	rows, _ := m.sidebar.buildRows()
	rowIdx, ok := m.sidebar.rowIndex(sidebarCollectionRow, col, -1)
	if !ok {
		return m
	}
	for i, r := range m.sidebar.collectionRequests[req.CollectionID] {
		if r != nil && r.ID == req.ID {
			if idx, visible := m.sidebar.rowIndex(sidebarRequestRow, col, i); visible {
				rowIdx = idx
			}
			break
		}
	}
	return m.selectSidebarRow(rows[rowIdx])
}

// addTab opens an empty tab next to the shown one and shows it.
func (m Model) addTab() (Model, tea.Cmd) {
	if len(m.tabs.items) == 0 {
		m.tabs = newTabsState(nil)
	}
	m = m.clearStatus().parkTab()
	at := m.tabs.active + 1
	m.tabs.items = slices.Insert(
		slices.Clone(m.tabs.items), at, m.newRequestTab(m.tabs.nextID, nil),
	)
	m.tabs.nextID++
	return m.loadTab(at).tabShown()
}

// openRequestTab opens req in a new tab. A request that is already open is
// shown where it is, and an empty tab is filled instead of adding one.
func (m Model) openRequestTab(req *domain.Request) (Model, tea.Cmd) {
	m.focus = requestPane
	if idx, ok := m.tabShowing(req); ok {
		if idx == m.tabs.active {
			return m.status("success", "This request is already open in this tab"), nil
		}
		return m.switchTab(idx)
	}
	var shown tea.Cmd
	if !m.tabIsBlank() {
		m, shown = m.addTab()
	}
	m, load := m.selectRequest(req)
	return m, tea.Batch(shown, load)
}

// openBlankTab shows an empty tab, reusing one that is open.
func (m Model) openBlankTab() (Model, tea.Cmd) {
	m.focus = requestPane
	if m.tabIsBlank() {
		return m.status("success", "This tab is empty"), nil
	}
	for i, t := range m.tabs.items {
		if i != m.tabs.active && t.blank() {
			return m.switchTab(i)
		}
	}
	return m.addTab()
}

// tabIsBlank reports whether the shown tab holds nothing.
func (m Model) tabIsBlank() bool {
	return requestTab{
		request: m.activeRequest, editor: m.editor, response: m.response, loading: m.loading,
	}.blank()
}

func (t requestTab) blank() bool {
	return t.request == nil && !t.loading && t.response.result == nil &&
		t.editor.field == noneField && strings.TrimSpace(t.editor.url.Value()) == ""
}

// closeTab closes a tab without asking. The last tab stays open.
func (m Model) closeTab(idx int) (Model, tea.Cmd) {
	if len(m.tabs.items) < 2 || idx < 0 || idx >= len(m.tabs.items) {
		return m, nil
	}
	wasShown := idx == m.tabs.active
	if wasShown {
		neighbour := idx + 1
		if neighbour == len(m.tabs.items) {
			neighbour = idx - 1
		}
		m = m.clearStatus().parkTab().loadTab(neighbour)
	}
	closed := m.tabs.items[idx]
	m.tabs.items = slices.Delete(slices.Clone(m.tabs.items), idx, idx+1)
	if m.tabs.active > idx {
		m.tabs.active--
	}
	release := closed.release()
	if !wasShown {
		return m.tabLayoutChanged(), release
	}
	m, shown := m.tabShown()
	return m, tea.Batch(release, shown)
}

// release frees what a closed tab holds: its running request, its response file
// and its WebSocket session.
func (t requestTab) release() tea.Cmd {
	if t.cancel != nil {
		t.cancel()
	}
	t.response.releaseResult()
	if t.ws.session != nil {
		return closeWSCmd(t.ws.session, t.ws.cancel)
	}
	return nil
}

// ReleaseResponses deletes the temporary response files of every tab, also
// those that the viewer, the save prompt or an abandoned save still holds, and
// the copy made for the pager. Call it after the program ended.
func (m Model) ReleaseResponses() {
	m.response.releaseResult()
	for _, t := range m.tabs.items {
		t.response.releaseResult()
	}
	if m.viewer.releaseBody != nil {
		m.viewer.releaseBody()
	}
	m.endSaveHold()
	m.pagerCopy.close()
	exec.RemoveExpiredTempFiles()
}

// --- Keys ---

// handleTabAction runs a request tab key.
func (m Model) handleTabAction(action string) (tea.Model, tea.Cmd) {
	if action == keybindings.ActionRequestTabOpen {
		if m.focus == sidebarPane {
			if req, ok := m.sidebar.cursorRequest(); ok {
				return m.openRequestTab(req)
			}
		}
		return m.openBlankTab()
	}
	n := len(m.tabs.items)
	if n < 2 {
		text := "Only one tab is open"
		if key := m.keyLabel(keybindings.ActionRequestTabOpen); key != "" {
			text += "; " + key + " opens another"
		}
		return m.status("warn", text), nil
	}
	switch action {
	case keybindings.ActionRequestTabNext:
		return m.switchTab((m.tabs.active + 1) % n)
	case keybindings.ActionRequestTabPrev:
		return m.switchTab((m.tabs.active + n - 1) % n)
	case keybindings.ActionRequestTabClose:
		return m.requestCloseTab(m.tabs.active)
	}
	return m, nil
}

// tabActionWhileEditing returns the tab action of a key pressed while a request
// field is open. In a text input only the ctrl+page keys switch tabs, since the
// others are text or editing keys. In a list editor every tab key works, unless
// the list uses it.
func (m Model) tabActionWhileEditing(msg tea.KeyMsg) (string, bool) {
	if m.editor.field == noneField {
		return "", false
	}
	mode, typing := m.fieldKeyMode()
	if typing {
		switch msg.Type {
		case tea.KeyCtrlPgDown:
			return keybindings.ActionRequestTabNext, !msg.Alt
		case tea.KeyCtrlPgUp:
			return keybindings.ActionRequestTabPrev, !msg.Alt
		}
		return "", false
	}
	if _, taken := m.resolver.Resolve(mode, keybindings.PaneSidebar, msg); taken {
		return "", false
	}
	action, ok := m.resolver.Resolve(keybindings.ModeNormal, keybindings.Pane(m.focus), msg)
	return action, ok && isTabAction(action)
}

func isTabAction(action string) bool {
	switch action {
	case keybindings.ActionRequestTabOpen, keybindings.ActionRequestTabNext,
		keybindings.ActionRequestTabPrev, keybindings.ActionRequestTabClose:
		return true
	}
	return false
}

// fieldKeyMode returns the resolver mode of the open field, and whether keys are
// being typed into a text input.
func (m Model) fieldKeyMode() (mode keybindings.Mode, typing bool) {
	switch m.editor.field {
	case headersField, paramsField, pathField, bodyFormField:
		return keybindings.ModeHeader, m.pairs.editing
	case authField:
		return keybindings.ModeAuth, m.editor.auth.editing
	case optionsField:
		return keybindings.ModeOptions, m.editor.options.editing
	case extractField:
		return keybindings.ModeExtract, m.editor.extract.editing
	case assertField:
		return keybindings.ModeAssert, m.editor.assert.editing
	}
	return keybindings.ModeBody, true
}

// searchHitForNewTab returns the selected search result when msg is the key
// that opens a new tab. A printable key is part of the query.
func (m Model) searchHitForNewTab(msg tea.KeyMsg) (*domain.Request, bool) {
	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace || m.isCommandPalette() ||
		m.search.cursor >= len(m.search.results) {
		return nil, false
	}
	action, ok := m.resolver.Resolve(keybindings.ModeNormal, keybindings.PaneSidebar, msg)
	if !ok || action != keybindings.ActionRequestTabOpen {
		return nil, false
	}
	return m.search.results[m.search.cursor].Request, true
}

// --- Requests that are open in a tab ---

// tabShowing returns the tab in which the saved request req is open.
func (m Model) tabShowing(req *domain.Request) (int, bool) {
	if req == nil {
		return 0, false
	}
	return m.tabShowingID(req.ID)
}

func (m Model) tabShowingID(id string) (int, bool) {
	if id == "" {
		return 0, false
	}
	if m.activeRequest != nil && m.activeRequest.ID == id {
		return m.tabs.active, true
	}
	for i, t := range m.tabs.items {
		if t.request != nil && t.request.ID == id {
			return i, true
		}
	}
	return 0, false
}

// mapTabRequests replaces the request of every tab with change's result.
func (m Model) mapTabRequests(change func(*domain.Request) *domain.Request) Model {
	if m.activeRequest != nil {
		if next := change(m.activeRequest); next != m.activeRequest {
			m.activeRequest = next
			m.editor.preview.preserveOffsetOnReformat = true
		}
	}
	items := slices.Clone(m.tabs.items)
	for i := range items {
		t := &items[i]
		if t.request == nil {
			continue
		}
		if next := change(t.request); next != t.request {
			t.request = next
			t.editor.preview.preserveOffsetOnReformat = true
		}
	}
	m.tabs.items = items
	return m
}

// refreshTabRequests takes over the name and the disabled flag of reloaded
// requests. Those change outside the tab, and saving the tab must not undo it.
func (m Model) refreshTabRequests(loaded []*domain.Request) Model {
	byID := make(map[string]*domain.Request, len(loaded))
	for _, req := range loaded {
		if req != nil && req.ID != "" {
			byID[req.ID] = req
		}
	}
	return m.mapTabRequests(func(req *domain.Request) *domain.Request {
		now, ok := byID[req.ID]
		if !ok || now.Name == req.Name && now.Disabled == req.Disabled {
			return req
		}
		next := *req
		next.Name, next.Disabled = now.Name, now.Disabled
		return &next
	})
}

// moveTabRequest records the new collection of a moved request, so that saving
// its tab does not move it back.
func (m Model) moveTabRequest(id, collectionID string) Model {
	return m.mapTabRequests(func(req *domain.Request) *domain.Request {
		if req.ID != id || req.CollectionID == collectionID {
			return req
		}
		next := *req
		next.CollectionID = collectionID
		return &next
	})
}

// closeTabOfDeletedRequest closes the tab of a request that was just deleted.
// A single tab is emptied by the caller instead.
func (m Model) closeTabOfDeletedRequest(id string) (Model, tea.Cmd) {
	if idx, ok := m.tabShowingID(id); ok {
		return m.closeTab(idx)
	}
	return m, nil
}

// closeTabsOfDeletedCollections closes the tabs whose collection was in known
// and is gone after a reload, since deleting a collection deletes its requests.
func (m Model) closeTabsOfDeletedCollections(known []*domain.Collection) (Model, tea.Cmd) {
	var cmds []tea.Cmd
	for _, col := range known {
		if col == nil {
			continue
		}
		if _, exists := m.sidebar.collectionIndex(col.ID); exists {
			continue
		}
		for i := len(m.tabs.items) - 1; i >= 0; i-- {
			req := m.tabs.items[i].request
			if i == m.tabs.active {
				req = m.activeRequest
			}
			if req == nil || req.CollectionID != col.ID {
				continue
			}
			if len(m.tabs.items) == 1 {
				m, _ = m.selectRequest(nil)
				break
			}
			var cmd tea.Cmd
			m, cmd = m.closeTab(i)
			cmds = append(cmds, cmd)
		}
	}
	return m, tea.Batch(cmds...)
}

// deselectOnCollapse empties the request pane after a collection was collapsed.
// With several tabs open the shown request stays: its tab is how it is reached.
func (m Model) deselectOnCollapse() Model {
	if len(m.tabs.items) < 2 {
		m, _ = m.selectRequest(nil)
	}
	return m
}

// showResultInTab stores a result in a tab that is not shown.
func (m Model) showResultInTab(idx int, result *exec.ExecuteResult) (Model, tea.Cmd) {
	items := slices.Clone(m.tabs.items)
	t := &items[idx]
	t.response = t.response.setResult(result)
	t.response.execCursor = 0
	t.unseen = true
	t.needsHistory = false
	m.tabs.items = items
	load := loadExecutionHistoryCmd(m.ctx, m.executionReader, t.request.ID)
	return m, tagTabCmd(load, t.id)
}

// --- Unsaved edits ---

// editFingerprint returns the content of the open field, for comparing it with
// the content it was opened with.
func editFingerprint(ed requestEditor, pairs pairEditor) string {
	switch ed.field {
	case urlField:
		return ed.url.Value()
	case methodField:
		return ed.methodInput.Value()
	case bodyField:
		return ed.body.Value()
	case headersField, paramsField, pathField, bodyFormField:
		items := slices.Clone(pairs.items)
		if pairs.editing && pairs.cursor < len(items) {
			items[pairs.cursor].Key = pairs.key.Value()
			items[pairs.cursor].Value = pairs.value.Value()
		}
		return fmt.Sprintf("%#v", items)
	case authField:
		return ed.auth.authType + marshalAuthConfig(ed.auth.config())
	case optionsField:
		o := ed.options
		return fmt.Sprintf("%d %t %q %q %q", o.follow, o.skipTLS,
			o.timeoutInput.Value(), o.maxRedirectsInput.Value(), o.proxyInput.Value())
	case extractField:
		rows := make([]string, len(ed.extract.rules))
		for i, r := range ed.extract.rules {
			rows[i] = r.Variable + "=" + extractRuleText(r)
		}
		if ed.extract.editing && ed.extract.cursor < len(rows) {
			rows[ed.extract.cursor] = ed.extract.varInput.Value() + "=" +
				ed.extract.srcInput.Value()
		}
		return fmt.Sprintf("%q", rows)
	case assertField:
		rows := make([]string, len(ed.assert.rules))
		for i, r := range ed.assert.rules {
			rows[i] = domain.FormatAssertion(r)
		}
		if ed.assert.editing && ed.assert.cursor < len(rows) {
			rows[ed.assert.cursor] = ed.assert.input.Value()
		}
		return fmt.Sprintf("%q", rows)
	case scriptField:
		s := ed.scripts
		s.stashScriptPhase()
		return fmt.Sprintf("%q %q", s.pre, s.post)
	}
	return ""
}

// unsaved reports whether closing the tab would lose input: an open field that
// was changed, or a URL that belongs to no saved request.
func (t requestTab) unsaved() bool {
	if t.editor.field != noneField && editFingerprint(t.editor, t.pairs) != t.baseline {
		return true
	}
	return t.request == nil && strings.TrimSpace(t.editor.url.Value()) != ""
}

// tabUnsaved is requestTab.unsaved for any tab, shown or parked.
func (m Model) tabUnsaved(idx int) bool {
	if idx == m.tabs.active {
		return requestTab{
			request: m.activeRequest, editor: m.editor, pairs: m.pairs, baseline: m.tabs.baseline,
		}.unsaved()
	}
	return m.tabs.items[idx].unsaved()
}

// requestCloseTab closes a tab, asking first when it has unsaved edits.
func (m Model) requestCloseTab(idx int) (Model, tea.Cmd) {
	if m.tabUnsaved(idx) {
		m.tabs.confirm = tabConfirm{tab: m.tabs.items[idx].id, from: m.mode}
		m.mode = tabConfirmMode
		return m, nil
	}
	return m.closeTab(idx)
}

// quit is the one way out of the program. It asks first when one of several
// tabs has unsaved edits, in the same question as a save that still runs. With
// only a running save, the first request is refused, because quitting would drop
// the file. With a single tab the quit key only works while no field is open.
func (m Model) quit() (Model, tea.Cmd) {
	if len(m.tabs.items) > 1 && len(m.unsavedTabTitles()) > 0 {
		m.tabs.confirm = tabConfirm{quit: true, from: m.mode}
		m.mode = tabConfirmMode
		return m, nil
	}
	if m.saving.running > 0 && !m.saving.quitWarned {
		m.saving.quitWarned = true
		return m.status("warn", "Still saving a response body; quit again to abandon it"), nil
	}
	return m, tea.Quit
}

func (m Model) unsavedTabTitles() []string {
	var titles []string
	for i := range m.tabs.items {
		if m.tabUnsaved(i) {
			titles = append(titles, m.tabTitle(i))
		}
	}
	return titles
}

// handleTabConfirmKey answers the unsaved edits question.
func (m Model) handleTabConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	action, _ := m.resolver.Resolve(
		keybindings.ModeCollectionPrompt, keybindings.PaneSidebar, msg,
	)
	switch action {
	case keybindings.ActionCancel:
		m.mode = m.tabs.confirm.from
		m.tabs.confirm = tabConfirm{}
	case keybindings.ActionConfirm:
		confirm := m.tabs.confirm
		m.mode = normalMode
		m.tabs.confirm = tabConfirm{}
		if confirm.quit {
			// The question named everything that quit checks.
			return m, tea.Quit
		}
		if idx, ok := m.tabs.index(confirm.tab); ok {
			return m.closeTab(idx)
		}
	}
	return m, nil
}

// --- Messages that belong to a tab ---

// tabTag is embedded in the messages that belong to a tab. Zero means the
// message was not tagged and belongs to the shown tab.
type tabTag struct{ tab uint64 }

func (t tabTag) tagged(id uint64) tabTag {
	if t.tab == 0 {
		t.tab = id
	}
	return t
}

func (t tabTag) tabID() uint64 { return t.tab }

// messageTab returns the tab msg belongs to, or 0.
func messageTab(msg tea.Msg) uint64 {
	if t, ok := msg.(interface{ tabID() uint64 }); ok {
		return t.tabID()
	}
	return 0
}

// tagTabCmd wraps cmd so that its result carries the tab it was started from.
func tagTabCmd(cmd tea.Cmd, tab uint64) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg { return tagTabMsg(cmd(), tab) }
}

func tagTabMsg(msg tea.Msg, tab uint64) tea.Msg {
	switch v := msg.(type) {
	case httpResponseMsg:
		v.tabTag = v.tagged(tab)
		return v
	case httpErrMsg:
		v.tabTag = v.tagged(tab)
		return v
	case streamBatchMsg:
		v.tabTag = v.tagged(tab)
		return v
	case wsOpenedMsg:
		v.tabTag = v.tagged(tab)
		return v
	case wsEventMsg:
		v.tabTag = v.tagged(tab)
		return v
	case wsSendFailedMsg:
		v.tabTag = v.tagged(tab)
		return v
	case executionHistoryLoadedMsg:
		v.tabTag = v.tagged(tab)
		return v
	case executionBodyLoadedMsg:
		v.tabTag = v.tagged(tab)
		return v
	case historyDiffLoadedMsg:
		v.tabTag = v.tagged(tab)
		return v
	case tea.BatchMsg:
		out := make(tea.BatchMsg, len(v))
		for i, c := range v {
			out[i] = tagTabCmd(c, tab)
		}
		return out
	}
	return msg
}

// updateTabs runs a message in the tab it belongs to, then records what changed
// about the tabs.
func (m Model) updateTabs(msg tea.Msg) (tea.Model, tea.Cmd) {
	if tab := messageTab(msg); tab != 0 {
		idx, ok := m.tabs.index(tab)
		if !ok {
			return m, discardTabMessage(msg)
		}
		if idx != m.tabs.active {
			return m.updateParkedTab(idx, msg)
		}
	}
	next, cmd := m.update(msg)
	nm, ok := next.(Model)
	if !ok || nm.tabs.background {
		return next, cmd
	}
	if nm.editor.field != m.editor.field && nm.activeTabID() == m.activeTabID() {
		nm.tabs.baseline = editFingerprint(nm.editor, nm.pairs)
	}
	return nm.openWaitingWS().saveTabs(), tagTabCmd(cmd, nm.activeTabID())
}

// updateParkedTab runs msg with a parked tab loaded, then shows the current tab
// again exactly as it was.
func (m Model) updateParkedTab(idx int, msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(historyDiffLoadedMsg); ok {
		return m, nil // it opens the viewer, which would cover the shown tab
	}
	shown, focus, mode := m.tabs.active, m.focus, m.mode
	m = m.parkTab()
	m.mode = normalMode // dialogs belong to the shown tab
	m = m.loadTab(idx)
	id, wasLoading := m.activeTabID(), m.loading
	m.tabs.background = true
	next, cmd := m.update(msg)
	if nm, ok := next.(Model); ok {
		m = nm
	}
	finished := wasLoading && !m.loading
	m = m.parkTab() // also gives m its own copy of the list
	if finished {
		m.tabs.items[idx].unseen = true
	}
	m.mode = mode
	m = m.loadTab(shown)
	m.tabs.background = false
	m.focus = focus
	return m, tagTabCmd(cmd, id)
}

// discardResult removes the response file of a result nobody will show.
func discardResult(msg tea.Msg) {
	if res, ok := msg.(httpResponseMsg); ok && res.result != nil {
		_ = res.result.Cleanup()
	}
}

// discardTabMessage drops a message whose tab was closed and frees what it
// holds. A stream is read to its end so that its sender does not block.
func discardTabMessage(msg tea.Msg) tea.Cmd {
	switch v := msg.(type) {
	case httpResponseMsg:
		discardResult(v)
	case streamBatchMsg:
		for _, item := range v.items {
			if item.done != nil {
				discardResult(item.done)
				return nil
			}
		}
		return tagTabCmd(waitStreamCmd(v.ch, v.seq, v.requestID), v.tab)
	case wsOpenedMsg:
		return closeWSCmd(v.session, nil)
	case externalEditorDoneMsg:
		_ = os.Remove(v.path)
		return tea.EnableMouseCellMotion
	}
	return nil
}

// --- Saving and restoring the open tabs ---

// openTabIDs lists the saved requests that are open, in tab order. It is empty
// for a single one, which last_request_id already records.
func (m Model) openTabIDs() []string {
	var ids []string
	for i, t := range m.tabs.items {
		req := t.request
		if i == m.tabs.active {
			req = m.activeRequest
		}
		if req != nil && req.ID != "" {
			ids = append(ids, req.ID)
		}
	}
	if len(ids) < 2 {
		return nil
	}
	return ids
}

// saveTabs writes the open tabs to config.toml when they changed.
func (m Model) saveTabs() Model {
	if m.configDir == "" || len(m.tabs.restoreIDs) > 0 || m.tabs.restoring {
		return m
	}
	ids, last := m.openTabIDs(), m.cfg.UI.LastRequestID
	if m.tabs.touched && m.activeRequest != nil && m.activeRequest.ID != "" {
		last = m.activeRequest.ID
	}
	if slices.Equal(ids, m.cfg.UI.OpenTabs) && last == m.cfg.UI.LastRequestID {
		return m
	}
	m.cfg.UI.OpenTabs, m.cfg.UI.LastRequestID = ids, last
	if err := config.SaveOpenTabs(m.configDir, ids, last); err != nil {
		return m.status("error", "Open tabs not saved: "+err.Error())
	}
	return m
}

// openTabsLoadedMsg carries the requests of the last session's tabs that still
// exist, in tab order.
type openTabsLoadedMsg struct {
	requests []*domain.Request
	err      error
}

func (m Model) tabsToRestore() bool {
	return len(m.tabs.restoreIDs) > 0 && m.reader != nil
}

// beginTabRestore loads the requests of the last session's tabs.
func (m Model) beginTabRestore() (Model, tea.Cmd) {
	ctx, reader, ids := m.ctx, m.reader, m.tabs.restoreIDs
	m.tabs.restoreIDs = nil
	m.tabs.restoring = true
	return m, func() tea.Msg {
		var msg openTabsLoadedMsg
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			req, err := reader.GetRequest(ctx, id)
			switch {
			case errors.Is(err, store.ErrNotFound):
				// Deleted since the last session.
			case err != nil:
				msg.err = errors.Join(msg.err, err)
			case req != nil:
				msg.requests = append(msg.requests, req)
			}
		}
		return msg
	}
}

// handleOpenTabsLoaded opens the tabs of the last session and then makes the
// usual startup selection. Only the shown tab loads its history now; the others
// do when they are first shown.
func (m Model) handleOpenTabsLoaded(msg openTabsLoadedMsg) (tea.Model, tea.Cmd) {
	m.tabs.restoring = false
	m.tabs.restored = len(msg.requests) > 0
	var history tea.Cmd
	if m.tabs.restored {
		m, history = m.restoreTabs(msg.requests)
	}
	if msg.err != nil {
		m = m.status("error", "Some tabs were not restored: "+msg.err.Error())
	}
	m, sidebar := m.openStartupCollection()
	return m, tea.Batch(history, sidebar)
}

func (m Model) restoreTabs(requests []*domain.Request) (Model, tea.Cmd) {
	current := requestTab{id: m.activeTabID()}
	wanted := m.cfg.UI.LastRequestID
	if m.activeRequest != nil {
		wanted = m.activeRequest.ID
	}
	shown := slices.IndexFunc(requests, func(r *domain.Request) bool { return r.ID == wanted })
	if shown < 0 && m.tabIsBlank() {
		shown = 0
	}
	items := make([]requestTab, 0, len(requests)+1)
	for i, req := range requests {
		if i == shown {
			items = append(items, current)
			continue
		}
		items = append(items, m.newRequestTab(m.tabs.nextID, req))
		m.tabs.nextID++
	}
	if shown < 0 {
		// Something was opened while the tabs were loading: keep it, last.
		items = append(items, current)
		m.tabs.items, m.tabs.active = items, len(items)-1
		return m, nil
	}
	m.tabs.items, m.tabs.active = items, shown
	if m.activeRequest != nil {
		return m, nil
	}
	return m.selectRequest(requests[shown])
}
