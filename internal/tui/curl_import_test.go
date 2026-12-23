package tui

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

const exactIAMCurl = `curl 'https://access.dev.wealthcareadmin.com/access/connect/token' \
  --header 'Content-Type: application/x-www-form-urlencoded' \
  --cert-type P12 \
  --cert '/mnt/c/Users/vedic.varma/Downloads/dev-auth 1.p12:Password1' \
  --data-urlencode 'user_id=3n1kl3DpdbiW3OANNDq6PA==' \
  --data-urlencode 'grant_type=Cert' \
  --data-urlencode 'client_id=dapr_cron_job' \
  --data-urlencode 'scope=mbi_api offline_access bensoft_api openid profile'`

type importedRequestWriter struct{ request *domain.Request }

func (w *importedRequestWriter) SaveRequest(_ context.Context, request *domain.Request) error {
	w.request = request
	return nil
}

func (w *importedRequestWriter) DeleteRequest(context.Context, string) error { return nil }

type pasteImporter struct{ calls int }

func (p *pasteImporter) Parse(_ io.Reader) (*curl.ImportResult, error) {
	p.calls++
	return &curl.ImportResult{
		Method:  http.MethodPost,
		URL:     "https://example.com",
		Headers: make(http.Header),
	}, nil
}

type importedCertificateManager struct{ cfg config.Config }

func (m *importedCertificateManager) Reload(cfg config.Config) error {
	m.cfg = cfg
	return nil
}

func requireImportModel(t *testing.T, value tea.Model) Model {
	t.Helper()
	model, ok := value.(Model)
	require.True(t, ok)
	return model
}

func TestImportCurlKeyOpensDedicatedMultilineModal(t *testing.T) {
	m := New(Deps{Importer: curl.NewImporter()})
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	var ok bool
	m, ok = updated.(Model)
	require.True(t, ok)

	require.Equal(t, importMode, m.mode)
	require.Nil(t, m.curlImport.preview)
	require.True(t, m.curlImport.input.Focused())
}

func TestURLFieldNeverAutoImportsCurl(t *testing.T) {
	importer := &pasteImporter{}
	m := New(Deps{Importer: importer})
	m.editor.field = urlField
	m.editor.url.Focus()
	m.editor.url.SetValue("curl https://example.com")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}, Paste: true})
	var ok bool
	m, ok = updated.(Model)
	require.True(t, ok)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m, ok = updated.(Model)
	require.True(t, ok)

	require.Equal(t, normalMode, m.mode)
	require.Equal(t, 0, importer.calls)
	require.Contains(t, m.statusErr, "Select a request first")
}

func TestIsCurlCommandRequiresCurlWord(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"curl https://x", true},
		{"curl\t-X POST https://x", true},
		{"  curl https://x", true},
		{"curl", true},
		{"curl.example.com", false},
		{"curlish", false},
		{"https://api.example.com", false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, isCurlCommand(tc.in), "isCurlCommand(%q)", tc.in)
	}
}

func TestCompleteClipboardValueParsesExactIAMCommand(t *testing.T) {
	m := New(Deps{Importer: curl.NewImporter()}).openCurlImport()
	var ok bool
	restore := StubClipboardForTest(func() (string, error) { return exactIAMCurl, nil })
	defer restore()
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	m, ok = updated.(Model)
	require.True(t, ok)
	res, ok := cmd().(textedit.PasteResultMsg)
	require.True(t, ok)
	updated, _ = m.Update(res)
	m, ok = updated.(Model)
	require.True(t, ok)
	require.Equal(t, exactIAMCurl, m.curlImport.input.Value())

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m, ok = updated.(Model)
	require.True(t, ok)
	require.NotNil(t, m.curlImport.preview)
	require.Equal(t, http.MethodPost, m.curlImport.preview.Method)
	require.Equal(
		t,
		"https://access.dev.wealthcareadmin.com/access/connect/token",
		m.curlImport.preview.URL,
	)
	require.Equal(
		t,
		"application/x-www-form-urlencoded",
		m.curlImport.preview.Headers.Get("Content-Type"),
	)
	require.Contains(t, m.curlImport.preview.Body, "user_id=3n1kl3DpdbiW3OANNDq6PA%3D%3D")
	require.Contains(t, m.curlImport.preview.Body, "scope=mbi_api%20offline_access")
	require.Equal(t, "P12", m.curlImport.preview.Certificate.Type)
}

func TestImportInputEnterInsertsNewlineWithoutPartialParse(t *testing.T) {
	importer := &pasteImporter{}
	m := New(Deps{Importer: importer}).openCurlImport()
	m.curlImport.input.SetValue("curl https://example.com \\")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)

	require.Nil(t, m.curlImport.preview)
	require.Equal(t, 0, importer.calls)
	require.Contains(t, m.curlImport.input.Value(), "\n")
}

