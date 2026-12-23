//go:build e2e

package tui_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/tui"
)

func TestE2E_CurlImportPersistsThroughModelAndSQLite(t *testing.T) {
	collection := &domain.Collection{ID: "curl-col", Name: "Imported APIs"}
	st := setupStore(t, collection)
	command := `curl -X POST 'https://access.dev.wealthcareadmin.com/access/connect/token' --header 'Content-Type: application/x-www-form-urlencoded' --header 'Authorization: Bearer secret-token' --header 'X-Trace: first' --header 'X-Trace: second' --data-urlencode 'scope=mbi_api offline_access openid'`

	m := newE2EModel(t, st, &mockExecutor{})
	m = resize(t, m, 130, 42)
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{collection}))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(command), Paste: true})
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlS})
	assertViewContains(t, m, "POST")
	assertViewContains(t, m, "[REDACTED]")

	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("IAM token")})
	m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		m = callUpdate(t, m, runCmd(t, cmd))
	}

	requests, err := st.ListRequests(context.Background(), collection.ID)
	require.NoError(t, err)
	require.Len(t, requests, 1)
	require.Equal(t, "IAM token", requests[0].Name)
	require.Equal(t, http.MethodPost, requests[0].Method)
	var headers http.Header
	require.NoError(t, json.Unmarshal([]byte(requests[0].Headers), &headers))
	require.Equal(t, []string{"first", "second"}, headers.Values("X-Trace"))

	// Import mode deliberately owns the input path; mouse input must not mutate it.
	before := m.View()
	m = callUpdate(t, m, tea.MouseMsg{X: 10, Y: 10, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	require.Equal(t, before, m.View())
}

// Ctrl+V in the import dialog reads the clipboard asynchronously and inserts
// the text at the cursor, both into an empty field and after existing text.
func TestE2E_CurlImportCtrlVPastesIntoInputField(t *testing.T) {
	const command = "curl -X GET https://example.com/pasted"
	restore := tui.StubClipboardForTest(func() (string, error) { return command, nil })
	t.Cleanup(restore)

	collection := &domain.Collection{ID: "paste-col", Name: "Paste APIs"}
	st := setupStore(t, collection)
	m := newE2EModel(t, st, &mockExecutor{})
	m = resize(t, m, 130, 42)
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{collection}))
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})

	paste := func(m tui.Model) tui.Model {
		m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlV})
		require.NotNil(t, cmd, "Ctrl+V must start a clipboard read")
		return callUpdate(t, m, runCmd(t, cmd))
	}

	m = paste(m)
	require.Equal(t, command, m.ImportInputValue(), "paste into an empty import field")

	m = paste(m)
	require.Equal(t, command+command, m.ImportInputValue(), "paste into a non-empty import field inserts at the cursor")
}

// openCurlImport pastes command into the import dialog and submits it.
func openCurlImport(t *testing.T, m tui.Model, command string) tui.Model {
	t.Helper()
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	// The input follows the terminal size while it is open.
	m = resize(t, m, 110, 36)
	m = resize(t, m, 130, 42)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(command), Paste: true})
	return callUpdate(t, m, tea.KeyMsg{Type: tea.KeyCtrlS})
}

