package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

func runes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

// fragmentModel edits the body "ab" just after the mouse moved.
func fragmentModel(t *testing.T) Model {
	t.Helper()
	now := time.Unix(1000, 0)
	m := editorTestModel(t, &domain.Request{ID: "r", Method: "POST", URL: "u", Body: "ab"})
	m.now = func() time.Time { return now }
	m = m.WithActiveField(bodyField).WithBodyEdit()
	m.editor.body.SetValue("")
	m, _ = updateModel(t, m, dragTo(1, 1))
	return m
}

func TestBracket_TypedAfterMouseMotionIsKept(t *testing.T) {
	// Nothing follows: the timer releases it.
	m := fragmentModel(t)
	m, tick := updateModel(t, m, runes("["))
	assert.Empty(t, m.BodyValue(), "not decided yet")
	require.NotNil(t, tick)
	release := tick()
	m, _ = updateModel(t, m, release)
	assert.Equal(t, "[", m.BodyValue())
	m, _ = updateModel(t, m, release)
	assert.Equal(t, "[", m.BodyValue(), "a stale timer does nothing")

	// The next key releases it first, so the order is kept.
	m = fragmentModel(t)
	m, first := updateModel(t, m, runes("["))
	m, _ = updateModel(t, m, runes("["))
	assert.Equal(t, "[", m.BodyValue())
	m, _ = updateModel(t, m, runes("x"))
	assert.Equal(t, "[[x", m.BodyValue())
	m, _ = updateModel(t, m, first())
	assert.Equal(t, "[[x", m.BodyValue())
}

func TestBracket_OfASplitMouseReportIsDropped(t *testing.T) {
	m := fragmentModel(t)
	m, tick := updateModel(t, m, runes("["))
	for _, piece := range []string{"<32;4", "9;8M"} {
		m, _ = updateModel(t, m, runes(piece))
	}
	m, _ = updateModel(t, m, tick())
	assert.Empty(t, m.BodyValue())
}

func TestBracket_WithoutMouseMotionIsImmediate(t *testing.T) {
	m := fragmentModel(t)
	m.lastMouseAt = time.Time{}
	m, _ = updateModel(t, m, runes("["))
	assert.Equal(t, "[", m.BodyValue())
}
