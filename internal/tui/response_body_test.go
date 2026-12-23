package tui

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

func readBody(t *testing.T, b *responseBody) string {
	t.Helper()
	src, err := b.open()
	require.NoError(t, err)
	defer src.Close()
	data, err := io.ReadAll(src)
	require.NoError(t, err)
	return string(data)
}

func TestShownResponseBodyPrefersFullLiveBodyOfTheSameRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body")
	require.NoError(t, os.WriteFile(path, []byte("the whole body"), 0o600))
	truncated := &domain.Execution{
		ID: "new", ResponseBody: "the", ResponseSize: 14, ResponseBodyTruncated: true,
	}
	older := &domain.Execution{ID: "old", ResponseBody: "older body"}
	m := New(Deps{})
	m.response.result = &exec.ExecuteResult{TempPath: path, ExecutionID: "new"}
	m.response = m.response.setExecutions([]*domain.Execution{truncated, older})

	body, err := m.shownResponseBody()
	require.NoError(t, err)
	assert.False(t, body.truncated())
	assert.Equal(t, "the whole body", readBody(t, body))

	m.response.execCursor = 1
	body, err = m.shownResponseBody()
	require.NoError(t, err)
	assert.Equal(t, "older body", readBody(t, body), "the selected run is used, not the latest")

	// After a restart there is no live result, only the stored prefix.
	m.response.execCursor = 0
	m.response.result = nil
	body, err = m.shownResponseBody()
	require.NoError(t, err)
	assert.True(t, body.truncated())
	assert.Equal(t, int64(3), body.stored)
	assert.Equal(t, int64(14), body.full)
}

func TestShownResponseBodyUnavailable(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(*Model)
		want  string
	}{
		"nothing sent": {func(*Model) {}, "no response body"},
		"empty live": {func(m *Model) {
			m.response.result = &exec.ExecuteResult{StatusCode: 204}
		}, "no response body"},
		"empty stored": {func(m *Model) {
			m.response.executions = []*domain.Execution{{ID: "a"}}
		}, "no response body"},
		"not loaded": {func(m *Model) {
			m.response.executions = []*domain.Execution{{ID: "a", BodyOmitted: true}}
		}, "still loading"},
		"streaming": {func(m *Model) {
			m.response.result = &exec.ExecuteResult{Body: []byte("data")}
			m.response.streaming = true
		}, "still streaming"},
		"file gone": {func(m *Model) {
			m.response.result = &exec.ExecuteResult{TempPath: filepath.Join("no", "such")}
		}, "response file is gone"},
	} {
		t.Run(name, func(t *testing.T) {
			m := New(Deps{})
			tc.setup(&m)
			_, err := m.shownResponseBody()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestSuggestedBodyFileName(t *testing.T) {
	m := New(Deps{})
	name := func(contentType string) string {
		return m.suggestedBodyFileName(&responseBody{contentType: contentType})
	}
	assert.Equal(t, "response.json", name("application/problem+json; charset=utf-8"))
	m.activeRequest = &domain.Request{Name: " ../Get user/1 "}
	assert.Equal(t, "Get-user-1.png", name("image/png"), "the name must not leave the folder")
	assert.Equal(t, "Get-user-1.bin", name("video/unknown"))
	assert.Equal(t, "Get-user-1.txt", name(""))
	m.activeRequest = &domain.Request{Name: "///"}
	assert.Equal(t, "response.html", name("text/html"))
}

// expiredViewerModel has the viewer open on a large response whose temp file a
// newer response has already given up, so that only the viewer keeps it.
func expiredViewerModel(t *testing.T, body []byte) (m Model, temp string) {
	t.Helper()
	temp = filepath.Join(t.TempDir(), "temp")
	require.NoError(t, os.WriteFile(temp, body, 0o600))
	m = saveModel(t, &exec.ExecuteResult{TempPath: temp}).openViewerForResponse()
	m, _ = sendMsg(t, m, httpResponseMsg{result: &exec.ExecuteResult{Body: []byte("next")}})
	require.Equal(t, viewerMode, m.mode)
	require.FileExists(t, temp)
	return m, temp
}

func TestSaveStartedOnExpiredTempFileSurvivesClosingViewer(t *testing.T) {
	want := bytes.Repeat([]byte("large\x00"), 10_000)
	m, temp := expiredViewerModel(t, want)
	path := filepath.Join(t.TempDir(), "out.bin")
	m = typeSavePath(t, m, path)
	m, save := sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, save)
	require.Equal(t, viewerMode, m.mode)
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, normalMode, m.mode)

	sendMsg(t, m, save())
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(want, got), "saved %d of %d bytes", len(got), len(want))
	assert.NoFileExists(t, temp)
}

func TestPagerStartedOnExpiredTempFileSurvivesClosingViewer(t *testing.T) {
	want := strings.Repeat("large body\n", 10_000)
	m, temp := expiredViewerModel(t, []byte(want))
	command, seen, _ := fakePager(t)
	m.cfg.UI.Pager = command
	m, prepare := sendKey(t, m.WithSyncExecProcess(), runeKey('o'))
	require.NotNil(t, prepare)
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, normalMode, m.mode)

	m, run := sendMsg(t, m, prepare())
	assert.NoFileExists(t, temp)
	require.NotNil(t, run, m.statusErr)
	sendMsg(t, m, run())
	assert.Equal(t, want, readFile(t, seen))
}
