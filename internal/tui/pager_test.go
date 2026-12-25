package tui

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
)

// fakePager returns a pager command that copies the file it is given to seen
// and records the file's path.
func fakePager(t *testing.T) (command, seen, pathLog string) {
	t.Helper()
	if onWindows {
		t.Skip("fake pager is a shell script")
	}
	dir := t.TempDir()
	seen, pathLog = filepath.Join(dir, "seen"), filepath.Join(dir, "path")
	script := filepath.Join(dir, "fake pager.sh")
	content := "#!/bin/sh\n[ \"$1\" = -x ] || exit 9\ncat \"$2\" > '" + seen +
		"'\nprintf %s \"$2\" > '" + pathLog + "'\n"
	require.NoError(t, os.WriteFile(script, []byte(content), 0o700)) //nolint:gosec // test script
	return `"` + script + `" -x`, seen, pathLog
}

// runPagerKey presses o and runs the pager through to its exit.
func runPagerKey(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m, prepare := sendKey(t, m.WithSyncExecProcess(), runeKey('o'))
	require.NotNil(t, prepare)
	m, run := sendMsg(t, m, prepare())
	require.NotNil(t, run)
	return sendMsg(t, m, run())
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestPagerShowsIndentedJSONAndCleansUp(t *testing.T) {
	m := saveModel(t, &exec.ExecuteResult{Body: []byte(`{"b":1.50,"a":"x\u001b"}`)})
	command, seen, pathLog := fakePager(t)
	m.cfg.UI.Pager = command

	m, cmd := runPagerKey(t, m)
	assert.Equal(t, "{\n  \"b\": 1.50,\n  \"a\": \"x\\u001b\"\n}\n", readFile(t, seen))
	path := readFile(t, pathLog)
	assert.Equal(t, ".json", filepath.Ext(path))
	assert.NoFileExists(t, path)
	assert.Equal(t, normalMode, m.mode)
	assert.Empty(t, m.statusErr)
	assert.False(t, m.pagerBusy)
	require.NotNil(t, cmd, "mouse reporting must be turned on again")
	assert.Equal(t, tea.EnableMouseCellMotion(), cmd())
}

// The temp file of a large response may be deleted by the next response while
// the copy is made.
func TestPagerStreamsHeldTempFile(t *testing.T) {
	temp := filepath.Join(t.TempDir(), "temp")
	require.NoError(t, os.WriteFile(temp, []byte("large \x1b[2J body"), 0o600))
	m := saveModel(t, &exec.ExecuteResult{TempPath: temp}).WithSyncExecProcess()
	command, seen, _ := fakePager(t)
	m.cfg.UI.Pager = command

	m, prepare := sendKey(t, m, runeKey('o'))
	require.NotNil(t, prepare)
	m, _ = sendMsg(t, m, httpResponseMsg{result: &exec.ExecuteResult{Body: []byte("next")}})
	require.FileExists(t, temp)
	m, again := sendKey(t, m, runeKey('o'))
	assert.Nil(t, again, "a second pager must not start while one is opening")
	assert.Contains(t, m.statusErr, "already opening")

	m, run := sendMsg(t, m, prepare())
	assert.NoFileExists(t, temp)
	require.NotNil(t, run)
	sendMsg(t, m, run())
	assert.Equal(t, "large \u241b[2J body", readFile(t, seen))
}

func TestPagerRefusesBinary(t *testing.T) {
	for _, body := range []string{"\x00PNG", "text then \xff\xfe", strings.Repeat("a", 70_000) + "\x00"} {
		m := saveModel(t, &exec.ExecuteResult{Body: []byte(body)})
		m.cfg.UI.Pager = "cat"
		before, _ := filepath.Glob(filepath.Join(os.TempDir(), "quark-pager-*"))
		m, prepare := sendKey(t, m, runeKey('o'))
		require.NotNil(t, prepare)
		m, run := sendMsg(t, m, prepare())
		assert.Nil(t, run, "the pager must not start")
		assert.Contains(t, m.statusErr, "binary; press w")
		assert.False(t, m.pagerBusy)
		after, _ := filepath.Glob(filepath.Join(os.TempDir(), "quark-pager-*"))
		assert.LessOrEqual(t, len(after), len(before), "no copy is left behind")
	}
}

func TestPagerFromViewer(t *testing.T) {
	command, seen, _ := fakePager(t)
	m := jsonViewerTestModel(t, filterTestBody)
	m.cfg.UI.Pager = command
	m, cmd := typeViewerFilter(t, m, ".items[].id")
	m = deliverViewerFilterResults(t, m, cmd)
	m, _ = sendKey(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = runPagerKey(t, m)
	assert.Equal(t, "1\n2", readFile(t, seen), "the pager shows the filter result")
	assert.Equal(t, viewerMode, m.mode)

	diff := saveModel(t, nil).openViewer("a diff", "a diff")
	diff.cfg.UI.Pager = command
	runPagerKey(t, diff)
	assert.Equal(t, "a diff", readFile(t, seen))
	diff, cmd = sendKey(t, diff.openViewer("", ""), runeKey('o'))
	assert.Nil(t, cmd)
	assert.Contains(t, diff.View(), "no text to show")
}

func TestPagerErrors(t *testing.T) {
	m := saveModel(t, &exec.ExecuteResult{Body: []byte("x")})
	for _, command := range []string{`"unterminated`, `''`} {
		m.cfg.UI.Pager = command
		next, cmd := sendKey(t, m, runeKey('o'))
		assert.Nil(t, cmd)
		assert.Contains(t, next.statusErr, "invalid pager command")
	}

	m.cfg.UI.Pager = filepath.Join(t.TempDir(), "missing")
	failed, _ := runPagerKey(t, m)
	assert.Contains(t, failed.statusErr, "Pager: ")
	assert.False(t, failed.pagerBusy)

	empty, cmd := sendKey(t, saveModel(t, nil), runeKey('o'))
	assert.Nil(t, cmd)
	assert.NotEmpty(t, empty.statusErr)

	gone := filepath.Join(t.TempDir(), "gone")
	require.NoError(t, os.WriteFile(gone, []byte("x"), 0o600))
	m = saveModel(t, &exec.ExecuteResult{TempPath: gone})
	m.cfg.UI.Pager = "cat"
	m, prepare := sendKey(t, m, runeKey('o'))
	require.NotNil(t, prepare)
	require.NoError(t, os.Remove(gone))
	m, cmd = sendMsg(t, m, prepare())
	assert.Nil(t, cmd)
	assert.Contains(t, m.statusErr, "read response body")
}

func TestPagerFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".EXE")
	m := New(Deps{})
	_, err := m.pagerCommand()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no pager found")

	ext := ""
	if onWindows {
		ext = ".EXE"
	}
	for _, name := range []string{"more", "less"} { // less is preferred
		file := filepath.Join(dir, name+ext)
		require.NoError(t, os.WriteFile(file, nil, 0o700)) //nolint:gosec // must be executable
		args, err := m.pagerCommand()
		require.NoError(t, err)
		assert.Equal(t, []string{name}, args)
	}
}

