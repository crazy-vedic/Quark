package keybindings

import tea "github.com/charmbracelet/bubbletea"

// Keybindings holds every configurable action → key mapping.
// Fields are grouped by mode for readability.
type Keybindings struct {
	// Global (normal mode, available everywhere)
	Quit          string `toml:"quit"`
	Help          string `toml:"help"`
	Search        string `toml:"search"`
	FocusSidebar  string `toml:"focus_sidebar"`
	FocusRequest  string `toml:"focus_request"`
	FocusResponse string `toml:"focus_response"`
	PaneNext      string `toml:"pane_next"`
	PanePrev      string `toml:"pane_prev"`
	ImportCurl    string `toml:"import_curl"`
	JumpMode      string `toml:"jump_mode"`
	PaneWider     string `toml:"pane_wider"`
	PaneNarrower  string `toml:"pane_narrower"`
	PaneTaller    string `toml:"pane_taller"`
	PaneShorter   string `toml:"pane_shorter"`
	PaneReset     string `toml:"pane_reset"`

	// Request tabs (normal mode, any pane)
	RequestTabOpen  string `toml:"request_tab_open"`
	RequestTabPrev  string `toml:"request_tab_prev"`
	RequestTabNext  string `toml:"request_tab_next"`
	RequestTabClose string `toml:"request_tab_close"`

	// Sidebar
	SidebarDown          string `toml:"sidebar_down"`
	SidebarUp            string `toml:"sidebar_up"`
	SidebarExpand        string `toml:"sidebar_expand"`
	SidebarCollapse      string `toml:"sidebar_collapse"`
	SidebarAdd           string `toml:"sidebar_add"`
	SidebarDelete        string `toml:"sidebar_delete"`
	SidebarRename        string `toml:"sidebar_rename"`
	SidebarAddRequest    string `toml:"sidebar_add_request"`
	SidebarImportPostman string `toml:"sidebar_import_postman"`
	SidebarImportOpenAPI string `toml:"sidebar_import_openapi"`
	// SidebarCollectionSettings opens the collection's auth and default headers.
	SidebarCollectionSettings string `toml:"sidebar_collection_settings"`

	// Request pane
	EditURL          string `toml:"edit_url"`
	MethodNext       string `toml:"method_next"`
	MethodPrev       string `toml:"method_prev"`
	EditMethod       string `toml:"edit_method"`
	SendRequest      string `toml:"send_request"`
	EditBody         string `toml:"edit_body"`
	BodyTypeNext     string `toml:"body_type_next"`
	EditHeaders      string `toml:"edit_headers"`
	EditParams       string `toml:"edit_params"`
	EditPath         string `toml:"edit_path"`
	RequestDelete    string `toml:"request_delete"`
	MoveRequest      string `toml:"move_request"`
	DuplicateRequest string `toml:"duplicate_request"`
	ExportCurl       string `toml:"export_curl"`
	EditAuth         string `toml:"edit_auth"`
	EditExtract      string `toml:"edit_extract"`
	EditAssert       string `toml:"edit_assert"`
	EditScripts      string `toml:"edit_scripts"`
	EditOptions      string `toml:"edit_options"`
	EditCookies      string `toml:"edit_cookies"`
	ClearCookies     string `toml:"clear_cookies"`
	ScheduleRun      string `toml:"schedule_run"`
	ToggleRequest    string `toml:"toggle_request"`
	EnvOpen          string `toml:"env_open"`
	ClientCerts      string `toml:"client_certificates"`
	CertDown         string `toml:"cert_down"`
	CertUp           string `toml:"cert_up"`
	CertAdd          string `toml:"cert_add"`
	CertEdit         string `toml:"cert_edit"`
	CertDelete       string `toml:"cert_delete"`
	CertClose        string `toml:"cert_close"`
	CertNextField    string `toml:"cert_next_field"`
	CertPrevField    string `toml:"cert_prev_field"`
	CertSave         string `toml:"cert_save"`
	EnvNext          string `toml:"env_next"`
	EnvPrev          string `toml:"env_prev"`

	// Env editor
	EnvSave            string `toml:"env_save"`
	EnvCancel          string `toml:"env_cancel"`
	EnvCreate          string `toml:"env_create"`
	EnvTabNext         string `toml:"env_tab_next"`
	EnvTabPrev         string `toml:"env_tab_prev"`
	EnvDown            string `toml:"env_down"`
	EnvUp              string `toml:"env_up"`
	EnvAdd             string `toml:"env_add"`
	EnvDelete          string `toml:"env_delete"`
	EnvEdit            string `toml:"env_edit"`
	EnvEditConfirm     string `toml:"env_edit_confirm"`
	EnvEditSwitchField string `toml:"env_edit_switch_field"`

	// Body editor
	BodySave    string `toml:"body_save"`
	BodyNewline string `toml:"body_newline"`
	BodyCancel  string `toml:"body_cancel"`
	// BodyExternalEditor opens the body in config ui.editor ($EDITOR).
	BodyExternalEditor string `toml:"body_external_editor"`

	// Header editor
	HeaderDown        string `toml:"header_down"`
	HeaderUp          string `toml:"header_up"`
	HeaderAdd         string `toml:"header_add"`
	HeaderDelete      string `toml:"header_delete"`
	HeaderEdit        string `toml:"header_edit"`
	HeaderSave        string `toml:"header_save"`
	HeaderCancel      string `toml:"header_cancel"`
	HeaderSwitchField string `toml:"header_switch_field"`
	ParamToggle       string `toml:"param_toggle"`

	// Auth editor
	AuthDown       string `toml:"auth_down"`
	AuthUp         string `toml:"auth_up"`
	AuthEdit       string `toml:"auth_edit"`
	AuthSave       string `toml:"auth_save"`
	AuthCancel     string `toml:"auth_cancel"`
	AuthOptionNext string `toml:"auth_option_next"`
	AuthOptionPrev string `toml:"auth_option_prev"`

	// Extraction editor
	ExtractDown        string `toml:"extract_down"`
	ExtractUp          string `toml:"extract_up"`
	ExtractAdd         string `toml:"extract_add"`
	ExtractDelete      string `toml:"extract_delete"`
	ExtractEdit        string `toml:"extract_edit"`
	ExtractSave        string `toml:"extract_save"`
	ExtractCancel      string `toml:"extract_cancel"`
	ExtractSwitchField string `toml:"extract_switch_field"`

	// Assertion editor
	AssertDown   string `toml:"assert_down"`
	AssertUp     string `toml:"assert_up"`
	AssertAdd    string `toml:"assert_add"`
	AssertDelete string `toml:"assert_delete"`
	AssertEdit   string `toml:"assert_edit"`
	AssertSave   string `toml:"assert_save"`
	AssertCancel string `toml:"assert_cancel"`

	// Script editor
	ScriptSave   string `toml:"script_save"`
	ScriptCancel string `toml:"script_cancel"`
	ScriptSwitch string `toml:"script_switch"`

	// Options editor
	OptionsDown       string `toml:"options_down"`
	OptionsUp         string `toml:"options_up"`
	OptionsEdit       string `toml:"options_edit"`
	OptionsSave       string `toml:"options_save"`
	OptionsCancel     string `toml:"options_cancel"`
	OptionsOptionNext string `toml:"options_option_next"`
	OptionsOptionPrev string `toml:"options_option_prev"`

	// Response pane
	ResponseDown  string `toml:"response_down"`
	ResponseUp    string `toml:"response_up"`
	ResponseRetry string `toml:"response_retry"`
	ResponseMark  string `toml:"response_mark"`
	ResponseDiff  string `toml:"response_diff"`
	TabBody       string `toml:"tab_body"`
	TabHeaders    string `toml:"tab_headers"`
	TabRaw        string `toml:"tab_raw"`
	TabNext       string `toml:"tab_next"`
	TabPrev       string `toml:"tab_prev"`

	// These work in the response pane and in the response viewer.
	ResponseSave    string `toml:"response_save"`
	ResponseFold    string `toml:"response_fold"`
	ResponseFoldAll string `toml:"response_fold_all"`
	ResponsePager   string `toml:"response_pager"` // config ui.pager ($PAGER)

	// Search modal
	SearchSelect string `toml:"search_select"`
	SearchDown   string `toml:"search_down"`
	SearchUp     string `toml:"search_up"`
	SearchCancel string `toml:"search_cancel"`

	// Help overlay
	HelpClose    string `toml:"help_close"`
	HelpDown     string `toml:"help_down"`
	HelpUp       string `toml:"help_up"`
	HelpEdit     string `toml:"help_edit"`
	HelpReset    string `toml:"help_reset"`
	HelpResetAll string `toml:"help_reset_all"`
	HelpUnbind   string `toml:"help_unbind"`

	// Import modal
	ImportConfirm string `toml:"import_confirm"`
	ImportParse   string `toml:"import_parse"`
	ImportCancel  string `toml:"import_cancel"`
	ImportEdit    string `toml:"import_edit"`

	// Text selection (available in text input fields)
	SelectCharLeft  string `toml:"select_char_left"`
	SelectCharRight string `toml:"select_char_right"`
	SelectWordLeft  string `toml:"select_word_left"`
	SelectWordRight string `toml:"select_word_right"`
	SelectLineStart string `toml:"select_line_start"`
	SelectLineEnd   string `toml:"select_line_end"`
	SelectAll       string `toml:"select_all"`
	Copy            string `toml:"copy"`
	Cut             string `toml:"cut"`

	// Text editing (plain movement, delete and paste in text fields)
	CharLeft       string `toml:"char_left"`
	CharRight      string `toml:"char_right"`
	WordLeft       string `toml:"word_left"`
	WordRight      string `toml:"word_right"`
	LineStart      string `toml:"line_start"`
	LineEnd        string `toml:"line_end"`
	LineUp         string `toml:"line_up"`
	LineDown       string `toml:"line_down"`
	SelectLineUp   string `toml:"select_line_up"`
	SelectLineDown string `toml:"select_line_down"`
	DeleteWord     string `toml:"delete_word"`
	Paste          string `toml:"paste"`

	// Find and viewer keys
	FindOpen     string `toml:"find_open"`
	FindNext     string `toml:"find_next"`
	FindPrev     string `toml:"find_prev"`
	ViewerFind   string `toml:"viewer_find"`
	ViewerCopy   string `toml:"viewer_copy"`
	ViewerFilter string `toml:"viewer_filter"`
	ViewerClose  string `toml:"viewer_close"`
	HistoryNext  string `toml:"history_next"`
	HistoryPrev  string `toml:"history_prev"`
}

