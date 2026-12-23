//go:build quarktest

package tui

import (
	"context"
	"os"
	osexec "os/exec"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/search"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// Test-support message constructors used by integration harnesses outside
// internal/tui. They expose model inputs without requiring same-directory tests.
func HttpResponseMsg(result *exec.ExecuteResult) httpResponseMsg {
	return httpResponseMsg{result: result}
}

func HttpErrMsg(err error) httpErrMsg { return httpErrMsg{err: err} }

// ThemeWatchTickMsg lets the E2E harness trigger a file check without waiting
// for the production timer, keeping hot-reload tests deterministic.
func ThemeWatchTickMsg() tea.Msg { return themeWatchTickMsg{} }

func CollectionsLoadedMsg(cols []*domain.Collection) collectionsLoadedMsg {
	return collectionsLoadedMsg{collections: cols}
}

func RequestsLoadedMsg(colID string, reqs []*domain.Request) requestsLoadedMsg {
	return requestsLoadedMsg{collectionID: colID, requests: reqs}
}

func ErrLoadMsg(err error) errLoadMsg { return errLoadMsg{err: err} }

func SearchResultsMsg(hits []*search.SearchHit) searchResultsMsg {
	return searchResultsMsg{hits: hits}
}

func SearchResultsMsgWithFailures(
	hits []*search.SearchHit,
	failures []search.CollectionFailure,
) searchResultsMsg {
	return searchResultsMsg{hits: hits, failures: failures}
}

func ExecutionHistoryLoadedMsg(requestID string, executions []*domain.Execution) tea.Msg {
	return executionHistoryLoadedMsg{requestID: requestID, executions: executions}
}

func ScheduledRunWakeMsg(seq int) tea.Msg { return scheduledRunWakeMsg{seq: seq} }

func ScheduledRunMissedMsg(seq int, name string) tea.Msg {
	return scheduledRunMissedMsg{seq: seq, name: name}
}

func ScheduledRunBackgroundResultMsg(sent []string, failedName string, err error) tea.Msg {
	msg := scheduledRunBackgroundResultMsg{}
	for _, name := range sent {
		msg.sent = append(msg.sent, scheduledRunSuccess{name: name})
	}
	if failedName != "" || err != nil {
		msg.failed = []scheduledRunFailure{{name: failedName, err: err}}
	}
	return msg
}

const (
	SidebarPane  = sidebarPane
	RequestPane  = requestPane
	ResponsePane = responsePane

	NormalMode           = normalMode
	ViewerMode           = viewerMode
	SearchMode           = searchMode
	HelpMode             = helpMode
	ImportMode           = importMode
	EnvMode              = envMode
	CollectionPromptMode = collectionPromptMode
	ScheduleMode         = scheduleMode
	OverdueRunsMode      = overdueRunsMode

	PromptNone                 = promptNone
	PromptAdd                  = promptAdd
	PromptRename               = promptRename
	PromptDeleteConfirm        = promptDeleteConfirm
	PromptDeleteTiny           = promptDeleteTiny
	PromptDeleteRequestConfirm = promptDeleteRequestConfirm
	PromptAddRequest           = promptAddRequest
	PromptMoveRequest          = promptMoveRequest
	PromptAddEnv               = promptAddEnv

	BodyTab    = bodyTab
	HeadersTab = headersTab
	RawTab     = rawTab

	VisualOverflowStatus = visualOverflowStatus

	// Dim mode exports for tests.
	DimModeAuto   = DimAuto
	DimModeWide   = DimWide
	DimModeNarrow = DimNarrow
	DimModeTiny   = DimTiny
	DimModeAbsurd = DimAbsurd
)

// ForceLogVisualOverflowForTest exercises maybeLogVisualOverflow with a tall
// frame string (used when the too-small gate prevents structural overflow).
func ForceLogVisualOverflowForTest(m Model, tallFrame string) {
	m.maybeLogVisualOverflow(tallFrame, nil)
}

const (
	NoneField     = noneField
	URLField      = urlField
	BodyField     = bodyField
	HeadersField  = headersField
	AuthField     = authField
	ExtractField  = extractField
	ParamsField   = paramsField
	PathField     = pathField
	AssertField   = assertField
	ScriptField   = scriptField
	BodyFormField = bodyFormField
	OptionsField  = optionsField
)

func (m Model) WithDebugLog(f *os.File) Model { m.debugLog = f; return m }

func (m Model) WithLoading(v bool) Model   { m.loading = v; return m }
func (m Model) WithCancel(fn func()) Model { m.cancel = fn; return m }
func (m Model) WithFocus(p paneID) Model   { m.focus = p; return m }
func (m Model) WithMode(mo modeID) Model   { m.mode = mo; return m }

func (m Model) WithURLValue(v string) Model {
	m.editor.url.SetValue(v)
	return m
}

func (m Model) WithBodyValue(v string) Model {
	m.editor.body.SetValue(v)
	return m
}

func (m Model) WithCollections(c []*domain.Collection) Model {
	m.sidebar.collections = c
	return m
}

func (m Model) WithRequests(r []*domain.Request) Model { m.sidebar.requests = r; return m }

func (m Model) WithCollectionRequests(c map[string][]*domain.Request) Model {
	m.sidebar.collectionRequests = c
	return m
}

func (m Model) WithColCursor(n int) Model             { m.sidebar.colCursor = n; return m }
func (m Model) WithMethod(s string) Model             { m.editor.method = s; return m }
func (m Model) WithResponseTab(t responseTabID) Model { m.response.tab = t; return m }
func (m Model) WithActiveField(f requestField) Model  { m.editor.field = f; return m }

func (m Model) WithActiveRequest(r *domain.Request) Model {
	m.activeRequest = r
	return m
}

func (m Model) WithURLSelection(start, end int) Model {
	m.editor.urlSelection.SelectRange(start, end)
	return m
}

func (m Model) WithValidationErr(s string) Model {
	if m.activeRequest != nil && m.activeRequest.ID != "" {
		m = m.setRequestValidationErr(m.activeRequest.ID, s)
	}
	return m
}

func (m Model) WithRequestValidationErr(requestID, s string) Model {
	return m.setRequestValidationErr(requestID, s)
}

// SelectRequest exposes selectRequest for tests outside same-directory access.
func (m Model) SelectRequest(r *domain.Request) (Model, tea.Cmd) {
	return m.selectRequest(r)
}

func (m Model) WithPromptMode(p promptType) Model   { m.prompt.mode = p; return m }
func (m Model) WithPromptTargetID(id string) Model  { m.prompt.targetID = id; return m }
func (m Model) WithPromptInputValue(v string) Model { m.prompt.input.SetValue(v); return m }
func (m Model) WithHelpCursor(n int) Model          { m.help.cursor = n; return m }
func (m Model) WithHelpScrollOffset(n int) Model    { m.help.scroll = n; return m }
func (m Model) WithSearchInputValue(v string) Model { m.search.input.SetValue(v); return m }

// WithSearchEdit focuses the search input, as opening search does, so keys
// reach the widget.
func (m Model) WithSearchEdit() Model { m.search.input.Focus(); return m }

// WithSearchSelection selects [start, end) in the search input.
func (m Model) WithSearchSelection(start, end int) Model {
	m.search.selection.SelectRange(start, end)
	m.search.input.SetCursor(end)
	return m
}

func (m Model) WithImportPreview(p *curl.ImportResult) Model {
	m.curlImport.preview = p
	return m
}

func (m Model) WithScheduleTimerSeq(seq int) Model {
	m.schedule.timerSeq = seq
	return m
}

func (m Model) WithSearchCancel(fn func()) Model {
	m.search.cancel = fn
	return m
}

func (m Model) WithResponse(r *exec.ExecuteResult) Model {
	m.response.result = r
	return m
}

func (m Model) WithExecutions(executions []*domain.Execution) Model {
	m.response.executions = executions
	return m
}

func (m Model) WithExecCursor(n int) Model { m.response.execCursor = n; return m }

func (m Model) HistoryPopupView(width, rows int) string {
	return m.viewExecutionHistoryPopup(width, rows)
}

func (m Model) Loading() bool         { return m.loading }
func (m Model) Err() error            { return m.err }
func (m Model) StatusErr() string     { return m.statusErr }
func (m Model) StatusSuccess() string { return m.statusSuccess }

func (m Model) ViewStatusBarForTest(
	override string,
) string {
	return m.viewStatusBar(override)
}
func (m Model) ViewRequestPaneForTest(w, h int) string { return m.viewRequestPane(w, h) }
func (m Model) ViewTabBarForTest(maxWidth int) string  { return m.viewTabBar(maxWidth) }
func (m Model) ValidationErr() string                  { return m.activeValidationErr() }
func (m Model) Response() *exec.ExecuteResult          { return m.response.result }
func (m Model) Executions() []*domain.Execution        { return m.response.executions }
func (m Model) HistoryMarks() []string                 { return m.response.marks }
func (m Model) ViewerContent() string                  { return m.viewer.content }
func (m Model) ExecCursor() int                        { return m.response.execCursor }
func (m Model) Width() int                             { return m.width }
func (m Model) Height() int                            { return m.height }
func (m Model) Focus() paneID                          { return m.focus }
func (m Model) Mode() modeID                           { return m.mode }
func (m Model) ViewerFindOpen() bool                   { return m.viewer.findOpen }
func (m Model) ViewerTextOffset() int                  { return m.viewer.text.offset }
func (m Model) ViewerMatchCount() int                  { return len(m.viewer.matches) }
func (m Model) ForceDim() DimMode                      { return m.forceDim }
func (m Model) EffectiveDim() DimMode                  { return m.effectiveDim() }
func (m Model) WithForceDim(d DimMode) Model           { m.forceDim = d; return m }
func (m Model) Collections() []*domain.Collection      { return m.sidebar.collections }
func (m Model) Requests() []*domain.Request            { return m.sidebar.requests }

func (m Model) CollectionRequests() map[string][]*domain.Request { return m.sidebar.collectionRequests }

func (m Model) IsExpanded(
	colID string,
) bool {
	return m.sidebar.expanded[colID]
}
func (m Model) ColCursor() int     { return m.sidebar.colCursor }
func (m Model) ReqCursor() int     { return m.sidebar.reqCursor }
func (m Model) SidebarOffset() int { return m.sidebar.offset }

// SidebarCollectionClickPos returns terminal coordinates for clicking a collection
// row's name area (not the disclosure icon).
func (m Model) SidebarCollectionClickPos(colIndex int) (x, y int, ok bool) {
	rowIndex, ok := m.sidebarRowIndexForCollection(colIndex)
	if !ok {
		return 0, 0, false
	}
	return m.sidebarTreeRowScreenPos(rowIndex)
}

// SidebarCollectionDisclosurePos returns terminal coordinates for clicking a
// collection row's expand/collapse icon.
func (m Model) SidebarCollectionDisclosurePos(colIndex int) (x, y int, ok bool) {
	rowIndex, ok := m.sidebarRowIndexForCollection(colIndex)
	if !ok {
		return 0, 0, false
	}
	_, y, ok = m.sidebarTreeRowScreenPos(rowIndex)
	if !ok {
		return 0, 0, false
	}
	layout := m.currentLayout()
	content := m.sidebarContentRect(layout)
	x = content.left + sidebarDisclosureStartX
	return x, y, true
}

// SidebarRequestClickPos returns terminal coordinates for clicking a request row.
func (m Model) SidebarRequestClickPos(colIndex, reqIndex int) (x, y int, ok bool) {
	rowIndex, ok := m.sidebarRowIndexForRequest(colIndex, reqIndex)
	if !ok {
		return 0, 0, false
	}
	return m.sidebarTreeRowScreenPos(rowIndex)
}

// SidebarMoreBelowPos returns terminal coordinates for the "more below" indicator.
func (m Model) SidebarMoreBelowPos() (x, y int, ok bool) {
	rows, start, end := m.sidebarListWindow()
	if end >= len(rows) {
		return 0, 0, false
	}
	layout := m.currentLayout()
	content := m.sidebarContentRect(layout)
	listLine := end - start
	if start > 0 {
		listLine++
	}
	y = content.top + 1 + listLine
	x = content.left + 3
	return x, y, true
}

// RequestMethodBadgeClickPos returns terminal coordinates for clicking the method badge.
func (m Model) RequestMethodBadgeClickPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	chrome := m.requestPaneChromeRects(layout)
	return chrome.methodBadge.left, chrome.methodBadge.top, true
}

