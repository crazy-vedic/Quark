//go:build e2e

package tui_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/bruno"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/insomnia"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/tui"
)

// arrived is what the test server received for one request.
type arrived struct {
	method, uri, body string
	header            http.Header
}

// importedApp is the TUI opened on collections another app exported.
type importedApp struct {
	st       *store.Store
	m        tui.Model
	requests map[string]*domain.Request
	url      string
	got      chan arrived
}

// openImported saves trees as the CLI importers do, then opens the TUI.
func openImported(t *testing.T, trees ...*fileformat.Collection) *importedApp {
	t.Helper()
	st := setupStore(t)
	for _, tree := range trees {
		_, err := fileformat.Apply(context.Background(), st, tree, fileformat.ActionDuplicate)
		require.NoError(t, err)
	}
	return openStored(t, st)
}

// openStored opens the TUI on st with a test server to send to.
func openStored(t *testing.T, st *store.Store) *importedApp {
	t.Helper()
	ctx := context.Background()
	app := &importedApp{
		st: st, got: make(chan arrived, 1), requests: map[string]*domain.Request{},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"issued","token_type":"Bearer"}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		app.got <- arrived{r.Method, r.RequestURI, string(body), r.Header}
		_, _ = io.WriteString(w, "received")
	}))
	t.Cleanup(srv.Close)
	app.url = srv.URL
	transport := &http.Transport{}
	t.Cleanup(transport.CloseIdleConnections)
	app.m = resize(t, newE2EModel(t, app.st, exec.New(transport)), 130, 42)
	cols, err := app.st.ListCollections(ctx)
	require.NoError(t, err)
	app.m = callUpdate(t, app.m, tui.CollectionsLoadedMsg(cols))
	for _, col := range cols {
		reqs, err := app.st.ListRequests(ctx, col.ID)
		require.NoError(t, err)
		app.m = callUpdate(t, app.m, tui.RequestsLoadedMsg(col.ID, reqs))
		for _, req := range reqs {
			app.requests[col.Name+"/"+req.Name] = req
		}
	}
	return app
}

// setVars changes variables of a collection's default environment, as the
// user does after an import that left secrets empty.
func (a *importedApp) setVars(t *testing.T, collection string, vars map[string]string) {
	t.Helper()
	ctx := context.Background()
	cols, err := a.st.ListCollections(ctx)
	require.NoError(t, err)
	for _, col := range cols {
		if col.Name != collection {
			continue
		}
		env, err := a.st.GetEnvironmentByName(ctx, col.ID, "default")
		require.NoError(t, err)
		all, err := env.DecodeVars()
		require.NoError(t, err)
		for key, value := range vars {
			all[key] = value
		}
		setTUIEnvironmentVars(t, a.st, env, all)
		return
	}
	require.Fail(t, "no such collection", collection)
}

// send sends "Collection/Request" from the request pane.
func (a *importedApp) send(t *testing.T, name string) arrived {
	t.Helper()
	req := a.requests[name]
	require.NotNil(t, req, "request %q was not imported", name)
	m := sendRequest(t, a.m, req)
	require.NotNil(t, m.Response(), m.View())
	assertViewContains(t, m, "200")
	select {
	case got := <-a.got:
		return got
	default:
		require.Fail(t, "nothing was sent for "+name)
		return arrived{}
	}
}

func brunoFixture(t *testing.T) *bruno.Result {
	t.Helper()
	res, err := bruno.Read(filepath.Join("..", "..", "..", "internal", "bruno", "testdata", "shop"))
	require.NoError(t, err)
	return res
}

