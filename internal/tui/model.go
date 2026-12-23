// Package tui implements the bubbletea TUI for Quark.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/postmanimport"
	"github.com/crazy-vedic/quark/internal/search"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/theme"
	"github.com/crazy-vedic/quark/internal/timing"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
	"github.com/crazy-vedic/quark/internal/updates"
)

// --- Layout enums ---

// paneID identifies which pane has keyboard focus.
type paneID int

const (
	sidebarPane paneID = iota
	requestPane
	responsePane
)

// modeID identifies the current overlay/modal mode.
type modeID int

const (
	normalMode modeID = iota
	searchMode
	viewerMode
	helpMode
	importMode
	envMode
	collectionPromptMode
	scheduleMode
	clientCertMode
	postmanImportMode
	wsMode
	overdueRunsMode
	jumpMode
	collectionSettingsMode
)

// promptType identifies which collection prompt is active.
type promptType int

const (
	promptNone promptType = iota
	promptAdd
	promptRename
	promptDeleteConfirm
	promptDeleteTiny
	promptDeleteRequestConfirm
	promptAddRequest
	promptAddEnv
	promptMoveRequest
)

const deleteToken = "delete"

// helpEditState tracks the sub-state of the interactive help overlay.
type helpEditState int

const (
	helpViewing helpEditState = iota
	helpRecording
	helpError
	helpConfirmResetAll
)

// requestField identifies which sub-field is active in the request pane.
type requestField int

const (
	noneField requestField = iota
	urlField
	bodyField
	headersField
	authField
	paramsField // query params; shares the header pair editor state
	methodField
	extractField
	pathField // URL path placeholder values; shares the header pair editor state
	assertField
	scriptField
	bodyFormField // form-urlencoded body rows; shares the header pair editor state
	optionsField
)

// responseTabID identifies which tab is active in the response pane.
type responseTabID int

const (
	bodyTab responseTabID = iota
	headersTab
	rawTab
)

// --- Message types ---

// httpResponseMsg is sent when an HTTP request completes successfully.
type httpResponseMsg struct {
	requestID string
	result    *exec.ExecuteResult
	logs      []string // console.log lines from the request's scripts
}

// httpErrMsg is sent when an HTTP request fails.
type httpErrMsg struct {
	requestID string
	err       error
}

// collectionsLoadedMsg carries the result of ListCollections.
type collectionsLoadedMsg struct{ collections []*domain.Collection }

// requestsLoadedMsg carries requests for a collection.
type requestsLoadedMsg struct {
	collectionID string
	requests     []*domain.Request
}

// requestMovedMsg reports a request saved under a new collection, with the
// refreshed request lists of both the old and the new collection.
type requestMovedMsg struct {
	requestID    string
	from, to     string
	toLabel      string
	name         string
	fromRequests []*domain.Request
	toRequests   []*domain.Request
}

// lastRequestLoadedMsg carries the request remembered from the previous TUI session.
type lastRequestLoadedMsg struct {
	request *domain.Request
}

// errLoadMsg carries a data-loading error.
type errLoadMsg struct{ err error }

// searchResultsMsg carries search hits.
type searchResultsMsg struct {
	hits     []*search.SearchHit
	failures []search.CollectionFailure
}

type viewerClipboardMsg struct{ err error }
type curlExportClipboardMsg struct{ err error }

type postmanImportResultMsg struct {
	result postmanimport.Result
	err    error
}

// executionHistoryLoadedMsg carries persisted executions for a request.
type executionHistoryLoadedMsg struct {
	requestID  string
	executions []*domain.Execution
}

// executionBodyLoadedMsg carries one history entry loaded with its body.
type executionBodyLoadedMsg struct {
	requestID string
	execution *domain.Execution
}

// collectionSavedMsg is sent when a collection is saved successfully.
type collectionSavedMsg struct{}

// collectionSavedErrMsg is sent when a collection save fails.
type collectionSavedErrMsg struct{ err error }

// promptCompletedMsg wraps a successful prompt action so prompt teardown
// happens in one place before the follow-up success message is handled.
type promptCompletedMsg struct{ inner tea.Msg }

type scheduledRunSavedMsg struct {
	runAt time.Time
}

type scheduledRunSaveErrMsg struct{ err error }

type scheduledRunWakeMsg struct {
	seq int
}

type scheduledRunMissedMsg struct {
	seq  int
	name string
}

type scheduledRunBackgroundResultMsg struct {
	sent   []scheduledRunSuccess
	failed []scheduledRunFailure
}

type scheduledRunSuccess struct {
	requestID string
	label     string
	name      string
	result    *exec.ExecuteResult
}

type scheduledRunFailure struct {
	name string
	err  error
}

type updateCheckMsg struct {
	available      bool
	latest         string
	upgradeCommand string
	err            error
}

// --- Model ---