func TestPagerNotesTruncatedHistory(t *testing.T) {
	m := saveModel(t, nil)
	command, _, _ := fakePager(t)
	m.cfg.UI.Pager = command
	m.response.executions = []*domain.Execution{{
		ID: "a", ResponseBody: "pre", ResponseSize: 10, ResponseBodyTruncated: true,
	}}
	m, _ = runPagerKey(t, m)
	assert.Contains(t, m.statusErr, "first 3 of 10 bytes")
}

func TestCopyPrintable(t *testing.T) {
	copyText := func(r io.Reader) (string, error) {
		var out bytes.Buffer
		w := bufio.NewWriter(&out)
		err := copyPrintable(w, r)
		require.NoError(t, w.Flush())
		return out.String(), err
	}
	in := "tab\t日本 é\r\nold\rmac \x1b]52;c;x\a \x7f \u009b1m \ufffd"
	want := "tab\t日本 é\nold\u240dmac \u241b]52;c;x\u2407 \u2421 \ufffd1m \ufffd"
	// One byte at a time, so that every rune is split across reads.
	for _, r := range []io.Reader{
		strings.NewReader(in), iotest.OneByteReader(strings.NewReader(in)),
	} {
		got, err := copyText(r)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := copyText(strings.NewReader("a\x00"))
	require.ErrorIs(t, err, errBinaryBody)
	_, err = copyText(iotest.ErrReader(io.ErrClosedPipe))
	require.ErrorIs(t, err, io.ErrClosedPipe)
}

func TestWritePagerFileKeepsLargeJSONAsReceived(t *testing.T) {
	body := &responseBody{data: []byte(`{"a":1}`), stored: pagerFormatLimit + 1}
	path, err := (&pagerCopy{}).write(body)
	require.NoError(t, err)
	defer os.Remove(path)
	assert.Equal(t, `{"a":1}`, readFile(t, path))
	info, err := os.Stat(path)
	require.NoError(t, err)
	if !onWindows {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}

// A copy that is still being written when Quark quits is deleted, and nothing
// can be written after that.
func TestPagerCopyClosedWhileWriting(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir) // Windows
	m := New(Deps{})
	f, err := m.pagerCopy.create(".txt")
	require.NoError(t, err)
	_, err = f.WriteString("private")
	require.NoError(t, err)

	m.ReleaseResponses()
	assert.NoFileExists(t, f.Name())
	_, err = f.WriteString("more")
	require.Error(t, err)
	_, err = m.pagerCopy.write(&responseBody{data: []byte("late")})
	require.Error(t, err)
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, left)
}
