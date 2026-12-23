package tui

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/search"
)

func TestClientCertEditorMoveFieldVisitsEveryInput(t *testing.T) {
	e := New(Deps{}).certs
	for step := 1; step <= clientCertFieldCount; step++ {
		e.moveField(1)
		require.Equal(t, step%clientCertFieldCount, e.field)
		require.NotNil(t, e.input())
		require.True(t, e.input().Focused())
	}
	e.moveField(-1)
	require.Equal(t, clientCertFieldCount-1, e.field, "wraps backwards")

	e.errMsg, e.editing = "bad", true
	e = e.endEdit()
	require.False(t, e.input().Focused())
	require.False(t, e.editing)
	require.Empty(t, e.errMsg)
}

func TestSearchStateReset(t *testing.T) {
	s := New(Deps{}).search
	s.input.SetValue("query")
	s.input.Focus()
	s.results = []*search.SearchHit{{}}
	s.cursor, s.done = 1, true

	s = s.resetInput().clearResults()
	require.Empty(t, s.input.Value())
	require.False(t, s.input.Focused())
	require.Equal(t, searchPlaceholder, s.input.Placeholder)
	require.Empty(t, s.results)
	require.Zero(t, s.cursor)
	require.False(t, s.done)
}
