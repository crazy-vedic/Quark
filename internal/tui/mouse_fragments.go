package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A split mouse report can put a lone "[" in the key stream just after mouse
// motion, and so can the user, who has "[" bound to a command or is typing it.
// Only what follows tells them apart: the rest of a report arrives within
// milliseconds. So such a "[" is held for bracketHoldTime. More report pieces
// drop it; otherwise it is handled as the key it is.

const bracketHoldTime = 40 * time.Millisecond

// heldBracket is a "[" waiting for what follows.
type heldBracket struct {
	held bool
	seq  int // tells a stale bracketReleaseMsg from the current one
}

// bracketReleaseMsg ends the wait for a held "[".
type bracketReleaseMsg struct{ seq int }

var bracketKey = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}}

// filterMouseFragments drops pieces of split mouse reports. handled is false
// when the caller should go on with msg.
func (m Model) filterMouseFragments(msg tea.Msg) (next tea.Model, cmd tea.Cmd, handled bool) {
	switch msg := msg.(type) {
	case bracketReleaseMsg:
		if !m.bracket.held || msg.seq != m.bracket.seq {
			return m, nil, true
		}
		next, cmd = m.releaseBracket()
		return next, cmd, true
	case tea.KeyMsg:
		leaked := m.isLeakedMouseKey(msg)
		isBracket := leaked && msg.String() == "["
		if m.bracket.held && (isBracket || !leaked) {
			// No report has "[" followed by this key, so the "[" was typed.
			released, first := m.releaseBracket()
			next, second := released.Update(msg)
			return next, tea.Batch(first, second), true
		}
		if isBracket {
			m.bracket.held = true
			m.bracket.seq++
			release := bracketReleaseMsg{seq: m.bracket.seq}
			return m, tea.Tick(bracketHoldTime, func(time.Time) tea.Msg { return release }), true
		}
		if leaked {
			m.bracket.held = false
			m.logDroppedKey(msg)
			return m, nil, true
		}
	}
	return m, nil, false
}

// releaseBracket handles the held "[" as a key press.
func (m Model) releaseBracket() (tea.Model, tea.Cmd) {
	m.bracket.held = false
	m.countHintKey(bracketKey)
	return m.updateTabs(bracketKey)
}