// Model is the root bubbletea model for Quark's TUI.
// It is a value type — all Update methods use value receivers, making it
// goroutine-safe through the bubbletea message loop.
type Model struct {
	// --- Dependencies (injected via Deps — all narrow interfaces) ---
	lister          store.CollectionLister
	reader          store.RequestReader
	writer          store.RequestWriter
	colWriter       store.CollectionWriter // for add/rename/delete collections
	collDefaults    store.CollectionDefaultsWriter
	collSettings    collectionSettings
	executionReader store.ExecutionReader
	executor        RequestExecutor // narrow interface; *exec.Executor satisfies this
	searcher        RequestSearcher // narrow interface; *search.Searcher satisfies this
	importer        CurlImporter    // narrow interface; *curl.Importer satisfies this
	postmanImporter PostmanImporter
	envReader       EnvironmentHierarchyReader // narrow interface; *store.Store satisfies this
	envWriter       store.EnvironmentWriter    // narrow interface; *store.Store satisfies this
	activeEnvStore  store.ActiveEnvironmentStore
	scheduler       store.ScheduledRunStore
	cfg             config.Config
	goos            string                             // platform for key labels and example paths: a runtime.GOOS value
	lastMouseAt     time.Time                          // last mouse event; stray mouse-report pieces shortly after it are dropped
	pasteTicket     uint64                             // last Ctrl+V request issued; 0 means none, and results with ticket 0 are ignored
	pasteApplied    uint64                             // last ticket whose result was applied; results apply in ticket order
	pasteHeld       map[uint64]textedit.PasteResultMsg // out-of-order results waiting for earlier tickets
	editKeys        *textedit.Keymap                   // built from cfg by cacheTextKeys; nil falls back to building it
	theme           theme.Theme
	styles          styleSet
	terminalDark    bool
	themeFileHash   [32]byte
	themeWatchError string
	ctx             context.Context // root context; cancelled when main signals shutdown
	now             func() time.Time

	// --- Layout ---
	width, height int
	focus         paneID
	mode          modeID
	forceDim      DimMode // DimAuto = choose from size; otherwise force that tier
	stickyDim     DimMode // last auto-selected tier (DimAuto = unset); hysteresis sticky

	// configSaving is true while a config.toml write runs in a tea.Cmd.
	configSaving bool

	// --- Help overlay editor state ---
	helpCursor       int
	helpEditState    helpEditState
	helpEditAction   string
	helpEditErrMsg   string
	helpScrollOffset int
	helpSearch       bool

	// --- Sidebar state (collection tree, cursor, scroll) ---
	sidebar sidebarState

	// --- Request pane state ---
	activeRequest *domain.Request // currently selected request (template)
	urlInput      textinput.Model
	method        string
	methodInput   textinput.Model // typed method, shown in the badge slot while methodField is active
	preEditMethod string          // method saved when editing starts; restored on Esc
	activeField   requestField    // which inline field is active in the request pane
	preEditURL    string          // URL value saved when editing starts; restored on Esc
	preEditBody   string          // Body value saved when editing starts; restored on Esc
	execProcess   execProcessFunc // nil = tea.ExecProcess; tests run the editor synchronously

	// --- Response state ---
	response            *exec.ExecuteResult
	responseTab         responseTabID
	responseText        scrollableText
	viewerText          scrollableText
	viewerCopy          string
	viewerContent       string
	viewerFind          textinput.Model
	viewerFindOpen      bool
	viewerLastMatch     int
	viewerMatches       []int
	viewerFilter        viewerFilterState
	jump                jumpState
	lastTextClick       time.Time
	lastTextClickX      int
	lastTextClickY      int
	lastTextClickSource string
	executions          []*domain.Execution
	execCursor          int
	historyMarks        []string // execution IDs marked for comparison, in mark order

	// --- In-flight request ---
	cancel  context.CancelFunc
	loading bool
	// wsDialCtx is the context of the latest send. A WebSocket handshake that
	// returns under another context was superseded and is closed.
	wsDialCtx context.Context
	// ws is the open WebSocket session shown in wsMode.
	ws wsState
	// streamSeq numbers dispatches so stream items from a replaced request
	// are dropped. streaming is set while a text/event-stream response is
	// being shown event by event; streamBody holds the events so far.
	streamSeq    int
	streaming    bool
	streamEvents int
	streamBody   []byte

	// --- Error / success state ---
	err                   error             // unexpected / fatal error
	requestValidationErrs map[string]string // request ID → Tier 1 validation error (invalid URL etc.)
	statusErr             string            // Tier 2 — timeout, retryable
	statusSuccess         string            // Tier 3 — body/headers saved, etc.
	updateStatus          string            // update available notification (e.g., "update: v1.2.3")

	// --- Search modal ---
	searchInput      textinput.Model
	searchResults    []*search.SearchHit
	searchCursor     int
	searchScroll     int
	searchCancel     context.CancelFunc // cancel func for the in-flight search goroutine
	searched         bool               // true once the first searchResultsMsg arrives
	commands         []commandPaletteItem
	themePreviewBase *theme.Theme

	// --- Import modal ---
	importPreview *curl.ImportResult
	importReplace bool // dialog replaces the active request instead of creating one
	importInput   textarea.Model
	importError   string
	importID      string
	importName    textinput.Model
	importColID   string
	postmanPath   textinput.Model
	postmanBusy   bool
	postmanOutput string

	// --- Collection prompt modal ---
	promptMode               promptType
	promptInput              textinput.Model
	promptTargetID           string // collection ID for rename/delete; empty for add
	promptTargetCollectionID string // collection ID when the target is a request

	// --- Schedule modal ---
	scheduleInput    textinput.Model
	scheduleTimerSeq int

	// --- Overdue scheduled runs prompt (shown once at startup) ---
	overdueRuns   []overdueRun
	overdueCursor int
	// deferredRuns holds IDs of overdue runs the user chose to decide on
	// later. They stay pending in the store but never fire this session.
	deferredRuns map[string]bool

	// --- Client certificate modal ---
	clientCerts        []config.ClientCertificate
	clientCertCursor   int
	clientCertEditing  bool
	clientCertField    int
	clientCertHost     textinput.Model
	clientCertFile     textinput.Model
	clientCertType     textinput.Model
	clientCertKeyFile  textinput.Model
	clientCertCAFile   textinput.Model
	clientCertPassword textinput.Model
	clientCertError    string

	// --- Body / Header inline editor ---
	bodyTextarea     textarea.Model
	requestText      scrollableText
	headerPairs      []headerPair
	headerCursor     int
	headerEditing    bool
	cookieEditing    bool // the header editor is editing the Cookie header's rows
	headerKeyInput   textinput.Model
	headerValueInput textinput.Model
	authEditor       authEditor
	optionsEditor    optionsEditor
	extract          extractEditor
	assert           assertEditor
	scripts          scriptEditor

	// --- Text selection state (keyboard and mouse) ---
	urlSelection          textedit.Selection // selection in URL input
	methodSelection       textedit.Selection // selection in the method input
	bodySelection         textedit.Selection // selection in body textarea
	bodyView              *bodyViewCache     // last rendered body view; shared by Model copies
	headerKeySelection    textedit.Selection // selection in header key input
	headerValueSelection  textedit.Selection // selection in header value input
	searchSelection       textedit.Selection // selection in search input
	viewerFindSelection   textedit.Selection // selection in viewer find input
	viewerFilterSelection textedit.Selection // selection in viewer filter input
	importInputSelection  textedit.Selection // selection in import textarea

	// --- Misc ---
	tmuxDetected    bool
	tmuxWarning     string
	showTmuxWarning bool   // BUG-010: true only until first keypress after startup
	version         string // current app version for update checking

	// DebugLog, when non-nil, receives a timestamped line for every key message.
	debugLog *os.File
	timing   *timing.Collector

	// configDir is the directory where config.toml and the DB are stored.
	configDir          string
	certificateManager CertificateManager
	// --- Environment state ---
	activeEnv map[string]string // collectionID → envID
	// envNameCache holds the active env name shown in the status bar. It is a
	// pointer so that activeEnvName, which runs on a copy of the Model during
	// View, can fill it: fields written through a value receiver are lost.
	envNameCache *envNameCache
	envEditor    envEditor // env editor modal state

	// resolver maps keys to actions. Immutable after construction; replaced on rebinding.
	resolver *keybindings.Resolver
}

// headerPair is a single key-value entry in the pair editor, which edits
// both headers and query params.
type headerPair struct {
	Key   string
	Value string
	// Disabled and raw are used by the query param editor only: a disabled
	// param stays in the list but not in the URL, and raw is its encoded
	// segment from the URL (see domain.QueryParam.Raw).
	Disabled bool
	raw      string
}

type authRowID int