// RequestURLLineClickPos returns terminal coordinates for clicking the URL line.
func (m Model) RequestURLLineClickPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	chrome := m.requestPaneChromeRects(layout)
	return chrome.urlLine.left + 2, chrome.urlLine.top, true
}

// RequestURLTextClickPosAtColumn returns coordinates for clicking the URL text at
// the given display column offset from the start of the URL text region.
func (m Model) RequestURLTextClickPosAtColumn(col int) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	chrome := m.requestPaneChromeRects(layout)
	x = chrome.urlLine.left + col
	if x > chrome.urlLine.right {
		x = chrome.urlLine.right
	}
	return x, chrome.urlLine.top, true
}

// URLCursorPosition returns the current URL textinput cursor byte offset.
func (m Model) URLCursorPosition() int {
	return m.editor.url.Position()
}

// HeaderListRowClickPos returns coordinates for clicking a header pair row in
// the header editor list view (before editing begins).
func (m Model) HeaderListRowClickPos(rowIndex int) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || m.pairs.editing {
		return 0, 0, false
	}
	if rowIndex < 0 || rowIndex >= len(m.pairs.items) {
		return 0, 0, false
	}
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()
	return content.left + 4, ll.editorContentY + rowIndex, true
}

// HeaderCursor returns the currently selected header pair index.
func (m Model) HeaderCursor() int { return m.pairs.cursor }

