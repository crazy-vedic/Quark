package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/schedule"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/theme"
	"github.com/crazy-vedic/quark/internal/timing"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

func (m Model) debugCurl(format string, args ...any) {
	if m.debugLog == nil {
		return
	}
	importID := m.curlImport.id
	if importID == "" {
		importID = "-"
	}
	fmt.Fprintf(
		m.debugLog,
		"[%s] CURL_IMPORT id=%s %s\n",
		time.Now().Format("15:04:05.000"),
		importID,
		fmt.Sprintf(format, args...),
	)
}

func debugHeaderKeys(headers http.Header) string {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

// mouseReportRe matches SGR mouse reports (ESC [ < b ; x ; y M) whose escape
// byte was lost, so they arrive as plain text.
var mouseReportRe = regexp.MustCompile(`^(\[?<\d+;\d+;\d+[Mm])+$`)

// isMouseReportText reports whether km is a mouse report that Bubble Tea failed
// to parse, which happens when a fast drag splits a report across reads. Typed
// text arrives one rune per key, so a multi-rune match is never the user's.
func isMouseReportText(km tea.KeyMsg) bool {
	return km.Type == tea.KeyRunes && !km.Paste && len(km.Runes) > 5 &&
		mouseReportRe.MatchString(string(km.Runes))
}

// mouseLeakWindow is how long after a mouse event a stray piece of a mouse
// report is still treated as part of one.
const mouseLeakWindow = 200 * time.Millisecond

// mouseFragmentRunes are the characters an SGR mouse report is made of.
const mouseFragmentRunes = "[<0123456789;Mm"

// isLeakedMouseKey reports whether km is a piece of a mouse report that Bubble
// Tea failed to parse. A whole report is recognised by its shape. A partial one
// (a lone "[", "<32;4") is recognised by its characters, and only just after
// mouse motion, so ordinary typing is never affected.
func (m Model) isLeakedMouseKey(km tea.KeyMsg) bool {
	if isMouseReportText(km) {
		return true
	}
	if km.Paste || len(km.Runes) == 0 || m.lastMouseAt.IsZero() ||
		m.now().Sub(m.lastMouseAt) > mouseLeakWindow {
		return false
	}
	if km.Type != tea.KeyRunes {
		return false
	}
	text := string(km.Runes)
	// A bare digit or "M" is ordinary typing; require a character that only a
	// mouse report contains.
	return strings.Trim(text, mouseFragmentRunes) == "" && strings.ContainsAny(text, "[<;")
}

func (m Model) logMouse(mm tea.MouseMsg) {
	if m.debugLog == nil {
		return
	}
	fmt.Fprintf(m.debugLog, "[%s] mouse action=%v button=%v x=%d y=%d shift=%v alt=%v ctrl=%v\n",
		time.Now().Format("15:04:05.000"), mm.Action, mm.Button, mm.X, mm.Y,
		mm.Shift, mm.Alt, mm.Ctrl)
}

func (m Model) logDroppedKey(km tea.KeyMsg) {
	if m.debugLog == nil {
		return
	}
	fmt.Fprintf(m.debugLog, "[%s] dropped leaked mouse report key=%q runes=%q alt=%v\n",
		time.Now().Format("15:04:05.000"), km.String(), string(km.Runes), km.Alt)
}

// Update implements tea.Model — routes every message to the correct handler.
//
// Update routes a message. A paste request (Ctrl+V) takes a new ticket so that
// results are applied in request order; see paste_routing.go.
func (m Model) Update(msg tea.Msg) (next tea.Model, cmd tea.Cmd) {
	defer m.trackHints(msg)(&next, &cmd)
	if mm, ok := msg.(tea.MouseMsg); ok {
		if mm.Action == tea.MouseActionMotion {
			m.lastMouseAt = m.now()
		}
		m.logMouse(mm)
	}
	if next, cmd, handled := m.filterMouseFragments(msg); handled {
		return next, cmd
	}
	if km, ok := msg.(tea.KeyMsg); ok && !km.Paste && m.textKeys().Paste.Match(km.String()) {
		target := m.pasteTargetOf()
		next, cmd := m.updateTabs(msg)
		nm, ok := next.(Model)
		if cmd == nil || !ok {
			return next, cmd
		}
		nm.pasteTicket++
		return nm, tagPasteCmd(cmd, nm.pasteTicket, target)
	}
	return m.updateTabs(msg)
}

//nolint:gocyclo // One case per message type; the work is in the handlers.
func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case textedit.PasteResultMsg:
		return m.handlePasteResult(msg)
	case clipboardMsg:
		return m.status(
			"success",
			fmt.Sprintf("Copied %d characters", utf8.RuneCountInString(msg.text)),
		), nil
	case clipboardErrorMsg:
		return m.status("error", "Clipboard: "+msg.err.Error()), nil
	case keyUsageSavedMsg:
		return m.handleKeyUsageSaved(msg), nil
	case themeWatchTickMsg:
		return m.handleThemeWatchTick()

	case updateCheckMsg:
		if msg.available && msg.latest != "" {
			if msg.upgradeCommand != "" {
				m.updateStatus = "↑ " + msg.latest + " · " + msg.upgradeCommand
			} else {
				m.updateStatus = "↑ " + msg.latest
			}
		}
		return m, nil

	case externalEditorDoneMsg:
		// Bubble Tea turns mouse reporting off for a child process and does
		// not turn it on again.
		return m.handleExternalEditorDone(msg), tea.EnableMouseCellMotion

	case pagerReadyMsg:
		return m.runPager(msg)
	case pagerDoneMsg:
		return m.handlePagerDone(msg)

	case saveBodyDoneMsg:
		return m.handleSaveBodyDone(msg), nil

	case postmanImportResultMsg:
		m.postman.busy = false
		m.postman.output = formatPostmanImportResult(msg.result, msg.err)
		if msg.err != nil {
			return m, nil
		}
		if m.lister != nil {
			return m, loadCollectionsCmd(m.ctx, m.lister)
		}
		return m, nil

	case openAPIImportResultMsg:
		return m.handleOpenAPIImportResult(msg)

	case tea.WindowSizeMsg:
		m, cmd := m.endPaneDrag()
		return m.resize(msg.Width, msg.Height), cmd

	case softWindowSizeMsg:
		m, cmd := m.endPaneDrag()
		return m.resize(msg.Width, msg.Height), cmd

	case paneSizesSettledMsg:
		return m.handlePaneSizesSettled(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case collectionsLoadedMsg:
		return m.handleCollectionsLoaded(msg)

	case lastRequestLoadedMsg:
		return m.handleLastRequestLoaded(msg)

	case openTabsLoadedMsg:
		return m.handleOpenTabsLoaded(msg)

	case requestMovedMsg:
		return m.handleRequestMoved(msg)

	case requestsLoadedMsg:
		return m.handleRequestsLoaded(msg)

	case errLoadMsg:
		m.err = fmt.Errorf("load: %w", msg.err)
		return m, nil

	case configSavedMsg:
		m.configSaving = false
		return msg.done(m, msg.err)

	case searchResultsMsg:
		m.search.results = msg.hits
		m.search.cursor = 0
		m.search.scroll = 0
		m.search.done = true // BUG-008: mark that at least one search has completed
		if n := len(msg.failures); n > 0 {
			m.statusErr = fmt.Sprintf(
				"search skipped %d collection(s); results may be incomplete",
				n,
			)
		}
		return m, nil

	case viewerFullBodyMsg:
		return m.showFullViewerBody(msg)

	case viewerFilterResultMsg:
		return m.applyViewerFilterResult(msg), nil

	case viewerClipboardMsg:
		if msg.err != nil {
			m.statusErr = "Copy failed: " + msg.err.Error()
		} else {
			m.statusSuccess = "Copied body"
		}
		return m, nil
	case curlExportClipboardMsg:
		if msg.err != nil {
			m.statusErr = "Copy failed: " + msg.err.Error()
		} else {
			m.statusSuccess = "Copied curl command"
		}
		return m, nil

	case executionHistoryLoadedMsg:
		if m.activeRequest == nil || msg.requestID != m.activeRequest.ID {
			return m, nil
		}
		m.response = m.response.setExecutions(msg.executions)
		return m, nil

	case historyDiffLoadedMsg:
		if m.activeRequest == nil || msg.requestID != m.activeRequest.ID {
			return m, nil
		}
		diff := historyDiffText(msg.first, msg.second)
		return m.openViewer(diff, diff), nil

	case executionBodyLoadedMsg:
		if m.activeRequest == nil || msg.execution == nil || msg.requestID != m.activeRequest.ID {
			return m, nil
		}
		m.response.replaceExecution(msg.execution)
		return m, nil

	case tea.KeyMsg:
		// A key can open a modal, so it ends a border drag first.
		m, dragCmd := m.endPaneDrag()
		next, cmd := m.handleKey(msg)
		return next, tea.Batch(dragCmd, cmd)

	case httpResponseMsg:
		return m.handleHTTPResponse(msg)

	case streamBatchMsg:
		return m.handleStreamBatch(msg)

	case httpErrMsg:
		return m.handleHTTPErr(msg)

	case wsOpenedMsg:
		return m.handleWSOpened(msg)
	case wsEventMsg:
		return m.handleWSEvent(msg)
	case wsSendFailedMsg:
		return m.handleWSSendFailed(msg)
	case envSavedMsg:
		m = m.status("success", "Environment saved")
		if draft, ok := m.envEditor.drafts[msg.envID]; ok {
			draft.dirty = false
			for i := range draft.vars {
				draft.vars[i].Saved = true
			}
			m.envEditor.drafts[msg.envID] = draft
		}
		if len(m.envEditor.tabs) > 0 && m.envEditor.tabs[m.envEditor.tabIdx].ID == msg.envID {
			m.envEditor.dirty = false
			for i := range m.envEditor.vars {
				m.envEditor.vars[i].Saved = true
			}
			m = m.stashEnvDraft()
		}
		// Invalidate cached env name — saved env may be the active one.
		m.envNameCache.invalidate()
		return m, nil
	case envSaveErrMsg:
		m.envEditor.saveErr = fmt.Sprintf("Save failed: %v", msg.err)
		return m, nil
	case envCreatedMsg:
		m = m.status("success", "Environment created")
		if m.envReader != nil {
			return m.openEnvEditor()
		}
		return m, nil
	case envLoadedMsg:
		if msg.envID != "" {
			m.activeEnv[msg.collectionID] = msg.envID
		}
		// Invalidate cached env name on active-env change.
		m.envNameCache.invalidate()
		return m, nil
	case activeEnvSaveErrMsg:
		m.envNameCache.invalidate()
		m = m.status("error", fmt.Sprintf("Save active environment: %v", msg.err))
		return m, nil
	case promptCompletedMsg:
		m = m.closeCollectionPrompt()
		if msg.inner == nil {
			return m, nil
		}
		return m.Update(msg.inner)
	case collectionSavedMsg:
		if m.mode == collectionPromptMode {
			m = m.closeCollectionPrompt()
		}
		if m.lister != nil {
			return m, loadCollectionsCmd(m.ctx, m.lister)
		}
		return m, nil
	case collectionSavedErrMsg:
		m = m.status("error", fmt.Sprintf("Collection failed: %v", msg.err))
		return m, nil
	case scheduledRunSavedMsg:
		m = m.closeSchedulePrompt()
		m = m.status("success", "Scheduled for "+msg.runAt.Format(time.RFC3339))
		return m.armScheduleTimer()
	case scheduledRunSaveErrMsg:
		m = m.status("error", fmt.Sprintf("Schedule failed: %v", msg.err))
		return m, nil
	case scheduledRunMissedMsg:
		if msg.seq != m.schedule.timerSeq {
			return m, nil
		}
		m = m.status(
			"error",
			fmt.Sprintf("We missed executing your scheduled request %q", msg.name),
		)
		return m, scheduleWakeAfterCmd(m.ctx, 15*time.Second, msg.seq)
	case scheduledRunWakeMsg:
		if msg.seq != m.schedule.timerSeq {
			return m, nil
		}
		return m, executeDueScheduledRunsCmd(
			m.ctx,
			m.scheduler,
			m.lister,
			m.reader,
			m.executor,
			m.envReader,
			m.external,
			m.now,
			m.schedule.deferred,
		)
	case overdueScheduledRunsMsg:
		return m.openOverdueRuns(msg.runs), nil
	case overdueRunsCancelledMsg:
		return m.applyOverdueRunsCancelled(msg)
	case scheduledRunBackgroundResultMsg:
		m, historyCmd := m.applyScheduledRunBackgroundResult(msg)
		m, timerCmd := m.armScheduleTimer()
		return m, tea.Batch(historyCmd, timerCmd)

	}
	return m.updateFocusedInput(msg)
}