// A Bruno collection opens in the TUI with its folders, and its requests are
// sent with the folder and collection settings they had in Bruno.
func TestE2E_BrunoImport_BrowseAndSend(t *testing.T) {
	app := openImported(t, brunoFixture(t).Collection)
	tree := app.m.WithFocus(tui.SidebarPane)
	assertViewContains(t, tree, "Shop API")
	assertViewContains(t, tree, "Log in")
	tree = runePress(t, tree, "jjl") // past the requests, then open the folder
	assertViewContains(t, tree, "Order desk")
	assertViewContains(t, tree, "Find order")
	assertViewContains(t, tree, "Refunds")
	app.setVars(t, "Shop API", map[string]string{
		"baseUrl": app.url, "orderId": "o-1", "HOSTNAME": "box", "clientSecret": "cs",
	})

	got := app.send(t, "Order desk/Find order")
	assert.Equal(t, "/orders/o-1/lines?page=1&sort=asc", got.uri, "the disabled parameter stays off")
	assert.Equal(t, "desk-key", got.header.Get("X-Shop-Key"), "folder auth")
	assert.Equal(t, "orders", got.header.Get("X-Desk"), "folder header")
	assert.Equal(t, "quark", got.header.Get("X-Client"), "collection header")

	got = app.send(t, "Shop API/Log in")
	assert.Equal(t, "POST", got.method)
	assert.JSONEq(t, `{"user":"ada","site":"http://shop.test","nested":{}}`, got.body)
	assert.Equal(t, "box", got.header.Get("X-Machine"))
	assert.Len(t, got.header.Get("X-Request-Id"), 36)
	assert.Empty(t, got.header.Get("X-Trace"), "a disabled header is not sent")
	assert.Empty(t, got.header.Get("Authorization"), "auth: none stops the collection's token")

	got = app.send(t, "Refunds/Create")
	assert.Equal(t, "REFUND", got.method)
	assert.Equal(t, "reason=broken+%26+late&order+id=o-1", got.body)

	got = app.send(t, "Order desk/Search")
	assert.Equal(t, "Bearer issued", got.header.Get("Authorization"))
	assert.JSONEq(t, `{"query":"query Find($id: ID!) {\n  order(id: $id) { total }\n}",`+
		`"variables":{"id":"o-1"}}`, got.body)
}

// The request pane shows the imported query switches, and turning the
// disabled one on sends it.
func TestE2E_BrunoImport_DisabledQueryCanBeSwitchedOn(t *testing.T) {
	app := openImported(t, brunoFixture(t).Collection)
	params, err := domain.ParseRequestParams(app.requests["Order desk/Find order"].Params)
	require.NoError(t, err)
	require.Len(t, params.DisabledQuery, 1)
	m := app.m.WithFocus(tui.RequestPane).WithActiveRequest(app.requests["Order desk/Find order"]).
		WithURLValue(app.requests["Order desk/Find order"].URL)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	assertViewContains(t, m, "verbose")
	assertViewContains(t, m, "sort")
}

