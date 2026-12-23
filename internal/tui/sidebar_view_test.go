package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSidebarStateViewShowsOnlyTheRowsThatFit(t *testing.T) {
	s := sidebarFixture() // rows: A, r1, r2, B, Scratch
	s.requests[0].Name, s.requests[1].Name = "first", "second"
	s.offset = 1

	out := s.view(sidebarViewOptions{width: 30, height: 10, visible: 2})
	require.Contains(t, out, "↑ more above")
	require.Contains(t, out, "first")
	require.Contains(t, out, "second")
	require.Contains(t, out, "↓ more below")
	require.NotContains(t, out, scratchSectionName)
}

func TestSidebarStateViewEmptyShowsAddKeys(t *testing.T) {
	out := sidebarState{}.view(
		sidebarViewOptions{width: 30, height: 10, visible: 5, addKeys: "[a]"},
	)
	require.Contains(t, out, "Press [a] to add.")
}

func TestSidebarStateViewCollectionCursorNeedsFocus(t *testing.T) {
	s := sidebarFixture()
	opts := sidebarViewOptions{width: 30, height: 10, visible: 5}
	require.NotContains(t, s.view(opts), "▸")
	opts.focused = true
	require.Contains(t, s.view(opts), "▸")
}