// HeaderKeyInputClickPos returns coordinates for clicking the header key input.
func (m Model) HeaderKeyInputClickPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || !m.pairs.editing {
		return 0, 0, false
	}
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()
	return content.left + 2, ll.headerKeyInputY, true
}

// HeaderValueInputClickPos returns coordinates for clicking the header value input.
func (m Model) HeaderValueInputClickPos() (x, y int, ok bool) {
	return m.HeaderValueInputClickPosAtColumn(2)
}

// HeaderValueInputClickPosAtColumn returns coordinates for clicking the header
// value input at the given display column.
func (m Model) HeaderValueInputClickPosAtColumn(col int) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || !m.pairs.editing {
		return 0, 0, false
	}
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()
	return content.left + col, ll.headerValInputY, true
}

// AuthRowClickPos returns coordinates for clicking an auth editor row.
func (m Model) AuthRowClickPos(rowIndex int) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || m.editor.field != authField {
		return 0, 0, false
	}
	rows := m.editor.auth.rows()
	if rowIndex < 0 || rowIndex >= len(rows) {
		return 0, 0, false
	}
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	content := layout.requestContentRect()
	x = authRowTextLeft(content.left, rows[rowIndex]) + 2
	y = ll.editorContentY + 3 + rowIndex
	return x, y, true
}

