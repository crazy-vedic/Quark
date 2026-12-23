package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

func TestResponseTabNextAndPrevWrap(t *testing.T) {
	for _, tab := range []responseTabID{bodyTab, headersTab, rawTab} {
		require.Equal(t, tab, tab.next().prev())
	}
	require.Equal(t, bodyTab, rawTab.next())
	require.Equal(t, rawTab, bodyTab.prev())
}

func TestResponseStateSetResultReleasesThePreviousOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	r := responseState{result: &exec.ExecuteResult{TempPath: path}, tab: rawTab}

	next := &exec.ExecuteResult{StatusCode: 200}
	r = r.setResult(next)
	require.NoFileExists(t, path)
	require.Same(t, next, r.result)
	require.Equal(t, bodyTab, r.tab)
}

func TestResponseStateClearKeepsTheTab(t *testing.T) {
	r := responseState{
		result:     &exec.ExecuteResult{},
		tab:        headersTab,
		executions: []*domain.Execution{{ID: "1"}, {ID: "2"}},
		execCursor: 1,
		marks:      []string{"2"},
	}.clear()
	require.Equal(t, responseState{tab: headersTab}, r)
}

func TestResponseStateHistoryWindowKeepsLatestAndCursorVisible(t *testing.T) {
	r := responseState{}
	for range 10 {
		r.executions = append(r.executions, &domain.Execution{})
	}
	for r.execCursor = 0; r.execCursor < len(r.executions); r.execCursor++ {
		indices, _, _ := r.historyWindow(4)
		require.Len(t, indices, 4)
		require.Equal(t, 0, indices[0])
		require.Contains(t, indices, r.execCursor)
	}
}