// updateFocusedInput passes a non-key message (cursor blink, etc.) to the input
// being edited.
func (m Model) updateFocusedInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.editor.field == urlField {
		var cmd tea.Cmd
		m.editor.url, cmd = m.editor.url.Update(msg)
		return m, cmd
	}
	if m.editor.field == methodField {
		var cmd tea.Cmd
		m.editor.methodInput, cmd = m.editor.methodInput.Update(msg)
		return m, cmd
	}
	if m.mode == importMode && m.curlImport.preview == nil {
		var cmd tea.Cmd
		m.curlImport.input, cmd = m.curlImport.input.Update(msg)
		return m, cmd
	}
	if m.editor.field == bodyField {
		var cmd tea.Cmd
		m.editor.body, cmd = m.editor.body.Update(msg)
		m.newTextEditor().Sync(&m.editor.bodySelection, textedit.Area(&m.editor.body))
		return m, cmd
	}
	if m.editor.field == authField {
		if !m.editor.auth.editing {
			return m, nil
		}
		var cmd tea.Cmd
		if _, in := m.editor.auth.activeInput(m.editor.auth.currentRow()); in != nil {
			*in, cmd = in.Update(msg)
		}
		return m, cmd
	}
	if m.editor.field == assertField && m.editor.assert.editing {
		var cmd tea.Cmd
		m.editor.assert.input, cmd = m.editor.assert.input.Update(msg)
		return m, cmd
	}
	if m.editor.field == extractField && m.editor.extract.editing {
		var cmd tea.Cmd
		if m.editor.extract.varInput.Focused() {
			m.editor.extract.varInput, cmd = m.editor.extract.varInput.Update(msg)
		} else {
			m.editor.extract.srcInput, cmd = m.editor.extract.srcInput.Update(msg)
		}
		return m, cmd
	}
	if m.pairEditorActive() && m.pairs.editing {
		var cmd tea.Cmd
		if m.pairs.key.Focused() {
			m.pairs.key, cmd = m.pairs.key.Update(msg)
		} else {
			m.pairs.value, cmd = m.pairs.value.Update(msg)
		}
		return m, cmd
	}

	return m, nil
}

// resize applies a new terminal size.
func (m Model) resize(width, height int) Model {
	m.width = width
	m.height = height
	m = m.applyDimSticky()
	if m.mode == jumpMode {
		// The labels were placed for the old size.
		m = m.closeJumpMode()
	}
	if m.editor.field == bodyField {
		m = m.resizeBodyTextarea()
	}
	if m.mode == importMode && m.curlImport.preview == nil {
		m.curlImport.input.SetWidth(max(20, min(m.width-12, 100)))
		m.curlImport.input.SetHeight(max(6, min(m.height/3, 14)))
	}
	if m.mode == postmanImportMode {
		m.postman.path.Width = max(20, min(m.width-12, 100))
	}
	if m.mode == openAPIImportMode {
		m = m.resizeOpenAPIImport()
	}
	if m.viewer.foldCursor {
		m.viewer.showFoldCursor(m.viewerTextSize())
	}
	return m
}

// handleThemeWatchTick reloads a custom theme when its file has changed.
func (m Model) handleThemeWatchTick() (tea.Model, tea.Cmd) {
	if m.configDir == "" || m.ctx.Err() != nil {
		return m, nil
	}
	if theme.IsBuiltin(m.theme.Name) {
		if m.search.themeBefore != nil && !theme.IsBuiltin(m.search.themeBefore.Name) {
			return m, themeWatchTick()
		}
		return m, nil
	}
	hash, err := theme.FileHash(m.configDir, m.theme.Name)
	if err != nil {
		if m.themeWatchError != err.Error() {
			m.themeWatchError = err.Error()
			m = m.status("error", "Theme reload: "+err.Error())
		}
		return m, themeWatchTick()
	}
	if hash != m.themeFileHash || m.themeWatchError != "" {
		m.themeFileHash = hash
		selected, err := theme.Resolve(m.configDir, m.theme.Name, m.terminalDark)
		if err != nil {
			if m.themeWatchError != err.Error() {
				m.themeWatchError = err.Error()
				m = m.status("error", "Theme reload: "+err.Error())
			}
		} else {
			m = m.useTheme(selected)
			m = m.status("success", "Theme reloaded: "+selected.Name)
		}
	}
	return m, themeWatchTick()
}

// handleKey routes a key press to the handler of the current mode.
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// A terminal paste in normal mode has no field to receive it. Its text
	// must not be read as shortcuts such as q, so it is dropped here.
	if msg.Paste && m.editor.field == noneField && m.mode == normalMode {
		if isCurlCommand(string(msg.Runes)) {
			return m.openCurlReplaceFromPaste(string(msg.Runes)), nil
		}
		return m.status("warn", "Paste ignored: no field is focused"), nil
	}
	m.logKey(msg)
	// Global shortcuts that work in all modes.
	if msg.Type == tea.KeyEsc && m.mode == normalMode {
		m = m.handleEsc()
		return m, nil
	}

	// Mode-specific routing.
	switch m.mode {
	case searchMode:
		return m.handleSearchKey(msg)
	case viewerMode:
		return m.handleViewerKey(msg)
	case helpMode:
		return m.handleHelpKey(msg)
	case envMode:
		return m.handleEnvKey(msg)
	case importMode:
		return m.handleImportKey(msg)
	case collectionPromptMode:
		return m.handleCollectionPromptKey(msg)
	case scheduleMode:
		return m.handleScheduleKey(msg)
	case clientCertMode:
		return m.handleClientCertKey(msg)
	case postmanImportMode:
		return m.handlePostmanImportKey(msg)
	case openAPIImportMode:
		return m.handleOpenAPIImportKey(msg)
	case collectionSettingsMode:
		return m.handleCollectionSettingsKey(msg)
	case wsMode:
		return m.handleWSKey(msg)
	case overdueRunsMode:
		return m.handleOverdueRunsKey(msg)
	case jumpMode:
		return m.handleJumpKey(msg)
	case tabConfirmMode:
		return m.handleTabConfirmKey(msg)
	case saveBodyMode:
		return m.handleSaveBodyKey(msg)
	default:
		return m.handleNormalKey(msg)
	}
}

// logKey writes a key press to the debug log, if there is one.
func (m Model) logKey(msg tea.KeyMsg) {
	if m.debugLog == nil {
		return
	}
	if m.mode == importMode || m.mode == postmanImportMode || m.mode == openAPIImportMode {
		// The import textarea can contain credentials, request bodies, and
		// literal certificate passwords. Log only structural key metadata.
		fmt.Fprintf(
			m.debugLog,
			"[%s] key=[REDACTED] type=%d type_name=%q rune_count=%d alt=%v paste=%v focus=%d mode=%d colCursor=%d reqCursor=%d requests=%d expanded=%v\n",
			time.Now().Format("15:04:05.000"),
			msg.Type,
			msg.Type.String(),
			len(msg.Runes),
			msg.Alt,
			msg.Paste,
			m.focus,
			m.mode,
			m.sidebar.colCursor,
			m.sidebar.reqCursor,
			len(m.sidebar.requests),
			m.sidebar.expanded,
		)
	} else {
		fmt.Fprintf(
			m.debugLog,
			"[%s] key=%q type=%d type_name=%q runes=%q rune_codes=%s alt=%v paste=%v focus=%d mode=%d colCursor=%d reqCursor=%d requests=%d expanded=%v\n",
			time.Now().Format("15:04:05.000"),
			msg.String(),
			msg.Type,
			msg.Type.String(),
			string(msg.Runes),
			debugRuneCodes(msg.Runes),
			msg.Alt,
			msg.Paste,
			m.focus,
			m.mode,
			m.sidebar.colCursor,
			m.sidebar.reqCursor,
			len(m.sidebar.requests),
			m.sidebar.expanded,
		)
	}
}

// --- Global handlers ---

func (m Model) handleEsc() Model {
	switch m.mode {
	case searchMode:
		return m.closeSearch()
	case helpMode:
		return m.closeHelp()
	case envMode:
		return m.closeEnvEditor()
	case importMode:
		return m.closeImport()
	case collectionPromptMode:
		return m.closeCollectionPrompt()
	case clientCertMode:
		return m.closeClientCertModal()
	case postmanImportMode:
		return m.closePostmanImportModal()
	case collectionSettingsMode:
		return m.closeCollectionSettings()
	}
	// In normal mode: cancel in-flight request.
	if m.loading && m.cancel != nil {
		m.cancel()
		m.cancel = nil
		m.loading = false
	}
	// Esc closes one open rule row and keeps the rule list.
	if m.editor.field == extractField && m.editor.extract.editing {
		return m.cancelExtractRuleEdit()
	}
	if m.editor.field == assertField && m.editor.assert.editing {
		return m.cancelAssertRowEdit()
	}
	if m.editor.field == scriptField {
		return m.cancelScriptEdit()
	}
	// Blur active inline field and revert changes.
	return m.cancelActiveFieldEdit()
}

// --- Normal mode ---

func (m Model) handleNormalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	timingSpan := m.timing.Track("tui.handle_normal_key")
	defer timingSpan.Done()
	started := time.Now()
	defer func() {
		logDebugTiming(m.debugLog, "handle_normal_key", started,
			fmt.Sprintf("key=%q focus=%d", msg.String(), m.focus))
	}()
	// BUG-010: dismiss tmux warning on first interaction.
	m.showTmuxWarning = false

	if action, ok := m.tabActionWhileEditing(msg); ok {
		return m.dispatchNormalAction(action)
	}

	// When any inline field is active, all keys go directly to the request handler.
	// This prevents 'q', '/', '?' etc. from firing global shortcuts mid-edit.
	if m.editor.field != noneField {
		return m.handleRequestKey("", msg)
	}

	// Ctrl+C never quits the app. Use q to quit.
	if m.textKeys().Copy.Match(msg.String()) {
		return m.ctrlCNoSelection(), nil
	}
	if m.focus == responsePane {
		if keys := m.textKeys(); keys.HistoryNext.Match(msg.String()) {
			return m.handleResponseAction("history_next", timingSpan)
		} else if keys.HistoryPrev.Match(msg.String()) {
			return m.handleResponseAction("history_prev", timingSpan)
		}
	}
	if m.focus == requestPane && m.editor.field == noneField && isVerticalScrollKey(msg) {
		m.editor.preview.SetDebugLog(m.debugLog, "request")
		m.editor.preview.SetTiming(m.timing)
		m.setRequestTextContent(timingSpan)
		r := m.requestBodyPreviewRect(m.currentLayout())
		if r.right >= r.left && r.bottom >= r.top {
			delta := -1
			if msg.Type == tea.KeyDown || msg.Type == tea.KeyPgDown {
				delta = 1
			}
			if msg.Type == tea.KeyPgUp || msg.Type == tea.KeyPgDown {
				delta *= max(1, r.bottom-r.top)
			}
			m.editor.preview.Scroll(
				delta,
				max(1, r.right-r.left+1),
				max(1, r.bottom-r.top+1),
				timingSpan,
			)
		}
		return m, nil
	}
	if m.focus == responsePane &&
		(msg.Type == tea.KeyUp || msg.Type == tea.KeyDown || msg.Type == tea.KeyPgUp || msg.Type == tea.KeyPgDown) {
		m.response.text.SetDebugLog(m.debugLog, "response")
		m.response.text.SetTiming(m.timing)
		m.setResponseTextContent(timingSpan)
		textRect := m.responseTextRect(m.currentLayout())
		width := max(1, textRect.right-textRect.left+1)
		height := max(1, textRect.bottom-textRect.top+1)
		delta := -1
		if msg.Type == tea.KeyDown || msg.Type == tea.KeyPgDown {
			delta = 1
		}
		if msg.Type == tea.KeyPgUp || msg.Type == tea.KeyPgDown {
			delta *= max(1, height-1)
		}
		m.response.text.Scroll(delta, width, height, timingSpan)
		return m, nil
	}

	pane := keybindings.Pane(m.focus)
	if action, ok := m.resolver.Resolve(keybindings.ModeNormal, pane, msg); ok {
		return m.dispatchNormalAction(action)
	}
	// Key didn't map to any action — intentional no-op.
	return m, nil
}

func isVerticalScrollKey(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyUp || msg.Type == tea.KeyDown || msg.Type == tea.KeyPgUp ||
		msg.Type == tea.KeyPgDown
}

