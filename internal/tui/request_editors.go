package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/format"
)

func requestContentType(req *domain.Request) string {
	if req == nil {
		return ""
	}
	for _, pair := range parseHeadersJSON(req.Headers) {
		if strings.EqualFold(strings.TrimSpace(pair.Key), headerContentType) {
			return strings.TrimSpace(pair.Value)
		}
	}
	return ""
}

func (m Model) clearStatus() Model {
	return m.status("", "")
}

func (m Model) beginURLEdit() (Model, tea.Cmd) {
	m = m.leavePastRun()
	m.preEditURL = m.urlInput.Value()
	m.activeField = urlField
	m.urlInput.Focus()
	return m, textinput.Blink
}

func (m Model) beginBodyEdit() Model {
	m = m.leavePastRun()
	if m.activeRequest == nil {
		return m.status("error", "Select a request first")
	}
	if bodyType := requestBodyType(m.activeRequest); bodyType == domain.BodyTypeFormURLEncoded ||
		bodyType == domain.BodyTypeMultipart {
		return m.beginBodyFormEdit()
	}
	text := m.activeRequest.Body
	if requestBodyType(m.activeRequest) == domain.BodyTypeGraphQL {
		graphQL, err := domain.ParseGraphQLBody(m.activeRequest.Body)
		if err != nil {
			return m.status(
				"error",
				"This request's stored GraphQL body is not valid; refusing to edit and overwrite it",
			)
		}
		text = domain.GraphQLEditorText(graphQL)
	}
	m.preEditBody = text
	m.bodyTextarea.SetValue(text)
	m.bodyTextarea.Focus()
	m.bodySelection.Collapse(0)
	m.activeField = bodyField
	m = m.clearStatus()
	return m.resizeBodyTextarea()
}

func (m Model) beginAuthEdit() Model {
	m = m.leavePastRun()
	if m.activeRequest == nil {
		return m.status("error", "Select a request first")
	}
	m.authEditor = newAuthEditor(m.activeRequest)
	m.styleInputs()
	m.activeField = authField
	return m.clearStatus()
}

func (m Model) beginHeadersEdit() Model {
	m = m.leavePastRun()
	if m.activeRequest == nil {
		return m.status("error", "Select a request first")
	}
	if !headersJSONValid(m.activeRequest.Headers) {
		// parseHeadersJSON would return nothing, the editor would look empty,
		// and saving it would replace the stored headers with {}.
		return m.status("error",
			"This request's stored headers are not valid JSON; refusing to edit and overwrite them")
	}
	m.headerPairs = parseHeadersJSON(m.activeRequest.Headers)
	m.headerCursor = 0
	m.headerEditing = false
	m.cookieEditing = false
	m.activeField = headersField
	return m.clearStatus()
}

func (m Model) beginHeaderPairEdit(pair headerPair) (Model, tea.Cmd) {
	m.headerEditing = true
	m.headerKeyInput.SetValue(pair.Key)
	m.headerValueInput.SetValue(pair.Value)
	m.headerKeyInput.Focus()
	m.headerValueInput.Blur()
	return m, textinput.Blink
}

func (m Model) finishHeaderPairEdit() Model {
	if m.headerCursor < len(m.headerPairs) {
		prev := m.headerPairs[m.headerCursor]
		key := m.headerKeyInput.Value()
		if m.activeField == pathField {
			// A path placeholder's name comes from the URL and cannot be renamed here.
			key = prev.Key
		}
		m.headerPairs[m.headerCursor] = headerPair{
			Key:      key,
			Value:    m.headerValueInput.Value(),
			Disabled: prev.Disabled,
			raw:      prev.raw,
		}
	}
	m.headerEditing = false
	m.headerKeyInput.Blur()
	m.headerValueInput.Blur()
	if m.activeField == paramsField {
		m = m.syncParamsURL()
	}
	return m
}

func (m Model) cancelActiveFieldEdit() Model {
	switch m.activeField {
	case urlField:
		m.activeField = noneField
		m.urlInput.SetValue(m.preEditURL)
		m.urlInput.Blur()
		m.urlSelection.Collapse(0)
	case methodField:
		m.activeField = noneField
		m.methodInput.Blur()
		m.methodSelection.Collapse(0)
	case bodyField:
		m.activeField = noneField
		m.bodyTextarea.Blur()
		m.bodyTextarea.SetValue(m.preEditBody)
		m.bodySelection.Collapse(0)
	case authField:
		m.activeField = noneField
		m.authEditor = authEditor{}
	case optionsField:
		m.activeField = noneField
		m.optionsEditor.endEdit()
		m.optionsEditor = optionsEditor{}
	case extractField:
		m.activeField = noneField
		m.extract = extractEditor{}
	case scriptField:
		m.activeField = noneField
		m.scripts = scriptEditor{}
	case assertField:
		m.activeField = noneField
		m.assert = assertEditor{}
	case headersField, paramsField, pathField, bodyFormField:
		if m.activeField == paramsField {
			m.urlInput.SetValue(m.preEditURL)
		}
		m.activeField = noneField
		m.headerPairs = nil
		m.headerEditing = false
		m.cookieEditing = false
		m.headerKeyInput.Blur()
		m.headerValueInput.Blur()
		m.headerKeySelection.Collapse(0)
		m.headerValueSelection.Collapse(0)
	}
	return m
}

// cycleMethod advances the HTTP method using the provided cycler and persists
// the change to the active request. Returns a save command when there is a
// saved active request to update.
func (m Model) cycleMethod(cycle func(string) string) (Model, tea.Cmd) {
	m.method = cycle(m.method)
	if m.activeRequest == nil {
		return m, nil
	}
	m.activeRequest.Method = m.method
	return m, saveRequestCmd(m.ctx, m.writer, m.reader, m.activeRequest)
}

