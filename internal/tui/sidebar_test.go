package tui

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

// sidebarFixture has two collections; the first is expanded with two requests.
func sidebarFixture() sidebarState {
	reqs := []*domain.Request{{ID: "r1", CollectionID: "a"}, {ID: "r2", CollectionID: "a"}}
	return sidebarState{
		collections:        []*domain.Collection{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}},
		expanded:           map[string]bool{"a": true},
		requests:           reqs,
		reqCursor:          -1,
		collectionRequests: map[string][]*domain.Request{"a": reqs},
	}
}

func TestSidebarStateRowFromCursorStopsAtBothEnds(t *testing.T) {
	s := sidebarFixture()
	_, ok := s.rowFromCursor(-1)
	require.False(t, ok, "above the first row")

	row, ok := s.rowFromCursor(1)
	require.True(t, ok)
	require.Equal(t, sidebarRow{kind: sidebarRequestRow, colIndex: 0, reqIndex: 0, depth: 1}, row)

	s.colCursor = len(s.collections) // scratch section, the last row
	_, ok = s.rowFromCursor(1)
	require.False(t, ok, "below the last row")
}

func TestSidebarStateCursorRequest(t *testing.T) {
	s := sidebarFixture()
	_, ok := s.cursorRequest()
	require.False(t, ok, "cursor on a collection row")

	s.reqCursor = 1
	req, ok := s.cursorRequest()
	require.True(t, ok)
	require.Equal(t, "r2", req.ID)

	s.reqCursor = 2
	_, ok = s.cursorRequest()
	require.False(t, ok, "cursor past the loaded requests")
}

func TestSidebarStateSelectInitialRequest(t *testing.T) {
	for _, tc := range []struct {
		name, lastID string
		requests     []*domain.Request
		want         int
	}{
		{"remembered request", "r2", sidebarFixture().requests, 1},
		{"unknown request falls back to the first", "gone", sidebarFixture().requests, 0},
		{"nothing remembered", "", sidebarFixture().requests, 0},
		{"no requests", "r2", nil, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sidebarFixture()
			s.initialSelectionPending = true
			s.requests = tc.requests
			s = s.selectInitialRequest(tc.lastID)
			require.Equal(t, tc.want, s.reqCursor)
			require.False(t, s.initialSelectionPending)
		})
	}
}

func TestSidebarStateSetRequestsOnlyChangesCurrentForActiveCollection(t *testing.T) {
	s := sidebarFixture()
	other := []*domain.Request{{ID: "r3", CollectionID: "b"}}

	s = s.setRequests("b", other)
	require.Equal(t, other, s.collectionRequests["b"])
	require.Len(t, s.requests, 2, "cursor is in a, so its requests stay current")

	s = s.setRequests("a", nil)
	require.Empty(t, s.requests)
}

func TestSidebarStateOpenAndCloseCollection(t *testing.T) {
	s := sidebarFixture()
	s.reqCursor = 1

	s = s.closeCollection("a")
	require.False(t, s.expanded["a"])
	require.NotContains(t, s.collectionRequests, "a", "reopening reloads the requests")
	require.Equal(t, -1, s.reqCursor)

	s = s.openCollection(len(s.collections))
	require.True(t, s.expanded[""], "the index past the last collection is the scratch section")
	require.Empty(t, s.activeCollectionID())
}
