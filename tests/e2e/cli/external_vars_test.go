//go:build e2e

package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

const envFileSecret = "hunter2-from-env-file"

// setupEnvFileRequest saves a request that needs TOKEN and WHO, and reports the
// headers the server gets.
func setupEnvFileRequest(t *testing.T) (home string, sent chan http.Header) {
	t.Helper()
	home, colID := setupHomeWithCollection(t)
	sent = make(chan http.Header, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent <- r.Header.Clone()
		_, _ = w.Write([]byte("request number " + r.Header.Get("X-Who")))
	}))
	t.Cleanup(srv.Close)
	seedRequest(t, home, colID, &domain.Request{
		Name: "Me", Method: http.MethodGet, URL: srv.URL + "/me",
		Headers:  `{"X-Who":"{{WHO}}"}`,
		AuthType: domain.AuthTypeBearer, AuthConfig: `{"token":"{{TOKEN}}"}`,
	})
	return home, sent
}

func writeFileIn(t *testing.T, home, name, text string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(home, name), []byte(text), 0o600))
}

// requireNotStored looks for text in the raw bytes of every file Quark keeps.
func requireNotStored(t *testing.T, home, text string) {
	t.Helper()
	files := 0
	require.NoError(t, filepath.WalkDir(filepath.Join(home, ".quark"),
		func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			assert.NotContains(t, string(data), text, "%s holds the value", path)
			return nil
		}))
	require.Positive(t, files)
}

func TestCLI_RunReadsEnvFilesAndShell(t *testing.T) {
	home, sent := setupEnvFileRequest(t)
	writeFileIn(t, home, "base.env", "WHO=base\nTOKEN='"+envFileSecret+"'\n")
	writeFileIn(t, home, "local.env", "WHO=local\n")
	shell := []string{"WHO=shell-user", "TOKEN=" + envFileSecret + "-shell"}

	_, stderr, code := runQuarkWithHomeEnv(t, home, shell, "run", "API/Me")
	require.NotEqual(t, 0, code, "shell variables are never used by default")
	assert.Contains(t, stderr, "unresolved variable")
	require.Empty(t, sent)

	_, stderr, code = runQuarkWithHomeEnv(t, home, shell, "run", "API/Me", "--shell-env")
	require.Equal(t, 0, code, stderr)
	got := <-sent
	assert.Equal(t, "shell-user", got.Get("X-Who"))
	assert.Equal(t, "Bearer "+envFileSecret+"-shell", got.Get("Authorization"))

	_, stderr, code = runQuarkWithHomeEnv(t, home, shell, "run", "API/Me",
		"--env-file", "base.env", "--env-file", "local.env", "--shell-env")
	require.Equal(t, 0, code, stderr)
	got = <-sent
	assert.Equal(t, "local", got.Get("X-Who"), "a later file wins")
	assert.Equal(t, "Bearer "+envFileSecret, got.Get("Authorization"), "a file wins over the shell")

	// A stored value wins over the shell and loses to a file; --var wins over all.
	_, stderr, code = runQuarkWithHome(t, home, "env", "set-global", "WHO", "stored")
	require.Equal(t, 0, code, stderr)
	for want, args := range map[string][]string{
		"stored": {"--shell-env"},
		"base":   {"--shell-env", "--env-file", "base.env"},
		"var":    {"--shell-env", "--env-file", "base.env", "--var", "WHO=var"},
	} {
		_, stderr, code = runQuarkWithHomeEnv(
			t,
			home,
			shell,
			append([]string{"run", "API/Me"}, args...)...)
		require.Equal(t, 0, code, stderr)
		assert.Equal(t, want, (<-sent).Get("X-Who"))
	}

	requireNotStored(t, home, envFileSecret)
	har, stderr, code := runQuarkWithHome(t, home, "export-har", "API/Me")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, har, "Bearer {{TOKEN}}")
}

func TestCLI_TestReadsEnvFile(t *testing.T) {
	home, sent := setupEnvFileRequest(t)
	writeFileIn(t, home, ".env", "WHO=ci\nTOKEN="+envFileSecret+"\n")

	stdout, _, code := runQuarkWithHome(t, home, "test", "API")
	require.NotEqual(t, 0, code)
	assert.Contains(t, stdout, "unresolved variable")

	stdout, stderr, code := runQuarkWithHome(t, home, "test", "API", "--env-file", ".env")
	require.Equal(t, 0, code, stdout+stderr)
	assert.Equal(t, "Bearer "+envFileSecret, (<-sent).Get("Authorization"))
	requireNotStored(t, home, envFileSecret)
}

// A wrong file stops the command before anything is sent, and the message does
// not show the line, which can hold a secret.
func TestCLI_EnvFileErrors(t *testing.T) {
	home, sent := setupEnvFileRequest(t)
	writeFileIn(t, home, "broken.env", "WHO=x\n"+envFileSecret+"\n")
	for _, args := range [][]string{
		{"run", "API/Me"}, {"test", "API"}, {"tui"}, {},
	} {
		_, stderr, code := runQuarkWithHome(t, home, append(args, "--env-file", "broken.env")...)
		assert.NotEqual(t, 0, code, "%v", args)
		assert.Contains(t, stderr, "env file broken.env: line 2: expected NAME=value", "%v", args)
		assert.NotContains(t, stderr, envFileSecret)
		_, stderr, code = runQuarkWithHome(t, home, append(args, "--env-file", "missing.env")...)
		assert.NotEqual(t, 0, code, "%v", args)
		assert.Contains(t, stderr, "missing.env")
	}
	assert.Empty(t, sent)
}

// The TUI reads the file for each send, so an edit applies at once. Sending a
// past run again fills in the value that history does not have.
func TestCLI_TUIReadsEnvFileOnTerminal(t *testing.T) {
	home, sent := setupEnvFileRequest(t)
	writeFileIn(t, home, ".env", "WHO=one\nTOKEN="+envFileSecret+"\n")

	s := startTerminalSession(t, home, "--env-file", ".env")
	s.waitFor("Me")
	pressKeys(s, "\r", "s")
	s.waitFor("request number one")
	assert.Equal(t, "Bearer "+envFileSecret, (<-sent).Get("Authorization"))

	writeFileIn(t, home, ".env", "WHO=two\nTOKEN="+envFileSecret+"\n")
	pressKeys(s, "2", "s")
	s.waitFor("request number two")
	assert.Equal(t, "two", (<-sent).Get("X-Who"))
	s.send("q")
	require.Equal(t, 0, s.exit(), "output: %s", s.out.String())
	requireNotStored(t, home, envFileSecret)
}