const (
	authRowType authRowID = iota
	authRowToken
	authRowUsername
	authRowPassword
	authRowAPIKeyIn
	authRowAPIKeyName
	authRowAPIKeyValue
	authRowAuthURL
	authRowTokenURL
	authRowClientID
	authRowClientSecret
	authRowScope
)

type authEditor struct {
	authType          string
	apiKeyIn          string
	cursor            int
	editing           bool
	tokenInput        textinput.Model
	usernameInput     textinput.Model
	passwordInput     textinput.Model
	apiKeyNameInput   textinput.Model
	apiKeyValueInput  textinput.Model
	authURLInput      textinput.Model
	tokenURLInput     textinput.Model
	clientIDInput     textinput.Model
	clientSecretInput textinput.Model
	scopeInput        textinput.Model
	// Selection state for each auth field
	tokenSelection        textedit.Selection
	usernameSelection     textedit.Selection
	passwordSelection     textedit.Selection
	apiKeyNameSelection   textedit.Selection
	apiKeyValueSelection  textedit.Selection
	authURLSelection      textedit.Selection
	tokenURLSelection     textedit.Selection
	clientIDSelection     textedit.Selection
	clientSecretSelection textedit.Selection
	scopeSelection        textedit.Selection
}

// Deps holds all TUI dependencies.
type Deps struct {
	Lister          store.CollectionLister
	Reader          store.RequestReader
	Writer          store.RequestWriter
	ColWriter       store.CollectionWriter // for add/rename/delete collections
	ExecutionReader store.ExecutionReader
	EnvReader       EnvironmentHierarchyReader
	EnvWriter       store.EnvironmentWriter
	ActiveEnvStore  store.ActiveEnvironmentStore
	Scheduler       store.ScheduledRunStore
	Executor        RequestExecutor // accepts *exec.Executor or any fake
	Searcher        RequestSearcher // accepts *search.Searcher or any fake
	Importer        CurlImporter    // accepts *curl.Importer or any fake
	PostmanImporter PostmanImporter
	Config          config.Config
	// ConfigWarnings are shown once in the status bar at startup, for
	// config.toml keys Quark does not recognise.
	ConfigWarnings []string
	Resolver       *keybindings.Resolver
	// GOOS is the platform whose key labels, default bindings and example
	// paths the TUI shows (a runtime.GOOS value). Empty means the host
	// platform. Tests set it to exercise other platforms.
	// CollectionDefaults saves a collection's inherited auth and headers from
	// the collection settings modal.
	CollectionDefaults store.CollectionDefaultsWriter
	GOOS               string
	// Ctx is the root context for all background operations. If nil,
	// context.Background() is used. Pass main.go's signal-aware context
	// so TUI goroutines are cancelled when the process receives SIGINT/SIGTERM.
	Ctx context.Context
	// Now returns the current time for scheduling. If nil, time.Now is used.
	Now func() time.Time
	// DebugLog, if set, receives a timestamped line for every key message.
	DebugLog *os.File
	// Timing enables opt-in operation timing. Nil uses timing.Default().
	Timing *timing.Collector
	// ConfigDir is the directory where config.toml and the DB are stored.
	// Used when persisting keybinding changes.
	ConfigDir string
	// CertificateManager reloads host-scoped client certificates after the
	// certificate modal saves configuration.
	CertificateManager CertificateManager
	// ForceDim permanently forces a density tier (wide|narrow|tiny|absurd).
	// DimAuto (zero) selects the tier from the terminal size.
	ForceDim DimMode
	// Version is the current application version (e.g., "1.0.0").
	// Used for update checking. If empty, update checks are skipped.
	Version string
}