// finishURLEdit commits the edited URL to the active request and persists it.
// Returns a save command when there is a saved active request to update.
func (m Model) finishURLEdit() (Model, tea.Cmd) {
	m.activeField = noneField
	m.urlInput.Blur()
	m.urlSelection.Collapse(0)
	if m.activeRequest == nil {
		return m, nil
	}
	m.activeRequest.URL = strings.TrimSpace(m.urlInput.Value())
	return m, saveRequestCmd(m.ctx, m.writer, m.reader, m.activeRequest)
}

func (m Model) finishBodyEdit() Model {
	body := m.bodyTextarea.Value()
	statusMsg := "Body updated"

	if requestBodyType(m.activeRequest) == domain.BodyTypeGraphQL {
		// The editor text is the query and variables; store them as the body.
		stored, err := domain.MarshalGraphQLBody(domain.GraphQLFromEditorText(body))
		if err != nil {
			return m.status("error", "Could not save GraphQL body: "+err.Error())
		}
		m.activeRequest.Body = stored
		m.bodyTextarea.Blur()
		m.activeField = noneField
		return m.status("success", statusMsg)
	}

	// Format JSON if enabled and the body is valid JSON.
	if m.cfg.Format.JSONOnSave {
		if formatted, changed := format.FormatJSONIfValid(body); changed {
			body = formatted
			statusMsg = "Body updated (JSON formatted)"
		}
	}

	m.activeRequest.Body = body
	m.bodyTextarea.Blur()
	m.activeField = noneField
	return m.status("success", statusMsg)
}

func (m Model) finishAuthEdit() Model {
	m.activeRequest.AuthType = m.authEditor.authType
	if m.authEditor.authType == domain.AuthTypeNone {
		m.activeRequest.AuthConfig = "{}"
	} else {
		m.activeRequest.AuthConfig = marshalAuthConfig(m.authEditor.config())
	}
	m.activeField = noneField
	m.authEditor = authEditor{}
	return m.status("success", "Auth updated")
}

// toggleRequestEnabled flips whether the selected request is disabled and
// persists the change. The request is picked the same way delete picks it: the
// sidebar selection when the sidebar has focus, otherwise the active request.
// A disabled request stays in its collection but is dimmed and refused by
// `quark run` and scheduled runs.
func (m Model) toggleRequestEnabled() (Model, tea.Cmd) {
	var req *domain.Request
	if m.focus == sidebarPane && m.sidebar.reqCursor >= 0 {
		colID := m.activeCollectionID()
		if requests := m.sidebar.collectionRequests[colID]; m.sidebar.reqCursor < len(requests) {
			req = requests[m.sidebar.reqCursor]
		}
	} else {
		req = m.activeRequest
	}
	if req == nil || req.ID == "" {
		return m.status("error", "Select a saved request first"), nil
	}
	if m.writer == nil {
		return m.status("error", "Cannot save: no store is open"), nil
	}
	req.Disabled = !req.Disabled
	state := "enabled"
	if req.Disabled {
		state = "disabled"
	}
	if m.activeRequest != nil && m.activeRequest.ID == req.ID {
		m.activeRequest.Disabled = req.Disabled
	}
	snapshot := *req
	return m.status("success", fmt.Sprintf("Request %q %s", req.Name, state)),
		saveRequestCmd(m.ctx, m.writer, m.reader, &snapshot)
}

// selectedStoredRequest returns the saved request the user is acting on: the
// sidebar selection when the sidebar has focus, otherwise the active request.
func (m Model) selectedStoredRequest() *domain.Request {
	if m.focus == sidebarPane && m.sidebar.reqCursor >= 0 {
		colID := m.activeCollectionID()
		if requests := m.sidebar.collectionRequests[colID]; m.sidebar.reqCursor < len(requests) {
			return requests[m.sidebar.reqCursor]
		}
		return nil
	}
	return m.activeRequest
}

// duplicateRequest saves a copy of src under the next free name in its
// collection ("<name> copy", "<name> copy 2", ...) with a new ID. Method, URL,
// headers, auth, body and the disabled flag are copied as stored. The copy
// becomes the active request. Names are checked against the requests loaded
// for the collection; the store's unique name constraint is the backstop.
func (m Model) duplicateRequest(src *domain.Request) (Model, tea.Cmd) {
	if m.writer == nil {
		return m.status("error", "Cannot save: no store is open"), nil
	}
	taken := make(map[string]bool)
	for _, r := range m.sidebar.collectionRequests[src.CollectionID] {
		if r != nil {
			taken[r.Name] = true
		}
	}
	copied := *src
	copied.ID = uuid.NewString()
	copied.Name = domain.CopyName(src.Name, func(name string) bool { return taken[name] })
	copied.CreatedAt = time.Time{}
	copied.UpdatedAt = time.Time{}
	// selectRequest also returns a history load. A new request has no history,
	// so that load is not needed.
	m, _ = m.selectRequest(&copied)
	saved := copied
	return m.status("success", fmt.Sprintf("Duplicated as %q", copied.Name)),
		saveRequestCmd(m.ctx, m.writer, m.reader, &saved)
}

// collectionNamed returns the collection with exactly this name, or nil.
func (m Model) collectionNamed(name string) *domain.Collection {
	for _, col := range m.sidebar.collections {
		if col != nil && col.Name == name {
			return col
		}
	}
	return nil
}