// dispatchNormalAction routes a resolver action in normal mode.
// It mirrors the exact logic from the hardcoded switch above.
func (m Model) dispatchNormalAction(action string) (tea.Model, tea.Cmd) {
	switch action {
	case "quit":
		return m.quit()
	case "help":
		return m.openHelp(), nil
	case keybindings.ActionSearch:
		return m.openSearch()
	case keybindings.ActionFocusSidebar:
		m.focus = sidebarPane
		m.editor.field = noneField
		return m, nil
	case keybindings.ActionFocusRequest:
		m.focus = requestPane
		return m, nil
	case keybindings.ActionFocusResponse:
		m.focus = responsePane
		m.editor.field = noneField
		return m, nil
	case "pane_next":
		m.focus = (m.focus + 1) % 3
		m.editor.field = noneField
		return m, nil
	case "pane_prev":
		m.focus = (m.focus + 2) % 3
		m.editor.field = noneField
		return m, nil
	case keybindings.ActionJumpMode:
		return m.openJumpMode(), nil
	case keybindings.ActionRequestTabOpen,
		keybindings.ActionRequestTabNext,
		keybindings.ActionRequestTabPrev,
		keybindings.ActionRequestTabClose:
		return m.handleTabAction(action)
	case keybindings.ActionEnvOpen:
		return m.openEnvEditor()
	case keybindings.ActionClientCerts:
		return m.openClientCertModal(), nil
	case keybindings.ActionImportCurl:
		// If no collections exist, create a default one before opening curl import.
		if len(m.sidebar.collections) == 0 {
			if m.colWriter != nil {
				c := &domain.Collection{Name: "Imported"}
				m = m.openCurlImport()
				return m, saveCollectionCmd(m.ctx, m.colWriter, c)
			}
		}
		return m.openCurlImport(), textarea.Blink
	case keybindings.ActionImportPostman:
		return m.openPostmanImportModal(), textinput.Blink
	case keybindings.ActionImportOpenAPI:
		return m.openOpenAPIImportModal(), textinput.Blink
	case keybindings.ActionEnvNext:
		return m.cycleEnv(1)
	case keybindings.ActionEnvPrev:
		return m.cycleEnv(-1)
	}
	if next, cmd, ok := m.handlePaneSizeAction(action); ok {
		return next, cmd
	}

	// Pane-specific actions.
	switch m.focus {
	case sidebarPane:
		return m.handleSidebarAction(action)
	case requestPane:
		return m.handleRequestAction(action)
	case responsePane:
		return m.handleResponseAction(action)
	}
	return m, nil
}

// handleRequestAction is the action-based version of handleRequestKey.
func (m Model) handleRequestAction(action string) (tea.Model, tea.Cmd) {
	// Every request action except a history replay uses the saved request,
	// so show that again first.
	if action != "retry_request" {
		m = m.leavePastRun()
	}
	switch action {
	case keybindings.ActionDeleteRequest:
		return m.promptDeleteRequest()
	case keybindings.ActionDuplicateRequest:
		req := m.selectedStoredRequest()
		if req == nil || req.ID == "" {
			return m.status("error", "Select a saved request first"), nil
		}
		return m.duplicateRequest(req)
	case keybindings.ActionToggleRequest:
		return m.toggleRequestEnabled()
	case keybindings.ActionMoveRequest:
		req := m.selectedStoredRequest()
		if req == nil || req.ID == "" {
			return m.status("error", "Select a saved request first"), nil
		}
		return m.enterCollectionPrompt(promptMoveRequest, req.ID)
	case keybindings.ActionEditURL:
		return m.beginURLEdit()
	case keybindings.ActionMethodNext:
		return m.cycleMethod(nextMethod)
	case keybindings.ActionMethodPrev:
		return m.cycleMethod(prevMethod)
	case keybindings.ActionEditMethod:
		return m.beginMethodEdit()
	case keybindings.ActionSendRequest:
		if m.loading || m.executor == nil {
			return m, nil
		}

		req := m.activePaneRequest()
		return m.startRequest(req)
	case keybindings.ActionScheduleRun:
		return m.openSchedulePrompt()
	case keybindings.ActionExportCurl:
		if m.activeRequest == nil {
			return m.status("error", "Select a request first"), nil
		}
		prepared, err := exec.ApplyPathParams(m.activeRequest)
		if err != nil {
			return m.status("error", "Export curl: "+err.Error()), nil
		}
		command, err := curl.ExportRequest(prepared)
		if err != nil {
			return m.status("error", "Export curl: "+err.Error()), nil
		}
		return m, copyCurlCommandCmd(command)
	case keybindings.ActionEditBody:
		return m.beginBodyEdit(), nil
	case keybindings.ActionEnvOpen:
		return m.openEnvEditor()
	case keybindings.ActionEnvNext:
		return m.cycleEnv(1)
	case keybindings.ActionEnvPrev:
		return m.cycleEnv(-1)
	case keybindings.ActionEditAuth:
		return m.beginAuthEdit(), nil
	case keybindings.ActionEditHeaders:
		return m.beginHeadersEdit(), nil
	case keybindings.ActionBodyTypeNext:
		return m.cycleBodyType()
	case keybindings.ActionEditExtract:
		return m.beginExtractEdit(), nil
	case keybindings.ActionEditParams:
		return m.beginParamsEdit(), nil
	case keybindings.ActionEditCookies:
		return m.beginCookiesEdit(), nil
	case keybindings.ActionClearCookies:
		return m.clearSessionCookies(), nil
	case keybindings.ActionEditPath:
		return m.beginPathEdit(), nil
	case keybindings.ActionEditAssert:
		return m.beginAssertEdit(), nil
	case keybindings.ActionEditScripts:
		return m.beginScriptEdit(), nil
	case keybindings.ActionEditOptions:
		return m.beginOptionsEdit(), nil
	}
	return m, nil
}

// promptDeleteRequest asks to confirm deleting the selected request.
func (m Model) promptDeleteRequest() (tea.Model, tea.Cmd) {
	var req *domain.Request
	if m.focus == sidebarPane && m.sidebar.reqCursor >= 0 {
		req, _ = m.sidebar.cursorRequest()
	} else {
		req = m.activePaneRequest()
	}
	if req == nil || req.ID == "" {
		return m.status("error", "Select a request first"), nil
	}
	m, cmd := m.enterCollectionPrompt(promptDeleteTiny, req.ID)
	m.prompt.targetCollectionID = req.CollectionID
	return m, cmd
}

// handleResponseAction routes resolver actions for the response pane.
func (m Model) handleResponseAction(action string, parent ...*timing.Span) (tea.Model, tea.Cmd) {
	timingSpan := m.timing.Track("tui.handle_response_action", timingParent(parent))
	defer timingSpan.Done()
	started := time.Now()
	defer func() {
		logDebugTiming(m.debugLog, "handle_response_action", started,
			fmt.Sprintf("action=%s cursor=%d", action, m.response.execCursor))
	}()
	switch action {
	case "history_next":
		if m.response.execCursor < len(m.response.executions)-1 {
			m.response.execCursor++
			return m, m.loadSelectedExecutionBodyCmd()
		}
	case "history_prev":
		if m.response.execCursor > 0 {
			m.response.execCursor--
			return m, m.loadSelectedExecutionBodyCmd()
		}
	case "history_mark":
		return m.toggleHistoryMark(), nil
	case "history_diff":
		return m.compareMarkedHistory()
	case keybindings.ActionResponseSave:
		return m.openSaveBody()
	case keybindings.ActionResponsePager:
		return m.openPager()
	case keybindings.ActionResponseFold:
		return m.openFoldViewer(false)
	case keybindings.ActionResponseFoldAll:
		return m.openFoldViewer(true)
	case "retry_request":
		if m.loading || m.executor == nil {
			return m, nil
		}
		req, externalVars, err := m.retryableRawRequest()
		if err != nil {
			return m.status("error", err.Error()), nil
		}
		return m.startRawRequest(req, externalVars)
	case actionTabBody:
		m.response.tab = bodyTab
	case actionTabHeaders:
		m.response.tab = headersTab
	case actionTabRaw:
		m.response.tab = rawTab
	case actionTabNext:
		m.response.tab = m.response.tab.next()
	case actionTabPrev:
		m.response.tab = m.response.tab.prev()
	}
	return m, nil
}

type executionRequestSnapshot struct {
	Method     string                 `json:"method"`
	URL        string                 `json:"url"`
	Headers    string                 `json:"headers"`
	AuthType   string                 `json:"auth_type,omitempty"`
	AuthConfig string                 `json:"auth_config,omitempty"`
	Body       string                 `json:"body"`
	BodyType   string                 `json:"body_type,omitempty"`
	Options    *domain.RequestOptions `json:"options,omitempty"`
	// ExternalVars names the {{variables}} whose values are not stored.
	ExternalVars []string `json:"external_vars,omitempty"`
}

// retryableRawRequest returns the request to send again, and the names of the
// external variables that history left in it.
func (m Model) retryableRawRequest() (*domain.Request, []string, error) {
	if ex := m.selectedExecution(); ex != nil {
		req, externalVars, err := snapshotRequest(ex)
		if err != nil {
			return nil, nil, fmt.Errorf("retry unavailable: invalid execution snapshot")
		}

		if m.activeRequest != nil {
			req.CollectionID = m.activeRequest.CollectionID
			req.Name = m.activeRequest.Name
		}
		return req, externalVars, nil
	}

	req := m.activePaneRequest()
	if req == nil || strings.TrimSpace(req.URL) == "" {
		return nil, nil, fmt.Errorf("retry unavailable: no request to replay")
	}
	return req, nil, nil
}

// --- Request pane ---

func (m Model) handleRequestKey(_ string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Inline field routing — when active, all keys go to the field.
	switch m.editor.field {
	case urlField:
		// A pasted curl command (single- or multi-line) is handed to the
		// parser instead of being inserted into the single-line field. The
		// check runs on the pasted text, not the field, so an existing URL
		// before the cursor does not hide it.
		if text, ok := pastedText(msg); ok && isCurlCommand(text) {
			return m.openCurlReplaceFromPaste(text), nil
		}
		ed := m.newTextEditor()
		b := textedit.Input(&m.editor.url)
		if cmd, handled := ed.HandleKey(&m.editor.urlSelection, b, msg); handled {
			return m, cmd
		}
		if m.textKeys().Copy.Match(msg.String()) {
			// No selection: nothing to copy. Ctrl+C never quits the app.
			return m.ctrlCNoSelection(), nil
		}
		if msg.Type == tea.KeyTab {
			if suggestion := m.urlSuggestion(m.editor.url.Value()); suggestion != "" {
				m.editor.url.SetValue(suggestion)
				m.editor.url.SetCursor(len([]rune(suggestion)))
				m.editor.urlSelection.Collapse(len([]rune(suggestion)))
				return m, nil
			}
		}
		var cmd tea.Cmd
		m.editor.url, cmd = m.editor.url.Update(msg)
		ed.Sync(&m.editor.urlSelection, b)
		if msg.Type == tea.KeyEnter {
			if isCurlCommand(m.editor.url.Value()) {
				return m.openCurlReplace(m.editor.url.Value()), nil
			}
			return m.finishURLEdit()
		}
		return m, cmd
	case methodField:
		if msg.Type == tea.KeyEnter {
			return m.finishMethodEdit()
		}
		ed := m.newTextEditor()
		b := textedit.Input(&m.editor.methodInput)
		if cmd, handled := ed.HandleKey(&m.editor.methodSelection, b, msg); handled {
			return m, cmd
		}
		if m.textKeys().Copy.Match(msg.String()) {
			return m.ctrlCNoSelection(), nil
		}
		var cmd tea.Cmd
		m.editor.methodInput, cmd = m.editor.methodInput.Update(msg)
		ed.Sync(&m.editor.methodSelection, b)
		return m, cmd
	case bodyField:
		return m.handleBodyFieldKey(msg)
	case authField:
		return m.handleAuthFieldKey(msg)
	case optionsField:
		return m.handleOptionsFieldKey(msg)
	case headersField:
		return m.handleHeadersFieldKey(msg)
	case extractField:
		return m.handleExtractFieldKey(msg)
	case paramsField:
		return m.handleParamsFieldKey(msg)
	case pathField:
		return m.handlePathFieldKey(msg)
	case assertField:
		return m.handleAssertFieldKey(msg)
	case scriptField:
		return m.handleScriptFieldKey(msg)
	case bodyFormField:
		return m.handleBodyFormKey(msg)
	}

	// Alt+Enter (macOS cmd+enter) sends request.
	if msg.Type == tea.KeyEnter && msg.Alt {
		if m.loading || m.executor == nil {
			return m, nil
		}
		req := m.activePaneRequest()
		return m.startRequest(req)
	}

	// Dead code removed: inline field routing (urlField/bodyField/headersField)
	// above handles all active-field keys. Remaining actions (u/m/M/s/b/h) are
	// dispatched via the resolver through handleRequestAction when focus is on
	// the request pane and no field is active.
	return m, nil
}

