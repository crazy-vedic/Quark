package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

// onWindows skips checks of Unix file modes and links.
var onWindows = filepath.Separator == '\\'

func runeKey(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

// saveModel shows result in the response pane of a 100x30 terminal.
func saveModel(t *testing.T, result *exec.ExecuteResult) Model {
	t.Helper()
	m, _ := sendMsg(t, New(Deps{}), tea.WindowSizeMsg{Width: 100, Height: 30})
	m = m.WithResponse(result)
	m.focus = responsePane
	return m
}

// typeSavePath opens the save prompt and enters path without confirming it.
func typeSavePath(t *testing.T, m Model, path string) Model {
	t.Helper()
	m, _ = sendKey(t, m, runeKey('w'))
	require.Equal(t, saveBodyMode, m.mode)
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyCtrlA})
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(path)})
	require.Equal(t, path, m.SaveBodyPath())
	return m
}

func TestSaveBodyWritesExactBytes(t *testing.T) {
	want := []byte("\x00\xff\x1b[31m{\"b\":1,  \"a\":2}\r\n")
	m := saveModel(t, &exec.ExecuteResult{Body: want})
	path := filepath.Join(t.TempDir(), "out.bin")

	m, cmd := sendKey(t, typeSavePath(t, m, path), tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	assert.Equal(t, normalMode, m.mode)
	assert.NoFileExists(t, path, "the file is written by the command, not in Update")
	m, _ = sendMsg(t, m, cmd())

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Contains(t, m.statusSuccess, path)
	if !onWindows {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}

func TestSaveBodyOverwriteNeedsSecondSaveKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o640)) //nolint:gosec // mode under test
	m := saveModel(t, &exec.ExecuteResult{Body: []byte("new")})
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	m, cmd := sendKey(t, typeSavePath(t, m, path), enter)
	assert.Nil(t, cmd)
	assert.Contains(t, m.View(), "File exists")
	m, cmd = sendKey(t, m, enter)
	assert.Nil(t, cmd, "a repeated Enter must not overwrite")

	// Esc returns to the path, not out of the prompt.
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, saveBodyMode, m.mode)
	assert.Equal(t, path, m.SaveBodyPath())

	m, _ = sendKey(t, m, enter)
	m, cmd = sendKey(t, m, runeKey('w'))
	require.NotNil(t, cmd)
	m, _ = sendMsg(t, m, cmd())
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
	assert.Contains(t, m.statusSuccess, "Saved 3 bytes")
	if !onWindows {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o640), info.Mode().Perm(), "an existing file keeps its mode")
	}
}

func TestSaveBodyDoesNotOverwriteFileCreatedAfterCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out")
	m := saveModel(t, &exec.ExecuteResult{Body: []byte("new")})
	m, cmd := sendKey(t, typeSavePath(t, m, path), tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	require.NoError(t, os.WriteFile(path, []byte("someone else's"), 0o600))

	m, _ = sendMsg(t, m, cmd())
	assert.Contains(t, m.statusErr, "not overwritten")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "someone else's", string(got))
}

// A new response replaces the old one, whose temp file must survive until the
// save that reads it is done.
func TestSaveBodyHoldsTempFileAcrossNewResponse(t *testing.T) {
	dir := t.TempDir()
	temp := filepath.Join(dir, "temp")
	require.NoError(t, os.WriteFile(temp, []byte("streamed"), 0o600))
	m := saveModel(t, &exec.ExecuteResult{TempPath: temp})
	path := filepath.Join(dir, "out")
	m, cmd := sendKey(t, typeSavePath(t, m, path), tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)

	m, _ = sendMsg(t, m, httpResponseMsg{result: &exec.ExecuteResult{Body: []byte("next")}})
	require.FileExists(t, temp)
	m, _ = sendMsg(t, m, cmd())

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "streamed", string(got))
	assert.NoFileExists(t, temp)
	assert.Contains(t, m.statusSuccess, "Saved 8 bytes")
}

func TestSaveBodyCancelReleasesTempFile(t *testing.T) {
	temp := filepath.Join(t.TempDir(), "temp")
	require.NoError(t, os.WriteFile(temp, []byte("streamed"), 0o600))
	m := saveModel(t, &exec.ExecuteResult{TempPath: temp})
	m, _ = sendKey(t, m, runeKey('w'))
	m, _ = sendMsg(t, m, httpResponseMsg{result: &exec.ExecuteResult{Body: []byte("next")}})
	require.FileExists(t, temp)
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, normalMode, m.mode)
	assert.NoFileExists(t, temp)
}