// Headers switched off in Bruno and Insomnia arrive switched off. Switching one
// on in the header editor sends it.
func TestE2E_AppImport_DisabledHeadersCanBeSwitchedOn(t *testing.T) {
	app := openImported(t, brunoFixture(t).Collection, insomniaFixture(t, "v5.yaml").Collections[0])
	for _, root := range []string{"Shop API", "Garden"} {
		app.setVars(t, root, map[string]string{"baseUrl": app.url, "HOSTNAME": "box"})
	}
	for name, want := range map[string]string{
		"Shop API/Log in": "secret-trace-value", "Beds/Add bed": "hidden-trace-value",
	} {
		req := app.requests[name]
		m := app.m.WithFocus(tui.RequestPane).WithActiveRequest(req).
			WithMethod(req.Method).WithURLValue(req.URL)
		m = runePress(t, m, "h")
		assertViewContains(t, m, "[ ] X-Trace: "+want)
		for i, pair := range m.HeaderPairs() {
			if pair.Key == "X-Trace" {
				m = runePress(t, m, strings.Repeat("j", i)+"t")
			}
		}
		assertViewContains(t, m, "[x] X-Trace: "+want)
		m, cmd := callUpdateWithCmd(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		require.NotNil(t, cmd)
		executeCmdUpdate(t, m, cmd)

		saved, err := app.st.GetRequest(context.Background(), req.ID)
		require.NoError(t, err)
		app.requests[name] = saved
		assert.Equal(t, want, app.send(t, name).header.Get("X-Trace"))
	}
}

func insomniaFixture(t *testing.T, name string) *insomnia.Result {
	t.Helper()
	res, err := insomnia.ReadFile(
		filepath.Join("..", "..", "..", "internal", "insomnia", "testdata", name))
	require.NoError(t, err)
	return res
}

// An Insomnia version 5 export opens in the TUI and its requests are sent
// with the values of their folder and environment.
func TestE2E_InsomniaImport_BrowseAndSend(t *testing.T) {
	app := openImported(t, insomniaFixture(t, "v5.yaml").Collections...)
	assertViewContains(t, app.m, "Garden")
	assertViewContains(t, app.m, "Upload photo")
	assertViewContains(t, app.m, "Beds")
	app.setVars(t, "Garden", map[string]string{
		"baseUrl": app.url, "clientSecret": "cs", "apiToken": "tok",
	})

	got := app.send(t, "Beds/List plants")
	assert.Equal(t, "/beds/b-1/plants?page=1&q=red%20%26%20green", got.uri)
	assert.Equal(t, "bed-key", got.header.Get("X-Garden-Key"), "folder auth")
	assert.Equal(t, "north", got.header.Get("X-Zone"), "folder header")
	assert.Equal(t, "quark", got.header.Get("X-Client"), "collection header")

	got = app.send(t, "Beds/Add bed")
	assert.Contains(t, got.body, `"name": "Roses"`)
	assert.NotContains(t, got.body, "{{")
	assert.Equal(t, "south", got.header.Get("X-Zone"), "the request's own header wins")
	assert.Empty(t, got.header.Get("X-Garden-Key"), "auth none stops the folder's key")

	got = app.send(t, "Garden/Log in")
	assert.Equal(t, "user=ada+%26+co", got.body)
	assert.Equal(t, "Basic YWRhOmhpZGRlbi1wYXNzd29yZA==", got.header.Get("Authorization"))

	got = app.send(t, "Deep/Count")
	assert.Equal(t, "Bearer issued", got.header.Get("Authorization"))
	assert.JSONEq(t, `{"query":"query Count($bed: ID!) { count(bed: $bed) }",`+
		`"variables":{"bed":"b-1"}}`, got.body)
}

// A version 4 export holds several workspaces; each one opens as a
// collection of its own.
func TestE2E_InsomniaImport_Version4Workspaces(t *testing.T) {
	app := openImported(t, insomniaFixture(t, "v4.json").Collections...)
	assertViewContains(t, app.m, "Books")
	assertViewContains(t, app.m, "Other")
	app.setVars(t, "Books", map[string]string{"base_url": app.url})
	got := app.send(t, "Inner/Get book")
	assert.Equal(t, "/books/7?lang=en", got.uri)
}

// A Swagger 2.0 file imports through the OpenAPI dialog, and its requests can be
// sent once baseUrl and the credentials are set.
func TestE2E_SwaggerImport_DialogImportsAndRequestsAreSent(t *testing.T) {
	st := setupStore(t)
	spec, err := filepath.Abs(
		filepath.Join("..", "..", "..", "internal", "openapi", "testdata", "swagger.json"))
	require.NoError(t, err)
	m := openAPIModel(t, st, keybindings.DefaultKeybindings())
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	assertViewContains(t, m, "OpenAPI 3.x or Swagger 2.0 file")
	m = importOpenAPIPath(t, m, spec)
	assertViewContains(t, m, "Imported 8 requests (1 folder) into")
	assertViewContains(t, m, `file field "image" has no file`)
	m = callUpdate(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	assertViewContains(t, m, "Depot")

	app := openStored(t, st)
	const root = "Depot \U0001F4E6"
	app.setVars(t, root, map[string]string{
		"baseUrl": app.url, "apiKey": "k-1", "username": "ada", "password": "pw",
	})

	got := app.send(t, "crates/List crates")
	assert.Equal(t, "/sites/s-1/crates?state=full%2Copen&k=k-1", got.uri)
	assert.Equal(t, "t-1", got.header.Get("X-Trace"))

	got = app.send(t, "crates/Add crate")
	assert.JSONEq(t, `{"label":"Apples","weight":12.5,"lid":{"open":false}}`, got.body)
	assert.Equal(t, "Basic YWRhOnB3", got.header.Get("Authorization"))

	got = app.send(t, root+"/Print label")
	assert.Equal(t, "text=Top+%26+bottom&copies=2", got.body)
	assert.Equal(t, "application/x-www-form-urlencoded", got.header.Get("Content-Type"))

	got = app.send(t, root+"/Upload label")
	assert.Contains(t, got.header.Get("Content-Type"), "multipart/form-data; boundary=")
	assert.Contains(t, got.body, `name="note"`)
}
