package tui

import (
	"sort"

	"github.com/crazy-vedic/quark/internal/domain"
)

// sidebarState is the collection tree the sidebar shows: the loaded collections,
// which ones are expanded, the cached requests per collection, and the cursor and
// scroll offset. Model holds one as m.sidebar.
type sidebarState struct {
	collections []*domain.Collection
	colCursor   int
	expanded    map[string]bool // collectionID → expanded
	requests    []*domain.Request
	reqCursor   int
	offset      int // BUG-011: scroll offset for long collection lists
	// collectionRequests stores loaded requests for all expanded collections.
	// Key is collection ID; value is the list of requests.
	collectionRequests      map[string][]*domain.Request
	initialSelectionPending bool
}

// selectedCollection returns the collection currently under the cursor, or nil.
func (s sidebarState) selectedCollection() *domain.Collection {
	if len(s.collections) == 0 || s.colCursor >= len(s.collections) {
		return nil
	}
	return s.collections[s.colCursor]
}

// activeCollectionID returns the ID of the collection under the cursor. It is
// empty when there are no collections and on the scratch section.
func (s sidebarState) activeCollectionID() string {
	if s.colCursor >= len(s.collections) {
		return ""
	}
	return s.collections[s.colCursor].ID
}

// cursorRequest returns the request under the cursor. ok is false when the
// cursor is on a collection row or past the loaded requests.
func (s sidebarState) cursorRequest() (req *domain.Request, ok bool) {
	reqs := s.collectionRequests[s.activeCollectionID()]
	if s.reqCursor < 0 || s.reqCursor >= len(reqs) {
		return nil, false
	}
	return reqs[s.reqCursor], true
}

// collectionIndex returns the position of the collection with this ID.
func (s sidebarState) collectionIndex(id string) (int, bool) {
	for idx, col := range s.collections {
		if col != nil && col.ID == id {
			return idx, true
		}
	}
	return 0, false
}

// setCollections replaces the collections and puts the cursor on the first one.
func (s sidebarState) setCollections(collections []*domain.Collection) sidebarState {
	s.collections = orderCollectionsTree(collections)
	s.colCursor = 0
	s.reqCursor = -1
	return s
}

// setRequests caches the requests of a collection. When the cursor is in that
// collection, they also become the current requests.
func (s sidebarState) setRequests(collectionID string, requests []*domain.Request) sidebarState {
	s.collectionRequests[collectionID] = requests
	if s.activeCollectionID() == collectionID {
		s.requests = requests
	}
	return s
}

// selectInitialRequest makes the one-time startup selection in the current
// collection: the request with ID lastID, or else the first one. With no
// requests the cursor stays on the collection.
func (s sidebarState) selectInitialRequest(lastID string) sidebarState {
	s.initialSelectionPending = false
	if len(s.requests) == 0 {
		return s
	}
	s.reqCursor = 0
	if lastID == "" {
		return s
	}
	for idx, req := range s.requests {
		if req != nil && req.ID == lastID {
			s.reqCursor = idx
			break
		}
	}
	return s
}

// openCollection puts the cursor on the collection row at colIndex and expands
// it. The index just past the last collection is the scratch section.
func (s sidebarState) openCollection(colIndex int) sidebarState {
	s.colCursor = colIndex
	s.reqCursor = -1
	colID, _ := s.collection(colIndex)
	s.expanded[colID] = true
	return s
}

// closeCollection collapses one collection and drops its cached requests, so
// expanding it again reloads them. Its descendants keep their expanded state.
func (s sidebarState) closeCollection(collectionID string) sidebarState {
	s.expanded[collectionID] = false
	delete(s.collectionRequests, collectionID)
	s.reqCursor = -1
	return s
}

type sidebarRowKind int

const (
	sidebarCollectionRow sidebarRowKind = iota
	sidebarRequestRow
)

type sidebarRow struct {
	kind     sidebarRowKind
	colIndex int
	reqIndex int
	depth    int
}

