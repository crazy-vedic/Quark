package tui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/updates"
)

// historyReader serves history entries without bodies from the list and with
// bodies from GetExecution, like the SQLite store.
type historyReader struct {
	entries []*domain.Execution
	listErr error
	getErr  error
	limit   int
	gets    []string
}

func (r *historyReader) ListExecutionsByRequest(
	_ context.Context, requestID string, limit int,
) ([]*domain.Execution, error) {
	r.limit = limit
	if r.listErr != nil {
		return nil, r.listErr
	}
	var out []*domain.Execution
	for _, ex := range r.entries {
		if ex.RequestID == requestID {
			cp := *ex
			cp.ResponseBody = ""
			cp.BodyOmitted = true
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *historyReader) GetExecution(_ context.Context, id string) (*domain.Execution, error) {
	r.gets = append(r.gets, id)
	if r.getErr != nil {
		return nil, r.getErr
	}
	for _, ex := range r.entries {
		if ex.ID == id {
			cp := *ex
			return &cp, nil
		}
	}
	return nil, errors.New("not found")
}

func historyTestEntries() []*domain.Execution {
	now := time.Now()
	return []*domain.Execution{
		{
			ID:           "new",
			RequestID:    "req-1",
			StatusCode:   200,
			ResponseBody: "newest body",
			CompletedAt:  now,
		},
		{
			ID: "old", RequestID: "req-1", StatusCode: 500, ResponseBody: "older body",
			CompletedAt: now.Add(-time.Minute),
		},
	}
}

func historyModel(reader *historyReader) Model {
	m := New(Deps{Config: config.Default(""), ExecutionReader: reader})
	m.activeRequest = &domain.Request{ID: "req-1"}
	return m
}

func TestLoadExecutionHistoryCmd_LoadsOnlyNewestBody(t *testing.T) {
	reader := &historyReader{entries: historyTestEntries()}
	msg := loadExecutionHistoryCmd(context.Background(), reader, "req-1")()

	loaded, ok := msg.(executionHistoryLoadedMsg)
	require.True(t, ok)
	require.Len(t, loaded.executions, 2)
	assert.Equal(t, historyListLimit, reader.limit)
	assert.Equal(t, []string{"new"}, reader.gets)
	assert.False(t, loaded.executions[0].BodyOmitted)
	assert.Equal(t, "newest body", loaded.executions[0].ResponseBody)
	assert.True(t, loaded.executions[1].BodyOmitted)
}

func TestLoadExecutionHistoryCmd_BodyErrorIsReported(t *testing.T) {
	reader := &historyReader{entries: historyTestEntries(), getErr: errors.New("boom")}
	msg := loadExecutionHistoryCmd(context.Background(), reader, "req-1")()
	require.IsType(t, errLoadMsg{}, msg)
}

func TestHistoryNavigation_LoadsSelectedBodyOnDemand(t *testing.T) {
	reader := &historyReader{entries: historyTestEntries()}
	m := historyModel(reader)
	msg := loadExecutionHistoryCmd(context.Background(), reader, "req-1")()
	updated, _ := m.Update(msg)
	m = asModel(t, updated)

	updated, cmd := m.handleResponseAction("history_next")
	m = asModel(t, updated)
	require.Equal(t, 1, m.response.execCursor)
	require.True(t, m.selectedExecution().BodyOmitted)
	assert.Contains(t, m.viewExecutionBody(m.selectedExecution()), "Loading body")
	assert.Contains(t, m.viewExecutionRawBody(m.selectedExecution()), "Loading body")
	require.NotNil(t, cmd, "an omitted body must be fetched")

	updated, _ = m.Update(cmd())
	m = asModel(t, updated)
	assert.False(t, m.selectedExecution().BodyOmitted)
	assert.Equal(t, "older body", m.selectedExecution().ResponseBody)

	// Moving back to an entry whose body is loaded fetches nothing.
	updated, cmd = m.handleResponseAction("history_prev")
	m = asModel(t, updated)
	assert.Equal(t, 0, m.response.execCursor)
	assert.Nil(t, cmd)
}

func TestExecutionBodyLoadedMsg_IgnoredForOtherRequest(t *testing.T) {
	reader := &historyReader{entries: historyTestEntries()}
	m := historyModel(reader)
	m.response.executions = []*domain.Execution{{ID: "old", RequestID: "req-1", BodyOmitted: true}}

	updated, _ := m.Update(executionBodyLoadedMsg{
		requestID: "req-2",
		execution: &domain.Execution{ID: "old", ResponseBody: "x"},
	})
	assert.True(t, asModel(t, updated).response.executions[0].BodyOmitted)
}

func TestLoadExecutionBodyCmd_Error(t *testing.T) {
	reader := &historyReader{getErr: errors.New("gone")}
	msg := loadExecutionBodyCmd(context.Background(), reader, "req-1", "x")()
	require.IsType(t, errLoadMsg{}, msg)
}

func TestHistoryClick_LoadsSelectedBody(t *testing.T) {
	reader := &historyReader{entries: historyTestEntries()}
	m := historyModel(reader)
	m.response.executions = []*domain.Execution{
		historyTestEntries()[0],
		{ID: "old", RequestID: "req-1", BodyOmitted: true},
	}
	m.response.execCursor = 1
	cmd := m.loadSelectedExecutionBodyCmd()
	require.NotNil(t, cmd)
	loaded, ok := cmd().(executionBodyLoadedMsg)
	require.True(t, ok)
	assert.Equal(t, "older body", loaded.execution.ResponseBody)

	m.executionReader = nil
	assert.Nil(t, m.loadSelectedExecutionBodyCmd(), "no reader, nothing to load")
}

func TestViewExecution_TruncatedBodyShowsNoteAndFullSize(t *testing.T) {
	m := New(Deps{Config: config.Default("")})
	ex := &domain.Execution{
		ID:                    "big",
		StatusCode:            200,
		ResponseBody:          "prefix",
		ResponseSize:          5000,
		ResponseBodyTruncated: true,
	}
	assert.Contains(t, m.viewExecutionBody(ex), "first 6 of 5000 bytes")
	assert.Contains(t, m.viewExecutionBody(ex), "prefix")
	assert.Contains(t, m.viewExecutionRawBody(ex), "first 6 of 5000 bytes")
	status := m.viewExecutionStatus(ex)
	assert.Contains(t, status, "5000 bytes")
	assert.Contains(t, status, "truncated")

	ex.ResponseBodyTruncated = false
	ex.ResponseSize = 0
	assert.Equal(t, "prefix", strings.TrimSpace(m.viewExecutionRawBody(ex)))
	assert.Contains(t, m.viewExecutionStatus(ex), "6 bytes")
	assert.Contains(t, m.viewExecutionRawBody(&domain.Execution{}), "empty body")
}

func asModel(t *testing.T, updated tea.Model) Model {
	t.Helper()
	m, ok := updated.(Model)
	require.True(t, ok)
	return m
}

// The in-app scheduler must refuse a disabled request without sending it.
func TestExecuteDueScheduledRuns_RefusesDisabledRequest(t *testing.T) {
	ctx := context.Background()
	st, err := store.New(filepath.Join(t.TempDir(), "quark.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	require.NoError(t, st.SaveCollection(ctx, &domain.Collection{ID: "col", Name: "API"}))
	require.NoError(t, st.SaveRequest(ctx, &domain.Request{
		ID: "req", CollectionID: "col", Name: "off", Method: http.MethodGet,
		URL: "https://example.test/off", Disabled: true,
	}))
	now := time.Date(2026, 6, 25, 15, 0, 0, 0, time.UTC)
	require.NoError(t, st.SaveScheduledRun(ctx, &domain.ScheduledRun{
		ID: "run", RequestID: "req", RunAt: now.Add(-time.Minute),
		Status: domain.ScheduledRunPending,
	}))

	sent := false
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		sent = true
		return &http.Response{
			StatusCode: 200, Status: "200 OK", Header: http.Header{},
			Body: io.NopCloser(http.NoBody),
		}, nil
	})
	msg := executeDueScheduledRunsCmd(
		ctx, st, st, st, exec.New(transport), st, exec.ExternalSources{},
		func() time.Time { return now }, nil,
	)()

	result, ok := msg.(scheduledRunBackgroundResultMsg)
	require.True(t, ok)
	require.Len(t, result.failed, 1)
	assert.ErrorIs(t, result.failed[0].err, domain.ErrRequestDisabled)
	assert.False(t, sent, "a disabled request must not be sent")

	run, err := st.GetScheduledRun(ctx, "run")
	require.NoError(t, err)
	assert.Equal(t, domain.ScheduledRunFailed, run.Status)
}

// The error of a failed scheduled run is saved, so it must not show a value from
// a .env file.
func TestExecuteDueScheduledRuns_SavedErrorHasNoExternalValue(t *testing.T) {
	ctx := context.Background()
	st, err := store.New(filepath.Join(t.TempDir(), "quark.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	require.NoError(t, st.SaveCollection(ctx, &domain.Collection{ID: "col", Name: "API"}))
	require.NoError(t, st.SaveRequest(ctx, &domain.Request{
		ID: "req", CollectionID: "col", Name: "keyed", Method: http.MethodGet,
		URL: "https://example.test/?key={{API_KEY}}",
	}))
	now := time.Date(2026, 6, 25, 15, 0, 0, 0, time.UTC)
	require.NoError(t, st.SaveScheduledRun(ctx, &domain.ScheduledRun{
		ID: "run", RequestID: "req", RunAt: now.Add(-time.Minute),
		Status: domain.ScheduledRunPending,
	}))
	envFile := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("API_KEY=top-secret"), 0o600))
	offline := errors.New("offline")
	var sent string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent = r.URL.Query().Get("key")
		return nil, offline
	})

	msg := executeDueScheduledRunsCmd(
		ctx, st, st, st, exec.New(transport), st,
		exec.ExternalSources{Files: []string{envFile}},
		func() time.Time { return now }, nil,
	)()

	result, ok := msg.(scheduledRunBackgroundResultMsg)
	require.True(t, ok)
	require.Len(t, result.failed, 1)
	assert.ErrorIs(t, result.failed[0].err, offline)
	assert.Equal(t, "top-secret", sent)
	run, err := st.GetScheduledRun(ctx, "run")
	require.NoError(t, err)
	assert.Contains(t, run.LastError, "{{API_KEY}}")
	assert.NotContains(t, run.LastError, "top-secret")
}