func TestImportModalAllowsUppercaseIInCommandAndSaveName(t *testing.T) {
	m := New(Deps{Importer: curl.NewImporter()}).openCurlImport()
	updated, _ := m.Update(
		tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("curl https://example.com/I")},
	)
	m = requireImportModel(t, updated)
	require.Contains(t, m.curlImport.input.Value(), "/I")

	m.curlImport.preview = &curl.ImportResult{Method: http.MethodGet, URL: "https://example.com"}
	m.curlImport.name.Focus()
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'I'}})
	m = requireImportModel(t, updated)
	require.Equal(t, "I", m.curlImport.name.Value())
}

func TestImportConfirmationPersistsHeadersBodyAndCertificate(t *testing.T) {
	writer := &importedRequestWriter{}
	manager := &importedCertificateManager{}
	configDir := t.TempDir()
	m := New(Deps{
		Writer: writer, Importer: curl.NewImporter(), CertificateManager: manager,
		Config: config.Default(configDir), ConfigDir: configDir,
	})
	m.curlImport.colID = "collection-1"
	m.curlImport.preview = &curl.ImportResult{
		Method: http.MethodPost,
		URL:    "https://example.com/token",
		Headers: http.Header{
			"Content-Type": {"application/x-www-form-urlencoded"},
			"X-Tag":        {"one", "two"},
		},
		Body: "user_id=abc&grant_type=Cert",
		Certificate: &curl.CertificateSpec{
			File: filepath.Join(configDir, "client.p12"), Type: "P12", Password: "literal-password",
		},
	}
	m.mode = importMode

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	require.Equal(t, importMode, m.mode, "the modal stays open until config.toml is written")
	m, saveCmd := finishConfigSave(t, m, cmd)
	require.Equal(t, normalMode, m.mode)
	require.NotNil(t, saveCmd)
	saveCmd()

	require.NotNil(t, writer.request)
	require.JSONEq(
		t,
		`{"Content-Type":["application/x-www-form-urlencoded"],"X-Tag":["one","two"]}`,
		writer.request.Headers,
	)
	require.Equal(t, "user_id=abc&grant_type=Cert", writer.request.Body)
	require.Len(t, manager.cfg.HTTP.ClientCertificates, 1)
	cert := manager.cfg.HTTP.ClientCertificates[0]
	require.Equal(t, "example.com", cert.Host)
	require.Equal(t, "literal-password", cert.Password)

	raw, err := config.Load(configDir)
	require.NoError(t, err)
	require.Equal(t, "literal-password", raw.HTTP.ClientCertificates[0].Password)
}

func TestImportConfirmationPersistsDigestAuth(t *testing.T) {
	writer := &importedRequestWriter{}
	m := New(Deps{
		Writer: writer, Importer: curl.NewImporter(), Config: config.Default(t.TempDir()),
	})
	m.curlImport.colID = "collection-1"
	m.curlImport.preview = &curl.ImportResult{
		Method:     http.MethodGet,
		URL:        "https://example.com/private",
		Headers:    http.Header{},
		AuthType:   "digest",
		AuthConfig: `{"username":"alice","password":"pw"}`,
	}
	m.mode = importMode

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	require.Equal(t, normalMode, m.mode)
	require.NotNil(t, cmd)
	cmd()

	require.NotNil(t, writer.request)
	require.Equal(t, "digest", writer.request.AuthType)
	require.JSONEq(t, `{"username":"alice","password":"pw"}`, writer.request.AuthConfig)
}

func TestImportCancelDoesNotChangeCurrentURL(t *testing.T) {
	m := New(Deps{Importer: curl.NewImporter()})
	m.editor.url.SetValue("https://current.example")
	m = m.openCurlImport()
	m.curlImport.input.SetValue(strings.ReplaceAll(exactIAMCurl, "access.dev", "other.dev"))

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = requireImportModel(t, updated)
	require.Equal(t, normalMode, m.mode)
	require.Equal(t, "https://current.example", m.editor.url.Value())
}

func TestImportCertificateSaveFailureKeepsModalAndRestoresCertificates(t *testing.T) {
	writer := &importedRequestWriter{}
	manager := &importedCertificateManager{}
	configDir := t.TempDir()
	// A regular file where the config directory should be makes the config write fail.
	badConfig := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(badConfig, []byte("file"), 0o600))
	m := New(Deps{
		Writer: writer, Importer: curl.NewImporter(), CertificateManager: manager,
		Config: config.Default(configDir), ConfigDir: badConfig,
	})
	m.curlImport.colID = "collection-1"
	m.curlImport.preview = &curl.ImportResult{
		Method: http.MethodGet,
		URL:    "https://example.com/token",
		Certificate: &curl.CertificateSpec{
			File: filepath.Join(configDir, "client.p12"), Type: "P12",
		},
	}
	m.mode = importMode

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = requireImportModel(t, updated)
	m, next := finishConfigSave(t, m, cmd)
	require.Nil(t, next, "no request is saved when the certificate write fails")
	require.Nil(t, writer.request)
	require.Equal(t, importMode, m.mode)
	require.Contains(t, m.curlImport.errMsg, "Certificate configuration failed")
	require.False(t, m.configSaving)
	require.Empty(t, manager.cfg.HTTP.ClientCertificates,
		"certificate manager restored to the previous config")
}