// triggerCurlImport parses a complete command already collected by the
// dedicated multiline importer.
func (m Model) triggerCurlImport(raw string) (Model, tea.Cmd) {
	m.debugCurl("parse start input_bytes=%d", len(raw))
	if m.importer == nil {
		m.debugCurl("parse skipped: importer is nil")
		m.curlImport.errMsg = "curl importer is unavailable"
		return m, nil
	}
	result, err := m.importer.Parse(strings.NewReader(strings.TrimSpace(raw)))
	if err != nil {
		m.debugCurl("parse failed")
		m.curlImport.errMsg = err.Error()
		return m, nil
	}
	m.debugCurl(
		"parse success method=%s url=%q header_count=%d header_keys=%q body_len=%d warning_count=%d",
		result.Method,
		result.URL,
		len(result.Headers),
		debugHeaderKeys(result.Headers),
		len(result.Body),
		len(result.Warnings),
	)
	if result.Certificate != nil {
		m.debugCurl(
			"certificate type=%s file=%q key_file=%q ca_file=%q",
			result.Certificate.Type,
			result.Certificate.File,
			result.Certificate.KeyFile,
			result.Certificate.CAFile,
		)
	}
	return m.openImport(result)
}

// --- Search modal ---

func (m Model) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ed := m.newTextEditor()
	b := textedit.Input(&m.search.input)
	// Up/Down belong to the result list, so the editor must not collapse a
	// selection on them. Only a text change re-runs the search.
	action, resolved := m.resolver.Resolve(keybindings.ModeSearch, keybindings.PaneSidebar, msg)
	vertical := resolved &&
		(action == keybindings.ActionNavigateUp || action == keybindings.ActionNavigateDown)
	if !vertical {
		before := m.search.input.Value()
		if cmd, handled := ed.HandleKey(&m.search.selection, b, msg); handled {
			if m.search.input.Value() == before {
				return m, cmd
			}
			return m.searchQueryChanged(cmd)
		}
	}
	if m.textKeys().Copy.Match(msg.String()) {
		// No selection: nothing to copy. Ctrl+C never quits the app.
		return m.ctrlCNoSelection(), nil
	}

	if req, ok := m.searchHitForNewTab(msg); ok {
		return m.closeSearch().openRequestTab(req)
	}

	// Resolver lookup for overlay mode.
	if resolved {
		switch action {
		case "select":
			if m.isCommandPalette() {
				return m.executeSelectedCommand()
			}
			if len(m.search.results) > 0 && m.search.cursor < len(m.search.results) {
				hit := m.search.results[m.search.cursor]
				// Close first: selecting can switch to a tab that opens a modal.
				m = m.closeSearch()
				m.focus = requestPane
				return m.selectRequest(hit.Request)
			}
			return m.closeSearch(), nil
		case keybindings.ActionNavigateDown:
			if m.isCommandPalette() {
				if len(m.search.commands) > 0 && m.search.cursor < len(m.search.commands)-1 {
					m.search.cursor++
				}
				return m.ensureCommandCursorVisible().previewCommandTheme(), nil
			}
			if len(m.search.results) > 0 && m.search.cursor < len(m.search.results)-1 {
				m.search.cursor++
				m = m.ensureSearchCursorVisible()
			}
			return m, nil
		case keybindings.ActionNavigateUp:
			if m.isCommandPalette() {
				if m.search.cursor > 0 {
					m.search.cursor--
				}
				return m.ensureCommandCursorVisible().previewCommandTheme(), nil
			}
			m.search.cursor--
			if m.search.cursor < 0 {
				m.search.cursor = 0
			}
			m = m.ensureSearchCursorVisible()
			return m, nil
		case keybindings.ActionCancel:
			return m.closeSearch(), nil
		}
	}

	// Route character input to the search textinput.
	beforeValue := m.search.input.Value()
	beforeCursor := m.search.input.Position()
	var inputCmd tea.Cmd
	m.search.input, inputCmd = m.search.input.Update(msg)
	ed.Sync(&m.search.selection, b)
	if m.debugLog != nil {
		fmt.Fprintf(
			m.debugLog,
			"[%s] search_input key=%q before=%q before_cursor=%d after=%q after_cursor=%d\n",
			time.Now().Format("15:04:05.000"),
			msg.String(),
			beforeValue,
			beforeCursor,
			m.search.input.Value(),
			m.search.input.Position(),
		)
	}
	if m.search.input.Value() == beforeValue {
		// Cursor-only key: the query is unchanged, so keep the current results.
		return m, inputCmd
	}
	return m.searchQueryChanged(inputCmd)
}

// searchQueryChanged re-runs the search (or refreshes the command palette)
// after the search input's text changed.
func (m Model) searchQueryChanged(inputCmd tea.Cmd) (tea.Model, tea.Cmd) {
	query := m.search.input.Value()
	if m.isCommandPaletteQuery(query) {
		m.search.commands = m.filterCommandPalette(
			strings.TrimSpace(strings.TrimPrefix(query, ">")),
		)
		m.search.results = nil
		m.search.cursor = 0
		m.search.scroll = 0
		m.search.done = true
		return m.previewCommandTheme(), inputCmd
	}
	// dispatchSearch cancels any stale search goroutine before starting a new one.
	var searchM Model
	var searchC tea.Cmd
	searchM, searchC = m.dispatchSearch(query)
	m = searchM
	return m, tea.Batch(inputCmd, searchC)
}

func debugRuneCodes(runes []rune) string {
	if len(runes) == 0 {
		return "[]"
	}
	parts := make([]string, 0, len(runes))
	for _, r := range runes {
		parts = append(parts, strconv.Itoa(int(r)))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (m Model) openHelp() Model {
	m.mode = helpMode
	m.help.searching = false
	m.search = m.search.resetInput()
	return m
}

func (m Model) closeHelp() Model {
	m.mode = normalMode
	m.help = helpState{}
	m.search = m.search.resetInput()
	return m
}

func (m Model) openSearch() (Model, tea.Cmd) {
	m.mode = searchMode
	m.search = m.search.resetInput().clearResults()
	m.search.input.Focus()
	m.search.cancel = nil
	searchM, searchCmd := m.dispatchSearch("")
	return searchM, tea.Batch(textinput.Blink, searchCmd)
}

func (m Model) closeSearch() Model {
	if m.search.themeBefore != nil {
		m = m.useTheme(*m.search.themeBefore)
		m.search.themeBefore = nil
	}
	if m.search.cancel != nil {
		m.search.cancel()
		m.search.cancel = nil
	}
	m.mode = normalMode
	m.search = m.search.resetInput()
	m.search = m.search.clearResults()
	return m
}

func (m Model) openSchedulePrompt() (Model, tea.Cmd) {
	if m.activePaneRequest() == nil || strings.TrimSpace(m.activePaneRequest().ID) == "" {
		return m.status("error", "Select a saved request first"), nil
	}
	if err := m.activePaneRequest().CheckEnabled(); err != nil {
		return m.status("error", err.Error()), nil
	}
	m.mode = scheduleMode
	m.schedule.input.SetValue("")
	m.schedule.input.Focus()
	return m, textinput.Blink
}

func (m Model) closeSchedulePrompt() Model {
	m.mode = normalMode
	m.schedule.input.Blur()
	m.schedule.input.SetValue("")
	return m
}

func (m Model) handleScheduleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if action, ok := m.resolver.Resolve(
		keybindings.ModeCollectionPrompt,
		keybindings.PaneSidebar,
		msg,
	); ok {
		switch action {
		case keybindings.ActionConfirm:
			req := m.activePaneRequest()
			if req == nil || req.ID == "" {
				return m.closeSchedulePrompt().status("error", "Select a saved request first"), nil
			}
			runAt, err := schedule.ParseWhen(m.schedule.input.Value(), m.now())
			if err != nil {
				return m.status("error", err.Error()), nil
			}
			return m.closeSchedulePrompt(), saveScheduledRunCmd(m.ctx, m.scheduler, req.ID, runAt)
		case keybindings.ActionCancel:
			return m.closeSchedulePrompt(), nil
		}
	}
	var cmd tea.Cmd
	m.schedule.input, cmd = m.schedule.input.Update(msg)
	return m, cmd
}

func (m Model) applyScheduledRunBackgroundResult(
	msg scheduledRunBackgroundResultMsg,
) (Model, tea.Cmd) {
	m = m.statusScheduledRunResult(msg)
	var historyCmd tea.Cmd
	var tabCmds []tea.Cmd
	for _, sent := range msg.sent {
		if sent.result == nil {
			continue
		}
		shown := m.activeRequest != nil && sent.requestID == m.activeRequest.ID
		if idx, ok := m.tabShowingID(sent.requestID); ok && idx != m.tabs.active {
			var cmd tea.Cmd
			m, cmd = m.showResultInTab(idx, sent.result)
			tabCmds = append(tabCmds, cmd)
			continue
		}
		if !shown || historyCmd != nil {
			// Nothing displays this result, so drop its temp file now.
			_ = sent.result.Cleanup()
			continue
		}
		m.response = m.response.setResult(sent.result)
		m.response.execCursor = 0
		historyCmd = loadExecutionHistoryCmd(m.ctx, m.executionReader, sent.requestID)
	}
	return m, tea.Batch(append(tabCmds, historyCmd)...)
}

func (m Model) statusScheduledRunResult(msg scheduledRunBackgroundResultMsg) Model {
	switch {
	case len(msg.failed) > 0:
		first := msg.failed[0]
		if first.err == nil {
			return m.status("error", fmt.Sprintf("Scheduled request %q failed", first.name))
		}
		return m.status(
			"error",
			fmt.Sprintf("Scheduled request %q failed: %v", first.name, first.err),
		)
	case len(msg.sent) == 1:
		label := msg.sent[0].label
		if strings.TrimSpace(label) == "" {
			label = msg.sent[0].name
		}
		return m.status("success", fmt.Sprintf("Sent %q in the background", label))
	case len(msg.sent) > 1:
		return m.status(
			"success",
			fmt.Sprintf("Sent %d scheduled requests in the background", len(msg.sent)),
		)
	default:
		return m
	}
}

type commandPaletteItem struct {
	Title     string
	Action    string
	ThemeName string
}

type themeWatchTickMsg struct{}

func themeWatchTick() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return themeWatchTickMsg{} })
}