// resultExecutor answers every request with the same result.
type resultExecutor struct{ result *exec.ExecuteResult }

func (e resultExecutor) Execute(context.Context, *domain.Request) (*exec.ExecuteResult, error) {
	return e.result, nil
}

// scheduledRunFixture stores one request and one run of it with the given status.
func scheduledRunFixture(
	t *testing.T,
	disabled bool,
	status string,
) (*store.Store, *domain.ScheduledRun) {
	t.Helper()
	ctx := context.Background()
	st, err := store.New(filepath.Join(t.TempDir(), "quark.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	require.NoError(t, st.SaveRequest(ctx, &domain.Request{
		ID: "req", Name: "ping", Method: http.MethodGet,
		URL: "https://example.test/ping", Disabled: disabled,
	}))
	run := &domain.ScheduledRun{
		ID: "run", RequestID: "req", Status: status,
		RunAt: time.Date(2026, 6, 25, 15, 0, 0, 0, time.UTC),
	}
	require.NoError(t, st.SaveScheduledRun(ctx, run))
	return st, run
}

// The in-app scheduler records an HTTP 5xx as a failed run, as run-due does.
func TestScheduledRunner_ServerErrorIsAFailedRun(t *testing.T) {
	ctx := context.Background()
	st, run := scheduledRunFixture(t, false, domain.ScheduledRunPending)
	runner := scheduledRunner{
		scheduler: st, lister: st, reader: st, envReader: st,
		executor: resultExecutor{&exec.ExecuteResult{StatusCode: 500, Status: "500 Oops"}},
	}

	msg := runner.execute(ctx, []*domain.ScheduledRun{run})

	assert.Len(t, msg.failed, 1)
	assert.Empty(t, msg.sent)
	saved, err := st.GetScheduledRun(ctx, "run")
	require.NoError(t, err)
	assert.Equal(t, domain.ScheduledRunFailed, saved.Status)
}

