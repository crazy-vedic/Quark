package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSidebarStateHitAtMatchesRowPos checks that a click on a row's reported
// position lands on that row at every scroll offset.
func TestSidebarStateHitAtMatchesRowPos(t *testing.T) {
	s := sidebarFixture() // rows: A, r1, r2, B, Scratch
	const visible = 2
	for s.offset = 0; s.offset <= 3; s.offset++ {
		_, start, end := s.window(visible)
		for idx := start; idx < end; idx++ {
			x, y, ok := s.rowPos(idx, visible)
			require.True(t, ok)
			hit, ok := s.hitAt(x, y, visible)
			require.True(t, ok)
			require.Equal(t, idx, hit.rowIndex, "offset %d", s.offset)
		}
	}
}

func TestSidebarStateHitAtIndicatorsAndDisclosure(t *testing.T) {
	s := sidebarFixture()
	s.offset = 1
	kindAt := func(x, y int) sidebarListHitKind {
		hit, ok := s.hitAt(x, y, 2)
		require.True(t, ok)
		return hit.kind
	}
	require.Equal(t, sidebarListHitTitle, kindAt(5, 0))
	require.Equal(t, sidebarListHitMoreAbove, kindAt(5, 1))
	require.Equal(t, sidebarListHitRequest, kindAt(5, 2))
	require.Equal(t, sidebarListHitMoreBelow, kindAt(5, 4))
	_, ok := s.hitAt(5, 5, 2)
	require.False(t, ok, "below the list")

	s.offset = 0
	require.Equal(t, sidebarListHitCollectionDisclosure, kindAt(sidebarDisclosureStartX, 1))
	require.Equal(t, sidebarListHitCollection, kindAt(sidebarDisclosureEndX+1, 1))
}

func TestSidebarStateScrollByStopsAtBothEnds(t *testing.T) {
	s := sidebarFixture() // five rows
	require.Equal(t, 0, s.scrollBy(-1, 2).offset)
	require.Equal(t, 1, s.scrollBy(1, 2).offset)
	s.offset = 3
	require.Equal(t, 3, s.scrollBy(1, 2).offset)
}
