package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
)

type startupRequestReader struct {
	requests map[string][]*domain.Request
	history  map[string][]*domain.Execution
}

func (r startupRequestReader) ListExecutionsByRequest(
	_ context.Context,
	requestID string,
	_ int,
) ([]*domain.Execution, error) {
	return r.history[requestID], nil
}

func (r startupRequestReader) GetExecution(
	_ context.Context,
	id string,
) (*domain.Execution, error) {
	for _, executions := range r.history {
		for _, ex := range executions {
			if ex.ID == id {
				return ex, nil
			}
		}
	}
	return nil, errors.New("execution not found")
}

func (r startupRequestReader) GetRequest(_ context.Context, id string) (*domain.Request, error) {
	for _, requests := range r.requests {
		for _, req := range requests {
			if req.ID == id {
				return req, nil
			}
		}
	}
	return nil, errors.New("request not found")
}

func (r startupRequestReader) ListRequests(
	_ context.Context,
	collectionID string,
) ([]*domain.Request, error) {
	return r.requests[collectionID], nil
}

func TestStartupRestoresLastRequest(t *testing.T) {
	first := &domain.Collection{ID: "first", Name: "First"}
	second := &domain.Collection{ID: "second", Name: "Second"}
	last := &domain.Request{
		ID:           "last",
		CollectionID: second.ID,
		Name:         "Last",
		Method:       "GET",
		URL:          "https://last.example",
	}
	reader := startupRequestReader{requests: map[string][]*domain.Request{second.ID: {last}}}
	dir := t.TempDir()
	cfg := config.Default(dir)
	cfg.UI.LastRequestID = last.ID
	m := New(Deps{Reader: reader, Config: cfg, ConfigDir: dir})

	updated, cmd := m.Update(collectionsLoadedMsg{collections: []*domain.Collection{first, second}})
	m = requireModel(t, updated)
	updated, cmd = m.Update(cmd())
	m = requireModel(t, updated)
	updated, _ = m.Update(cmd())
	m = requireModel(t, updated)

	if m.activeRequest == nil || m.activeRequest.ID != last.ID {
		t.Fatalf("active request = %v, want %q", m.activeRequest, last.ID)
	}
	if m.sidebar.colCursor != 1 || m.sidebar.reqCursor != 0 {
		t.Fatalf(
			"sidebar selection = (%d, %d), want (1, 0)",
			m.sidebar.colCursor,
			m.sidebar.reqCursor,
		)
	}
}

func TestStartupSelectsFirstRequestWhenNoRequestWasPersisted(t *testing.T) {
	col := &domain.Collection{ID: "col", Name: "Collection"}
	first := &domain.Request{
		ID:           "first",
		CollectionID: col.ID,
		Name:         "First",
		Method:       "GET",
		URL:          "https://first.example",
	}
	second := &domain.Request{
		ID:           "second",
		CollectionID: col.ID,
		Name:         "Second",
		Method:       "GET",
		URL:          "https://second.example",
	}
	reader := startupRequestReader{requests: map[string][]*domain.Request{col.ID: {first, second}}}
	m := New(Deps{Reader: reader, Config: config.Default(t.TempDir())})

	updated, cmd := m.Update(collectionsLoadedMsg{collections: []*domain.Collection{col}})
	m = requireModel(t, updated)
	updated, _ = m.Update(cmd())
	m = requireModel(t, updated)

	if m.activeRequest == nil || m.activeRequest.ID != first.ID {
		t.Fatalf("active request = %v, want %q", m.activeRequest, first.ID)
	}
}

func TestStartupSelectionLoadsExecutionHistory(t *testing.T) {
	col := &domain.Collection{ID: "col", Name: "Collection"}
	req := &domain.Request{
		ID:           "req",
		CollectionID: col.ID,
		Name:         "Request",
		Method:       "GET",
		URL:          "https://example.com",
	}
	execution := &domain.Execution{ID: "ex", RequestID: req.ID, StatusCode: 200}
	reader := startupRequestReader{
		requests: map[string][]*domain.Request{col.ID: {req}},
		history:  map[string][]*domain.Execution{req.ID: {execution}},
	}
	m := New(Deps{Reader: reader, ExecutionReader: reader, Config: config.Default(t.TempDir())})

	updated, cmd := m.Update(collectionsLoadedMsg{collections: []*domain.Collection{col}})
	m = requireModel(t, updated)
	updated, cmd = m.Update(cmd())
	m = requireModel(t, updated)
	updated, cmd = m.Update(cmd())
	m = requireModel(t, updated)
	if cmd != nil {
		updated, _ = m.Update(cmd())
		m = requireModel(t, updated)
	}

	if len(m.response.executions) != 1 || m.response.executions[0].ID != execution.ID {
		t.Fatalf("startup execution history = %#v, want %q", m.response.executions, execution.ID)
	}
}

func TestRequestPaneShowsGettingStartedMessageWithoutRequests(t *testing.T) {
	m := New(Deps{Config: config.Default(t.TempDir())})
	m.width, m.height = 100, 30
	if got := m.viewRequestPane(100, 30); !strings.Contains(got, "Get started") {
		t.Fatalf("request pane = %q, want getting-started guidance", got)
	}
}

func TestStartupShowsConfigWarningInStatusBar(t *testing.T) {
	cfg := config.Default(t.TempDir())
	m := New(Deps{
		Config:         cfg,
		ConfigDir:      t.TempDir(),
		ConfigWarnings: []string{`/x/config.toml: unknown setting "ui.themee" is ignored`},
	})
	if !strings.Contains(m.statusErr, `unknown setting "ui.themee"`) {
		t.Fatalf("status = %q, want the config warning", m.statusErr)
	}
}