// The viewer keeps showing the old body after a new response, so saving from
// it must save the old body.
func TestSaveBodyFromViewerSavesTheBodyOnScreen(t *testing.T) {
	dir := t.TempDir()
	temp := filepath.Join(dir, "temp")
	require.NoError(t, os.WriteFile(temp, []byte("on screen"), 0o600))
	m := saveModel(t, &exec.ExecuteResult{TempPath: temp}).openViewerForResponse()
	m, _ = sendMsg(t, m, httpResponseMsg{result: &exec.ExecuteResult{Body: []byte("next")}})

	path := filepath.Join(dir, "out")
	m, cmd := sendKey(t, typeSavePath(t, m, path), tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	assert.Equal(t, viewerMode, m.mode, "the viewer comes back")
	m, _ = sendMsg(t, m, cmd())
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "on screen", string(got))
	assert.Contains(t, m.View(), "Saved 9 bytes", "the viewer footer reports the result")

	require.FileExists(t, temp)
	m = m.closeViewer()
	assert.NoFileExists(t, temp)
	assert.Equal(t, normalMode, m.mode)
}

func TestSaveBodyWarnsAboutTruncatedHistory(t *testing.T) {
	m := saveModel(t, nil)
	m.response.executions = []*domain.Execution{{
		ID: "a", ResponseBody: "pre", ResponseSize: 10, ResponseBodyTruncated: true,
	}}
	path := filepath.Join(t.TempDir(), "out")
	m = typeSavePath(t, m, path)
	assert.Contains(t, m.View(), "first 3 of 10 bytes", "the warning comes before saving")
	m, cmd := sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	m, _ = sendMsg(t, m, cmd())
	assert.Contains(t, m.statusErr, "only the first 3 of 10 bytes")
}

func TestSaveBodyFromOtherViewersIsRefused(t *testing.T) {
	m := saveModel(t, &exec.ExecuteResult{Body: []byte("x")}).openViewer("diff", "diff")
	m, _ = sendKey(t, m, runeKey('w'))
	assert.Equal(t, viewerMode, m.mode)
	assert.Contains(t, m.View(), "not a response body")
}

func TestQuitWarnsOnceWhileSaving(t *testing.T) {
	m := saveModel(t, &exec.ExecuteResult{Body: []byte("x")})
	path := filepath.Join(t.TempDir(), "out")
	m, save := sendKey(t, typeSavePath(t, m, path), tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, save)

	m, cmd := sendKey(t, m, runeKey('q'))
	assert.Nil(t, cmd)
	assert.Contains(t, m.statusErr, "Still saving")
	_, cmd = sendKey(t, m, runeKey('q'))
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd())

	m, _ = sendMsg(t, m, save())
	_, cmd = sendKey(t, m, runeKey('q'))
	require.NotNil(t, cmd, "quit works at once when the save is done")
}

func TestCheckSavePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, os.WriteFile(filepath.Join(home, "taken"), nil, 0o600))

	path, exists, err := checkSavePath(" ~/new.json ")
	require.NoError(t, err)
	assert.False(t, exists)
	assert.Equal(t, filepath.Join(home, "new.json"), path)

	_, exists, err = checkSavePath("~/taken")
	require.NoError(t, err)
	assert.True(t, exists)

	for typed, want := range map[string]string{
		"  ":          "enter a file path",
		"~":           "is a folder",
		"~/new/":      "is a folder",
		"~/no/such/f": "does not exist",
	} {
		_, _, err := checkSavePath(typed)
		require.Error(t, err, typed)
		assert.Contains(t, err.Error(), want)
	}

	if onWindows {
		return
	}
	require.NoError(t, os.Symlink(filepath.Join(home, "missing"), filepath.Join(home, "link")))
	_, exists, err = checkSavePath("~/link")
	require.NoError(t, err)
	assert.True(t, exists, "a dangling symlink would be replaced")
	_, _, err = checkSavePath(os.DevNull)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a regular file")
}

func TestWriteResponseBodyFailureKeepsOldFile(t *testing.T) {
	dir := t.TempDir()
	temp, path := filepath.Join(dir, "temp"), filepath.Join(dir, "out")
	require.NoError(t, os.WriteFile(temp, []byte("short"), 0o600))
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

	err := writeResponseBody(path, &responseBody{path: temp, stored: 99, full: 99}, true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "5 of 99 bytes")
	got, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	assert.Equal(t, "old", string(got))
}

func TestSavePromptFitsEveryLayout(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {60, 14}, {30, 10}, {24, 8}} {
		m := saveModel(t, &exec.ExecuteResult{Body: []byte("x")})
		m, _ = sendMsg(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = typeSavePath(t, m, filepath.Join(t.TempDir(), "a-long-file-name-that-wraps.json"))
		assert.False(t, frameOverflows(m.View(), size[0], size[1]), "%v", size)
		m.saving.overwrite = m.SaveBodyPath()
		assert.False(t, frameOverflows(m.View(), size[0], size[1]), "%v", size)
		assert.Contains(t, m.View(), "File exists", "%v", size)
	}
}