var commandPaletteItems = []commandPaletteItem{
	{Title: "Quit Quark", Action: "quit"},
	{Title: "Focus sidebar", Action: keybindings.ActionFocusSidebar},
	{Title: "Focus request", Action: keybindings.ActionFocusRequest},
	{Title: "Focus response", Action: keybindings.ActionFocusResponse},
	{Title: "Open request in new tab", Action: keybindings.ActionRequestTabOpen},
	{Title: "Next request tab", Action: keybindings.ActionRequestTabNext},
	{Title: "Previous request tab", Action: keybindings.ActionRequestTabPrev},
	{Title: "Close request tab", Action: keybindings.ActionRequestTabClose},
	{Title: "Make focused pane wider", Action: keybindings.ActionPaneWider},
	{Title: "Make focused pane narrower", Action: keybindings.ActionPaneNarrower},
	{Title: "Make focused pane taller", Action: keybindings.ActionPaneTaller},
	{Title: "Make focused pane shorter", Action: keybindings.ActionPaneShorter},
	{Title: "Reset pane sizes", Action: keybindings.ActionPaneReset},
	{Title: "Search saved requests", Action: keybindings.ActionSearch},
	{Title: "Send request", Action: keybindings.ActionSendRequest},
	{Title: "Edit request URL", Action: keybindings.ActionEditURL},
	{Title: "Edit request body", Action: keybindings.ActionEditBody},
	{Title: "Cycle body type", Action: keybindings.ActionBodyTypeNext},
	{Title: "Edit request headers", Action: keybindings.ActionEditHeaders},
	{Title: "Edit query parameters", Action: keybindings.ActionEditParams},
	{Title: "Edit path parameters", Action: keybindings.ActionEditPath},
	{Title: "Edit request authorization", Action: keybindings.ActionEditAuth},
	{Title: "Edit request extraction rules", Action: keybindings.ActionEditExtract},
	{Title: "Edit request cookies", Action: keybindings.ActionEditCookies},
	{Title: "Clear session cookies", Action: keybindings.ActionClearCookies},
	{Title: "Edit request assertions", Action: keybindings.ActionEditAssert},
	{Title: "Edit request scripts", Action: keybindings.ActionEditScripts},
	{Title: "Edit request options", Action: keybindings.ActionEditOptions},
	{Title: "Next HTTP method", Action: keybindings.ActionMethodNext},
	{Title: "Previous HTTP method", Action: keybindings.ActionMethodPrev},
	{Title: "Type an HTTP method", Action: keybindings.ActionEditMethod},
	{Title: "Delete selected request", Action: keybindings.ActionDeleteRequest},
	{Title: "Duplicate selected request", Action: keybindings.ActionDuplicateRequest},
	{Title: "Move request to collection", Action: keybindings.ActionMoveRequest},
	{Title: "New request outside any collection", Action: actionScratchAdd},
	{Title: "Schedule request", Action: keybindings.ActionScheduleRun},
	{Title: "Enable or disable request", Action: keybindings.ActionToggleRequest},
	{Title: "Copy request as curl", Action: keybindings.ActionExportCurl},
	{Title: "Save response body to a file", Action: keybindings.ActionResponseSave},
	{Title: "Open response body in pager", Action: keybindings.ActionResponsePager},
	{Title: "Fold response JSON in the viewer", Action: keybindings.ActionResponseFold},
	{Title: "Open environment editor", Action: keybindings.ActionEnvOpen},
	{Title: "Next environment", Action: keybindings.ActionEnvNext},
	{Title: "Previous environment", Action: keybindings.ActionEnvPrev},
	{Title: "Create collection", Action: "add"},
	{Title: "Create request in collection", Action: "add_request"},
	{Title: "Rename selected collection", Action: actionRename},
	{Title: "Delete selected collection", Action: deleteToken},
	{Title: "Import curl command", Action: keybindings.ActionImportCurl},
	{Title: "Import Postman collection", Action: keybindings.ActionImportPostman},
	{Title: "Import OpenAPI document", Action: keybindings.ActionImportOpenAPI},
	{Title: "Client certificates", Action: keybindings.ActionClientCerts},
	{Title: "Open help", Action: "help"},
}

func (m Model) isCommandPalette() bool {
	return m.isCommandPaletteQuery(m.search.input.Value())
}

func (m Model) isCommandPaletteQuery(query string) bool {
	return strings.HasPrefix(strings.TrimSpace(query), ">")
}

func (m Model) filterCommandPalette(query string) []commandPaletteItem {
	items := append([]commandPaletteItem(nil), commandPaletteItems...)
	if names, err := theme.List(m.configDir); err == nil {
		for _, name := range names {
			items = append(
				items,
				commandPaletteItem{Title: "Theme: " + name, Action: "theme", ThemeName: name},
			)
		}
	}
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return items
	}
	var out []commandPaletteItem
	for _, item := range items {
		title := strings.ToLower(item.Title)
		action := strings.ReplaceAll(item.Action, "_", " ")
		if strings.Contains(title, query) || strings.Contains(action, query) {
			out = append(out, item)
		}
	}
	return out
}

func (m Model) executeSelectedCommand() (tea.Model, tea.Cmd) {
	if len(m.search.commands) == 0 || m.search.cursor >= len(m.search.commands) {
		return m.closeSearch(), nil
	}
	item := m.search.commands[m.search.cursor]
	if item.ThemeName != "" {
		wasWatching := !theme.IsBuiltin(m.theme.Name)
		if m.search.themeBefore != nil {
			wasWatching = !theme.IsBuiltin(m.search.themeBefore.Name)
		}
		selected, err := theme.Resolve(m.configDir, item.ThemeName, m.terminalDark)
		if err != nil {
			return m.status("error", err.Error()), nil
		}
		if busy, ok := m.configBusy(); ok {
			return busy, nil
		}
		name, dir := item.ThemeName, m.configDir
		m.configSaving = true
		return m, saveConfigCmd(
			func() error { return config.SaveTheme(dir, name) },
			func(m Model, err error) (Model, tea.Cmd) {
				if err != nil {
					return m.status("error", fmt.Sprintf("save theme: %v", err)), nil
				}
				m.cfg.UI.Theme = name
				m.search.themeBefore = nil
				m = m.useTheme(selected)
				m = m.closeSearch().status("success", "Theme: "+name)
				if !wasWatching && !theme.IsBuiltin(name) {
					return m, themeWatchTick()
				}
				return m, nil
			},
		)
	}
	action := item.Action
	m = m.closeSearch()
	switch action {
	case "quit":
		return m.quit()
	case "help":
		return m.openHelp(), nil
	case keybindings.ActionSendRequest:
		m.focus = requestPane
		return m.handleRequestAction(action)
	case keybindings.ActionScheduleRun, keybindings.ActionToggleRequest:
		m.focus = requestPane
		return m.handleRequestAction(action)
	case keybindings.ActionExportCurl:
		m.focus = requestPane
		return m.handleRequestAction(action)
	case keybindings.ActionImportCurl,
		keybindings.ActionImportPostman,
		keybindings.ActionImportOpenAPI,
		keybindings.ActionClientCerts:
		return m.dispatchNormalAction(action)
	case keybindings.ActionFocusSidebar,
		keybindings.ActionFocusRequest,
		keybindings.ActionFocusResponse,
		keybindings.ActionRequestTabOpen,
		keybindings.ActionRequestTabNext,
		keybindings.ActionRequestTabPrev,
		keybindings.ActionRequestTabClose,
		keybindings.ActionPaneWider,
		keybindings.ActionPaneNarrower,
		keybindings.ActionPaneTaller,
		keybindings.ActionPaneShorter,
		keybindings.ActionPaneReset,
		keybindings.ActionSearch:
		return m.dispatchNormalAction(action)
	case keybindings.ActionEditURL,
		keybindings.ActionEditBody,
		keybindings.ActionEditHeaders,
		keybindings.ActionBodyTypeNext,
		keybindings.ActionEditParams,
		keybindings.ActionEditPath,
		keybindings.ActionMethodNext,
		keybindings.ActionMethodPrev,
		keybindings.ActionEditMethod,
		keybindings.ActionEditAuth,
		keybindings.ActionEditExtract,
		keybindings.ActionEditCookies,
		keybindings.ActionClearCookies,
		keybindings.ActionEditAssert,
		keybindings.ActionEditScripts,
		keybindings.ActionEditOptions:
		m.focus = requestPane
		return m.dispatchNormalAction(action)
	case keybindings.ActionEnvOpen, keybindings.ActionEnvNext, keybindings.ActionEnvPrev:
		return m.dispatchNormalAction(action)
	case "add", "add_request", actionRename, deleteToken:
		m.focus = sidebarPane
		return m.dispatchNormalAction(action)
	case keybindings.ActionDeleteRequest,
		keybindings.ActionDuplicateRequest,
		keybindings.ActionMoveRequest:
		m.focus = requestPane
		return m.dispatchNormalAction(action)
	case keybindings.ActionResponseSave,
		keybindings.ActionResponsePager,
		keybindings.ActionResponseFold:
		m.focus = responsePane
		return m.dispatchNormalAction(action)
	case actionScratchAdd:
		m.focus = sidebarPane
		m.sidebar = m.sidebar.openCollection(len(m.sidebar.collections))
		return m.enterCollectionPrompt(promptAddRequest, "")
	}
	return m, nil
}

func (m Model) previewCommandTheme() Model {
	name := ""
	if m.search.cursor < len(m.search.commands) {
		name = m.search.commands[m.search.cursor].ThemeName
	}
	if name == "" {
		if m.search.themeBefore != nil {
			m = m.useTheme(*m.search.themeBefore)
			m.search.themeBefore = nil
		}
		return m
	}
	selected, err := theme.Resolve(m.configDir, name, m.terminalDark)
	if err != nil {
		return m.status("error", err.Error())
	}
	if selected == m.theme {
		return m
	}
	if m.search.themeBefore != nil && selected == *m.search.themeBefore {
		m.search.themeBefore = nil
		return m.useTheme(selected)
	}
	if m.search.themeBefore == nil {
		previous := m.theme
		m.search.themeBefore = &previous
	}
	return m.useTheme(selected)
}

func (m Model) openImport(preview *curl.ImportResult) (Model, tea.Cmd) {
	m.debugCurl(
		"open import modal method=%s url=%q header_count=%d body_len=%d",
		preview.Method,
		preview.URL,
		len(preview.Headers),
		len(preview.Body),
	)
	m.curlImport.preview = preview
	m.curlImport.replace = false
	m.curlImport.errMsg = ""
	m.curlImport.colID = m.activeCollectionID()
	m.mode = importMode
	m.curlImport.input.Blur()
	m.curlImport.name.SetValue("")
	m.curlImport.name.Focus()
	return m, textinput.Blink
}

func (m Model) openCurlImport() Model {
	m.mode = importMode
	m.curlImport.preview = nil
	m.curlImport.replace = false
	m.curlImport.errMsg = ""
	m.curlImport.id = uuid.NewString()
	m.curlImport.colID = m.activeCollectionID()
	m.curlImport.name.SetValue("")
	m.curlImport.name.Blur()
	m.curlImport.input.SetValue("")
	m.curlImport.input.SetWidth(max(20, min(m.width-12, 100)))
	m.curlImport.input.SetHeight(max(6, min(m.height/3, 14)))
	m.curlImport.input.Focus()
	m.editor.field = noneField
	m.editor.url.Blur()
	m.debugCurl("open input modal")
	return m
}

func (m Model) closeImport() Model {
	m.mode = normalMode
	m.curlImport.preview = nil
	m.curlImport.replace = false
	m.curlImport.errMsg = ""
	m.curlImport.id = ""
	m.curlImport.input.SetValue("")
	m.curlImport.input.Blur()
	m.curlImport.name.Blur()
	m.editor.field = noneField
	m.editor.url.Blur()
	return m
}

const (
	helpModalMarginLines      = 4
	helpMinimumBoxHeight      = 8
	helpHeaderLines           = 2
	helpInstructionLines      = 2
	helpFooterLines           = 2
	helpBorderAndPaddingLines = 4
	helpRecordingHintLines    = 2
	helpErrorHintLines        = 2
	helpMinimumVisibleRows    = 3
)

func (m Model) helpMaxLines() int {
	boxHeight := max(m.height-helpModalMarginLines, helpMinimumBoxHeight)
	// Reserve vertical budget for the title, instructions, footer, and modal chrome.
	overhead := helpHeaderLines + helpInstructionLines + helpFooterLines + helpBorderAndPaddingLines
	if m.help.edit == helpRecording {
		overhead += helpRecordingHintLines
	}
	if m.help.edit == helpError {
		overhead += helpErrorHintLines
	}
	maxLines := max(boxHeight-overhead, helpMinimumVisibleRows)
	return maxLines
}

func (m Model) adjustHelpScroll(entries []keybindings.Entry, direction int) Model {
	rows, selectedRow := buildHelpRows(entries, m.help.cursor)
	if len(rows) == 0 {
		m.help = m.help.toTop()
		return m
	}

	if m.help.cursor < 0 {
		m.help.cursor = 0
	}
	if m.help.cursor >= len(entries) {
		m.help.cursor = len(entries) - 1
	}
	if m.help.scroll < 0 {
		m.help.scroll = 0
	}
	maxLines := m.helpMaxLines()
	pad := max(1, maxLines/4)
	if pad*2 >= maxLines {
		pad = 1
	}
	m.help.scroll = adjustListViewport(listViewport{
		Scroll:      m.help.scroll,
		SelectedRow: selectedRow,
		TotalRows:   len(rows),
		VisibleRows: maxLines,
		Direction:   direction,
		LeadingPad:  pad,
		TrailingPad: pad,
	})
	return m
}

func filterKeybindingEntries(entries []keybindings.Entry, query string) []keybindings.Entry {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return entries
	}
	filtered := make([]keybindings.Entry, 0, len(entries))
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.Action), query) ||
			strings.Contains(strings.ToLower(helpActionLabel(entry.Action)), query) ||
			strings.Contains(strings.ToLower(entry.Key), query) ||
			strings.Contains(strings.ToLower(entry.Group), query) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

// --- Help overlay ---