// Resolver maps Bubble Tea key strings to action names per mode.
// It is immutable after construction; replace it (don't mutate) on rebinding.
type Resolver struct {
	global map[string]string // key → action

	// Normal mode, per-pane.
	sidebar  map[string]string
	request  map[string]string
	response map[string]string
	// paneSize holds the resize keys. They work in every pane but only in
	// normal mode, and a pane's own binding for the same key wins.
	paneSize map[string]string

	// requestTabs is checked after global and the pane tables, so a key that a
	// user bound before request tabs existed keeps its meaning.
	requestTabs map[string]string

	// Overlay modes.
	search      map[string]string
	help        map[string]string
	import_     map[string]string
	body        map[string]string
	header      map[string]string
	env         map[string]string
	collection  map[string]string
	auth        map[string]string
	extract     map[string]string
	assert      map[string]string
	script      map[string]string
	options     map[string]string
	certificate map[string]string

	// binds is the configuration the maps were built from. Hints read it through
	// Binding, so they show the same keys that Resolve acts on.
	binds Keybindings
}

// addAlias adds a key → action alias to a map, but only if the key is not
// already configured. This prevents a user binding from being overwritten by a
// fallback alias.
func addAlias(m map[string]string, key, action string) {
	if _, exists := m[key]; !exists {
		m[key] = action
	}
}