// New constructs the root TUI model and detects multiplexer conflicts.
func New(deps Deps) Model {
	goos := deps.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	certFileHint, certKeyHint, certCAHint := clientCertPlaceholders(goos)

	urlInput := textinput.New()
	urlInput.Placeholder = "https://..."
	urlInput.CharLimit = 2048

	methodInput := textinput.New()
	methodInput.Placeholder = "METHOD"
	methodInput.Prompt = ""
	methodInput.CharLimit = 32

	searchInput := textinput.New()
	searchInput.Placeholder = searchPlaceholder
	searchInput.CharLimit = 256

	viewerFind := textinput.New()
	viewerFind.Placeholder = "find in text..."
	viewerFind.CharLimit = 256

	viewerFilterInput := textinput.New()
	viewerFilterInput.Placeholder = "jq expression, e.g. .items[].id"
	viewerFilterInput.CharLimit = 1024

	importName := textinput.New()
	importName.Placeholder = "request name"
	importName.CharLimit = 128
	postmanPath := textinput.New()
	postmanPath.Placeholder = "Path to .postman_collection.json or export directory"
	postmanPath.CharLimit = 4096

	importTA := textarea.New()
	importTA.Placeholder = "Paste a complete curl command..."
	importTA.SetHeight(10)
	importTA.CharLimit = 4 << 20

	promptInput := textinput.New()
	promptInput.CharLimit = 128

	scheduleInput := textinput.New()
	scheduleInput.Placeholder = "10m, in 1h, 2026-06-25 18:30"
	scheduleInput.CharLimit = 64

	clientCertHost := textinput.New()
	clientCertHost.Placeholder = "api.example.com"
	clientCertHost.CharLimit = 253
	clientCertFile := textinput.New()
	clientCertFile.Placeholder = certFileHint
	clientCertFile.CharLimit = 2048
	clientCertType := textinput.New()
	clientCertType.Placeholder = "P12 or PEM"
	clientCertType.CharLimit = 8
	clientCertKeyFile := textinput.New()
	clientCertKeyFile.Placeholder = certKeyHint
	clientCertKeyFile.CharLimit = 2048
	clientCertCAFile := textinput.New()
	clientCertCAFile.Placeholder = certCAHint
	clientCertCAFile.CharLimit = 2048
	clientCertPassword := textinput.New()
	clientCertPassword.EchoMode = textinput.EchoPassword
	clientCertPassword.CharLimit = 512

	bodyTA := textarea.New()
	bodyTA.Placeholder = "Enter request body..."
	bodyTA.SetHeight(5)

	extractVarInput, extractSrcInput := newExtractInputs()
	headerKeyInput := textinput.New()
	headerKeyInput.Placeholder = "Header key"
	headerKeyInput.CharLimit = 128

	headerValueInput := textinput.New()
	headerValueInput.Placeholder = "Header value"
	headerValueInput.CharLimit = 2048

	rootCtx := deps.Ctx
	if rootCtx == nil {
		rootCtx = context.Background()
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}

	m := Model{
		lister:          deps.Lister,
		collDefaults:    deps.CollectionDefaults,
		reader:          deps.Reader,
		writer:          deps.Writer,
		colWriter:       deps.ColWriter,
		executionReader: deps.ExecutionReader,
		executor:        deps.Executor,
		searcher:        deps.Searcher,
		importer:        deps.Importer,
		postmanImporter: deps.PostmanImporter,
		cfg:             deps.Config,
		goos:            goos,
		ctx:             rootCtx,
		method:          deps.Config.UI.DefaultMethod,
		urlInput:        urlInput,
		methodInput:     methodInput,
		searchInput:     searchInput,
		viewerFind:      viewerFind,
		viewerFilter:    viewerFilterState{input: viewerFilterInput},
		importName:      importName,
		postmanPath:     postmanPath,
		importInput:     importTA,
		promptInput:     promptInput,
		bodyTextarea:    bodyTA,
		extract: extractEditor{
			varInput: extractVarInput,
			srcInput: extractSrcInput,
		},
		assert:                assertEditor{input: newAssertInput()},
		requestText:           scrollableText{cache: &scrollableTextCache{}},
		responseText:          scrollableText{cache: &scrollableTextCache{}},
		viewerText:            scrollableText{cache: &scrollableTextCache{}},
		headerKeyInput:        headerKeyInput,
		headerValueInput:      headerValueInput,
		requestValidationErrs: make(map[string]string),
		sidebar: sidebarState{
			expanded:                make(map[string]bool),
			collectionRequests:      make(map[string][]*domain.Request),
			initialSelectionPending: true,
			reqCursor:               -1, // start on collection, not on a request
		},
		focus:              sidebarPane,
		debugLog:           deps.DebugLog,
		timing:             collectorOrDefault(deps.Timing),
		configDir:          deps.ConfigDir,
		certificateManager: deps.CertificateManager,
		forceDim:           deps.ForceDim,
		resolver:           resolverOrDefault(deps.Resolver, deps.Config),
		envReader:          deps.EnvReader,
		envNameCache:       &envNameCache{},
		envWriter:          deps.EnvWriter,
		activeEnvStore:     deps.ActiveEnvStore,
		scheduler:          deps.Scheduler,
		activeEnv:          make(map[string]string),
		now:                now,
		bodyView:           &bodyViewCache{},
		scheduleInput:      scheduleInput,
		clientCertHost:     clientCertHost,
		clientCertFile:     clientCertFile,
		clientCertType:     clientCertType,
		clientCertKeyFile:  clientCertKeyFile,
		clientCertCAFile:   clientCertCAFile,
		clientCertPassword: clientCertPassword,
		scheduleTimerSeq:   1,
		version:            deps.Version,
		scripts:            scriptEditor{area: newScriptArea()},
	}

	// Detect tmux/screen keybinding conflicts.
	if os.Getenv("TMUX") != "" {
		m.tmuxDetected = true
		m.showTmuxWarning = true // BUG-010: show briefly on startup
		m.tmuxWarning = "tmux detected: some " + m.keyLabelOr(
			keybindings.ActionDeleteWord, "key",
		) + " bindings may be intercepted"
	} else if os.Getenv("STY") != "" {
		m.tmuxDetected = true
		m.showTmuxWarning = true
		m.tmuxWarning = "GNU screen detected: some " + m.keyLabelOr(
			keybindings.ActionDeleteWord, "key",
		) + " bindings may be intercepted"
	}

	m.cacheTextKeys()
	m.terminalDark = lipgloss.HasDarkBackground()
	selected, err := theme.Resolve(deps.ConfigDir, deps.Config.UI.Theme, m.terminalDark)
	if err != nil {
		selected, _ = theme.Resolve(deps.ConfigDir, "auto", m.terminalDark)
		m.statusErr = err.Error()
	}
	if len(deps.ConfigWarnings) > 0 && m.statusErr == "" {
		m = m.status("warn", strings.Join(deps.ConfigWarnings, "; "))
	}
	return m.useTheme(selected)
}

// resolverOrDefault returns a resolver built from cfg.Keybindings when r is nil.
// Guarantees tests that pass Deps{} still get a resolver so hardcoded fallbacks
// are never reached at runtime.
func resolverOrDefault(r *keybindings.Resolver, cfg config.Config) *keybindings.Resolver {
	if r != nil {
		return r
	}
	binds := cfg.Keybindings
	if binds.Quit == "" {
		binds = keybindings.DefaultKeybindings()
	}
	return keybindings.NewResolver(binds)
}

// Init loads collections on startup.
// Returns nil if lister is not injected (e.g. in unit tests that drive Update directly).
func (m Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.configDir != "" && !theme.IsBuiltin(m.theme.Name) {
		cmds = append(cmds, themeWatchTick())
	}
	// Check for updates in background (non-blocking)
	if m.cfg.Updates.Check {
		cmds = append(cmds, m.checkUpdatesCmd(m.ctx, m.cfg))
	}
	if m.lister != nil {
		cmds = append(cmds, loadCollectionsCmd(m.ctx, m.lister))
	}
	if m.scheduler != nil {
		cmds = append(cmds, startupScheduleCmd(
			m.ctx,
			m.scheduler,
			m.lister,
			m.reader,
			m.now,
			m.scheduleTimerSeq,
		))
	}
	return tea.Batch(cmds...)
}

// --- Commands ---

func (m Model) checkUpdatesCmd(ctx context.Context, cfg config.Config) tea.Cmd {
	return func() tea.Msg {
		// Skip if version not provided
		if m.version == "" {
			return updateCheckMsg{available: false, latest: "", err: nil}
		}

		// Load saved state to check if we should skip this check
		state, err := updates.LoadReleaseState(m.configDir)
		if err == nil && !state.ShouldCheck() {
			// Use cached latest version if available
			if state.LatestVersion != "" {
				return updateCheckMsg{available: false, latest: state.LatestVersion, err: nil}
			}
			return updateCheckMsg{available: false, latest: "", err: nil}
		}

		// Create a short timeout for update check (don't block startup)
		checkCtx, cancel := context.WithTimeout(ctx, cfg.Updates.Timeout.Duration)
		defer cancel()

		// Detect installation channel
		channel := updates.DetectChannel()

		// Create appropriate source based on channel
		var source updates.Source
		switch channel {
		case updates.ChannelBrew:
			source = updates.NewBrewSource("crazy-vedic/quark", "quark")
		case updates.ChannelApt:
			source = updates.NewAptSource("quark")
		case updates.ChannelWinget:
			source = updates.NewWingetSource("Quark.Quark")
		case updates.ChannelBinary:
			// For binary channel installs, check against the GitHub releases source
			source = updates.NewGitHubSource("crazy-vedic/quark")
		case updates.ChannelNpm:
			source = updates.NewNpmSource("@quark-client/quark")
		default:
			return updateCheckMsg{available: false, latest: "", err: nil}
		}

		// Check for updates
		available, latest, err := source.IsUpdateAvailable(checkCtx, m.version)
		if err != nil {
			// Save failed check state
			failedState := state.WithFailedCheck(
				err, cfg.Updates.RetryAfterFailure.Duration,
			)
			_ = updates.SaveReleaseState(m.configDir, failedState)
			// Silently ignore check failures
			return updateCheckMsg{available: false, latest: "", upgradeCommand: "", err: nil}
		}

		// Save successful check state
		successState := state.WithSuccessfulCheck(latest, cfg.Updates.CheckInterval.Duration)
		_ = updates.SaveReleaseState(m.configDir, successState)

		if available && latest != "" {
			return updateCheckMsg{
				available: true, latest: latest, upgradeCommand: source.UpgradeCommand(), err: nil,
			}
		}

		return updateCheckMsg{available: false, latest: latest, upgradeCommand: "", err: nil}
	}
}

