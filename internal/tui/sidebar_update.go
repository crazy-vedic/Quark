package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/crazy-vedic/quark/internal/keybindings"
)

// This file connects sidebarState to the rest of Model: the messages and
// actions that change the sidebar, plus the steps that need the layout, the
// store or another pane.

func (m Model) handleCollectionsLoaded(msg collectionsLoadedMsg) (tea.Model, tea.Cmd) {
	// Collections (and their environments) may have changed underneath
	// the cached status-bar env name, e.g. after an import.
	m.envNameCache.invalidate()
	// Remember the selection so a reload (add, rename, delete, import)
	// does not throw the user back to the top of the sidebar.
	previousID := m.activeCollectionID()
	known := m.sidebar.collections
	m.sidebar = m.sidebar.setCollections(msg.collections)
	m, closeCmd := m.closeTabsOfDeletedCollections(known)
	next, cmd := m.reloadAfterCollections(previousID)
	return next, tea.Batch(closeCmd, cmd)
}

// reloadAfterCollections puts the cursor back on the collection it was on, or
// makes the startup selection.
func (m Model) reloadAfterCollections(previousID string) (Model, tea.Cmd) {
	// If we're in import mode with no collection set, use the first collection.
	if m.mode == importMode && m.curlImport.colID == "" && len(m.sidebar.collections) > 0 {
		m.curlImport.colID = m.sidebar.collections[0].ID
	}
	if previousID != "" {
		if idx, ok := m.sidebar.collectionIndex(previousID); ok {
			m.sidebar.colCursor = idx
			if m.reader == nil {
				return m, nil
			}
			// Refresh its requests; leave its expanded state as it was.
			return m, loadRequestsCmd(m.ctx, m.reader, previousID)
		}
	}
	if m.tabsToRestore() {
		return m.beginTabRestore()
	}
	return m.openStartupCollection()
}

// openStartupCollection expands the collection of the last request, or else
// the first collection.
func (m Model) openStartupCollection() (Model, tea.Cmd) {
	if m.cfg.UI.LastRequestID != "" && m.reader != nil {
		return m, loadLastRequestCmd(m.ctx, m.reader, m.cfg.UI.LastRequestID)
	}
	return m.openFirstCollection()
}

func (m Model) handleLastRequestLoaded(msg lastRequestLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.request != nil {
		if idx, ok := m.sidebar.collectionIndex(msg.request.CollectionID); ok {
			m.sidebar = m.sidebar.openCollection(idx)
			return m, loadRequestsCmd(m.ctx, m.reader, msg.request.CollectionID)
		}
	}
	// The remembered request may have been deleted. Start from the first
	// visible collection and let requestsLoadedMsg choose its first request.
	m.cfg.UI.LastRequestID = ""
	return m.openFirstCollection()
}

// openFirstCollection expands the first collection and loads its requests. The
// cursor stays where it is.
func (m Model) openFirstCollection() (Model, tea.Cmd) {
	if len(m.sidebar.collections) == 0 || m.reader == nil {
		return m, nil
	}
	id := m.sidebar.collections[0].ID
	m.sidebar.expanded[id] = true
	return m, loadRequestsCmd(m.ctx, m.reader, id)
}

func (m Model) handleRequestMoved(msg requestMovedMsg) (tea.Model, tea.Cmd) {
	m.sidebar = m.sidebar.setRequests(msg.from, msg.fromRequests)
	m.sidebar = m.sidebar.setRequests(msg.to, msg.toRequests)
	m.sidebar.reqCursor = -1
	m = m.moveTabRequest(msg.requestID, msg.to)
	return m.status("success", fmt.Sprintf("Moved %q to %s", msg.name, msg.toLabel)), nil
}

func (m Model) handleRequestsLoaded(msg requestsLoadedMsg) (tea.Model, tea.Cmd) {
	m.sidebar = m.sidebar.setRequests(msg.collectionID, msg.requests)
	m, closeCmd := m.closeTabOfDeletedRequest(msg.deletedID)
	m = m.refreshTabRequests(msg.requests)
	var historyCmd tea.Cmd
	if m.activeCollectionID() == msg.collectionID {
		if m.sidebar.initialSelectionPending {
			m.sidebar = m.sidebar.selectInitialRequest(m.cfg.UI.LastRequestID)
			// Restored tabs already show the last request.
			if req, ok := m.sidebar.cursorRequest(); ok && !m.tabs.restored {
				m, historyCmd = m.selectRequest(req)
			}
		}
		// The list of one collection says nothing about requests of another.
		if m.activeRequest != nil && m.activeRequest.CollectionID == msg.collectionID {
			found := false
			for _, req := range msg.requests {
				if req.ID == m.activeRequest.ID {
					found = true
					break
				}
			}
			if !found {
				m, _ = m.selectRequest(nil)
			}
		}
	}
	// Also try to load persisted active env for this collection.
	if m.activeEnvStore != nil {
		return m, tea.Batch(
			closeCmd,
			historyCmd,
			loadActiveEnvCmd(m.ctx, m.activeEnvStore, msg.collectionID),
		)
	}
	return m, tea.Batch(closeCmd, historyCmd)
}