// NewResolver builds a Resolver from a Keybindings config.
func NewResolver(binds Keybindings) *Resolver {
	// Global keys — checked first in every mode.
	global := map[string]string{
		binds.Quit:          "quit",
		binds.Help:          "help",
		binds.Search:        ActionSearch,
		binds.FocusSidebar:  ActionFocusSidebar,
		binds.FocusRequest:  ActionFocusRequest,
		binds.FocusResponse: ActionFocusResponse,
		binds.PaneNext:      "pane_next",
		binds.PanePrev:      "pane_prev",
		binds.ImportCurl:    ActionImportCurl,
		binds.JumpMode:      ActionJumpMode,
		binds.EnvOpen:       ActionEnvOpen,
		binds.ClientCerts:   ActionClientCerts,
		binds.EnvNext:       ActionEnvNext,
		binds.EnvPrev:       ActionEnvPrev,
	}

	// Sidebar
	sidebar := map[string]string{
		binds.SidebarDown:               "cursor_down",
		binds.SidebarUp:                 "cursor_up",
		binds.SidebarExpand:             "expand",
		binds.SidebarCollapse:           "collapse",
		binds.SidebarAdd:                "add",
		binds.SidebarDelete:             "delete",
		binds.SidebarRename:             "rename",
		binds.SidebarAddRequest:         "add_request",
		binds.SidebarImportPostman:      ActionImportPostman,
		binds.SidebarCollectionSettings: ActionSidebarCollectionSettings,
		binds.RequestDelete:             ActionDeleteRequest,
		binds.MoveRequest:               ActionMoveRequest,
		binds.DuplicateRequest:          ActionDuplicateRequest,
		binds.ToggleRequest:             ActionToggleRequest,
	}
	// Added after the other keys, so it never takes a key that an existing
	// config already uses in the sidebar.
	addAlias(sidebar, binds.SidebarImportOpenAPI, ActionImportOpenAPI)
	// Arrow-key aliases mirror the hardcoded fallbacks in handleSidebarKey.
	addAlias(sidebar, "down", "cursor_down")
	addAlias(sidebar, "up", "cursor_up")
	addAlias(sidebar, "enter", "expand")
	addAlias(sidebar, "right", "expand")
	addAlias(sidebar, "left", "collapse")

	// Request pane
	request := map[string]string{
		binds.EditURL:          ActionEditURL,
		binds.MethodNext:       ActionMethodNext,
		binds.MethodPrev:       ActionMethodPrev,
		binds.EditMethod:       ActionEditMethod,
		binds.SendRequest:      ActionSendRequest,
		binds.EditBody:         ActionEditBody,
		binds.BodyTypeNext:     ActionBodyTypeNext,
		binds.EditHeaders:      ActionEditHeaders,
		binds.EditParams:       ActionEditParams,
		binds.EditPath:         ActionEditPath,
		binds.RequestDelete:    ActionDeleteRequest,
		binds.MoveRequest:      ActionMoveRequest,
		binds.ExportCurl:       ActionExportCurl,
		binds.EditAuth:         ActionEditAuth,
		binds.EditExtract:      ActionEditExtract,
		binds.EditAssert:       ActionEditAssert,
		binds.EditScripts:      ActionEditScripts,
		binds.EditOptions:      ActionEditOptions,
		binds.EditCookies:      ActionEditCookies,
		binds.ClearCookies:     ActionClearCookies,
		binds.ScheduleRun:      ActionScheduleRun,
		binds.DuplicateRequest: ActionDuplicateRequest,
		binds.ToggleRequest:    ActionToggleRequest,
	}
	addAlias(request, "alt+enter", ActionSendRequest)

	// Response pane
	response := map[string]string{
		binds.ResponseDown:  "history_next",
		binds.ResponseUp:    "history_prev",
		binds.ResponseRetry: "retry_request",
		binds.ResponseMark:  "history_mark",
		binds.ResponseDiff:  "history_diff",
		binds.TabBody:       "tab_body",
		binds.TabHeaders:    "tab_headers",
		binds.TabRaw:        "tab_raw",
		binds.TabNext:       "tab_next",
		binds.TabPrev:       "tab_prev",
	}
	// Added after the older actions so that a config written before these keys
	// existed keeps its own bindings.
	addAlias(response, binds.ResponseSave, ActionResponseSave)
	addAlias(response, binds.ResponseFold, ActionResponseFold)
	addAlias(response, binds.ResponseFoldAll, ActionResponseFoldAll)
	addAlias(response, binds.ResponsePager, ActionResponsePager)
	addAlias(response, "down", "history_next")
	addAlias(response, "up", "history_prev")
	addAlias(response, "left", "tab_prev")
	addAlias(response, "right", "tab_next")

	// Request tabs. The ctrl+page aliases also work while a field is edited,
	// where the default keys are text.
	requestTabs := map[string]string{
		binds.RequestTabOpen:  ActionRequestTabOpen,
		binds.RequestTabPrev:  ActionRequestTabPrev,
		binds.RequestTabNext:  ActionRequestTabNext,
		binds.RequestTabClose: ActionRequestTabClose,
	}
	addAlias(requestTabs, KeyCtrlPgUp, ActionRequestTabPrev)
	addAlias(requestTabs, KeyCtrlPgDown, ActionRequestTabNext)

	// Search
	search := map[string]string{
		binds.SearchSelect: "select",
		binds.SearchDown:   ActionNavigateDown,
		binds.SearchUp:     ActionNavigateUp,
		binds.SearchCancel: ActionCancel,
	}

	// Help
	help := map[string]string{
		binds.HelpClose:    ActionClose,
		binds.HelpDown:     ActionNavigateDown,
		binds.HelpUp:       ActionNavigateUp,
		binds.HelpEdit:     "edit",
		binds.HelpReset:    "reset",
		binds.HelpResetAll: "reset_all",
	}
	addAlias(help, "down", ActionNavigateDown)
	addAlias(help, "up", ActionNavigateUp)

	// Import
	import_ := map[string]string{
		binds.ImportParse:   ActionImportParse,
		binds.ImportConfirm: ActionConfirm,
		binds.ImportCancel:  ActionCancel,
		binds.ImportEdit:    ActionImportEdit,
	}

	// Env editor
	env := map[string]string{
		binds.EnvSave:    "save",
		binds.EnvCancel:  ActionCancel,
		binds.EnvCreate:  "create_env",
		binds.EnvTabNext: "tab_next",
		binds.EnvTabPrev: "tab_prev",
		binds.EnvDown:    ActionNavigateDown,
		binds.EnvUp:      ActionNavigateUp,
		binds.EnvAdd:     "add",
		binds.EnvDelete:  "delete",
		binds.EnvEdit:    "edit",
	}
	addAlias(env, "down", ActionNavigateDown)
	addAlias(env, "up", ActionNavigateUp)
	addAlias(env, "left", "tab_prev")
	addAlias(env, "right", "tab_next")

	// Body editor
	body := map[string]string{
		binds.BodySave:    "save",
		binds.BodyNewline: "insert_newline",
		binds.BodyCancel:  ActionCancel,
	}
	if binds.BodyExternalEditor != "" {
		body[binds.BodyExternalEditor] = ActionBodyExternalEditor
	}
	addAlias(body, "enter", "save")

	// Header editor
	header := map[string]string{
		binds.HeaderDown:        ActionNavigateDown,
		binds.HeaderUp:          ActionNavigateUp,
		binds.HeaderAdd:         "add_pair",
		binds.HeaderDelete:      "delete_pair",
		binds.HeaderEdit:        "edit_pair",
		binds.HeaderSave:        "save",
		binds.HeaderCancel:      ActionCancel,
		binds.HeaderSwitchField: "switch_field",
		binds.ParamToggle:       ActionTogglePair,
	}
	addAlias(header, "down", ActionNavigateDown)
	addAlias(header, "up", ActionNavigateUp)
	addAlias(header, "enter", "save")
	addAlias(header, "ctrl+s", "save")

	// Collection prompt (cancel is the only binding; confirm is always Enter).
	collection := map[string]string{
		binds.ImportConfirm: ActionConfirm,
		binds.ImportCancel:  ActionCancel,
	}

	auth := map[string]string{
		binds.AuthDown:       ActionNavigateDown,
		binds.AuthUp:         ActionNavigateUp,
		binds.AuthEdit:       "edit",
		binds.AuthSave:       "save",
		binds.AuthCancel:     ActionCancel,
		binds.AuthOptionNext: "option_next",
		binds.AuthOptionPrev: "option_prev",
	}
	addAlias(auth, "down", ActionNavigateDown)
	addAlias(auth, "up", ActionNavigateUp)
	addAlias(auth, "left", "option_prev")
	addAlias(auth, "right", "option_next")
	addAlias(auth, "enter", "save")

	// Extraction editor
	extract := map[string]string{
		binds.ExtractDown:        ActionNavigateDown,
		binds.ExtractUp:          ActionNavigateUp,
		binds.ExtractAdd:         "add_rule",
		binds.ExtractDelete:      "delete_rule",
		binds.ExtractEdit:        "edit_rule",
		binds.ExtractSave:        "save",
		binds.ExtractCancel:      ActionCancel,
		binds.ExtractSwitchField: "switch_field",
	}
	addAlias(extract, "down", ActionNavigateDown)
	addAlias(extract, "up", ActionNavigateUp)
	addAlias(extract, "enter", "save")
	addAlias(extract, "tab", "switch_field")
	addAlias(extract, "ctrl+s", "save")

	// Assertion editor
	assert := map[string]string{
		binds.AssertDown:   ActionNavigateDown,
		binds.AssertUp:     ActionNavigateUp,
		binds.AssertAdd:    "add_rule",
		binds.AssertDelete: "delete_rule",
		binds.AssertEdit:   "edit_rule",
		binds.AssertSave:   "save",
		binds.AssertCancel: ActionCancel,
	}
	addAlias(assert, "down", ActionNavigateDown)
	addAlias(assert, "up", ActionNavigateUp)
	addAlias(assert, "enter", "save")
	addAlias(assert, "ctrl+s", "save")

	// Script editor: only save, cancel and phase switch; other keys edit text.
	script := map[string]string{
		binds.ScriptSave:   "save",
		binds.ScriptCancel: ActionCancel,
		binds.ScriptSwitch: "switch_phase",
	}

	options := map[string]string{
		binds.OptionsDown:       ActionNavigateDown,
		binds.OptionsUp:         ActionNavigateUp,
		binds.OptionsEdit:       "edit",
		binds.OptionsSave:       "save",
		binds.OptionsCancel:     ActionCancel,
		binds.OptionsOptionNext: "option_next",
		binds.OptionsOptionPrev: "option_prev",
	}
	addAlias(options, "down", ActionNavigateDown)
	addAlias(options, "up", ActionNavigateUp)
	addAlias(options, "left", "option_prev")
	addAlias(options, "right", "option_next")
	addAlias(options, "enter", "save")

	certificate := map[string]string{
		binds.CertDown: "navigate_down", binds.CertUp: "navigate_up",
		binds.CertAdd: "add", binds.CertEdit: "edit", binds.CertDelete: "delete",
		binds.CertClose: "close", binds.CertNextField: "next_field",
		binds.CertPrevField: "prev_field", binds.CertSave: "save",
	}
	addAlias(certificate, "down", "navigate_down")
	addAlias(certificate, "up", "navigate_up")
	addAlias(certificate, "enter", "edit")

	paneSize := map[string]string{
		binds.PaneWider:    ActionPaneWider,
		binds.PaneNarrower: ActionPaneNarrower,
		binds.PaneTaller:   ActionPaneTaller,
		binds.PaneShorter:  ActionPaneShorter,
		binds.PaneReset:    ActionPaneReset,
	}
	delete(paneSize, "") // unbound

	return &Resolver{
		paneSize:    paneSize,
		binds:       binds,
		global:      global,
		sidebar:     sidebar,
		request:     request,
		response:    response,
		requestTabs: requestTabs,
		search:      search,
		help:        help,
		import_:     import_,
		body:        body,
		header:      header,
		env:         env,
		collection:  collection,
		auth:        auth,
		extract:     extract,
		assert:      assert,
		script:      script,
		options:     options,
		certificate: certificate,
	}
}