func loadCollectionsCmd(ctx context.Context, lister store.CollectionLister) tea.Cmd {
	return func() tea.Msg {
		cols, err := lister.ListCollections(ctx)
		if err != nil {
			return errLoadMsg{err: err}
		}
		return collectionsLoadedMsg{collections: cols}
	}
}

func loadRequestsCmd(ctx context.Context, reader store.RequestReader, collectionID string) tea.Cmd {
	return func() tea.Msg {
		reqs, err := reader.ListRequests(ctx, collectionID)
		if err != nil {
			return errLoadMsg{err: err}
		}
		return requestsLoadedMsg{collectionID: collectionID, requests: reqs}
	}
}

func loadLastRequestCmd(ctx context.Context, reader store.RequestReader, requestID string) tea.Cmd {
	return func() tea.Msg {
		if reader == nil || requestID == "" {
			return lastRequestLoadedMsg{}
		}
		req, err := reader.GetRequest(ctx, requestID)
		if err != nil {
			return lastRequestLoadedMsg{}
		}
		return lastRequestLoadedMsg{request: req}
	}
}

// historyListLimit caps how many history entries the response pane lists.
const historyListLimit = 200

func loadExecutionHistoryCmd(
	ctx context.Context,
	reader store.ExecutionReader,
	requestID string,
) tea.Cmd {
	return func() tea.Msg {
		if reader == nil || requestID == "" {
			return executionHistoryLoadedMsg{requestID: requestID}
		}
		executions, err := reader.ListExecutionsByRequest(ctx, requestID, historyListLimit)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("load executions: %w", err)}
		}
		// The list omits bodies. Load the newest entry's body now, since the
		// response pane shows it first.
		if len(executions) > 0 && executions[0].BodyOmitted {
			full, err := reader.GetExecution(ctx, executions[0].ID)
			if err != nil {
				return errLoadMsg{err: fmt.Errorf("load execution body: %w", err)}
			}
			executions[0] = full
		}
		return executionHistoryLoadedMsg{requestID: requestID, executions: executions}
	}
}

// loadExecutionBodyCmd fetches one history entry with its stored body.
func loadExecutionBodyCmd(
	ctx context.Context,
	reader store.ExecutionReader,
	requestID, executionID string,
) tea.Cmd {
	return func() tea.Msg {
		full, err := reader.GetExecution(ctx, executionID)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("load execution body: %w", err)}
		}
		return executionBodyLoadedMsg{requestID: requestID, execution: full}
	}
}

// loadSelectedExecutionBodyCmd returns a command that loads the body of the
// selected history entry when the history list omitted it, or nil.
func (m Model) loadSelectedExecutionBodyCmd() tea.Cmd {
	ex := m.selectedExecution()
	if ex == nil || !ex.BodyOmitted || m.executionReader == nil {
		return nil
	}
	return loadExecutionBodyCmd(m.ctx, m.executionReader, ex.RequestID, ex.ID)
}

// loadActiveEnvCmd queries the store for the persisted active env of a collection.
func loadActiveEnvCmd(
	ctx context.Context,
	s store.ActiveEnvironmentStore,
	collectionID string,
) tea.Cmd {
	return func() tea.Msg {
		id, err := s.GetActiveEnvironment(ctx, collectionID)
		if err != nil {
			return envLoadedMsg{collectionID: collectionID} // empty envID: no persisted state
		}
		return envLoadedMsg{collectionID: collectionID, envID: id}
	}
}

// Status levels accepted by status.
const (
	levelError   = "error"
	levelSuccess = "success"
)

// status sets a status message of the given level and clears all other status fields.
// level is one of: "error", "success", "warn".
func (m Model) status(level, msg string) Model {
	switch level {
	case levelError, "warn":
		m.statusErr = msg
		m.statusSuccess = ""
	case levelSuccess:
		m.statusSuccess = msg
		m.statusErr = ""
	default:
		m.statusErr = ""
		m.statusSuccess = ""
	}
	return m
}

// ctrlCNoSelection is the Ctrl+C result when there is nothing to copy. Ctrl+C
// never quits, so the hint names the key that does.
func (m Model) ctrlCNoSelection() Model {
	if key := m.keyLabel(keybindings.ActionQuit); key != "" {
		return m.status("warn", "Press "+key+" to quit")
	}
	return m.status("warn", "Nothing to copy")
}

// unsavedRequestKey is the validation-error map key used for the request
// currently in the pane when it has no persisted ID yet (new/unsaved request).
const unsavedRequestKey = "\x00unsaved"

// activeRequestKey returns the validation-error map key for the active request,
// falling back to a sentinel when no saved request is selected.
func (m Model) activeRequestKey() string {
	if m.activeRequest == nil || m.activeRequest.ID == "" {
		return unsavedRequestKey
	}
	return m.activeRequest.ID
}

func (m Model) activeValidationErr() string {
	if m.requestValidationErrs == nil {
		return ""
	}
	return m.requestValidationErrs[m.activeRequestKey()]
}

func (m Model) setRequestValidationErr(requestID, msg string) Model {
	if requestID == "" {
		requestID = unsavedRequestKey
	}
	if m.requestValidationErrs == nil {
		m.requestValidationErrs = make(map[string]string)
	}
	if msg == "" {
		delete(m.requestValidationErrs, requestID)
	} else {
		m.requestValidationErrs[requestID] = msg
	}
	return m
}

func (m Model) clearRequestValidationErr(requestID string) Model {
	return m.setRequestValidationErr(requestID, "")
}

func searchCmd(ctx context.Context, s RequestSearcher, collectionID, query string) tea.Cmd {
	return func() tea.Msg {
		if s == nil {
			return searchResultsMsg{}
		}
		result, err := s.Search(ctx, collectionID, query)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("search: %w", err)}
		}
		return searchResultsMsg{hits: result.Hits}
	}
}

type allCollectionsSearcher interface {
	SearchAll(
		ctx context.Context,
		query string,
		collectionIDs []string,
	) (*search.SearchResult, error)
}