// BodyTextareaClickPos returns coordinates for clicking a body editor line/column.
func (m Model) BodyTextareaClickPos(displayLine, col int) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || m.editor.field != bodyField {
		return 0, 0, false
	}
	layout := m.currentLayout()
	ll := m.requestPaneLineLayout(layout)
	if displayLine < 0 || displayLine >= m.editor.body.Height() {
		return 0, 0, false
	}
	return m.bodyTextareaTextLeft(layout) + col, ll.editorContentY + displayLine, true
}

// BodyTextareaWheelPos returns a point inside the editable request body.
func (m Model) BodyTextareaWheelPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || m.editor.field != bodyField {
		return 0, 0, false
	}
	r := m.requestBodyTextRect(m.currentLayout())
	return r.left, r.top, r.right >= r.left && r.bottom >= r.top
}

// RequestBodyPreviewWheelPos returns a point inside the read-only body preview.
func (m Model) RequestBodyPreviewWheelPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	r := m.requestBodyPreviewRect(m.currentLayout())
	return r.left, r.top, r.right >= r.left && r.bottom >= r.top
}

func (m Model) RequestTextOffset() int { return m.editor.preview.offset }

// RequestSendButtonClickPos returns terminal coordinates for clicking the send button.
func (m Model) RequestSendButtonClickPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	chrome := m.requestPaneChromeRects(layout)
	center := chrome.sendButton.left + (chrome.sendButton.right-chrome.sendButton.left)/2
	return center, chrome.sendButton.top, true
}

// RequestPaneContentClickPos returns coordinates inside the request pane body area.
func (m Model) RequestPaneContentClickPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	content := layout.requestContentRect()
	// Below chrome lines (title, method/url, optional auth, blank).
	y = content.top + 5
	if y > content.bottom-2 {
		y = content.bottom - 2
	}
	x = content.left + 4
	return x, y, true
}

func (m Model) Method() string                           { return m.editor.method }
func (m Model) URLValue() string                         { return m.editor.url.Value() }
func (m Model) URLSelection() textedit.Selection         { return m.editor.urlSelection }
func (m Model) BodySelection() textedit.Selection        { return m.editor.bodySelection }
func (m Model) HeaderKeySelection() textedit.Selection   { return m.pairs.keySelection }
func (m Model) HeaderValueSelection() textedit.Selection { return m.pairs.valueSelection }
func (m Model) SearchSelection() textedit.Selection      { return m.search.selection }
func (m Model) ViewerFindSelection() textedit.Selection  { return m.viewer.findSelection }
func (m Model) ImportInputSelection() textedit.Selection { return m.curlImport.selection }
func (m Model) AuthTokenSelection() textedit.Selection   { return m.editor.auth.tokenSelection }
func (m Model) AuthUsernameSelection() textedit.Selection {
	return m.editor.auth.usernameSelection
}
func (m Model) AuthPasswordSelection() textedit.Selection {
	return m.editor.auth.passwordSelection
}
func (m Model) AuthAPIKeyNameSelection() textedit.Selection {
	return m.editor.auth.apiKeyNameSelection
}
func (m Model) AuthAPIKeyValueSelection() textedit.Selection {
	return m.editor.auth.apiKeyValueSelection
}
func (m Model) EnvEditKeySelection() textedit.Selection { return m.envEditor.keySel }
func (m Model) EnvEditValSelection() textedit.Selection { return m.envEditor.valSel }
func (m Model) ResponseTab() responseTabID              { return m.response.tab }
func (m Model) SearchResults() []*search.SearchHit      { return m.search.results }