// Resolve returns the action name for a given key in a given mode.
// Binding returns the configured key for action, or "" when the action is
// unbound or r is nil.
func (r *Resolver) Binding(action string) string {
	if r == nil {
		return ""
	}
	return GetAction(r.binds, action)
}

// Resolve returns the action name for a given key in a given mode.
// pane is only consulted in ModeNormal.
func (r *Resolver) Resolve(mode Mode, pane Pane, msg tea.KeyMsg) (string, bool) {
	key := msg.String()

	// Validate mode.
	if mode < ModeNormal || mode > ModeOptions {
		return "", false
	}

	// Overlay modes (search, help, import, body, header) check mode-specific first,
	// then global, so that e.g. tab in the header editor maps to switch_field rather
	// than pane_next.
	if mode != ModeNormal {
		if action, ok := r.lookupOverlay(mode, key); ok {
			return action, true
		}
		if action, ok := r.global[key]; ok {
			return action, true
		}
		return "", false
	}

	// Normal mode: global keys checked first, then pane-specific.
	if action, ok := r.global[key]; ok {
		return action, true
	}

	switch pane {
	case PaneSidebar:
		if action, ok := r.sidebar[key]; ok {
			return action, true
		}
	case PaneRequest:
		if action, ok := r.request[key]; ok {
			return action, true
		}
	case PaneResponse:
		if action, ok := r.response[key]; ok {
			return action, true
		}
	}

	if action, ok := r.requestTabs[key]; ok {
		return action, true
	}
	action, ok := r.paneSize[key]
	return action, ok
}