// handleHelpSearchKey handles keys while the keybinding reference search is open.
func (m Model) handleHelpSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ed := m.newTextEditor()
	b := textedit.Input(&m.search.input)
	if cmd, handled := ed.HandleKey(&m.search.selection, b, msg); handled {
		m.help = m.help.toTop()
		return m, cmd
	}
	if action, ok := m.resolver.Resolve(keybindings.ModeHelp, keybindings.PaneSidebar, msg); ok {
		switch action {
		case keybindings.ActionSearch:
			// Don't consume "/" — let it be typed into the search input.
		case keybindings.ActionClose:
			m.help.searching = false
			m.search.input.Blur()
			m.search.input.SetValue("")
			m.search.selection.Collapse(0)
			m.help = m.help.toTop()
			return m, nil
		case keybindings.ActionNavigateUp, keybindings.ActionNavigateDown:
			// Let printable navigation keys (often j/k) become part of the
			// query. Arrow keys remain available for moving through matches.
			if msg.Type != tea.KeyRunes {
				entries := filterKeybindingEntries(
					keybindings.ListEntries(m.cfg.Keybindings),
					m.search.input.Value(),
				)
				if action == keybindings.ActionNavigateUp && m.help.cursor > 0 {
					m.help.cursor--
				}
				if action == keybindings.ActionNavigateDown && m.help.cursor < len(entries)-1 {
					m.help.cursor++
				}
				direction := 1
				if action == keybindings.ActionNavigateUp {
					direction = -1
				}
				return m.adjustHelpScroll(entries, direction), nil
			}
		}
	}
	var inputCmd tea.Cmd
	m.search.input, inputCmd = m.search.input.Update(msg)
	ed.Sync(&m.search.selection, b)
	m.help = m.help.toTop()
	return m, inputCmd
}

func (m Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Keys wait while a keybinding save is pending, so the state machine does
	// not start a second write from the same state.
	if busy, ok := m.configBusy(); ok {
		return busy, nil
	}
	// Search is an inline, live filter over the keybinding reference.
	if m.help.searching {
		return m.handleHelpSearchKey(msg)
	}

	// Handle recording state first — capture the next keypress.
	if m.help.edit == helpRecording {
		switch msg.String() {
		case m.cfg.Keybindings.HelpClose:
			m.help.edit = helpViewing
			m.help.action = ""
			return m, nil
		case m.cfg.Keybindings.HelpUnbind:
			msg = tea.KeyMsg{}
		}

		key := msg.String()
		// Apply change.
		newBinds, err := keybindings.RecordBinding(m.cfg.Keybindings, m.help.action, key)
		if err != nil {
			m.help = m.help.fail(err.Error())
			return m, nil
		}

		// Persist, then apply the change in memory once the write succeeds.
		action, dir := m.help.action, m.configDir
		m.configSaving = true
		return m, saveConfigCmd(
			func() error { return config.SaveKeybindings(dir, newBinds) },
			func(m Model, err error) (Model, tea.Cmd) {
				if err != nil {
					m.help = m.help.fail(fmt.Sprintf("save failed: %v", err))
					return m, nil
				}
				m.cfg.Keybindings = newBinds
				m.resolver = keybindings.NewResolver(newBinds)
				m.help.edit = helpViewing
				m.help.action = ""
				if key == "" {
					return m.status("success", fmt.Sprintf("Unbound %s", action)), nil
				}
				return m.status("success", fmt.Sprintf("Bound %s -> %s", action, key)), nil
			},
		)
	}

	if m.help.edit == helpConfirmResetAll {
		if msg.Type == tea.KeyEnter {
			defaults, dir := keybindings.DefaultKeybindings(), m.configDir
			m.configSaving = true
			return m, saveConfigCmd(
				func() error { return config.SaveKeybindings(dir, defaults) },
				func(m Model, err error) (Model, tea.Cmd) {
					if err != nil {
						m.help = m.help.fail(fmt.Sprintf("save failed: %v", err))
						return m, nil
					}
					m.cfg.Keybindings = defaults
					m.resolver = keybindings.NewResolver(defaults)
					m.help.edit = helpViewing
					m.help = m.help.toTop()
					return m.status("success", "Reset all keybindings to defaults"), nil
				},
			)
		}
		if action, ok := m.resolver.Resolve(
			keybindings.ModeHelp,
			keybindings.PaneSidebar,
			msg,
		); ok &&
			action == keybindings.ActionClose {
			m.help.edit = helpViewing
			return m, nil
		}
		return m, nil
	}

	// Error state — any key dismisses.
	if m.help.edit == helpError {
		m.help.edit = helpViewing
		m.help.errMsg = ""
		return m, nil
	}

	// Viewing state — navigate, edit, reset, or close.
	entries := keybindings.ListEntries(m.cfg.Keybindings)

	if action, ok := m.resolver.Resolve(keybindings.ModeHelp, keybindings.PaneSidebar, msg); ok {
		switch action {
		case keybindings.ActionSearch:
			m.help.searching = true
			m.search.input.SetValue("")
			m.search.selection.Collapse(0)
			m.search.input.Placeholder = "search keybindings (optional)..."
			m.search.input.Focus()
			m.help = m.help.toTop()
			return m, textinput.Blink
		case "quit":
			return m.quit()
		case keybindings.ActionClose:
			m.mode = normalMode
			m.help = m.help.toTop()
			return m, nil
		case keybindings.ActionNavigateUp:
			if m.help.cursor > 0 {
				m.help.cursor--
			}
			return m.adjustHelpScroll(entries, -1), nil
		case keybindings.ActionNavigateDown:
			if m.help.cursor < len(entries)-1 {
				m.help.cursor++
			}
			return m.adjustHelpScroll(entries, 1), nil
		case "edit":
			if m.help.cursor >= 0 && m.help.cursor < len(entries) {
				m.help.edit = helpRecording
				m.help.action = entries[m.help.cursor].Action
				m.help.errMsg = ""
			}
			return m, nil
		case "reset":
			if m.help.cursor >= 0 && m.help.cursor < len(entries) {
				action := entries[m.help.cursor].Action
				defaults := keybindings.DefaultKeybindings()
				key := keybindings.GetAction(defaults, action)
				newBinds, err := keybindings.RecordBinding(m.cfg.Keybindings, action, key)
				if err != nil {
					m.help = m.help.fail(err.Error())
					return m, nil
				}
				dir := m.configDir
				m.configSaving = true
				return m, saveConfigCmd(
					func() error { return config.SaveKeybindings(dir, newBinds) },
					func(m Model, err error) (Model, tea.Cmd) {
						if err != nil {
							m.help = m.help.fail(fmt.Sprintf("save failed: %v", err))
							return m, nil
						}
						m.cfg.Keybindings = newBinds
						m.resolver = keybindings.NewResolver(newBinds)
						return m.status("success", fmt.Sprintf("Reset %s to %s", action, key)), nil
					},
				)
			}
			return m, nil
		case "reset_all":
			if len(helpResetAllDiffs(m.goos, m.cfg.Keybindings)) == 0 {
				m = m.status("success", "All keybindings already match defaults")
				return m, nil
			}
			m.help.edit = helpConfirmResetAll
			return m, nil
		}
	}

	return m, nil
}

func helpResetAllDiffs(goos string, current keybindings.Keybindings) []string {
	defaults := keybindings.DefaultKeybindings()
	currentEntries := keybindings.ListEntries(current)
	diffs := make([]string, 0)
	for _, entry := range currentEntries {
		defaultKey := keybindings.GetAction(defaults, entry.Action)
		if entry.Key == defaultKey {
			continue
		}

		currentKey := "(unbound)"
		if entry.Key != "" {
			currentKey = keybindings.FormatKey(goos, entry.Key)
		}
		defaultLabel := "(unbound)"
		if defaultKey != "" {
			defaultLabel = keybindings.FormatKey(goos, defaultKey)
		}
		diffs = append(
			diffs,
			fmt.Sprintf("%s: %s -> %s", helpActionLabel(entry.Action), currentKey, defaultLabel),
		)
	}
	return diffs
}

// --- Import modal ---

func (m Model) handleImportKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Ctrl+V falls through to the import input's editor below. It is read by
	// the same ticketed clipboard path as every other field, and it inserts at
	// the cursor, so existing import text is kept.
	// Resolver lookup for overlay mode.
	if action, ok := m.resolver.Resolve(
		keybindings.ModeImport,
		keybindings.PaneSidebar,
		msg,
	); ok &&
		action != keybindings.ActionImportCurl {
		switch action {
		case keybindings.ActionImportParse:
			if m.curlImport.preview == nil {
				return m.triggerCurlImport(m.curlImport.input.Value())
			}
		case keybindings.ActionConfirm:
			if m.curlImport.preview == nil {
				break // Enter remains a newline in the multiline input stage.
			}
			if m.curlImport.replace {
				return m.confirmCurlReplace()
			}
			if m.curlImport.preview.Certificate != nil && m.writer == nil {
				m.curlImport.errMsg = "Cannot save imported request: request storage is unavailable"
				return m, nil
			}
			previousConfig := m.cfg
			previousCerts := append([]config.ClientCertificate(nil), m.certs.items...)
			if m.curlImport.preview.Certificate != nil {
				if _, busy := m.configBusy(); busy {
					m.curlImport.errMsg = "Still saving config.toml, try again"
					return m, nil
				}
				var certErr error
				var certCmd tea.Cmd
				m, certCmd, certErr = m.persistImportedCertificate(
					m.curlImport.preview.Certificate,
					m.curlImport.preview.URL,
					previousConfig,
					previousCerts,
				)
				if certErr != nil {
					m.curlImport.errMsg = "Certificate configuration failed: " + certErr.Error()
					m.debugCurl("confirm certificate failed: %v", certErr)
					return m, nil
				}
				return m, certCmd
			}
			return m.confirmImportRequest(previousConfig, previousCerts)
		case keybindings.ActionCancel:
			m.debugCurl("cancel")
			return m.closeImport(), nil
		}
	}

	// Check for edit action when naming the imported request.
	if m.curlImport.preview != nil && !m.curlImport.replace {
		if action, ok := m.resolver.Resolve(
			keybindings.ModeImport,
			keybindings.PaneSidebar,
			msg,
		); ok &&
			action == keybindings.ActionImportEdit {
			m.curlImport.preview = nil
			m.curlImport.errMsg = ""
			m.curlImport.name.Blur()
			m.curlImport.input.Focus()
			return m, textarea.Blink
		}
	}

	if m.curlImport.preview != nil {
		var cmd tea.Cmd
		m.curlImport.name, cmd = m.curlImport.name.Update(msg)
		return m, cmd
	}

	ed := m.newTextEditor()
	b := textedit.Area(&m.curlImport.input)
	if cmd, handled := ed.HandleKey(&m.curlImport.selection, b, msg); handled {
		return m, cmd
	}
	if m.textKeys().Copy.Match(msg.String()) {
		// No selection: nothing to copy. Ctrl+C never quits the app.
		return m.ctrlCNoSelection(), nil
	}
	var cmd tea.Cmd
	m.curlImport.input, cmd = m.curlImport.input.Update(msg)
	ed.Sync(&m.curlImport.selection, b)
	return m, cmd
}