func searchAllCmd(
	ctx context.Context,
	s allCollectionsSearcher,
	collectionIDs []string,
	query string,
) tea.Cmd {
	return func() tea.Msg {
		if s == nil {
			return searchResultsMsg{}
		}
		result, err := s.SearchAll(ctx, query, collectionIDs)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("search: %w", err)}
		}
		return searchResultsMsg{hits: result.Hits, failures: result.Failures}
	}
}

// saveRequestCmd wraps a SaveRequest call in a tea.Cmd so it runs in a goroutine.
// On success it returns a requestsLoadedMsg with the collectionID so the sidebar reloads.
func saveRequestCmd(
	ctx context.Context,
	w store.RequestWriter,
	reader store.RequestReader,
	req *domain.Request,
) tea.Cmd {
	return func() tea.Msg {
		if err := w.SaveRequest(ctx, req); err != nil {
			return errLoadMsg{err: fmt.Errorf("save request: %w", err)}
		}
		if reader == nil {
			return requestsLoadedMsg{}
		}
		reqs, err := reader.ListRequests(ctx, req.CollectionID)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("reload requests: %w", err)}
		}
		return requestsLoadedMsg{collectionID: req.CollectionID, requests: reqs}
	}
}

func saveRequestCmdWithRollback(
	ctx context.Context,
	w store.RequestWriter,
	reader store.RequestReader,
	req *domain.Request,
	rollback func(),
) tea.Cmd {
	return func() tea.Msg {
		if err := w.SaveRequest(ctx, req); err != nil {
			if rollback != nil {
				rollback()
			}
			return errLoadMsg{err: fmt.Errorf("save request: %w", err)}
		}
		if reader == nil {
			return requestsLoadedMsg{}
		}
		reqs, err := reader.ListRequests(ctx, req.CollectionID)
		if err != nil {
			if rollback != nil {
				rollback()
			}
			return errLoadMsg{err: fmt.Errorf("reload requests: %w", err)}
		}
		return requestsLoadedMsg{collectionID: req.CollectionID, requests: reqs}
	}
}

// dispatchCmd follows Go convention: context.Context is the first parameter.
// Closes over immutable values only — never a *Model pointer.
func dispatchCmd(
	ctx context.Context,
	executor RequestExecutor,
	req *domain.Request,
	seq int,
) tea.Cmd {
	return func() tea.Msg {
		return dispatchRequest(ctx, executor, req, seq)
	}
}

func saveScheduledRunCmd(
	ctx context.Context,
	scheduler store.ScheduledRunWriter,
	requestID string,
	runAt time.Time,
) tea.Cmd {
	return func() tea.Msg {
		if scheduler == nil {
			return scheduledRunSaveErrMsg{err: fmt.Errorf("scheduler unavailable")}
		}
		run := &domain.ScheduledRun{
			ID:        uuid.New().String(),
			RequestID: requestID,
			RunAt:     runAt,
			Status:    domain.ScheduledRunPending,
		}
		if err := scheduler.SaveScheduledRun(ctx, run); err != nil {
			return scheduledRunSaveErrMsg{err: err}
		}
		return scheduledRunSavedMsg{runAt: runAt}
	}
}

func scheduleWakeAfterCmd(ctx context.Context, delay time.Duration, seq int) tea.Cmd {
	if delay < 0 {
		delay = 0
	}
	return func() tea.Msg {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return scheduledRunWakeMsg{seq: seq}
		}
	}
}

func scheduleNextWakeCmd(
	ctx context.Context,
	scheduler store.ScheduledRunReader,
	reader store.RequestReader,
	now func() time.Time,
	seq int,
	skip map[string]bool,
) tea.Cmd {
	skip = cloneRunIDSet(skip)
	return func() tea.Msg {
		if scheduler == nil {
			return nil
		}
		run, err := nextWakeRun(ctx, scheduler, skip)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("schedule next wake: %w", err)}
		}
		if run == nil {
			return nil
		}
		nowTime := now()
		if run.RunAt.Before(nowTime) {
			return scheduledRunMissedMsg{
				seq:  seq,
				name: scheduledRunName(ctx, reader, run),
			}
		}
		return scheduleWakeAfterCmd(ctx, run.RunAt.Sub(nowTime), seq)()
	}
}

func scheduledRunName(
	ctx context.Context,
	reader store.RequestReader,
	run *domain.ScheduledRun,
) string {
	if reader == nil || run == nil || run.RequestID == "" {
		return "scheduled request"
	}
	req, err := reader.GetRequest(ctx, run.RequestID)
	if err != nil || req == nil || strings.TrimSpace(req.Name) == "" {
		return run.RequestID
	}
	return req.Name
}

func scheduledRunSuccessLabel(
	ctx context.Context,
	lister store.CollectionLister,
	req *domain.Request,
) string {
	if req == nil {
		return "scheduled request"
	}
	reqName := strings.TrimSpace(req.Name)
	if reqName == "" {
		reqName = req.ID
	}
	colName := strings.TrimSpace(req.CollectionID)
	if lister != nil && req.CollectionID != "" {
		if cols, err := lister.ListCollections(ctx); err == nil {
			for _, col := range cols {
				if col != nil && col.ID == req.CollectionID && strings.TrimSpace(col.Name) != "" {
					colName = strings.TrimSpace(col.Name)
					break
				}
			}
		}
	}
	if colName == "" {
		return reqName
	}
	return colName + " / " + reqName
}

func executeDueScheduledRunsCmd(
	ctx context.Context,
	scheduler store.ScheduledRunStore,
	lister store.CollectionLister,
	reader store.RequestReader,
	executor RequestExecutor,
	envReader EnvironmentHierarchyReader,
	activeEnvStore store.ActiveEnvironmentStore,
	activeEnv map[string]string,
	now func() time.Time,
	skip map[string]bool,
) tea.Cmd {
	runner := scheduledRunner{
		scheduler:      scheduler,
		lister:         lister,
		reader:         reader,
		executor:       executor,
		envReader:      envReader,
		activeEnvStore: activeEnvStore,
		activeEnv:      cloneActiveEnv(activeEnv),
	}
	skip = cloneRunIDSet(skip)
	return func() tea.Msg {
		if !runner.ready() {
			return runner.unavailable()
		}
		runs, err := scheduler.ListDueScheduledRuns(ctx, now())
		if err != nil {
			return scheduledRunBackgroundResultMsg{
				failed: []scheduledRunFailure{{name: "scheduled request", err: err}},
			}
		}
		due := runs[:0]
		for _, run := range runs {
			if !skip[run.ID] {
				due = append(due, run)
			}
		}
		return runner.execute(ctx, due)
	}
}