// A run that another process claimed belongs to that process, even when this
// one could not have sent it.
func TestScheduledRunner_LeavesARunClaimedElsewhere(t *testing.T) {
	ctx := context.Background()
	st, stored := scheduledRunFixture(t, true, domain.ScheduledRunRunning)
	listed := *stored
	listed.Status = domain.ScheduledRunPending // as read before the other claim
	runner := scheduledRunner{
		scheduler: st, lister: st, reader: st, envReader: st, executor: resultExecutor{},
	}

	msg := runner.execute(ctx, []*domain.ScheduledRun{&listed})

	assert.Empty(t, msg.failed)
	saved, err := st.GetScheduledRun(ctx, "run")
	require.NoError(t, err)
	assert.Equal(t, domain.ScheduledRunRunning, saved.Status)
}

// A large response is streamed to a temp file. When its request is not open,
// nothing shows the result, so the file must be removed.
func TestScheduledRunResult_RemovesTempFileThatIsNotShown(t *testing.T) {
	for name, active := range map[string]*domain.Request{
		"no open request":      nil,
		"another request open": {ID: "other"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "body")
			require.NoError(t, os.WriteFile(path, []byte("big"), 0o600))
			m := New(Deps{Config: config.Default(t.TempDir())})
			m.activeRequest = active

			m.applyScheduledRunBackgroundResult(scheduledRunBackgroundResultMsg{
				sent: []scheduledRunSuccess{{
					requestID: "req", result: &exec.ExecuteResult{TempPath: path},
				}},
			})

			assert.NoFileExists(t, path)
		})
	}
}

