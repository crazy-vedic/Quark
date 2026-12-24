package tui

import (
	"maps"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/crazy-vedic/quark/internal/keybindings"
)

// keyUsageSaveInterval is the shortest time between two writes of the key
// usage file while the TUI runs. SaveKeyUsage writes the rest at exit.
const keyUsageSaveInterval = time.Minute

// hintTracker counts the hinted actions the user runs and holds the counts
// that rank the hints. Only the event loop touches it; a save works on a copy.
// Copies of Model share one tracker. A nil tracker counts nothing, which is
// how [ui] track_key_usage = false works.
type hintTracker struct {
	dir     string            // config directory; empty keeps the counts in memory
	live    keybindings.Usage // stored counts plus this session
	ranked  keybindings.Usage // counts the hints are ordered by; see open
	pending keybindings.Usage // counted but not saved yet
	savedAt time.Time
	warned  bool // a failed save was already reported

	focus   paneID
	overlay string // open modal or field editor, "" for none
}

// newHintTracker loads the stored counts. It is called once, when the model is
// built, so rendering never reads the file.
func newHintTracker(dir string, now time.Time) (*hintTracker, error) {
	t := &hintTracker{
		dir:     dir,
		live:    make(keybindings.Usage),
		pending: make(keybindings.Usage),
		savedAt: now,
	}
	var err error
	if dir != "" {
		t.live, err = keybindings.LoadUsage(dir)
	}
	t.ranked = t.live.Clone()
	return t, err
}

func (t *hintTracker) record(context, action string) {
	t.live.Add(context, action, 1)
	t.pending.Add(context, action, 1)
}

// counts returns the counts that order the hints of a context.
func (t *hintTracker) counts(context string) map[string]int {
	if t == nil {
		return nil
	}
	return t.ranked[context]
}

// open refreshes the ranking of a pane, modal or field editor when the user
// enters it. Between two calls the ranking is frozen, so hints do not move
// while it stays open. Closing a modal does not re-rank the pane under it.
func (t *hintTracker) open(focus paneID, overlay string) {
	if focus != t.focus {
		t.focus = focus
		t.rerank(paneHintContexts[focus])
	}
	if overlay != t.overlay {
		t.overlay = overlay
		if overlay != "" {
			t.rerank(overlay)
		}
	}
}

// rerank takes the current counts for a context and its sub-states ("env" and
// "env.edit").
func (t *hintTracker) rerank(base string) {
	for context, actions := range t.live {
		if hintContextBase(context) == base {
			t.ranked[context] = maps.Clone(actions)
		}
	}
}

// takePending returns the unsaved counts when a write is due, else nil.
func (t *hintTracker) takePending(now time.Time) keybindings.Usage {
	if t.dir == "" || len(t.pending) == 0 || now.Sub(t.savedAt) < keyUsageSaveInterval {
		return nil
	}
	delta := t.pending
	t.pending = make(keybindings.Usage)
	t.savedAt = now
	return delta
}

// hintContextBase returns the part of a context name before the sub-state.
func hintContextBase(context string) string {
	base, _, _ := strings.Cut(context, ".")
	return base
}

// keyUsageSavedMsg reports the result of a background write of the counts.
type keyUsageSavedMsg struct {
	delta keybindings.Usage
	err   error
}

// trackHints counts msg if it is the key of a hinted action. The returned
// function runs after the message is handled: it re-ranks the hints of a pane
// or modal that was just opened, and starts a write when one is due.
func (m Model) trackHints(msg tea.Msg) func(*tea.Model, *tea.Cmd) {
	if m.hints == nil {
		return func(*tea.Model, *tea.Cmd) {}
	}
	// With a "[" held back, the key is counted when it is handled after it.
	if key, ok := msg.(tea.KeyMsg); ok && !key.Paste && !m.bracket.held &&
		!m.isLeakedMouseKey(key) {
		m.countHintKey(key)
	}
	return func(next *tea.Model, cmd *tea.Cmd) {
		nm, ok := (*next).(Model)
		if !ok || nm.tabs.background { // a parked tab must not re-rank what is shown
			return
		}
		nm.hints.open(nm.focus, nm.hintOverlay())
		if delta := nm.hints.takePending(nm.now()); delta != nil {
			dir := nm.hints.dir
			*cmd = tea.Batch(*cmd, func() tea.Msg {
				return keyUsageSavedMsg{delta: delta, err: keybindings.AddUsage(dir, delta)}
			})
		}
	}
}

// countHintKey counts key if a hint of the current context shows it.
func (m Model) countHintKey(key tea.KeyMsg) {
	if m.hints == nil {
		return
	}
	context := m.hintContext()
	if action := m.hintedAction(context, key.String()); action != "" {
		m.hints.record(context, action)
	}
}

// hintedAction returns the action of the available hint in context whose key
// is key, or "" when there is none.
func (m Model) hintedAction(context, key string) string {
	for _, item := range m.hintCandidates(context) {
		if item.Keys != nil || item.TextKeys != nil {
			for _, k := range m.hintItemKeys(item) {
				if k == key {
					return item.Actions[0]
				}
			}
			continue
		}
		for _, action := range item.Actions {
			for _, k := range keybindings.HintKeys(
				m.cfg.Keybindings, action, item.IncludeAliases,
			) {
				if k == key {
					return action
				}
			}
		}
	}
	return ""
}

// handleKeyUsageSaved keeps the counts of a failed write for the next one and
// reports the first failure.
func (m Model) handleKeyUsageSaved(msg keyUsageSavedMsg) Model {
	if msg.err == nil || m.hints == nil {
		return m
	}
	m.hints.pending.Merge(msg.delta)
	if m.hints.warned {
		return m
	}
	m.hints.warned = true
	return m.status("warn", "Key usage not saved: "+msg.err.Error())
}

// SaveKeyUsage writes the counts that are not saved yet. Call it after the
// program has stopped.
func (m Model) SaveKeyUsage() error {
	if m.hints == nil || m.hints.dir == "" {
		return nil
	}
	if err := keybindings.AddUsage(m.hints.dir, m.hints.pending); err != nil {
		return err
	}
	m.hints.pending = make(keybindings.Usage)
	return nil
}