// scheduledRunner sends scheduled runs. It holds immutable values only so
// a tea.Cmd can capture it safely.
type scheduledRunner struct {
	scheduler      store.ScheduledRunStore
	lister         store.CollectionLister
	reader         store.RequestReader
	executor       RequestExecutor
	envReader      EnvironmentHierarchyReader
	activeEnvStore store.ActiveEnvironmentStore
	activeEnv      map[string]string
}

func (m Model) scheduledRunner() scheduledRunner {
	return scheduledRunner{
		scheduler:      m.scheduler,
		lister:         m.lister,
		reader:         m.reader,
		executor:       m.executor,
		envReader:      m.envReader,
		activeEnvStore: m.activeEnvStore,
		activeEnv:      cloneActiveEnv(m.activeEnv),
	}
}

func (r scheduledRunner) ready() bool {
	return r.scheduler != nil && r.reader != nil && r.executor != nil
}

func (r scheduledRunner) unavailable() scheduledRunBackgroundResultMsg {
	return scheduledRunBackgroundResultMsg{
		failed: []scheduledRunFailure{{
			name: "scheduled request",
			err:  fmt.Errorf("scheduler unavailable"),
		}},
	}
}

// execute claims and sends each run. A run another process already claimed
// is skipped silently.
func (r scheduledRunner) execute(
	ctx context.Context,
	runs []*domain.ScheduledRun,
) scheduledRunBackgroundResultMsg {
	result := scheduledRunBackgroundResultMsg{}
	for _, run := range runs {
		name := scheduledRunName(ctx, r.reader, run)
		req, err := r.reader.GetRequest(ctx, run.RequestID)
		if err == nil {
			err = req.CheckEnabled()
		}
		if err != nil {
			if saveErr := markScheduledRunFailed(ctx, r.scheduler, run, err); saveErr != nil {
				err = errors.Join(err, saveErr)
			}
			result.failed = append(result.failed, scheduledRunFailure{name: name, err: err})
			continue
		}
		claimed, err := r.scheduler.ClaimScheduledRun(ctx, run.ID)
		if err != nil {
			result.failed = append(result.failed, scheduledRunFailure{name: name, err: err})
			continue
		}
		if !claimed {
			// Another quark process (for example cron run-due) took it.
			continue
		}
		run.Status = domain.ScheduledRunRunning
		run.LastError = ""
		execReq, err := interpolateScheduledRequest(
			ctx,
			r.envReader,
			r.activeEnvStore,
			r.activeEnv,
			req,
		)
		var execResult *exec.ExecuteResult
		if err == nil {
			execResult, err = r.executor.Execute(ctx, execReq)
		}
		if err != nil {
			if saveErr := markScheduledRunFailed(ctx, r.scheduler, run, err); saveErr != nil {
				err = errors.Join(err, saveErr)
			}
			result.failed = append(result.failed, scheduledRunFailure{name: name, err: err})
			continue
		}
		run.Status = domain.ScheduledRunCompleted
		run.LastError = ""
		if err := r.scheduler.SaveScheduledRun(ctx, run); err != nil {
			result.failed = append(result.failed, scheduledRunFailure{name: name, err: err})
			continue
		}
		result.sent = append(result.sent, scheduledRunSuccess{
			requestID: req.ID,
			label:     scheduledRunSuccessLabel(ctx, r.lister, req),
			name:      name,
			result:    execResult,
		})
	}
	return result
}

func interpolateScheduledRequest(
	ctx context.Context,
	envReader EnvironmentHierarchyReader,
	activeEnvStore store.ActiveEnvironmentStore,
	activeEnv map[string]string,
	req *domain.Request,
) (*domain.Request, error) {
	if envReader == nil {
		return req, nil
	}
	_ = activeEnvStore // Resolution reads every hierarchy level directly from envReader.
	_ = activeEnv
	req, err := exec.ApplyCollectionDefaults(ctx, envReader, req)
	if err != nil {
		return nil, fmt.Errorf("collection defaults: %w", err)
	}
	colEnv, globalEnv, err := exec.ResolveEnvVars(ctx, envReader, req.CollectionID)
	if err != nil {
		return nil, fmt.Errorf("resolve environments: %w", err)
	}
	return exec.InterpolateRequest(req, colEnv, globalEnv)
}

func markScheduledRunFailed(
	ctx context.Context,
	scheduler store.ScheduledRunWriter,
	run *domain.ScheduledRun,
	err error,
) error {
	run.Status = domain.ScheduledRunFailed
	run.LastError = err.Error()
	return scheduler.SaveScheduledRun(ctx, run)
}