// Between network checks the notice comes from the saved state, so it stays
// visible until the user updates.
func TestCheckUpdates_ShowsTheCachedNewerVersion(t *testing.T) {
	for name, tc := range map[string]struct {
		current string
		shown   bool
	}{
		"older than cached": {current: "v1.0.0", shown: true},
		"already updated":   {current: "v1.1.0", shown: false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			state := updates.ReleaseState{}.WithSuccessfulCheck("v1.1.0", time.Hour)
			require.NoError(t, updates.SaveReleaseState(dir, state))
			cfg := config.Default(dir)
			m := New(Deps{Config: cfg, ConfigDir: dir, Version: tc.current})

			updated, _ := m.Update(m.checkUpdatesCmd(context.Background(), cfg)())

			if tc.shown {
				assert.Contains(t, asModel(t, updated).updateStatus, "v1.1.0")
			} else {
				assert.Empty(t, asModel(t, updated).updateStatus)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// No TUI path sends a disabled request: neither send nor a history replay.
func TestStartRequest_RefusesDisabled(t *testing.T) {
	m := New(Deps{Config: config.Default(t.TempDir())})
	disabled := &domain.Request{ID: "r", Name: "off", Method: "GET", Disabled: true}
	m.activeRequest = disabled

	sent, cmd := m.startRequest(disabled)
	assert.Nil(t, cmd)
	assert.False(t, sent.loading)
	assert.Contains(t, sent.statusErr, "disabled")

	sent, cmd = m.startRawRequest(&domain.Request{ID: "r", Method: "GET"}, nil)
	assert.Nil(t, cmd)
	assert.Contains(t, sent.statusErr, "disabled")
}
