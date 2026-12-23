package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPairEditorDeleteSelectedKeepsCursorOnTheList(t *testing.T) {
	e := pairEditor{}.load([]headerPair{{Key: "a"}, {Key: "b"}, {Key: "c"}})
	e = e.cursorDown().cursorDown().cursorDown()
	require.Equal(t, 2, e.cursor, "stops at the last pair")

	e = e.deleteSelected()
	pair, ok := e.selected()
	require.True(t, ok)
	require.Equal(t, "b", pair.Key)

	e = e.deleteSelected().deleteSelected().deleteSelected()
	require.Empty(t, e.items)
	require.Equal(t, 0, e.cursor)
	_, ok = e.selected()
	require.False(t, ok)
}

func TestPairEditorEditFocus(t *testing.T) {
	e := New(Deps{}).pairs.beginEdit(headerPair{Key: "k", Value: "v"})
	require.True(t, e.editing)
	require.Equal(t, "k", e.key.Value())
	require.Equal(t, "v", e.value.Value())
	require.True(t, e.key.Focused())

	e.switchInput()
	require.False(t, e.key.Focused())
	require.True(t, e.value.Focused())

	e = e.endEdit()
	require.False(t, e.editing)
	require.False(t, e.key.Focused() || e.value.Focused())
}