func cloneActiveEnv(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (m Model) armScheduleTimer() (Model, tea.Cmd) {
	if m.scheduler == nil {
		return m, nil
	}
	m.scheduleTimerSeq++
	return m, scheduleNextWakeCmd(
		m.ctx,
		m.scheduler,
		m.reader,
		m.now,
		m.scheduleTimerSeq,
		m.deferredRuns,
	)
}

// startRequest cancels any in-flight request and dispatches a new one.
func (m Model) startRequest(req *domain.Request) (Model, tea.Cmd) {
	if err := req.CheckEnabled(); err != nil {
		return m.status("error", err.Error()), nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.wsDialCtx = ctx
	m.loading = true
	m.streamSeq++
	m = m.endStream()
	m.err = nil
	m.statusErr = ""
	if req != nil {
		m = m.clearRequestValidationErr(req.ID)
	}
	return m, dispatchWithEnvCmd(ctx, m.executor, m.envReader, m.activeEnv, req, m.streamSeq)
}

// startRawRequest dispatches a request without mutating or interpolating the
// editable request template shown in the request pane.
func (m Model) startRawRequest(req *domain.Request) (Model, tea.Cmd) {
	// A replayed history snapshot has no flag of its own: the saved request
	// decides whether sending is allowed.
	if err := m.activeRequest.CheckEnabled(); err != nil {
		return m.status("error", err.Error()), nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.wsDialCtx = ctx
	m.loading = true
	m.streamSeq++
	m = m.endStream()
	m.err = nil
	m.statusErr = ""
	if req != nil {
		m = m.clearRequestValidationErr(req.ID)
	}
	return m, dispatchCmd(ctx, m.executor, req, m.streamSeq)
}

// dispatchSearch cancels any stale search goroutine, then dispatches a new one.
// Using context cancellation prevents nondeterministic result ordering.
func (m Model) dispatchSearch(query string) (Model, tea.Cmd) {
	if m.searchCancel != nil {
		m.searchCancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.searchCancel = cancel
	collectionIDs := m.allCollectionIDs()
	if searchAller, ok := m.searcher.(allCollectionsSearcher); ok && len(collectionIDs) > 0 {
		return m, searchAllCmd(ctx, searchAller, collectionIDs, query)
	}
	colID := m.activeCollectionID()
	return m, searchCmd(ctx, m.searcher, colID, query)
}

// activePaneRequest builds a *domain.Request from the current request pane state.
func (m Model) activePaneRequest() *domain.Request {
	base := m.activeRequest
	url := strings.TrimSpace(m.urlInput.Value())
	method := m.method
	if method == "" {
		method = "GET"
	}

	r := &domain.Request{
		Method: method,
		URL:    url,
	}
	if base != nil {
		r.ID = base.ID
		r.CollectionID = base.CollectionID
		r.Name = base.Name
		r.Headers = base.Headers
		r.AuthType = base.AuthType
		r.AuthConfig = base.AuthConfig
		r.Options = base.Options
		r.Body = base.Body
		// Without the rules the response is never extracted when sent from the TUI.
		r.Extractions = base.Extractions
		r.Params = base.Params
		r.Disabled = base.Disabled
		r.BodyType = base.BodyType
	}
	return r
}

func (m Model) selectRequest(req *domain.Request) (Model, tea.Cmd) {
	previousID := ""
	if m.activeRequest != nil {
		previousID = m.activeRequest.ID
	}

	m.activeRequest = req
	if req == nil {
		if m.response != nil {
			_ = m.response.Cleanup()
		}
		m.response = nil
		m.executions = nil
		m.execCursor = 0
		m.historyMarks = nil
		return m, nil
	}

	m.urlInput.SetValue(req.URL)
	m.method = req.Method
	m.cfg.UI.LastRequestID = req.ID
	if m.configDir != "" {
		_ = config.SaveLastRequestID(m.configDir, req.ID)
	}

	if req.ID != previousID {
		if m.response != nil {
			_ = m.response.Cleanup()
		}
		m.response = nil
		m.executions = nil
		m.execCursor = 0
		m.historyMarks = nil
		m = m.clearStatus()
	}

	return m, loadExecutionHistoryCmd(m.ctx, m.executionReader, req.ID)
}

// activeCollectionID returns the ID of the currently cursor-selected collection.
func (m Model) activeCollectionID() string {
	if len(m.sidebar.collections) == 0 || m.sidebar.colCursor >= len(m.sidebar.collections) {
		return ""
	}
	return m.sidebar.collections[m.sidebar.colCursor].ID
}

func (m Model) allCollectionIDs() []string {
	if len(m.sidebar.collections) == 0 {
		return nil
	}
	ids := make([]string, 0, len(m.sidebar.collections))
	for _, col := range m.sidebar.collections {
		if col == nil || col.ID == "" {
			continue
		}
		ids = append(ids, col.ID)
	}
	return ids
}

// sidebarVisible returns the number of sidebar tree rows reserved for the
// scrollable list. Two rows are kept available for the optional scroll
// indicators so they cannot push the pane past its inner height.
func (m Model) sidebarVisible() int {
	layout := m.currentLayout()
	v := layout.sidebarInnerH
	if m.effectiveDim() == DimWide {
		v = m.height - 5 // header + borders + status bar (legacy wide budget)
	}
	v -= 2
	if v < 1 {
		return 1
	}
	return v
}

// effectiveDim returns the forced dim mode, or auto-selected from size with
// hysteresis so breakpoint edges do not thrash layouts during fast resize.
func (m Model) effectiveDim() DimMode {
	if m.forceDim != DimAuto {
		return m.forceDim
	}
	return dimWithHysteresis(m.width, m.height, m.stickyDim)
}

// applyDimSticky refreshes stickyDim after width/height change (auto mode only).
func (m Model) applyDimSticky() Model {
	if m.forceDim != DimAuto {
		return m
	}
	m.stickyDim = dimWithHysteresis(m.width, m.height, m.stickyDim)
	return m
}

// currentLayout returns pane geometry for the active dim mode and focus.
func (m Model) currentLayout() normalLayout {
	return layoutFor(m.width, m.height, m.effectiveDim(), m.focus)
}

// resizeBodyTextarea sets the body textarea to fill the exact remaining space
// in the request pane. Called on body activation and window resize.
func (m Model) resizeBodyTextarea() Model {
	layout := m.currentLayout()
	requestInnerH := layout.requestH
	if requestInnerH < 1 {
		requestInnerH = 1
	}

	// Count fixed lines in the request pane (everything except the body).
	// Always: title + method/URL + blank + separator + hints = 5
	fixedLines := 5
	if m.activeRequest != nil {
		fixedLines++ // request name line
	}
	if m.activeValidationErr() != "" {
		fixedLines++ // validation error line
	}
	if m.loading {
		fixedLines++ // loading indicator line
	}

	avail := requestInnerH - fixedLines
	if avail < 3 {
		avail = 3
	}
	m.bodyTextarea.SetHeight(avail)

	innerW := layout.mainW - 2 // subtract border
	if innerW < 5 {
		innerW = 5
	}
	m.bodyTextarea.SetWidth(innerW)

	return m
}

// httpMethods is the cycling order for the method key (m).
var httpMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// nextMethod returns the next method in the cycle after current.
func nextMethod(current string) string {
	for i, m := range httpMethods {
		if m == current {
			return httpMethods[(i+1)%len(httpMethods)]
		}
	}
	return "GET"
}

// prevMethod returns the previous method in the cycle before current.
func prevMethod(current string) string {
	for i, m := range httpMethods {
		if m == current {
			return httpMethods[(i-1+len(httpMethods))%len(httpMethods)]
		}
	}
	return "GET"
}

// HelpCursor returns the current cursor position in the help overlay.
func (m Model) HelpCursor() int { return m.helpCursor }

// searchPlaceholder is the hint shown in the empty search input.
const searchPlaceholder = "search requests (optional)..."

// moveRequestCmd saves the request under targetID ("" for no collection). It
// returns the refreshed lists of the old and the new collection, so the
// sidebar can show the move at once.
func moveRequestCmd(
	ctx context.Context,
	w store.RequestWriter,
	reader store.RequestReader,
	requestID, targetID, targetLabel string,
) tea.Cmd {
	return func() tea.Msg {
		if reader == nil {
			return errLoadMsg{err: fmt.Errorf("move request: reader unavailable")}
		}
		req, err := reader.GetRequest(ctx, requestID)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("move request: %w", err)}
		}
		from := req.CollectionID
		req.CollectionID = targetID
		if err := w.SaveRequest(ctx, req); err != nil {
			return errLoadMsg{err: fmt.Errorf("move request: %w", err)}
		}
		fromReqs, err := reader.ListRequests(ctx, from)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("reload requests: %w", err)}
		}
		toReqs, err := reader.ListRequests(ctx, targetID)
		if err != nil {
			return errLoadMsg{err: fmt.Errorf("reload requests: %w", err)}
		}
		return requestMovedMsg{
			requestID:    requestID,
			from:         from,
			to:           targetID,
			toLabel:      targetLabel,
			name:         req.Name,
			fromRequests: fromReqs,
			toRequests:   toReqs,
		}
	}
}