// persistImportedCertificate applies a certificate from a cURL import. It
// updates the certificate manager now and writes config.toml in a tea.Cmd. The
// command reports back through configSavedMsg. On success that message saves
// the imported request. On failure it rolls the certificate manager back.
// The returned error covers only the synchronous checks.
func (m Model) persistImportedCertificate(
	spec *curl.CertificateSpec,
	rawURL string,
	previousConfig config.Config,
	previousCerts []config.ClientCertificate,
) (Model, tea.Cmd, error) {
	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Hostname() == "" {
		return m, nil, fmt.Errorf("cannot determine request hostname")
	}
	certType := strings.ToUpper(strings.TrimSpace(spec.Type))
	if certType != "" && certType != "P12" && certType != "PEM" {
		return m, nil, fmt.Errorf("unsupported certificate type %q", certType)
	}
	if spec.File == "" && spec.CAFile == "" {
		return m, nil, fmt.Errorf("certificate or CA file is required")
	}
	entry := config.ClientCertificate{
		Host:     strings.ToLower(parsedURL.Hostname()),
		File:     spec.File,
		Type:     certType,
		KeyFile:  spec.KeyFile,
		CAFile:   spec.CAFile,
		Password: spec.Password,
	}
	next := append([]config.ClientCertificate(nil), m.cfg.HTTP.ClientCertificates...)
	replaced := false
	for index := range next {
		if strings.EqualFold(next[index].Host, entry.Host) {
			next[index] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		next = append(next, entry)
	}
	nextConfig := m.cfg
	nextConfig.HTTP.ClientCertificates = next
	if m.certificateManager != nil {
		if err := m.certificateManager.Reload(nextConfig); err != nil {
			return m, nil, err
		}
	}
	dir := m.configDir
	m.configSaving = true
	return m, saveConfigCmd(
		func() error { return config.SaveClientCertificates(dir, next) },
		func(m Model, err error) (Model, tea.Cmd) {
			if err != nil {
				if m.certificateManager != nil {
					_ = m.certificateManager.Reload(m.cfg)
				}
				m.curlImport.errMsg = "Certificate configuration failed: " + err.Error()
				m.debugCurl("confirm certificate failed: %v", err)
				return m, nil
			}
			m.cfg = nextConfig
			m.cacheTextKeys()
			m.certs.items = append([]config.ClientCertificate(nil), next...)
			return m.confirmImportRequest(previousConfig, previousCerts)
		},
	), nil
}

// confirmImportRequest saves the imported request and closes the import modal.
// previousConfig and previousCerts restore the certificate state if that save
// fails.
func (m Model) confirmImportRequest(
	previousConfig config.Config,
	previousCerts []config.ClientCertificate,
) (Model, tea.Cmd) {
	var saveCmd tea.Cmd
	if m.writer != nil {
		if m.curlImport.colID == "" {
			m.curlImport.errMsg = "No collection available for import. Please create a collection first."
			m.debugCurl("confirm failed: no collection available")
			return m, nil
		}
		name := strings.TrimSpace(m.curlImport.name.Value())
		if name == "" {
			name = m.curlImport.preview.URL
		}
		headersJSON, err := json.Marshal(m.curlImport.preview.Headers)
		if err != nil {
			m.debugCurl("confirm failed marshaling headers: %v", err)
			return m.status(
				"error",
				"Failed to marshal imported headers: "+err.Error(),
			), nil
		}
		req := &domain.Request{
			CollectionID: m.curlImport.colID,
			Name:         name,
			Method:       m.curlImport.preview.Method,
			URL:          m.curlImport.preview.URL,
			Headers:      string(headersJSON),
			Body:         m.curlImport.preview.Body,
			BodyType:     m.curlImport.preview.BodyType,
			Options:      m.curlImport.preview.Options,
			AuthType:     m.curlImport.preview.AuthType,
			AuthConfig:   m.curlImport.preview.AuthConfig,
		}
		m.debugCurl(
			"confirm save name=%q method=%s url=%q header_names=%q body_len=%d",
			name,
			req.Method,
			req.URL,
			debugHeaderKeys(m.curlImport.preview.Headers),
			len(req.Body),
		)
		saveCmd = saveRequestCmdWithRollback(m.ctx, m.writer, m.reader, req, func() {
			_ = m.writer.DeleteRequest(m.ctx, req.ID)
			_ = config.SaveClientCertificates(m.configDir, previousCerts)
			if m.certificateManager != nil {
				_ = m.certificateManager.Reload(previousConfig)
			}
		})
	}
	m.debugCurl("confirm complete")
	return m.closeImport(), saveCmd
}

// --- HTTP response/error handlers ---

func (m Model) handleHTTPResponse(msg httpResponseMsg) (tea.Model, tea.Cmd) {
	if msg.requestID != "" && m.activeRequest != nil && m.activeRequest.ID != msg.requestID {
		discardResult(msg)
		m.loading = false
		m.cancel = nil
		return m, nil
	}
	m.loading = false
	m.cancel = nil
	m.err = nil
	m = m.clearStatus()
	m = m.clearRequestValidationErr(msg.requestID)
	m.response = m.response.setResult(msg.result)
	m.focus = responsePane
	if msg.result != nil {
		m = m.responseStatus(msg.result, msg.logs)
	}
	if msg.requestID == "" {
		return m, nil
	}
	return m, loadExecutionHistoryCmd(m.ctx, m.executionReader, msg.requestID)
}

func (m Model) handleHTTPErr(msg httpErrMsg) (tea.Model, tea.Cmd) {
	if msg.requestID != "" && (m.activeRequest == nil || m.activeRequest.ID != msg.requestID) {
		m.loading = false
		m.cancel = nil
		if errors.Is(msg.err, exec.ErrInvalidURL) {
			m = m.setRequestValidationErr(msg.requestID, msg.err.Error())
		}
		return m, nil
	}
	m.loading = false
	m.cancel = nil
	m = m.clearStatus()
	historyCmd := tea.Cmd(nil)
	if msg.requestID != "" {
		historyCmd = loadExecutionHistoryCmd(m.ctx, m.executionReader, msg.requestID)
	}

	if errors.Is(msg.err, exec.ErrInvalidURL) {
		requestID := msg.requestID
		if requestID == "" && m.activeRequest != nil {
			requestID = m.activeRequest.ID
		}
		m = m.setRequestValidationErr(requestID, msg.err.Error())
		return m, historyCmd
	}
	if errors.Is(msg.err, exec.ErrRequestCancelled) {
		return m, historyCmd
	}
	if errors.Is(msg.err, exec.ErrTimeout) {
		retryKey := keybindings.FormatKey(m.goos, keybindings.KeyAltEnter)
		m = m.status("error", "Request timed out. Press ["+retryKey+"] to retry.")
		return m, historyCmd
	}
	m.err = fmt.Errorf("request failed: %w", msg.err)
	return m, historyCmd
}

// --- Inline body / header field handlers ---

func (m Model) handleBodyFieldKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ed := m.newTextEditor()
	b := textedit.Area(&m.editor.body)

	// Body actions come first: Enter saves and Ctrl+J inserts a newline. The
	// editor would otherwise take Enter as a plain newline.
	if action, ok := m.resolver.Resolve(keybindings.ModeBody, keybindings.PaneSidebar, msg); ok {
		switch action {
		case "save":
			saved, cmd := m.saveBody()
			m.newTextEditor().Sync(&saved.editor.bodySelection, textedit.Area(&saved.editor.body))
			return saved, cmd
		case "insert_newline":
			ed.InsertText(&m.editor.bodySelection, b, "\n")
			return m, nil
		case keybindings.ActionBodyExternalEditor:
			return m.openBodyInExternalEditor()
		}
	}

	if cmd, handled := ed.HandleKey(&m.editor.bodySelection, b, msg); handled {
		return m, cmd
	}
	if m.textKeys().Copy.Match(msg.String()) {
		// No selection: nothing to copy. Ctrl+C never quits the app.
		return m.ctrlCNoSelection(), nil
	}

	var cmd tea.Cmd
	m.editor.body, cmd = m.editor.body.Update(msg)
	ed.Sync(&m.editor.bodySelection, b)
	return m, cmd
}

func (m Model) saveBody() (Model, tea.Cmd) {
	if m.activeRequest == nil {
		return m, nil
	}
	// Pretty-print a valid JSON body in the editor when json_on_save is set.
	// Malformed JSON and {{placeholders}} are stored exactly as typed; they are
	// only validated (if at all) when the request is sent.
	body := m.editor.body.Value()
	if m.cfg.Format.JSONOnSave && requestBodyType(m.activeRequest) != domain.BodyTypeGraphQL &&
		isJSONContentType(requestContentType(m.activeRequest)) {
		var pretty bytes.Buffer
		if json.Indent(&pretty, []byte(body), "", "  ") == nil {
			body = pretty.String()
		}
	}
	m.editor.body.SetValue(body)
	m = m.finishBodyEdit()
	return m, saveRequestCmd(m.ctx, m.writer, m.reader, m.activeRequest)
}

func (m Model) handleAuthFieldKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.editor.auth.editing {
		return m.handleAuthFieldEdit(msg)
	}

	if action, ok := m.resolver.Resolve(keybindings.ModeAuth, keybindings.PaneSidebar, msg); ok {
		switch action {
		case "save":
			return m.saveAuth()
		case keybindings.ActionNavigateDown:
			m.editor.auth.cursor++
			m.editor.auth.clampCursor()
			return m, nil
		case keybindings.ActionNavigateUp:
			m.editor.auth.cursor--
			m.editor.auth.clampCursor()
			return m, nil
		case "edit":
			switch m.editor.auth.currentRow() {
			case authRowType:
				m.editor.auth.cycleType(1)
			case authRowAPIKeyIn:
				m.editor.auth.cycleAPIKeyIn(1)
			default:
				m.editor.auth.beginEdit()
				if m.editor.auth.editing {
					return m, textinput.Blink
				}
			}
			return m, nil
		case "option_next":
			switch m.editor.auth.currentRow() {
			case authRowType:
				m.editor.auth.cycleType(1)
			case authRowAPIKeyIn:
				m.editor.auth.cycleAPIKeyIn(1)
			}
			return m, nil
		case "option_prev":
			switch m.editor.auth.currentRow() {
			case authRowType:
				m.editor.auth.cycleType(-1)
			case authRowAPIKeyIn:
				m.editor.auth.cycleAPIKeyIn(-1)
			}
			return m, nil
		}
	}
	return m, nil
}

func (m Model) handleAuthFieldEdit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	sel, input := m.editor.auth.activeInput(m.editor.auth.currentRow())
	if input == nil {
		return m, nil
	}
	ed := m.newTextEditor()
	b := textedit.Input(input)
	if cmd, handled := ed.HandleKey(sel, b, msg); handled {
		return m, cmd
	}
	if m.textKeys().Copy.Match(msg.String()) {
		// No selection: nothing to copy. Ctrl+C never quits the app.
		return m.ctrlCNoSelection(), nil
	}
	if msg.Type == tea.KeyTab {
		return m, nil
	}
	if msg.Type == tea.KeyEnter {
		m.editor.auth.endEdit()
		return m, nil
	}
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	ed.Sync(sel, b)
	return m, cmd
}

func (m Model) saveAuth() (Model, tea.Cmd) {
	if m.activeRequest == nil {
		return m, nil
	}
	m = m.finishAuthEdit()
	return m, saveRequestCmd(m.ctx, m.writer, m.reader, m.activeRequest)
}

func (m Model) handleHeadersFieldKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Editing sub-mode takes precedence over the resolver. When editing a
	// single pair, keys go directly to the textinputs (Enter confirms, Tab
	// switches field, etc.) so the resolver can't intercept them.
	if m.pairs.editing {
		return m.handleHeaderFieldEdit(msg)
	}

	// Resolver lookup for header editor mode (list mode only).
	if action, ok := m.resolver.Resolve(keybindings.ModeHeader, keybindings.PaneSidebar, msg); ok {
		switch action {
		case "save":
			return m.saveHeaders()
		case keybindings.ActionNavigateDown:
			m.pairs = m.pairs.cursorDown()
			return m, nil
		case keybindings.ActionNavigateUp:
			m.pairs = m.pairs.cursorUp()
			return m, nil
		case "add_pair":
			m.pairs.items = append(m.pairs.items, headerPair{})
			m.pairs.cursor = len(m.pairs.items) - 1
			return m.beginHeaderPairEdit(headerPair{})
		case "delete_pair":
			m.pairs = m.pairs.deleteSelected()
			return m, nil
		case keybindings.ActionTogglePair:
			return m.toggleHeaderPair(), nil
		case "edit_pair":
			if pair, ok := m.pairs.selected(); ok {
				return m.beginHeaderPairEdit(pair)
			}
			return m, nil
		}
	}
	return m, nil
}

func (m Model) handleHeaderFieldEdit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	sel, input := &m.pairs.valueSelection, &m.pairs.value
	if m.pairs.key.Focused() {
		sel, input = &m.pairs.keySelection, &m.pairs.key
	}
	ed := m.newTextEditor()
	b := textedit.Input(input)
	if cmd, handled := ed.HandleKey(sel, b, msg); handled {
		return m, cmd
	}
	if m.textKeys().Copy.Match(msg.String()) {
		// No selection: nothing to copy. Ctrl+C never quits the app.
		return m.ctrlCNoSelection(), nil
	}

	if msg.Type == tea.KeyTab && m.editor.field == pathField {
		// The placeholder name is fixed: only the value can be edited.
		return m, nil
	}
	if msg.Type == tea.KeyTab &&
		(m.editor.field == paramsField || m.editor.field == bodyFormField) {
		// Query params and form fields have no name/value suggestions: Tab only switches field.
		m.pairs.switchInput()
		return m, nil
	}
	if msg.Type == tea.KeyTab {
		if m.pairs.key.Focused() {
			suggestion := headerNameSuggestion(m.pairs.key.Value())
			if suggestion != "" && !m.pairs.cookies {
				m.pairs.key.SetValue(suggestion)
				m.pairs.key.SetCursor(len([]rune(suggestion)))
				m.pairs.keySelection.Collapse(len([]rune(suggestion)))
				return m, nil
			}
			m.pairs.switchInput()
		} else if suggestion := headerValueSuggestion(
			m.pairs.key.Value(), m.pairs.value.Value(),
		); suggestion != "" && !m.pairs.cookies {
			m.pairs.value.SetValue(suggestion)
			m.pairs.value.SetCursor(len([]rune(suggestion)))
			m.pairs.valueSelection.Collapse(len([]rune(suggestion)))
			return m, nil
		} else {
			m.pairs.switchInput()
		}
		return m, nil
	}
	if msg.Type == tea.KeyEnter {
		return m.finishHeaderPairEdit(), nil
	}

	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	ed.Sync(sel, b)
	return m, cmd
}