// ResponseTabClickPos returns coordinates for clicking a response tab label.
// tab must be BodyTab, HeadersTab, or RawTab.
func (m Model) ResponseTabClickPos(tab responseTabID) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	tabs := m.responsePaneTabRects(layout)
	var r layoutRect
	switch tab {
	case bodyTab:
		r = tabs.body
	case headersTab:
		r = tabs.headers
	case rawTab:
		r = tabs.raw
	default:
		return 0, 0, false
	}
	if r.right < r.left {
		return 0, 0, false
	}
	return r.left, r.top, true
}

// ResponsePaneWheelPos returns a point inside the response pane for wheel events.
func (m Model) ResponsePaneWheelPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	layout := m.currentLayout()
	r := layout.responseContentRect()
	return r.left + 2, r.top + 2, true
}

// ResponseTextWheelPos returns a point inside the response text component.
func (m Model) ResponseTextWheelPos() (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 {
		return 0, 0, false
	}
	r := m.responseTextRect(m.currentLayout())
	if r.right < r.left || r.bottom < r.top {
		return 0, 0, false
	}
	return r.left, r.top, true
}

// ResponseTextOffset exposes the passive text component's viewport for tests.
func (m Model) ResponseTextOffset() int { return m.response.text.offset }

// ResponseHistoryRowClickPos returns coordinates for clicking a history popup row
// when historical execution view is active. rowIndex is an index into the current
// visible history window (0 = first visible row).
func (m Model) ResponseHistoryRowClickPos(rowIndex int) (x, y int, ok bool) {
	if m.width <= 0 || m.height <= 0 || !m.response.historyPopupVisible() {
		return 0, 0, false
	}
	layout := m.currentLayout()
	content := layout.responseContentRect()
	innerW := max(1, content.right-content.left+1)
	if innerW < 64 {
		return 0, 0, false
	}
	tabs := m.responsePaneTabRects(layout)
	bodyTop := tabs.tabBarY + 2
	bodyLines := content.bottom - bodyTop + 1
	if bodyLines < 6 {
		return 0, 0, false
	}
	popup := m.viewExecutionHistoryPopup(innerW, bodyLines)
	if popup == "" {
		return 0, 0, false
	}
	popupW := lipgloss.Width(popup)
	bodyWidth := innerW - popupW - 4
	if bodyWidth < 18 {
		return 0, 0, false
	}
	maxVisible := min(historyPopupVisibleRows, bodyLines-3)
	indices, _, _ := m.response.historyWindow(maxVisible)
	if rowIndex < 0 || rowIndex >= len(indices) {
		return 0, 0, false
	}
	popupLeft := content.left + bodyWidth + 2
	// +1 border, +1 title, +1 spacer, then row
	y = bodyTop + 1 + 2 + rowIndex
	x = popupLeft + 3
	return x, y, true
}
func (m Model) SearchInputValue() string       { return m.search.input.Value() }
func (m Model) ScheduleTimerSeq() int          { return m.schedule.timerSeq }
func (m Model) ScheduleInputValue() string     { return m.schedule.input.Value() }
func (m Model) ImportPreview() interface{}     { return m.curlImport.preview }
func (m Model) TmuxDetected() bool             { return m.tmuxDetected }
func (m Model) TmuxWarning() string            { return m.tmuxWarning }
func (m Model) ActiveField() requestField      { return m.editor.field }
func (m Model) ActiveRequest() *domain.Request { return m.activeRequest }
func (m Model) BodyValue() string              { return m.editor.body.Value() }
func (m Model) HeaderPairs() []headerPair      { return m.pairs.items }
func (m Model) HeaderEditing() bool            { return m.pairs.editing }
func (m Model) CookieEditing() bool            { return m.pairs.cookies }
func (m Model) AuthEditor() authEditor         { return m.editor.auth }
func (m Model) OptionsEditor() optionsEditor   { return m.editor.options }
func (m Model) OptionsError() string           { return m.editor.options.err }
func (m Model) OptionsCursor() int             { return m.editor.options.cursor }
func (m Model) OptionsEditing() bool           { return m.editor.options.editing }

// Row indexes for the options editor, for tests.
const (
	OptionRowTimeout      = int(optionRowTimeout)
	OptionRowMaxRedirects = int(optionRowMaxRedirects)
	OptionRowProxy        = int(optionRowProxy)
)

// WithOptionsFieldEdit opens the options editor on one row with its text input
// in edit mode, the way a user reaches it.
func (m Model) WithOptionsFieldEdit(row int, value string) Model {
	m.editor.field = optionsField
	m.editor.options = newOptionsEditor(&domain.Request{})
	m.editor.options.cursor = row
	_, in := m.editor.options.input(m.editor.options.currentRow())
	in.SetValue(value)
	m.editor.options.beginEdit()
	return m
}

// OptionsTimeoutValue, OptionsMaxRedirectsValue and OptionsProxyValue return the
// text inputs of the options editor.
func (m Model) OptionsTimeoutValue() string {
	return m.editor.options.timeoutInput.Value()
}