func (s sidebarState) buildRows() ([]sidebarRow, int) {
	rows := make([]sidebarRow, 0, len(s.collections))
	selectedRow := 0
	children := make(map[string][]int, len(s.collections))
	byID := make(map[string]*domain.Collection, len(s.collections))
	roots := make([]int, 0, len(s.collections))
	for i, col := range s.collections {
		if col != nil {
			byID[col.ID] = col
		}
		if col == nil || col.ParentID == "" {
			roots = append(roots, i)
			continue
		}
		children[col.ParentID] = append(children[col.ParentID], i)
	}
	byName := func(indices []int) {
		sort.SliceStable(indices, func(i, j int) bool {
			return s.collections[indices[i]].Name < s.collections[indices[j]].Name
		})
	}
	byName(roots)
	for _, indices := range children {
		byName(indices)
	}
	var appendCollection func(int, int, map[int]bool)
	appendCollection = func(colIdx, depth int, visiting map[int]bool) {
		if colIdx < 0 || colIdx >= len(s.collections) || visiting[colIdx] {
			return
		}
		visiting[colIdx] = true
		col := s.collections[colIdx]
		rows = append(
			rows,
			sidebarRow{kind: sidebarCollectionRow, colIndex: colIdx, reqIndex: -1, depth: depth},
		)
		if s.colCursor == colIdx && s.reqCursor == -1 {
			selectedRow = len(rows) - 1
		}
		if s.expanded[col.ID] {
			reqs := s.collectionRequests[col.ID]
			for reqIdx := range reqs {
				rows = append(
					rows,
					sidebarRow{
						kind:     sidebarRequestRow,
						colIndex: colIdx,
						reqIndex: reqIdx,
						depth:    depth + 1,
					},
				)
				if s.colCursor == colIdx && s.reqCursor == reqIdx {
					selectedRow = len(rows) - 1
				}
			}
			for _, childIdx := range children[col.ID] {
				appendCollection(childIdx, depth+1, visiting)
			}
		}
		delete(visiting, colIdx)
	}
	for _, colIdx := range roots {
		appendCollection(colIdx, 0, make(map[int]bool))
	}
	// Broken or cyclic parent references should remain visible instead of being
	// silently dropped from the sidebar. Legitimate descendants hidden by a
	// collapsed ancestor are deliberately excluded from this fallback.
	for colIdx := range s.collections {
		// A valid child whose parent is collapsed is intentionally absent from
		// rows; it must not be re-added by the malformed-tree fallback below.
		parentExists := false
		if s.collections[colIdx] != nil && s.collections[colIdx].ParentID != "" {
			for _, parent := range s.collections {
				if parent != nil && parent.ID == s.collections[colIdx].ParentID {
					parentExists = true
					break
				}
			}
		}
		if parentExists {
			continue
		}
		found := false
		for _, row := range rows {
			if row.kind == sidebarCollectionRow && row.colIndex == colIdx {
				found = true
				break
			}
		}
		if !found && hasBrokenOrCyclicCollectionAncestry(s.collections[colIdx], byID) {
			appendCollection(colIdx, 0, make(map[int]bool))
		}
	}

	// The scratch section lists requests that belong to no collection. It sits
	// after the tree, at the index just past the last collection, and its
	// requests are cached under the empty collection ID.
	scratchIdx := len(s.collections)
	rows = append(rows, sidebarRow{kind: sidebarCollectionRow, colIndex: scratchIdx, reqIndex: -1})
	if s.colCursor == scratchIdx && s.reqCursor == -1 {
		selectedRow = len(rows) - 1
	}
	if s.expanded[""] {
		for reqIdx := range s.collectionRequests[""] {
			rows = append(rows, sidebarRow{
				kind:     sidebarRequestRow,
				colIndex: scratchIdx,
				reqIndex: reqIdx,
				depth:    1,
			})
			if s.colCursor == scratchIdx && s.reqCursor == reqIdx {
				selectedRow = len(rows) - 1
			}
		}
	}
	return rows, selectedRow
}

// scratchSectionName labels the sidebar section of scratch requests.
const scratchSectionName = "Scratch"

// collection returns the ID and display name behind a sidebar collection row.
// The scratch section, at index len(s.collections), has the empty ID.
func (s sidebarState) collection(colIndex int) (id, name string) {
	if colIndex >= 0 && colIndex < len(s.collections) && s.collections[colIndex] != nil {
		return s.collections[colIndex].ID, s.collections[colIndex].Name
	}
	return "", scratchSectionName
}

// collapseSubtree closes a collection and all of its descendants.
// Descendants may be hidden while their parent is collapsed, so walking the
// collection tree rather than only the visible rows is intentional. Request
// data remains cached so reopening a collection does not require a reload.
func (s sidebarState) collapseSubtree(collectionID string) {
	children := make(map[string][]string, len(s.collections))
	for _, col := range s.collections {
		if col != nil && col.ParentID != "" {
			children[col.ParentID] = append(children[col.ParentID], col.ID)
		}
	}

	stack := []string{collectionID}
	seen := make(map[string]bool)
	for len(stack) > 0 {
		last := len(stack) - 1
		id := stack[last]
		stack = stack[:last]
		if seen[id] {
			continue
		}
		seen[id] = true
		s.expanded[id] = false
		stack = append(stack, children[id]...)
	}
}

// window returns every row, and the range [start, end) of them that is on screen
// when visible rows fit.
func (s sidebarState) window(visible int) (rows []sidebarRow, start, end int) {
	rows, _ = s.buildRows()
	start = min(s.offset, max(0, len(rows)-visible))
	end = min(len(rows), start+visible)
	return rows, start, end
}

// rowFromCursor returns the visible row delta rows away from the cursor. ok is
// false when that is past either end of the tree.
func (s sidebarState) rowFromCursor(delta int) (row sidebarRow, ok bool) {
	rows, selected := s.buildRows()
	target := selected + delta
	if target < 0 || target >= len(rows) {
		return sidebarRow{}, false
	}
	return rows[target], true
}

// selectRow moves the cursor onto row and reloads the cached requests of its collection.
func (s sidebarState) selectRow(row sidebarRow) sidebarState {
	s.colCursor = row.colIndex
	s.reqCursor = -1
	if row.kind == sidebarRequestRow {
		s.reqCursor = row.reqIndex
	}
	if row.colIndex >= 0 && row.colIndex <= len(s.collections) {
		colID, _ := s.collection(row.colIndex)
		s.requests = s.collectionRequests[colID]
	}
	return s
}