func (m Model) saveHeaders() (Model, tea.Cmd) {
	if m.pairs.cookies {
		return m.saveCookies()
	}
	if m.activeRequest == nil {
		return m, nil
	}
	stored, err := domain.ParseRequestParams(m.activeRequest.Params)
	if err != nil {
		return m.status("error",
			"This request's stored disabled headers are not valid JSON; not saving over them"), nil
	}
	headersJSON, disabled, err := splitHeaderPairs(m.pairs.items)
	if err != nil {
		m = m.status("error", "Failed to marshal headers: "+err.Error())
		return m, nil
	}
	stored.DisabledHeaders = disabled
	m.activeRequest.Headers = headersJSON
	m.activeRequest.Params = stored.String()
	m.pairs.items = nil
	m.editor.field = noneField
	m = m.status("success", "Headers updated")
	return m, saveRequestCmd(m.ctx, m.writer, m.reader, m.activeRequest)
}

// headersJSONValid reports whether raw is empty or a JSON object whose values
// are strings or string arrays, i.e. something parseHeadersJSON can represent.
func headersJSONValid(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return true
	}
	var encoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &encoded); err != nil {
		return false
	}
	for _, valueJSON := range encoded {
		var values []string
		if json.Unmarshal(valueJSON, &values) == nil {
			continue
		}
		var value string
		if json.Unmarshal(valueJSON, &value) != nil {
			return false
		}
	}
	return true
}

// parseHeadersJSON parses a JSON object string into a slice of headerPair.
// Returns empty slice on invalid JSON or empty input.
func parseHeadersJSON(raw string) []headerPair {
	if raw == "" || raw == "{}" {
		return nil
	}
	var encoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &encoded); err != nil {
		return nil
	}
	pairs := make([]headerPair, 0, len(encoded))
	for key, valueJSON := range encoded {
		var values []string
		if err := json.Unmarshal(valueJSON, &values); err != nil {
			var value string
			if err := json.Unmarshal(valueJSON, &value); err != nil {
				return nil
			}
			values = []string{value}
		}
		for _, value := range values {
			pairs = append(pairs, headerPair{Key: key, Value: value})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Key == pairs[j].Key {
			return pairs[i].Value < pairs[j].Value
		}
		return pairs[i].Key < pairs[j].Key
	})
	return pairs
}

// enterCollectionPrompt switches to collectionPromptMode with the given type and target.
func (m Model) enterCollectionPrompt(pt promptType, targetID string) (Model, tea.Cmd) {
	m.mode = collectionPromptMode
	m.prompt.mode = pt
	m.prompt.targetID = targetID
	m.prompt.input.SetValue("")
	// Clear stale status from prior actions (e.g. 'a' with no collection) so it
	// does not appear inside the new prompt overlay.
	m.statusErr = ""
	m.statusSuccess = ""

	switch pt {
	case promptAdd:
		m.prompt.input.Placeholder = "Collection name"
	case promptAddRequest:
		m.prompt.input.Placeholder = "Request name"
	case promptMoveRequest:
		m.prompt.input.Placeholder = "Collection name, blank for none"
	case promptRename:
		m.prompt.input.Placeholder = "New name"
	case promptDeleteConfirm:
		m.prompt.input.Placeholder = "Type 'delete' to confirm"
	case promptDeleteTiny:
		m.prompt.input.Placeholder = m.tinyDeletePlaceholder()
	}

	m.prompt.input.Focus()
	return m, textinput.Blink
}

func (m Model) closeCollectionPrompt() Model {
	m.mode = normalMode
	m.prompt = m.prompt.reset()
	return m
}

func wrapPromptSuccess(cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		if cmd == nil {
			return nil
		}
		msg := cmd()
		switch msg.(type) {
		case collectionSavedMsg, envCreatedMsg, requestsLoadedMsg, requestMovedMsg:
			return promptCompletedMsg{inner: msg}
		default:
			return msg
		}
	}
}

// tinyDeletePlaceholder asks for the request delete key to be pressed again,
// naming that key from the resolver.
func (m Model) tinyDeletePlaceholder() string {
	key := m.keyLabelOr(keybindings.ActionRequestDelete, "the delete key")
	return "Press " + key + " again to confirm"
}

// handleCollectionPromptKey handles key input in the collection prompt overlay.
func (m Model) handleCollectionPromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// The tiny prompt deletes a request once the same delete key is pressed
	// again. A scratch request has an empty targetCollectionID.
	if m.prompt.mode == promptDeleteTiny && msg.String() == m.cfg.Keybindings.RequestDelete {
		if m.writer == nil {
			m = m.status("error", "Request writer not available")
			m = m.closeCollectionPrompt()
			return m, nil
		}
		return m, wrapPromptSuccess(deleteRequestCmd(
			m.ctx,
			m.writer,
			m.prompt.targetID,
			m.prompt.targetCollectionID,
			m.reader,
		))
	}

	if action, ok := m.resolver.Resolve(
		keybindings.ModeCollectionPrompt,
		keybindings.PaneSidebar,
		msg,
	); ok {
		switch action {
		case keybindings.ActionCancel:
			return m.closeCollectionPrompt(), nil
		case keybindings.ActionConfirm:
			val := strings.TrimSpace(m.prompt.input.Value())

			switch m.prompt.mode {
			case promptAdd:
				if val == "" {
					m = m.status("error", "Collection name cannot be empty")
					return m, nil
				}
				if m.colWriter == nil {
					m = m.status("error", "Collection writer not available")
					return m, nil
				}
				c := &domain.Collection{Name: val}
				return m, wrapPromptSuccess(saveCollectionCmd(m.ctx, m.colWriter, c))

			case promptRename:
				if val == "" {
					m = m.status("error", "Collection name cannot be empty")
					return m, nil
				}
				if m.colWriter == nil {
					m = m.status("error", "Collection writer not available")
					return m, nil
				}
				return m, wrapPromptSuccess(
					renameCollectionCmd(m.ctx, m.colWriter, m.prompt.targetID, val),
				)

			case promptDeleteConfirm:
				if val != deleteToken {
					m = m.status("error", "Delete cancelled")
					return m.closeCollectionPrompt(), nil
				}
				if m.colWriter == nil {
					m = m.status("error", "Collection writer not available")
					return m, nil
				}
				return m, wrapPromptSuccess(
					deleteCollectionCmd(m.ctx, m.colWriter, m.prompt.targetID),
				)

			case promptDeleteTiny:
				// Handled in the outer switch by checking the configured collection-delete key.
				// This case is unreachable from Enter but kept for completeness.
				return m, nil

			case promptMoveRequest:
				targetID, targetLabel := "", "no collection"
				if val != "" {
					col := m.collectionNamed(val)
					if col == nil {
						m = m.status("error", fmt.Sprintf("No collection named %q", val))
						return m, nil
					}
					targetID, targetLabel = col.ID, fmt.Sprintf("%q", col.Name)
				}
				if m.writer == nil {
					m = m.status("error", "Request writer not available")
					return m, nil
				}
				return m, wrapPromptSuccess(moveRequestCmd(
					m.ctx, m.writer, m.reader, m.prompt.targetID, targetID, targetLabel,
				))

			case promptAddRequest:
				if val == "" {
					m = m.status("error", "Request name cannot be empty")
					return m, nil
				}
				if m.writer == nil {
					m = m.status("error", "Request writer not available")
					return m, nil
				}
				req := &domain.Request{
					CollectionID: m.prompt.targetID,
					Name:         val,
					Method:       m.editor.method,
					URL:          "",
					Headers:      "{}",
					Body:         "",
				}
				return m, wrapPromptSuccess(saveRequestCmd(m.ctx, m.writer, m.reader, req))

			case promptAddEnv:
				if val == "" {
					m = m.status("error", "Environment name cannot be empty")
					return m, nil
				}
				if val == defaultEnvironmentName {
					m = m.status("error", "'default' is a reserved name")
					return m, nil
				}
				if m.envWriter == nil {
					m = m.status("error", "Environment writer not available")
					return m, nil
				}
				env := &domain.Environment{
					ID:           uuid.New().String(),
					CollectionID: m.prompt.targetID,
					Name:         val,
					Data:         "{}",
				}
				return m, wrapPromptSuccess(
					saveEnvAndReloadCmd(m.ctx, m.envWriter, env),
				)
			}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.prompt.input, cmd = m.prompt.input.Update(msg)
	return m, cmd
}

// saveEnvAndReloadCmd saves an environment and returns a message that triggers a reload.
func saveEnvAndReloadCmd(
	ctx context.Context,
	w store.EnvironmentWriter,
	env *domain.Environment,
) tea.Cmd {
	return func() tea.Msg {
		if err := w.SaveEnvironment(ctx, env); err != nil {
			return collectionSavedErrMsg{err: err}
		}
		// Return success — the caller will reload envs on success.
		return envCreatedMsg{}
	}
}

// saveCollectionCmd wraps a SaveCollection call in a tea.Cmd.
func saveCollectionCmd(
	ctx context.Context,
	w store.CollectionWriter,
	c *domain.Collection,
) tea.Cmd {
	return func() tea.Msg {
		if err := w.SaveCollection(ctx, c); err != nil {
			return collectionSavedErrMsg{err: err}
		}
		return collectionSavedMsg{}
	}
}

// renameCollectionCmd wraps a RenameCollection call in a tea.Cmd. It must not
// go through SaveCollection: that upsert rewrites parent and description.
func renameCollectionCmd(
	ctx context.Context,
	w store.CollectionWriter,
	id, name string,
) tea.Cmd {
	return func() tea.Msg {
		if err := w.RenameCollection(ctx, id, name); err != nil {
			return collectionSavedErrMsg{err: err}
		}
		return collectionSavedMsg{}
	}
}

// deleteCollectionCmd wraps a DeleteCollection call in a tea.Cmd.
func deleteCollectionCmd(ctx context.Context, w store.CollectionWriter, id string) tea.Cmd {
	return func() tea.Msg {
		if err := w.DeleteCollection(ctx, id); err != nil {
			return collectionSavedErrMsg{err: err}
		}
		return collectionSavedMsg{}
	}
}

func deleteRequestCmd(
	ctx context.Context,
	w store.RequestWriter,
	id string,
	collectionID string,
	r store.RequestReader,
) tea.Cmd {
	return func() tea.Msg {
		if err := w.DeleteRequest(ctx, id); err != nil {
			return collectionSavedErrMsg{err: err}
		}
		if r == nil {
			return requestsLoadedMsg{collectionID: collectionID, deletedID: id}
		}
		requests, err := r.ListRequests(ctx, collectionID)
		if err != nil {
			return collectionSavedErrMsg{err: fmt.Errorf("reload requests: %w", err)}
		}
		return requestsLoadedMsg{collectionID: collectionID, requests: requests, deletedID: id}
	}
}

// copyToClipboardCmd copies text to clipboard and returns a command.
// If clipboard write fails, returns an error message for notification.
func copyToClipboardCmd(text string) tea.Cmd {
	return func() tea.Msg {
		err := clipboard.WriteAll(text)
		if err != nil {
			return clipboardErrorMsg{err: err}
		}
		return clipboardMsg{text: text}
	}
}

// clipboardMsg signals a successful clipboard copy.
type clipboardMsg struct {
	text string
}

// clipboardErrorMsg signals clipboard operation failure
type clipboardErrorMsg struct {
	err error
}

const mediaTypeJSON = "application/json"

// isJSONContentType reports whether a Content-Type value is JSON
// (application/json, or any +json media type).
func isJSONContentType(contentType string) bool {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	return mediaType == mediaTypeJSON || strings.HasSuffix(mediaType, "+json")
}