func (m Model) OptionsMaxRedirectsValue() string {
	return m.editor.options.maxRedirectsInput.Value()
}

func (m Model) OptionsProxyValue() string {
	return m.editor.options.proxyInput.Value()
}

// AuthCursor returns the index of the auth field that has focus.
func (m Model) AuthCursor() int                      { return m.editor.auth.cursor }
func (m Model) Searched() bool                       { return m.search.done }
func (m Model) PromptMode() promptType               { return m.prompt.mode }
func (m Model) HelpScrollOffset() int                { return m.help.scroll }
func (m Model) CommandResults() []commandPaletteItem { return m.search.commands }
func (m Model) SearchCancel() context.CancelFunc     { return m.search.cancel }
func (m Model) ModelCtx() context.Context            { return m.ctx }
func ScheduleWakeAfterCmd(ctx context.Context, delay time.Duration, seq int) tea.Cmd {
	return scheduleWakeAfterCmd(ctx, delay, seq)
}

func (m Model) ActiveEnv() map[string]string { return m.activeEnv }
func (m Model) EnvEditorActive() bool        { return m.envEditor.active }
func (m Model) EnvEditorTabIdx() int         { return m.envEditor.tabIdx }
func (m Model) EnvEditorVars() []envVar      { return m.envEditor.vars }
func (m Model) EnvEditorVarCursor() int      { return m.envEditor.varCursor }
func (m Model) EnvEditorEditing() bool       { return m.envEditor.editing }
func (m Model) EnvEditorSaveErr() string     { return m.envEditor.saveErr }
func EnvSavedMsg() tea.Msg                   { return envSavedMsg{} }
func EnvSaveErrMsg(err error) tea.Msg        { return envSaveErrMsg{err: err} }
func CollectionSavedMsg() tea.Msg            { return collectionSavedMsg{} }
func CollectionSavedErrMsg(err error) tea.Msg {
	return collectionSavedErrMsg{err: err}
}

func (m Model) EnvEditor() envEditor { return m.envEditor }

func (m Model) WithEnvReader(r EnvironmentHierarchyReader) Model { m.envReader = r; return m }
func (m Model) WithEnvWriter(w store.EnvironmentWriter) Model    { m.envWriter = w; return m }
func (m Model) WithColWriter(w store.CollectionWriter) Model     { m.colWriter = w; return m }

// Truncate / LimitLines / VisualRows expose view helpers for external tests.
func Truncate(s string, maxCols int) string { return truncate(s, maxCols) }
func LimitLines(s string, contentWidth, maxRows int) string {
	return limitLines(s, contentWidth, maxRows)
}
func VisualRows(s string, contentWidth int) int { return visualRows(s, contentWidth) }

// WithBodyEdit starts editing the active request's body, the same way the body
// field does when the user presses b: the textarea is loaded and focused.
func (m Model) WithBodyEdit() Model { return m.beginBodyEdit() }

// WithMethodEdit opens the method input the way pressing t does.
func (m Model) WithMethodEdit() Model {
	mm, _ := m.beginMethodEdit()
	return mm
}

// MethodInputValue returns the text typed into the method input.
func (m Model) MethodInputValue() string { return m.editor.methodInput.Value() }

// WithURLEdit starts editing the URL field the way pressing u does: the value
// is remembered for cancel and the input is focused.
func (m Model) WithURLEdit() Model {
	mm, _ := m.beginURLEdit()
	return mm
}

// StubClipboardForTest replaces the clipboard reader and returns a function that
// restores the original.
func StubClipboardForTest(read func() (string, error)) (restore func()) {
	prev := readClipboardText
	readClipboardText = read
	return func() { readClipboardText = prev }
}

// WithHeaderPairEdit opens the header key/value editor on a pair, as Enter on a
// header row does.
func (m Model) WithHeaderPairEdit(key, value string) Model {
	mm, _ := m.beginHeaderPairEdit(headerPair{Key: key, Value: value})
	mm.editor.field = headersField
	return mm
}

// WithAuthFieldEdit opens the auth editor for authType with the text row at
// rowIndex (0 is the type row) in edit mode, holding value.
func (m Model) WithAuthFieldEdit(authType string, rowIndex int, value string) Model {
	ed := newAuthEditor(&domain.Request{AuthType: authType})
	ed.cursor = rowIndex
	ed.beginEdit()
	switch ed.currentRow() {
	case authRowToken:
		ed.tokenInput.SetValue(value)
	case authRowUsername:
		ed.usernameInput.SetValue(value)
	case authRowPassword:
		ed.passwordInput.SetValue(value)
	case authRowAPIKeyName:
		ed.apiKeyNameInput.SetValue(value)
	case authRowAPIKeyValue:
		ed.apiKeyValueInput.SetValue(value)
	case authRowAuthURL:
		ed.authURLInput.SetValue(value)
	case authRowTokenURL:
		ed.tokenURLInput.SetValue(value)
	case authRowClientID:
		ed.clientIDInput.SetValue(value)
	case authRowClientSecret:
		ed.clientSecretInput.SetValue(value)
	case authRowScope:
		ed.scopeInput.SetValue(value)
	}
	m.editor.auth = ed
	m.editor.field = authField
	return m
}