// The options of an imported command decide the request that is saved.
func TestE2E_CurlImport_OptionsBecomeTheSavedRequest(t *testing.T) {
	const url = "https://example.test/x"
	for name, tc := range map[string]struct {
		command string
		check   func(*testing.T, *domain.Request, http.Header)
	}{
		"json": {
			`curl --json '{"a":1}' -A agent -e https://ref.test ` + url,
			func(t *testing.T, r *domain.Request, h http.Header) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, `{"a":1}`, r.Body)
				assert.Equal(t, "application/json", h.Get("Content-Type"))
				assert.Equal(t, "application/json", h.Get("Accept"))
				assert.Equal(t, "agent", h.Get("User-Agent"))
				assert.Equal(t, "https://ref.test", h.Get("Referer"))
			},
		},
		"form": {
			`curl -F a=1 --form-string b=@2 ` + url,
			func(t *testing.T, r *domain.Request, _ http.Header) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, domain.BodyTypeMultipart, r.BodyType)
			},
		},
		"get with data and query": {
			`curl -G -d a=1 --url-query b=2 --url ` + url,
			func(t *testing.T, r *domain.Request, h http.Header) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Contains(t, r.URL, "a=1")
				assert.Contains(t, r.URL, "b=2")
				assert.Empty(t, r.Body)
				assert.Empty(t, h.Get("Content-Type"))
			},
		},
		"digest user and cookie": {
			`curl -u me:secret --digest -b k=v ` + url,
			func(t *testing.T, r *domain.Request, h http.Header) {
				assert.Equal(t, domain.AuthTypeDigest, r.AuthType)
				assert.Empty(t, h.Get("Authorization"))
				assert.Equal(t, "k=v", h.Get("Cookie"))
			},
		},
		"transport": {
			`curl -I -L -k --max-redirs 3 -m 1.5 -x proxy.test:8080 -- ` + url,
			func(t *testing.T, r *domain.Request, _ http.Header) {
				assert.Equal(t, http.MethodHead, r.Method)
				assert.True(t, r.Options.SkipTLSVerify)
				assert.Equal(t, 1500, r.Options.TimeoutMS)
				assert.Contains(t, r.Options.Proxy, "proxy.test:8080")
				require.NotNil(t, r.Options.FollowRedirects)
				assert.True(t, *r.Options.FollowRedirects)
				require.NotNil(t, r.Options.MaxRedirects)
				assert.Equal(t, 3, *r.Options.MaxRedirects)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			collection := &domain.Collection{ID: "curl-col", Name: "Imported APIs"}
			st := setupStore(t, collection)
			m := resize(t, newE2EModel(t, st, &mockExecutor{}), 130, 42)
			m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{collection}))
			m = openCurlImport(t, m, tc.command)
			m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Imported")})
			_, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			require.NotNil(t, cmd, "the import must reach the preview and save")
			runCmd(t, cmd)

			requests, err := st.ListRequests(context.Background(), collection.ID)
			require.NoError(t, err)
			require.Len(t, requests, 1)
			headers := http.Header{}
			parsed, err := domain.ParseHeaders(requests[0].Headers)
			require.NoError(t, err)
			for key, values := range parsed {
				headers[http.CanonicalHeaderKey(key)] = values
			}
			tc.check(t, requests[0], headers)
		})
	}
}

// The preview must not show secrets of any credential header.
func TestE2E_CurlImport_PreviewRedactsProxyCredentials(t *testing.T) {
	collection := &domain.Collection{ID: "curl-col", Name: "Imported APIs"}
	m := resize(t, newE2EModel(t, setupStore(t, collection), &mockExecutor{}), 130, 42)
	m = callUpdate(t, m, tui.CollectionsLoadedMsg([]*domain.Collection{collection}))
	m = openCurlImport(t, m,
		`curl -H 'Proxy-Authorization: Basic c2VjcmV0' https://example.test/x`)
	assertViewContains(t, m, "Proxy-Authorization: [REDACTED]")
	assertViewNotContains(t, m, "c2VjcmV0")
}

func TestE2E_CurlImport_RejectsWhatItCannotImport(t *testing.T) {
	for command, want := range map[string]string{
		"curl --nope https://example.test":     "unsupported option",
		"curl -d a=1 -F b=2 https://a.test":    "cannot be mixed",
		"curl https://a.test https://b.test":   "multiple URLs",
		"curl -X POST":                         "no URL found",
		"curl -G -F a=1 https://example.test":  "cannot be combined",
		"curl --max-time x https://a.test":     "needs a number",
		"curl https://example.test --max-time": "requires a value",
	} {
		t.Run(want, func(t *testing.T) {
			m := resize(t, newE2EModel(t, setupStore(t), &mockExecutor{}), 130, 42)
			m = openCurlImport(t, m, command)
			assertViewContains(t, m, want)
		})
	}
}