// lookupOverlay returns the action for an overlay mode (search, help, import, body, header, env, collection, auth).
func (r *Resolver) lookupOverlay(mode Mode, key string) (string, bool) {
	switch mode {
	case ModeSearch:
		if action, ok := r.search[key]; ok {
			return action, true
		}
	case ModeHelp:
		if action, ok := r.help[key]; ok {
			return action, true
		}
	case ModeImport:
		if action, ok := r.import_[key]; ok {
			return action, true
		}
	case ModeBody:
		if action, ok := r.body[key]; ok {
			return action, true
		}
	case ModeHeader:
		if action, ok := r.header[key]; ok {
			return action, true
		}
	case ModeEnv:
		if action, ok := r.env[key]; ok {
			return action, true
		}
	case ModeCollectionPrompt:
		if action, ok := r.collection[key]; ok {
			return action, true
		}
	case ModeAuth:
		if action, ok := r.auth[key]; ok {
			return action, true
		}
	case ModeCertificate:
		if action, ok := r.certificate[key]; ok {
			return action, true
		}
	case ModeExtract:
		if action, ok := r.extract[key]; ok {
			return action, true
		}
	case ModeAssert:
		if action, ok := r.assert[key]; ok {
			return action, true
		}
	case ModeScript:
		if action, ok := r.script[key]; ok {
			return action, true
		}
	case ModeOptions:
		if action, ok := r.options[key]; ok {
			return action, true
		}
	}
	return "", false
}

