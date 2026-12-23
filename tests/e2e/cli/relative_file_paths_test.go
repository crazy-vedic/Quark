//go:build e2e

package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
)

// runQuarkIn runs the quark binary from dir with home as the home directory.
func runQuarkIn(t *testing.T, dir, home string, args ...string) (stderr string, code int) {
	t.Helper()
	cmd := exec.Command(binaryPath, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
	}
	return errOut.String(), cmd.ProcessState.ExitCode()
}

// Relative files in a multipart part, a raw body and a header are read from the
// directory quark runs in, not from the config directory. A missing file fails
// before anything is sent.
func TestCLI_RunReadsRelativeFilesFromWorkingDirectory(t *testing.T) {
	home, colID := setupHomeWithCollection(t)
	project := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(project, "data.txt"), []byte("from project"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".quark", "data.txt"), []byte("from config"), 0o600))

	type received struct{ body, header, fileName, title string }
	var got atomic.Pointer[received]
	var sent atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		rec := &received{header: r.Header.Get("X-Data")}
		if r.URL.Path == "/form" {
			if file, info, err := r.FormFile("upload"); err == nil {
				data, _ := io.ReadAll(file)
				rec.body, rec.fileName, rec.title = string(data), info.Filename, r.FormValue("title")
			}
		} else {
			data, _ := io.ReadAll(r.Body)
			rec.body = string(data)
		}
		got.Store(rec)
	}))
	t.Cleanup(srv.Close)

	multipart, err := domain.MarshalMultipartParts([]domain.MultipartPart{
		{Name: "title", Value: "report"},
		{Name: "upload", File: "data.txt"},
	})
	require.NoError(t, err)
	seedRequest(t, home, colID, &domain.Request{
		Name: "form", Method: http.MethodPost, URL: srv.URL + "/form",
		Body: multipart, BodyType: domain.BodyTypeMultipart,
	})
	seedRequest(t, home, colID, &domain.Request{
		Name: "raw", Method: http.MethodPost, URL: srv.URL + "/raw",
		Body: "@data.txt", Headers: `{"X-Data":"@data.txt"}`,
	})

	errOut, code := runQuarkIn(t, project, home, "run", "API/form")
	require.Equal(t, 0, code, errOut)
	assert.Equal(t, &received{body: "from project", fileName: "data.txt", title: "report"}, got.Load())

	errOut, code = runQuarkIn(t, project, home, "run", "API/raw")
	require.Equal(t, 0, code, errOut)
	assert.Equal(t, &received{body: "from project", header: "from project"}, got.Load())

	elsewhere := t.TempDir()
	before := sent.Load()
	for _, name := range []string{"form", "raw"} {
		errOut, code = runQuarkIn(t, elsewhere, home, "run", "API/"+name)
		assert.NotEqual(t, 0, code)
		assert.Contains(t, errOut, "data.txt")
	}
	assert.Equal(t, before, sent.Load(), "a missing file must stop the send")
}
