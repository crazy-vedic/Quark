//go:build e2e

package cli

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

// mouseOn is what Bubble Tea writes to turn mouse reporting on.
const mouseOn = "\x1b[?1002h"

// On a real terminal, the pager reads the keyboard while it runs, never gets a
// raw escape from the body, and hands back a TUI that still works: the mouse is
// on again and the body can be saved exactly as received.
func TestCLI_TUIPagerAndSaveOnTerminal(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	body := "first line\r\nsecond \x1b]0;hostile\x07 line\r\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	seedRequest(t, home, colID, &domain.Request{
		Name: "Socket", Method: http.MethodGet, URL: srv.URL,
	})
	script := filepath.Join(home, "pager.sh")
	require.NoError(t, os.WriteFile(script, []byte( //nolint:gosec // test script
		"#!/bin/sh\ncat \"$1\"\nprintf 'PAGER WAITS'\nread answer\nprintf 'GOT %s' \"$answer\"\n",
	), 0o700))
	t.Setenv("PAGER", script)

	s := startTerminalSession(t, home, "tui")
	openSeededSocket(t, s)
	s.waitFor("first line") // the response takes the focus
	s.send("o")
	s.waitFor("PAGER WAITS")
	s.send("reply\r")
	s.waitFor("GOT reply")
	assert.Contains(t, s.out.String(), "second \u241b]0;hostile\u2407 line")
	assert.NotContains(t, s.out.String(), "\x1b]0;hostile")

	s.send("w")
	s.waitFor("Save response")
	_, afterPager, _ := strings.Cut(s.out.String(), "GOT reply")
	assert.Contains(t, afterPager, mouseOn)
	s.send("\x15") // clear the suggested name
	s.send("out.txt")
	s.waitFor("out.txt")
	s.send("\r")
	s.waitFor("Saved")
	s.send("q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())
	saved, err := os.ReadFile(filepath.Join(home, "out.txt"))
	require.NoError(t, err)
	assert.Equal(t, body, string(saved))
}

// A body too large for memory is kept in a temp file. Saving copies that file
// byte for byte, not the prefix that history stores.
func TestCLI_TUISaveLargeBinaryBodyOnTerminal(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	tmp := filepath.Join(home, "tmp")
	require.NoError(t, os.Mkdir(tmp, 0o700))
	t.Setenv("TMPDIR", tmp)
	body := bytes.Repeat([]byte{0x00, 0xff, '\r', '\n', 0x1b, 'q', 'k'}, 11<<20/7)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	seedRequest(t, home, colID, &domain.Request{
		Name: "Socket", Method: http.MethodGet, URL: srv.URL,
	})

	s := startTerminalSession(t, home, "tui")
	openSeededSocket(t, s)
	s.waitFor(fmt.Sprintf("of %d bytes", len(body))) // history has only a prefix
	s.send("w")
	s.waitFor("Save response")
	s.send("\x15")
	s.send("big.bin")
	s.waitFor("big.bin")
	s.send("\r")
	s.waitFor("Saved")
	s.send("q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())
	saved, err := os.ReadFile(filepath.Join(home, "big.bin"))
	require.NoError(t, err)
	assert.True(t, bytes.Equal(body, saved), "saved %d of %d bytes", len(saved), len(body))
}

// The keys can be remapped, and a pager in config.toml is a known setting.
func TestCLI_ResponseToolKeysAndPagerSetting(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".quark")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "config.toml"), []byte("[ui]\npager = \"less -S\"\n"), 0o600,
	))
	_, stderr, code := runQuarkWithHome(t, home, "keybindings", "set", "response_pager", "P")
	require.Equal(t, 0, code, stderr)
	out, stderr, code := runQuarkWithHome(t, home, "keybindings", "list")
	require.Equal(t, 0, code)
	assert.Empty(t, stderr, "ui.pager must not be reported as unknown")
	for action, key := range map[string]string{
		"response_save": "w", "response_pager": "P", "response_fold": "z", "response_fold_all": "Z",
	} {
		assert.Regexp(t, `(?m)\b`+action+`\b.*\b`+key+`\b`, out)
	}
	_, stderr, code = runQuarkWithHome(t, home, "keybindings", "set", "response_save", "z")
	assert.NotEqual(t, 0, code, "a key used twice in the response pane is refused")
	assert.Contains(t, stderr, "response_fold")
}

// The mouse works again after a body was edited in an external editor.
func TestCLI_TUIMouseAfterExternalEditorOnTerminal(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	seedRequest(t, home, colID, &domain.Request{
		Name: "Socket", Method: http.MethodPost, URL: "http://127.0.0.1:1/", Body: "old body",
	})
	script := filepath.Join(home, "editor.sh")
	require.NoError(t, os.WriteFile(script, []byte( //nolint:gosec // test script
		"#!/bin/sh\nprintf 'edited text' > \"$1\"\nprintf 'EDITOR RAN'\n",
	), 0o700))
	t.Setenv("EDITOR", script)

	s := startTerminalSession(t, home, "tui")
	s.waitFor("Socket")
	pressKeys(s, "\r", "2", "b", "\x0f") // edit the body, then Ctrl+O
	s.waitFor("EDITOR RAN")
	s.waitFor("edited text")
	assert.Eventually(t, func() bool {
		_, after, _ := strings.Cut(s.out.String(), "EDITOR RAN")
		return strings.Contains(after, mouseOn)
	}, 5*time.Second, 20*time.Millisecond, "mouse reporting stayed off")
	pressKeys(s, "\x1b", "q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())
}