// handleSidebarAction is the action-based version of handleSidebarKey.
func (m Model) handleSidebarAction(action string) (tea.Model, tea.Cmd) {
	switch action {
	case keybindings.ActionDeleteRequest,
		keybindings.ActionDuplicateRequest,
		keybindings.ActionToggleRequest,
		keybindings.ActionMoveRequest:
		return m.handleRequestAction(action)
	case "cursor_down":
		return m.sidebarDown()
	case "cursor_up":
		return m.sidebarUp()
	case "expand":
		colID := m.activeCollectionID()
		if colID == "" {
			return m, nil
		}
		if m.sidebar.expanded[colID] {
			// If a request is selected, load it and shift focus.
			if req, ok := m.sidebar.cursorRequest(); ok {
				m.sidebar.requests = m.sidebar.collectionRequests[colID]
				m.focus = requestPane
				return m.selectRequest(req)
			}
			// Otherwise toggle expand/collapse.
			m.sidebar = m.sidebar.closeCollection(colID)
			return m, nil
		}
		m.sidebar.expanded[colID] = true
		if m.reader != nil {
			return m, loadRequestsCmd(m.ctx, m.reader, colID)
		}
		return m, nil
	case "collapse":
		colID := m.activeCollectionID()
		if colID != "" {
			m.sidebar.collapseSubtree(colID)
			m.sidebar.reqCursor = -1
			m = m.deselectOnCollapse()
		}
		return m, nil
	case "add":
		return m.enterCollectionPrompt(promptAdd, "")
	case "add_request":
		if len(m.sidebar.collections) > 0 && m.sidebar.colCursor == len(m.sidebar.collections) {
			// The scratch section: the new request belongs to no collection.
			// With no collections at all, 'a' keeps asking for a collection.
			m.sidebar.expanded[""] = true
			return m.enterCollectionPrompt(promptAddRequest, "")
		}
		colID := m.activeCollectionID()
		if colID == "" {
			return m.status("error", "Select a collection first"), nil
		}
		return m.enterCollectionPrompt(promptAddRequest, colID)
	case deleteToken:
		colID := m.activeCollectionID()
		if colID == "" {
			return m.status("error", "Select a collection first"), nil
		}
		return m.enterCollectionPrompt(promptDeleteConfirm, colID)
	case actionRename:
		colID := m.activeCollectionID()
		if colID == "" {
			return m.status("error", "Select a collection first"), nil
		}
		return m.enterCollectionPrompt(promptRename, colID)
	case keybindings.ActionImportPostman:
		return m.openPostmanImportModal(), textinput.Blink
	case keybindings.ActionImportOpenAPI:
		return m.openOpenAPIImportModal(), textinput.Blink
	case keybindings.ActionSidebarCollectionSettings:
		return m.openCollectionSettings(), nil
	}
	return m, nil
}

// sidebarDown moves cursor down through the full sidebar tree.
// Navigation goes: collection → (if expanded) its requests → next collection.
func (m Model) sidebarDown() (tea.Model, tea.Cmd) {
	return m.moveSidebarCursor(1), nil
}

// sidebarUp moves cursor up through the full sidebar tree.
// Navigation goes: request → previous request (or collection) → previous collection's last request.
func (m Model) sidebarUp() (tea.Model, tea.Cmd) {
	return m.moveSidebarCursor(-1), nil
}

// moveSidebarCursor moves the cursor by delta rows and keeps it on screen. At
// either end of the tree it does nothing, including to the scroll offset.
func (m Model) moveSidebarCursor(delta int) Model {
	row, ok := m.sidebar.rowFromCursor(delta)
	if !ok {
		return m
	}
	return m.selectSidebarRow(row)
}

func (m Model) selectSidebarRow(row sidebarRow) Model {
	m.sidebar = m.sidebar.selectRow(row)
	return m.ensureSidebarCollectionVisible()
}

func (m Model) ensureSidebarCollectionVisible() Model {
	rows, selectedRow := m.sidebar.buildRows()
	m.sidebar.offset = adjustListViewport(listViewport{
		Scroll:      m.sidebar.offset,
		SelectedRow: selectedRow,
		TotalRows:   len(rows),
		VisibleRows: m.sidebarVisible(),
	})
	return m
}