// HeaderKeyValue returns the header key input's text.
func (m Model) HeaderKeyValue() string { return m.pairs.key.Value() }

// HeaderValueValue returns the header value input's text.
func (m Model) HeaderValueValue() string { return m.pairs.value.Value() }

// AuthTokenValue returns the bearer token input's text.
func (m Model) AuthTokenValue() string { return m.editor.auth.tokenInput.Value() }

// AuthPasswordValue returns the basic auth password input's text.
func (m Model) AuthPasswordValue() string { return m.editor.auth.passwordInput.Value() }

// AuthAPIKeyValueValue returns the API key value input's text.
func (m Model) AuthAPIKeyValueValue() string { return m.editor.auth.apiKeyValueInput.Value() }

// WithViewerFilterEdit opens the response viewer with the jq filter input
// focused and holding text, as the viewer does after the | key.
func (m Model) WithViewerFilterEdit(text string) Model {
	m.mode = viewerMode
	m.viewer.filter.open = true
	m.viewer.filter.input.SetValue(text)
	m.viewer.filter.input.Focus()
	return m
}

// ViewerFilterValue returns the viewer jq filter input's text.
func (m Model) ViewerFilterValue() string { return m.viewer.filter.input.Value() }

// AuthAuthURLValue returns the OAuth 2.0 authorization URL input's text.
func (m Model) AuthAuthURLValue() string { return m.editor.auth.authURLInput.Value() }

// AuthTokenURLValue returns the OAuth 2.0 token URL input's text.
func (m Model) AuthTokenURLValue() string { return m.editor.auth.tokenURLInput.Value() }

// AuthClientIDValue returns the OAuth 2.0 client ID input's text.
func (m Model) AuthClientIDValue() string { return m.editor.auth.clientIDInput.Value() }

// AuthClientSecretValue returns the OAuth 2.0 client secret input's text.
func (m Model) AuthClientSecretValue() string { return m.editor.auth.clientSecretInput.Value() }

// AuthScopeValue returns the OAuth 2.0 scope input's text.
func (m Model) AuthScopeValue() string { return m.editor.auth.scopeInput.Value() }

// WithImportInputEdit opens the import dialog in its input stage with text in
// the multi-line input, as the replace and import flows do before a preview.
func (m Model) WithImportInputEdit(text string) Model {
	m.mode = importMode
	m.curlImport.preview = nil
	m.curlImport.input.SetValue(text)
	m.curlImport.input.Focus()
	return m
}

// ImportInputValue returns the import textarea's text.
func (m Model) ImportInputValue() string { return m.curlImport.input.Value() }

// WithWSInputEdit opens the WebSocket modal with its input focused and text in
// the input. No session is attached, so nothing is sent.
func (m Model) WithWSInputEdit(text string) Model {
	m.mode = wsMode
	m.ws.input = textinput.New()
	m.ws.input.SetValue(text)
	m.ws.input.Focus()
	return m
}

// WSInputValue returns the WebSocket modal's input text.
func (m Model) WSInputValue() string { return m.ws.input.Value() }

// AuthUsernameValue returns the basic auth username input's text.
func (m Model) AuthUsernameValue() string { return m.editor.auth.usernameInput.Value() }

// AuthAPIKeyNameValue returns the API key name input's text.
func (m Model) AuthAPIKeyNameValue() string { return m.editor.auth.apiKeyNameInput.Value() }

// WithEnvValEdit puts the env editor in edit mode on the value field with text.
func (m Model) WithEnvValEdit(text string) Model {
	m = m.WithEnvKeyEdit("")
	m.envEditor.editKey.Blur()
	m.envEditor.editVal.SetValue(text)
	m.envEditor.editVal.Focus()
	return m
}

// EnvValValue returns the env editor's value input text.
func (m Model) EnvValValue() string { return m.envEditor.editVal.Value() }

// WithEnvKeyEdit puts the env editor in edit mode on the key field with text.
func (m Model) WithEnvKeyEdit(text string) Model {
	m.mode = envMode
	m.envEditor.editing = true
	m.envEditor.editKey = textinput.New()
	m.envEditor.editVal = textinput.New()
	m.envEditor.editKey.SetValue(text)
	m.envEditor.editKey.Focus()
	m.envEditor.keySel = textedit.Selection{}
	return m
}

