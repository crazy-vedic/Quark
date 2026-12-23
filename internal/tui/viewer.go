package tui

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

const viewerDoubleClickWindow = 400

func viewerAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (m Model) openViewerForResponse() Model {
	m.setResponseTextContent()
	display := ""
	if m.response.text.cache != nil {
		display = m.response.text.cache.content
	}
	body, err := m.shownResponseBody()
	m = m.openViewer(display, m.responseCopyText(display))
	m.viewer = m.viewer.showBody(body, err)
	return m
}

func (m Model) openViewerForRequest() Model {
	m.setRequestTextContent()
	display := ""
	if m.editor.preview.cache != nil {
		display = m.editor.preview.cache.content
	}
	return m.openViewer(display, m.viewerRequestContent())
}

// openViewer shows content in the scrollable viewer. The copy key copies
// copyText.
func (m Model) openViewer(content, copyText string) Model {
	m.viewer = m.viewer.open(content, copyText)
	m.viewer.text.SetDebugLog(m.debugLog, "viewer")
	m.viewer.text.SetTiming(m.timing)
	m.mode = viewerMode
	return m
}

func (m Model) closeViewer() Model {
	m.mode = normalMode
	m.viewer = m.viewer.showBody(nil, errNotResponse)
	m.viewer.resetFilter()
	m.viewer = m.viewer.resetFind()
	return m
}

func (m Model) openViewerFind() (Model, tea.Cmd) {
	m.viewer = m.viewer.resetFind()
	m.viewer.findOpen = true
	m.viewer.find.Focus()
	return m, textinput.Blink
}

func (m Model) handleViewerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.viewer.filter.open {
		return m.handleViewerFilterKey(msg)
	}
	m.viewer.notice = ""
	key := msg.String()
	keys := m.textKeys()
	if m.viewer.findOpen {
		ed := m.newTextEditor()
		b := textedit.Input(&m.viewer.find)
		if cmd, handled := ed.HandleKey(&m.viewer.findSelection, b, msg); handled {
			m.viewer.findFirstMatch(m.width)
			return m, cmd
		}
		if keys.Copy.Match(key) {
			// No selection: nothing to copy. Ctrl+C never quits the app.
			return m.ctrlCNoSelection(), nil
		}
		switch {
		case keys.ViewerClose.Match(key):
			m.viewer.findOpen = false
			m.viewer.find.Blur()
			return m, nil
		case keys.FindPrev.Match(key):
			m.viewer.moveMatch(-1, m.width)
			return m, nil
		case keys.FindNext.Match(key):
			m.viewer.moveMatch(1, m.width)
			return m, nil
		}
		var cmd tea.Cmd
		m.viewer.find, cmd = m.viewer.find.Update(msg)
		ed.Sync(&m.viewer.findSelection, b)
		m.viewer.findFirstMatch(m.width)
		return m, cmd
	}

	if keys.ViewerClose.Match(key) {
		return m.closeViewer(), nil
	}
	switch msg.Type {
	case tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown, tea.KeyHome, tea.KeyEnd:
		m.scrollViewer(msg)
		return m, nil
	}

	switch {
	case keys.ViewerFind.Match(key), keys.FindOpen.Match(key):
		return m.openViewerFind()
	case keys.ViewerFilter.Match(key):
		return m.openViewerFilter()
	case keys.ViewerCopy.Match(key):
		return m, copyViewerContentCmd(m.viewer.copyText)
	case keys.ViewerSave.Match(key):
		return m.openSaveBody()
	case keys.ViewerPager.Match(key):
		return m.openPager()
	case keys.ViewerFold.Match(key):
		return m.toggleFold(), nil
	case keys.ViewerFoldAll.Match(key):
		return m.toggleFoldAll(), nil
	case keys.ViewerLineDown.Match(key):
		return m.moveFoldCursor(1), nil
	case keys.ViewerLineUp.Match(key):
		return m.moveFoldCursor(-1), nil
	}
	return m, nil
}

func (m *Model) scrollViewer(msg tea.KeyMsg) {
	width := max(1, m.width)
	height := max(1, m.height-1)
	switch msg.Type {
	case tea.KeyHome:
		m.viewer.text.offset = 0
	case tea.KeyEnd:
		m.viewer.text.Scroll(1<<30, width, height)
	default:
		delta := -1
		if msg.Type == tea.KeyDown || msg.Type == tea.KeyPgDown {
			delta = 1
		}
		if msg.Type == tea.KeyPgUp || msg.Type == tea.KeyPgDown {
			delta *= max(1, height-1)
		}
		m.viewer.text.Scroll(delta, width, height)
	}
	m.viewer.pullFoldCursor(width, height)
}

func countFoldMatches(text, query string) int {
	textRunes := []rune(text)
	queryRunes := []rune(query)
	if len(queryRunes) == 0 {
		return 0
	}
	count := 0
	for i := 0; i+len(queryRunes) <= len(textRunes); i++ {
		if strings.EqualFold(string(textRunes[i:i+len(queryRunes)]), query) {
			count++
			i += len(queryRunes) - 1
		}
	}
	return count
}

// viewerRequestContent returns the text copied from the request viewer.
func (m Model) viewerRequestContent() string {
	if m.activeRequest == nil {
		return ""
	}
	if _, past := m.pastRunRequest(); !past && m.activeRequest.Body != "" {
		return stripANSI(m.activeRequest.Body)
	}
	return stripANSI(m.requestBodyPreviewContent())
}