// Validate returns a map of duplicate keys: key → []actions.
// Checks (1) within each mode, and (2) global keys against normal-mode keys.
// Overlay modes are not checked against global because they take precedence.
// An empty map means no conflicts.
func Validate(binds Keybindings) map[string][]string {
	// binding is a (key, action) pair.
	type binding struct {
		key    string
		action string
	}

	global := []binding{
		{binds.Quit, "quit"}, {binds.Help, "help"}, {binds.Search, ActionSearch},
		{binds.FocusSidebar, ActionFocusSidebar}, {binds.FocusRequest, ActionFocusRequest},
		{binds.FocusResponse, ActionFocusResponse}, {binds.PaneNext, "pane_next"},
		{binds.PanePrev, "pane_prev"}, {binds.ImportCurl, ActionImportCurl},
		{binds.JumpMode, ActionJumpMode},
		{binds.RequestTabOpen, ActionRequestTabOpen},
		{binds.RequestTabPrev, ActionRequestTabPrev},
		{binds.RequestTabNext, ActionRequestTabNext},
		{binds.RequestTabClose, ActionRequestTabClose},
		{binds.ClientCerts, ActionClientCerts},
		{binds.PaneWider, ActionPaneWider}, {binds.PaneNarrower, ActionPaneNarrower},
		{binds.PaneTaller, ActionPaneTaller}, {binds.PaneShorter, ActionPaneShorter},
		{binds.PaneReset, ActionPaneReset},
	}
	modes := [][]binding{
		// normal mode panes
		{
			{binds.SidebarDown, "sidebar_down"},
			{binds.SidebarUp, "sidebar_up"},
			{binds.SidebarExpand, "sidebar_expand"},
			{binds.SidebarCollapse, "sidebar_collapse"},
			{binds.SidebarAdd, "sidebar_add"},
			{binds.SidebarDelete, "sidebar_delete"},
			{
				binds.SidebarRename,
				"sidebar_rename",
			},
			{binds.SidebarAddRequest, "sidebar_add_request"},
			{binds.SidebarImportPostman, ActionImportPostman},
			{binds.SidebarImportOpenAPI, ActionImportOpenAPI},
			{binds.SidebarCollectionSettings, ActionSidebarCollectionSettings},
			{binds.DuplicateRequest, ActionDuplicateRequest},
			{binds.ToggleRequest, ActionToggleRequest},
		},
		{{binds.EditURL, ActionEditURL}, {binds.MethodNext, ActionMethodNext},
			{binds.MethodPrev, ActionMethodPrev}, {binds.EditMethod, ActionEditMethod},
			{binds.SendRequest, ActionSendRequest},
			{binds.EditBody, ActionEditBody}, {binds.EditHeaders, ActionEditHeaders},
			{binds.BodyTypeNext, ActionBodyTypeNext},
			{binds.EditParams, ActionEditParams}, {binds.EditPath, ActionEditPath},
			{binds.RequestDelete, ActionDeleteRequest},
			{binds.MoveRequest, ActionMoveRequest},
			{binds.EditAuth, ActionEditAuth}, {binds.ScheduleRun, ActionScheduleRun},
			{binds.EditExtract, ActionEditExtract}, {binds.EditAssert, ActionEditAssert},
			{binds.EditScripts, ActionEditScripts}, {binds.EditOptions, ActionEditOptions},
			{binds.EditCookies, ActionEditCookies}, {binds.ClearCookies, ActionClearCookies},
			{binds.ExportCurl, ActionExportCurl},
			{binds.DuplicateRequest, ActionDuplicateRequest},
			{binds.ToggleRequest, ActionToggleRequest}},
		{{binds.ResponseDown, "response_down"}, {binds.ResponseUp, "response_up"},
			{binds.ResponseRetry, "response_retry"},
			{binds.ResponseMark, "response_mark"}, {binds.ResponseDiff, "response_diff"},
			{binds.ResponseSave, ActionResponseSave},
			{binds.ResponseFold, ActionResponseFold},
			{binds.ResponseFoldAll, ActionResponseFoldAll},
			{binds.ResponsePager, ActionResponsePager},
			{binds.TabBody, "tab_body"}, {binds.TabHeaders, "tab_headers"},
			{binds.TabRaw, "tab_raw"}, {binds.TabNext, "tab_next"},
			{binds.TabPrev, "tab_prev"}},
		// overlay modes
		{{binds.SearchSelect, "search_select"}, {binds.SearchDown, "search_down"},
			{binds.SearchUp, "search_up"}, {binds.SearchCancel, "search_cancel"}},
		{{binds.HelpClose, "help_close"}, {binds.HelpDown, "help_down"},
			{binds.HelpUp, "help_up"}, {binds.HelpEdit, "help_edit"},
			{binds.HelpReset, "help_reset"}, {binds.HelpResetAll, "help_reset_all"},
			{binds.HelpUnbind, "help_unbind"}},
		{{binds.ImportParse, ActionImportParse}, {binds.ImportConfirm, "import_confirm"},
			{binds.ImportCancel, ActionImportCancel}, {binds.ImportEdit, ActionImportEdit}},
		{{binds.BodySave, "body_save"}, {binds.BodyNewline, "body_newline"},
			{binds.BodyCancel, "body_cancel"},
			{binds.BodyExternalEditor, ActionBodyExternalEditor}},
		{{binds.HeaderDown, "header_down"}, {binds.HeaderUp, "header_up"},
			{binds.HeaderAdd, "header_add"}, {binds.HeaderDelete, "header_delete"},
			{binds.HeaderEdit, "header_edit"}, {binds.HeaderSave, "header_save"},
			{binds.HeaderCancel, "header_cancel"},
			{binds.HeaderSwitchField, "header_switch_field"},
			{binds.ParamToggle, "param_toggle"}},
		{{binds.EnvSave, "env_save"}, {binds.EnvCancel, "env_cancel"},
			{binds.EnvCreate, "env_create"}, {binds.EnvTabNext, "env_tab_next"},
			{binds.EnvTabPrev, "env_tab_prev"}, {binds.EnvDown, "env_down"},
			{binds.EnvUp, "env_up"}, {binds.EnvAdd, "env_add"},
			{binds.EnvDelete, "env_delete"}, {binds.EnvEdit, "env_edit"}},
		{{binds.EnvCancel, "env_cancel"}, {binds.EnvEditConfirm, "env_edit_confirm"},
			{binds.EnvEditSwitchField, "env_edit_switch_field"}},
		{{binds.ImportConfirm, "import_confirm"}, {binds.ImportCancel, ActionImportCancel}},
		{{binds.AuthDown, "auth_down"}, {binds.AuthUp, "auth_up"},
			{binds.AuthEdit, "auth_edit"}, {binds.AuthSave, "auth_save"},
			{binds.AuthCancel, "auth_cancel"}, {binds.AuthOptionNext, "auth_option_next"},
			{binds.AuthOptionPrev, "auth_option_prev"}},
		{{binds.OptionsDown, "options_down"}, {binds.OptionsUp, "options_up"},
			{binds.OptionsEdit, "options_edit"}, {binds.OptionsSave, "options_save"},
			{binds.OptionsCancel, "options_cancel"},
			{binds.OptionsOptionNext, "options_option_next"},
			{binds.OptionsOptionPrev, "options_option_prev"}},
		{{binds.ScriptSave, "script_save"}, {binds.ScriptCancel, "script_cancel"},
			{binds.ScriptSwitch, "script_switch"}},
		{{binds.AssertDown, "assert_down"}, {binds.AssertUp, "assert_up"},
			{binds.AssertAdd, "assert_add"}, {binds.AssertDelete, "assert_delete"},
			{binds.AssertEdit, "assert_edit"}, {binds.AssertSave, "assert_save"},
			{binds.AssertCancel, "assert_cancel"}},
		{{binds.ExtractDown, "extract_down"}, {binds.ExtractUp, "extract_up"},
			{binds.ExtractAdd, "extract_add"}, {binds.ExtractDelete, "extract_delete"},
			{binds.ExtractEdit, "extract_edit"}, {binds.ExtractSave, "extract_save"},
			{binds.ExtractCancel, "extract_cancel"},
			{binds.ExtractSwitchField, "extract_switch_field"}},
		{{binds.CertDown, "cert_down"}, {binds.CertUp, "cert_up"},
			{binds.CertAdd, "cert_add"}, {binds.CertEdit, "cert_edit"},
			{binds.CertDelete, "cert_delete"}, {binds.CertClose, "cert_close"},
			{binds.CertNextField, "cert_next_field"}, {binds.CertPrevField, "cert_prev_field"},
			{binds.CertSave, "cert_save"}},
		// Text selection: only active inside text fields, so it is checked
		// within itself but not against the normal-mode keys above.
		{
			{binds.SelectCharLeft, "select_char_left"},
			{binds.SelectCharRight, "select_char_right"},
			{
				binds.SelectWordLeft,
				"select_word_left",
			},
			{binds.SelectWordRight, "select_word_right"},
			{binds.SelectLineStart, "select_line_start"},
			{binds.SelectLineEnd, "select_line_end"},
			{binds.SelectAll, "select_all"},
			{binds.Copy, "copy"},
			{binds.Cut, "cut"},
		},
	}

	conflicts := make(map[string][]string)

	// Check within each mode.
	all := append([][]binding{global}, modes...)
	for _, mode := range all {
		byKey := make(map[string][]string)
		for _, b := range mode {
			if b.key == "" {
				continue
			}
			byKey[b.key] = append(byKey[b.key], b.action)
		}
		for key, actions := range byKey {
			if len(actions) > 1 {
				conflicts[key] = append(conflicts[key], actions...)
			}
		}
	}

	// Check global keys against normal-mode keys only (first 3 modes).
	// Overlay modes take precedence at runtime, so no conflict.
	for _, g := range global {
		if g.key == "" {
			continue
		}
		for _, mode := range modes[:3] {
			for _, b := range mode {
				if b.key == g.key {
					conflicts[b.key] = append(conflicts[b.key], g.action, b.action)
				}
			}
		}
	}

	return conflicts
}