// EnvKeyValue returns the env editor's key input text.
func (m Model) EnvKeyValue() string { return m.envEditor.editKey.Value() }

// EnvEditing reports whether the env editor is in edit mode.
func (m Model) EnvEditing() bool { return m.envEditor.editing }

// TextWidgetAccessors returns every text widget in Model by path, from the list
// the paste target is built from.
func TextWidgetAccessors() map[string]func(*Model) TextWidget {
	out := make(map[string]func(*Model) TextWidget, len(textWidgets))
	for _, w := range textWidgets {
		out[w.name] = w.get
	}
	return out
}

// BlurredModelForTest returns a model with every text widget blurred.
func BlurredModelForTest() Model {
	m := New(Deps{})
	// The auth and env editors build their inputs only when opened, so build
	// them here the same way the editors do.
	m.editor.auth = newAuthEditor(&domain.Request{AuthType: "bearer"})
	m.editor.options = newOptionsEditor(&domain.Request{})
	m.envEditor.editKey = textinput.New()
	m.envEditor.editVal = textinput.New()
	m.ws.input = textinput.New()
	for _, w := range textWidgets {
		acc := w.get
		acc(&m).Blur()
	}
	return m
}

// PasteTargetForTest returns the value that identifies the input receiving keys.
// Two models with equal values route keys to the same input.
func (m Model) PasteTargetForTest() any { return m.pasteTargetOf() }

// ExtractRules returns the extraction rules open in the request pane editor.
func (m Model) ExtractRules() []domain.Extraction { return m.editor.extract.rules }

// ExtractEditing reports whether one extraction rule row is being edited.
func (m Model) ExtractEditing() bool { return m.editor.extract.editing }

// ExtractError returns the validation error for the open rule row, if any.
func (m Model) ExtractError() string { return m.editor.extract.err }

// ExtractVarValue returns the variable input of the open rule row.
func (m Model) ExtractVarValue() string { return m.editor.extract.varInput.Value() }

// ExtractSourceValue returns the source input of the open rule row.
func (m Model) ExtractSourceValue() string { return m.editor.extract.srcInput.Value() }

// WithExtractRowEdit opens the extraction editor with one rule row in edit
// mode, its variable input focused and holding name.
func (m Model) WithExtractRowEdit(name, source string) Model {
	m.editor.extract = extractEditor{
		rules:   []domain.Extraction{{}},
		editing: true,
	}
	m.editor.extract.varInput, m.editor.extract.srcInput = newExtractInputs()
	m.editor.extract.varInput.SetValue(name)
	m.editor.extract.srcInput.SetValue(source)
	m.editor.extract.varInput.Focus()
	m.editor.field = extractField
	return m
}

// WithExtractSourceFocused moves focus to the source input of the open row.
func (m Model) WithExtractSourceFocused() Model {
	m.editor.extract.varInput.Blur()
	m.editor.extract.srcInput.Focus()
	return m
}

// WithSyncExecProcess makes external processes (the body editor) run
// synchronously inside the returned tea.Cmd instead of via tea.ExecProcess,
// so tests can drive the full flow without a running program.
func (m Model) WithSyncExecProcess() Model {
	m.execProcess = func(cmd *osexec.Cmd, callback tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return callback(cmd.Run()) }
	}
	return m
}

// AssertRules returns the assertions open in the request pane editor.
func (m Model) AssertRules() []domain.Assertion { return m.editor.assert.rules }

// AssertEditing reports whether one assertion row is being edited.
func (m Model) AssertEditing() bool { return m.editor.assert.editing }

// AssertError returns the validation error for the open assertion row.
func (m Model) AssertError() string { return m.editor.assert.err }

// AssertInputValue returns the text of the open assertion row.
func (m Model) AssertInputValue() string { return m.editor.assert.input.Value() }

// WithAssertRowEdit opens the assertion editor with one row in edit mode
// holding text.
func (m Model) WithAssertRowEdit(text string) Model {
	m.editor.assert = assertEditor{
		rules:   []domain.Assertion{{}},
		editing: true,
		input:   newAssertInput(),
	}
	m.editor.assert.input.SetValue(text)
	m.editor.assert.input.Focus()
	m.editor.field = assertField
	return m
}

// ScriptText returns the text of the script textarea.
func (m Model) ScriptText() string { return m.editor.scripts.area.Value() }

// ScriptPhase reports whether the post-response script is shown (1) or the
// pre-request script (0).
func (m Model) ScriptPhase() int { return m.editor.scripts.phase }

// WithScriptEdit opens the script editor on the pre-request script with text.
func (m Model) WithScriptEdit(text string) Model {
	m.editor.scripts = scriptEditor{area: newScriptArea(), pre: text}
	m.editor.scripts.area.SetValue(text)
	m.editor.scripts.area.Focus()
	m.editor.field = scriptField
	return m
}