// responseCopyText returns the text copied from the response viewer: the raw body
// on the body tabs, and otherwise what is displayed.
func (m Model) responseCopyText(display string) string {
	if ex := m.selectedExecution(); ex != nil {
		if m.response.tab == bodyTab || m.response.tab == rawTab {
			return stripANSI(ex.ResponseBody)
		}
		return stripANSI(display)
	}
	if m.response.result != nil && (m.response.tab == bodyTab || m.response.tab == rawTab) {
		if m.response.result.Body == nil && m.response.result.TempPath != "" {
			if body, err := os.ReadFile(m.response.result.TempPath); err == nil {
				return stripANSI(string(body))
			}
		}
		return stripANSI(string(m.response.result.Body))
	}
	return stripANSI(display)
}

func copyViewerContentCmd(content string) tea.Cmd {
	return func() tea.Msg {
		return viewerClipboardMsg{err: clipboard.WriteAll(content)}
	}
}

func copyCurlCommandCmd(content string) tea.Cmd {
	return func() tea.Msg {
		return curlExportClipboardMsg{err: clipboard.WriteAll(content)}
	}
}

func (m Model) viewViewer() string {
	keys := m.textKeys()
	help := "[" + keys.ViewerFind[0] + "] find  [" + keys.ViewerFilter[0] + "] jq filter  [" +
		keys.ViewerCopy[0] + "] copy body  [" + keys.ViewerSave[0] + "] save  [" +
		keys.ViewerPager[0] + "] pager  [" + keys.ViewerFold[0] + "] fold  "
	closeHelp := "[" + strings.Join(keys.ViewerClose, "/") + "] close  "
	foldHelp := "[" + keys.ViewerFoldAll[0] + "] fold all  [" + keys.ViewerLineDown[0] + "/" +
		keys.ViewerLineUp[0] + "] fold line  "
	if m.viewer.foldCursor {
		help += foldHelp + closeHelp
	} else {
		help += closeHelp + foldHelp
	}
	help += "[shift+click] terminal select"
	matchStatus := m.viewer.matchStatus()
	switch {
	case m.viewer.filter.open:
		help = "jq: " + m.viewer.filter.input.View() + m.viewer.filterStatus() +
			"  [enter] keep  [" + strings.Join(keys.ViewerClose, "/") + "] clear"
	case m.viewer.findOpen:
		help = "Find: " + m.viewer.find.View() + matchStatus + "  [" + keys.FindNext[0] +
			"] next  [" + keys.FindPrev[0] + "] previous  [" + strings.Join(keys.ViewerClose, "/") + "] close"
	default:
		help += matchStatus
	}
	if !m.viewer.filter.open {
		// The filter status leads the footer so a narrow terminal keeps it.
		if status := m.viewer.filterStatus(); status != "" {
			help = strings.TrimPrefix(status, "  ") + "  " + help
		}
	}
	if m.viewer.notice != "" {
		help = firstLine(m.viewer.notice) + "  " + help
	}
	help = truncate(stripANSI(help), max(1, m.width))
	help = m.styles.mutedStyle.Render(help)
	textHeight := max(1, m.height-1)
	body := m.highlightFoldCursor(m.viewer.text.View(max(1, m.width), textHeight))
	if query := strings.TrimSpace(m.viewer.find.Value()); query != "" {
		body = highlightViewerMatches(body, query)
	}
	body = lipgloss.NewStyle().Width(max(1, m.width)).Height(textHeight).Render(body)
	out := lipgloss.JoinVertical(lipgloss.Left, body, help)
	return clipToRows(out, m.width, m.height)
}

func highlightViewerMatches(content, query string) string {
	query = strings.TrimSpace(query)
	if query == "" {
		return content
	}
	// Reverse video keeps matches readable on either terminal background and
	// retains any foreground syntax color beneath the temporary marker.
	const matchStart = "\x1b[7m\x1b[1m"
	const matchEnd = "\x1b[27m\x1b[22m"
	contentRunes := []rune(content)
	queryRunes := []rune(query)
	if len(queryRunes) == 0 {
		return content
	}
	// Walk the original ANSI stream while matching only visible runes. This
	// preserves the syntax colors emitted by the parent scrollable component.
	var out strings.Builder
	visible := make([]rune, 0, len(contentRunes))
	for i := 0; i < len(content); {
		if match := ansiEscape.FindStringIndex(content[i:]); match != nil && match[0] == 0 {
			out.WriteString(content[i : i+match[1]])
			i += match[1]
			continue
		}
		r, size := utf8.DecodeRuneInString(content[i:])
		visible = append(visible, r)
		i += size
	}

	matches := make(map[int]bool)
	for i := 0; i+len(queryRunes) <= len(visible); i++ {
		if strings.EqualFold(string(visible[i:i+len(queryRunes)]), query) {
			for j := i; j < i+len(queryRunes); j++ {
				matches[j] = true
			}
		}
	}
	if len(matches) == 0 {
		return content
	}

	// Re-scan the stream, inserting only background/bold controls so existing
	// foreground syntax colors remain active underneath the match highlight.
	out.Reset()
	visibleIndex := 0
	matchOpen := false
	for i := 0; i < len(content); {
		if match := ansiEscape.FindStringIndex(content[i:]); match != nil && match[0] == 0 {
			out.WriteString(content[i : i+match[1]])
			i += match[1]
			continue
		}
		r, size := utf8.DecodeRuneInString(content[i:])
		shouldHighlight := matches[visibleIndex]
		if shouldHighlight && !matchOpen {
			out.WriteString(matchStart)
			matchOpen = true
		} else if !shouldHighlight && matchOpen {
			out.WriteString(matchEnd)
			matchOpen = false
		}
		out.WriteRune(r)
		visibleIndex++
		i += size
	}
	if matchOpen {
		out.WriteString(matchEnd)
	}
	return out.String()
}
