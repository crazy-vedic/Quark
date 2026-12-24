package tui

import (
	"slices"
	"strings"

	"github.com/crazy-vedic/quark/internal/domain"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/tui/textedit"
)

// This file registers the hints of every context. To add one:
//
//  1. Map the new modeID in modeHintContexts, or the new requestField in
//     fieldHintContexts, to a context name.
//  2. List its hints in hintSets, most useful first.
//
// A modal then draws m.modalHints(innerWidth); a field editor is drawn by the
// request pane. A new action in an existing context is one line in hintSets.
// If a state of the context takes other keys, name it in hintSubState and add
// a "<context>.<state>" entry.

const (
	ctxGlobal   = "global" // works in every pane; not a context of its own
	ctxSidebar  = "sidebar"
	ctxRequest  = "request"
	ctxResponse = "response"
	ctxHeaders  = "headers"
	ctxCookies  = "cookies"
	ctxOptions  = "options"
	ctxExtract  = "extract"
	ctxAssert   = "assert"

	hintAdd    = "add"
	hintEdit   = "edit"
	hintSave   = "save"
	hintPager  = "pager"
	hintFold   = "fold"
	hintMove   = "move"
	hintChange = "change"
	hintSearch = "search" // also the search modal and the help filter
	escKey     = "esc"
)

// paneHintContexts is indexed by paneID.
var paneHintContexts = [...]string{
	sidebarPane:  ctxSidebar,
	requestPane:  ctxRequest,
	responsePane: ctxResponse,
}

var paneFocusActions = [...]string{
	sidebarPane:  keybindings.ActionFocusSidebar,
	requestPane:  keybindings.ActionFocusRequest,
	responsePane: keybindings.ActionFocusResponse,
}

var modeHintContexts = map[modeID]string{
	searchMode:             hintSearch,
	viewerMode:             "viewer",
	helpMode:               "help",
	importMode:             "import",
	envMode:                "env",
	collectionPromptMode:   "prompt",
	scheduleMode:           "schedule",
	clientCertMode:         "certs",
	postmanImportMode:      "postman",
	wsMode:                 "websocket",
	overdueRunsMode:        "overdue",
	collectionSettingsMode: "collection_settings",
	openAPIImportMode:      "openapi",
	saveBodyMode:           "save_body",
	tabConfirmMode:         "tab_confirm",
}

// fieldHintContexts names the field editors. The status bar shows the name.
var fieldHintContexts = map[requestField]string{
	urlField:      "url",
	methodField:   "method",
	bodyField:     "body",
	headersField:  ctxHeaders,
	paramsField:   "params",
	pathField:     "path",
	bodyFormField: "form",
	authField:     "auth",
	optionsField:  ctxOptions,
	extractField:  ctxExtract,
	assertField:   ctxAssert,
	scriptField:   "script",
}

// escCancel is the cancel hint of the editors where only Esc cancels.
var escCancel = hintItem{
	Label: helpLabelCancel, Actions: []string{keybindings.ActionCancel},
	Keys: []string{escKey}, Required: true,
}

var (
	pairSave = hintItem{Label: hintSave, Actions: []string{"header_save"}, Required: true}
	pairAdd  = hintItem{Label: hintAdd, Actions: []string{actionHeaderAdd}}
	pairEdit = hintItem{Label: hintEdit, Actions: []string{"header_edit"}, When: Model.hasPairs}
	pairDel  = hintItem{
		Label: deleteToken, Actions: []string{"header_delete"}, When: Model.hasPairs,
	}
	pairToggle = hintItem{
		Label: "toggle", Actions: []string{"param_toggle"}, When: Model.hasPairs,
	}
	pairMove = hintItem{
		Label: hintMove, Actions: []string{"header_up", "header_down"}, When: Model.hasManyPairs,
	}
	pairRowDone = hintItem{
		Label: helpLabelConfirm, Actions: []string{"row_confirm"},
		Keys: []string{keybindings.KeyEnter}, Required: true,
	}
	pairRowNext = hintItem{
		Label: "switch field", Actions: []string{"row_switch_field"}, Keys: []string{"tab"},
	}

	pairList = []hintItem{pairSave, escCancel, pairAdd, pairEdit, pairDel, pairMove}
	// Only headers and query params can keep a disabled row.
	pairToggleList = []hintItem{
		pairSave, escCancel, pairToggle, pairAdd, pairEdit, pairDel, pairMove,
	}
	pairRow  = []hintItem{pairRowDone, escCancel, pairRowNext}
	textLine = []hintItem{
		{
			Label: hintSave, Actions: []string{"field_save"},
			Keys: []string{keybindings.KeyEnter}, Required: true,
		},
		escCancel,
	}
)

// hintSets lists the hints of each context, most useful first.
var hintSets = map[string][]hintItem{
	// --- Panes ---
	ctxGlobal: {
		{Label: "help", Actions: []string{"help"}, Required: true},
		{
			Label: helpLabelCancel, Actions: []string{"cancel_request"}, Keys: []string{escKey},
			// The request pane shows it next to its progress line.
			Required: true, When: func(m Model) bool { return m.loading && m.focus != requestPane },
		},
		{Label: hintSearch, Actions: []string{keybindings.ActionSearch}, Rank: 1},
		{Label: "pane", Actions: []string{
			keybindings.ActionFocusSidebar,
			keybindings.ActionFocusRequest,
			keybindings.ActionFocusResponse,
		}, Rank: 1},
		{Label: "quit", Actions: []string{keybindings.ActionQuit}, Rank: 1},
		{
			Label: "cycle", Actions: []string{"pane_next", "pane_prev"}, Rank: 1,
			When: func(m Model) bool { return !m.tmuxDetected },
		},
		{
			Label: "env", Actions: []string{keybindings.ActionEnvOpen}, Rank: 1,
			// The request pane lists it with its own keys.
			When: func(m Model) bool { return m.hasEnvScope() && m.focus != requestPane },
		},
		{
			Label: "tabs",
			Actions: []string{
				keybindings.ActionRequestTabPrev, keybindings.ActionRequestTabNext,
			},
			Rank: 1, When: Model.hasManyTabs,
		},
		{
			Label: "close tab", Actions: []string{keybindings.ActionRequestTabClose}, Rank: 1,
			When: Model.hasManyTabs,
		},
		{
			Label: "new tab", Actions: []string{keybindings.ActionRequestTabOpen}, Rank: 1,
			When: Model.canOpenTab,
		},
		{Label: "jump", Actions: []string{keybindings.ActionJumpMode}, Rank: 1},
		{Label: "import curl", Actions: []string{keybindings.ActionImportCurl}, Rank: 1},
		{Label: "certs", Actions: []string{keybindings.ActionClientCerts}, Rank: 1},
		{
			Label:   "width",
			Actions: []string{keybindings.ActionPaneNarrower, keybindings.ActionPaneWider},
			Rank:    1, When: Model.canResizeWidth,
		},
		{
			Label:   "height",
			Actions: []string{keybindings.ActionPaneShorter, keybindings.ActionPaneTaller},
			Rank:    1, When: Model.canResizeHeight,
		},
		{
			Label: "reset sizes", Actions: []string{keybindings.ActionPaneReset}, Rank: 1,
			When: Model.hasPaneSizes,
		},
	},
	ctxSidebar: {
		{
			Label: "nav", Actions: []string{"sidebar_up", "sidebar_down"},
			When: Model.hasSidebarRows,
		},
		{
			Label: "new req", Actions: []string{"sidebar_add_request"},
			When: Model.hasSidebarRows,
		},
		{Label: "new col", Actions: []string{"sidebar_add"}},
		{
			Label: "tree", Actions: []string{"sidebar_collapse", "sidebar_expand"},
			When: Model.hasSidebarCollection,
		},
		{
			Label: actionRename, Actions: []string{"sidebar_rename"}, Rank: 2,
			When: Model.hasSidebarCollection,
		},
		{
			Label: "delete col", Actions: []string{"sidebar_delete"}, Rank: 2,
			When: Model.hasSidebarCollection,
		},
		{
			Label: "duplicate", Actions: []string{keybindings.ActionDuplicateRequest}, Rank: 2,
			When: Model.hasStoredRequest,
		},
		{
			Label: "delete req", Actions: []string{keybindings.ActionRequestDelete}, Rank: 2,
			When: Model.hasStoredRequest,
		},
		{
			Label: "move req", Actions: []string{keybindings.ActionMoveRequest}, Rank: 2,
			When: Model.hasStoredRequest,
		},
		{
			Label: "on/off", Actions: []string{keybindings.ActionToggleRequest}, Rank: 2,
			When: Model.hasStoredRequest,
		},
		{
			Label: "settings", Actions: []string{keybindings.ActionSidebarCollectionSettings},
			Rank: 2, When: Model.hasSidebarCollection,
		},
		{Label: "import Postman", Actions: []string{keybindings.ActionImportPostman}, Rank: 2},
		{Label: "import OpenAPI", Actions: []string{keybindings.ActionImportOpenAPI}, Rank: 2},
	},
	ctxRequest: {
		{
			Label: "send", Actions: []string{keybindings.ActionSendRequest}, IncludeAliases: true,
			When: Model.canSend,
		},
		{Label: "url", Actions: []string{keybindings.ActionEditURL}},
		{Label: "body", Actions: []string{keybindings.ActionEditBody}, When: Model.hasRequest},
		{
			Label:   ctxHeaders,
			Actions: []string{keybindings.ActionEditHeaders},
			When:    Model.hasRequest,
		},
		{
			Label:   "cycle method",
			Actions: []string{keybindings.ActionMethodNext, keybindings.ActionMethodPrev},
		},
		{Label: "params", Actions: []string{keybindings.ActionEditParams}, When: Model.hasRequest},
		{Label: "auth", Actions: []string{keybindings.ActionEditAuth}, When: Model.hasRequest},
		{Label: "path", Actions: []string{keybindings.ActionEditPath}, When: Model.hasPathParams},
		{Label: "env", Actions: []string{keybindings.ActionEnvOpen}, When: Model.hasEnvScope},
		{
			Label:   "cycle env",
			Actions: []string{keybindings.ActionEnvPrev, keybindings.ActionEnvNext},
			When:    Model.hasEnvScope,
		},
		{
			Label:   ctxExtract,
			Actions: []string{keybindings.ActionEditExtract},
			When:    Model.hasRequest,
		},
		{
			Label:   ctxOptions,
			Actions: []string{keybindings.ActionEditOptions},
			When:    Model.hasRequest,
		},
		{Label: ctxAssert, Actions: []string{keybindings.ActionEditAssert}, When: Model.hasRequest},
		{
			Label:   "scripts",
			Actions: []string{keybindings.ActionEditScripts},
			When:    Model.hasRequest,
		},
		{
			Label: "body type", Actions: []string{keybindings.ActionBodyTypeNext},
			When: Model.hasRequest,
		},
		{
			Label:   "cookies",
			Actions: []string{keybindings.ActionEditCookies},
			When:    Model.hasRequest,
		},
		{
			Label: "copy as curl", Actions: []string{keybindings.ActionExportCurl},
			When: Model.hasRequest,
		},
		{Label: "type method", Actions: []string{keybindings.ActionEditMethod}},
		{
			Label: "schedule", Actions: []string{keybindings.ActionScheduleRun},
			When: func(m Model) bool { return m.hasStoredRequest() && !m.activeRequest.Disabled },
		},
		{
			Label: "duplicate", Actions: []string{keybindings.ActionDuplicateRequest},
			When: Model.hasStoredRequest,
		},
		{
			Label: "on/off", Actions: []string{keybindings.ActionToggleRequest},
			When: Model.hasStoredRequest,
		},
		{
			Label:   hintMove,
			Actions: []string{keybindings.ActionMoveRequest},
			When:    Model.hasStoredRequest,
		},
		{
			Label: deleteToken, Actions: []string{keybindings.ActionRequestDelete},
			When: Model.hasStoredRequest,
		},
	},
	ctxResponse: {
		{
			Label: "compare", Actions: []string{"response_diff"}, Required: true,
			When: func(m Model) bool { return len(m.response.marks) == historyMarkLimit },
		},
		{Label: "view", Actions: []string{actionTabPrev, actionTabNext}, When: Model.hasResponse},
		{Label: "retry", Actions: []string{"response_retry"}, When: Model.canRetry},
		{
			Label: "history", Actions: []string{"response_up", "response_down"},
			When: Model.hasHistory,
		},
		{Label: "mark", Actions: []string{"response_mark"}, When: Model.hasHistory},
		{
			Label: hintSave, Actions: []string{keybindings.ActionResponseSave},
			When: Model.canSaveBody,
		},
		{
			Label: hintPager, Actions: []string{keybindings.ActionResponsePager},
			When: Model.canPageBody,
		},
		{
			Label: hintFold, Actions: []string{keybindings.ActionResponseFold},
			When: Model.canFoldBody,
		},
	},

	// --- Modals ---
	hintSearch: {
		{
			Label: "select", Actions: []string{"search_select"}, Required: true,
			When: Model.hasSearchRows,
		},
		{Label: helpLabelClose, Actions: []string{"search_cancel"}, Required: true},
		{
			Label: "navigate", Actions: []string{"search_up", "search_down"},
			When: Model.hasSearchRows,
		},
	},
	"viewer": {
		{Label: "find", Actions: []string{"viewer_find"}, TextKeys: keymapViewerFind},
		{
			Label: "jq filter", Actions: []string{"viewer_filter"},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.ViewerFilter },
		},
		{
			Label: "copy body", Actions: []string{"viewer_copy"},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.ViewerCopy },
		},
		{
			Label: hintSave, Actions: []string{keybindings.ActionResponseSave},
			TextKeys: keymapViewerSave, When: Model.canSaveBody,
		},
		{
			Label: hintPager, Actions: []string{keybindings.ActionResponsePager},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.ViewerPager },
			When:     Model.canPageBody,
		},
		{
			Label: hintFold, Actions: []string{keybindings.ActionResponseFold},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.ViewerFold },
			When:     Model.canFoldBody,
		},
		{
			Label: "fold all", Actions: []string{keybindings.ActionResponseFoldAll},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.ViewerFoldAll },
			When:     Model.canFoldBody,
		},
		{
			Label: "fold line", Actions: []string{"viewer_fold_line"},
			TextKeys: func(k textedit.Keymap) textedit.Binding {
				return slices.Concat(k.ViewerLineUp, k.ViewerLineDown)
			},
			When: Model.canFoldBody,
		},
		viewerClose(helpLabelClose),
		{
			Label: "terminal select", Actions: []string{"terminal_select"},
			Keys: []string{"shift+click"},
		},
	},
	"viewer.find": {
		{
			Label: "next", Actions: []string{"find_next"},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.FindNext[:1] },
		},
		{
			Label: "previous", Actions: []string{"find_prev"},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.FindPrev[:1] },
		},
		viewerClose(helpLabelClose),
	},
	"viewer.filter": {
		{
			Label: "keep", Actions: []string{"viewer_filter_keep"},
			Keys: []string{keybindings.KeyEnter}, Required: true,
		},
		viewerClose("clear"),
	},
	"help": {
		{Label: helpLabelClose, Actions: []string{actionHelpClose}, Required: true},
		{Label: "navigate", Actions: []string{"help_up", "help_down"}},
		{Label: hintEdit, Actions: []string{"help_edit"}},
		{Label: hintSearch, Actions: []string{keybindings.ActionSearch}},
		{Label: "reset one", Actions: []string{"help_reset"}},
		{Label: "reset all", Actions: []string{"help_reset_all"}},
	},
	"help.search": {
		{Label: helpLabelClose, Actions: []string{actionHelpClose}, Required: true},
		// Letters are typed into the filter, so only the arrows navigate.
		{Label: "navigate", Actions: []string{"help_up"}, Keys: []string{"up", "down"}},
	},
	"help.record": {
		{Label: helpLabelCancel, Actions: []string{actionHelpClose}, Required: true},
		{Label: "unbind", Actions: []string{"help_unbind"}},
	},
	"help.confirm": {
		{
			Label: helpLabelConfirm, Actions: []string{"help_confirm"},
			Keys: []string{keybindings.KeyEnter}, Required: true,
		},
		{Label: helpLabelCancel, Actions: []string{actionHelpClose}, Required: true},
	},
	"import": {
		{Label: "parse", Actions: []string{keybindings.ActionImportParse}, Required: true},
		{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}, Required: true},
		{
			Label: "read clipboard", Actions: []string{keybindings.ActionPaste},
			TextKeys: func(k textedit.Keymap) textedit.Binding { return k.Paste[:1] },
		},
	},
	"import.preview": {
		{
			Label: "import", Actions: []string{keybindings.ActionImportConfirm}, Required: true,
			When: func(m Model) bool { return !m.curlImport.replace },
		},
		{
			Label: "replace", Actions: []string{keybindings.ActionImportConfirm}, Required: true,
			When: func(m Model) bool { return m.curlImport.replace },
		},
		{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}, Required: true},
		{
			Label: "edit command", Actions: []string{keybindings.ActionImportEdit},
			When: func(m Model) bool { return !m.curlImport.replace },
		},
	},
	"postman": confirmHints("import", helpLabelCancel),
	"openapi": confirmHints("import", helpLabelCancel),
	"openapi.result": {
		{
			Label: helpLabelClose, Actions: []string{keybindings.ActionImportCancel},
			Required: true,
		},
		{
			Label: "scroll", Actions: []string{"help_up", "help_down"},
			When: func(m Model) bool { return m.openAPIResultLayout().scrolls() },
		},
	},
	"save_body": confirmHints(hintSave, helpLabelCancel),
	"save_body.overwrite": {
		{
			Label: "overwrite", Actions: []string{keybindings.ActionResponseSave},
			TextKeys: keymapViewerSave, Required: true,
		},
		{
			Label: "change path", Actions: []string{keybindings.ActionImportCancel},
			Required: true,
		},
	},
	"tab_confirm": {
		{
			Label: "close", Actions: []string{keybindings.ActionImportConfirm}, Required: true,
			When: func(m Model) bool { return !m.tabs.confirm.quit },
		},
		{
			Label: "quit", Actions: []string{keybindings.ActionImportConfirm}, Required: true,
			When: func(m Model) bool { return m.tabs.confirm.quit },
		},
		{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}, Required: true},
	},
	"prompt":   confirmHints(helpLabelConfirm, helpLabelCancel),
	"schedule": confirmHints(hintSave, helpLabelClose),
	"prompt.delete": {
		{Label: "continue", Actions: []string{keybindings.ActionRequestDelete}, Required: true},
		{Label: helpLabelCancel, Actions: []string{keybindings.ActionImportCancel}, Required: true},
	},
	"env": {
		{Label: hintSave, Actions: []string{"env_save"}, Required: true, When: Model.canEditEnv},
		{Label: helpLabelClose, Actions: []string{"env_cancel"}, Required: true},
		{Label: "add var", Actions: []string{"env_add"}, When: Model.canEditEnv},
		{Label: hintEdit, Actions: []string{"env_edit"}, When: Model.hasEnvVars},
		{
			Label: "tabs", Actions: []string{"env_tab_prev", "env_tab_next"},
			When: func(m Model) bool { return len(m.envEditor.tabs) > 1 },
		},
		{
			Label: deleteToken, Actions: []string{"env_delete"},
			When: func(m Model) bool { return m.canEditEnv() && m.hasEnvVars() },
		},
		{Label: "new env", Actions: []string{"env_create"}, When: Model.hasSidebarCollection},
		{
			Label: "nav", Actions: []string{"env_up", "env_down"},
			When: func(m Model) bool { return len(m.envEditor.vars) > 1 },
		},
	},
	"env.edit": {
		{Label: helpLabelConfirm, Actions: []string{"env_edit_confirm"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{"env_cancel"}, Required: true},
		{Label: "switch", Actions: []string{"env_edit_switch_field"}},
	},
	"certs": {
		{Label: helpLabelClose, Actions: []string{"cert_close"}, Required: true},
		{Label: hintAdd, Actions: []string{keybindings.ActionCertAdd}},
		{
			Label: hintEdit, Actions: []string{"cert_edit"}, When: Model.hasCerts,
		},
		{Label: deleteToken, Actions: []string{"cert_delete"}, When: Model.hasCerts},
		{
			Label: hintMove, Actions: []string{"cert_up", "cert_down"},
			When: func(m Model) bool { return len(m.certs.items) > 1 },
		},
	},
	"certs.edit": {
		{Label: hintSave, Actions: []string{"cert_save"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{"cert_close"}, Required: true},
		{Label: "next field", Actions: []string{"cert_next_field"}},
		{Label: "previous field", Actions: []string{"cert_prev_field"}},
	},
	"websocket": {
		{
			Label: "send", Actions: []string{"ws_send"}, Keys: []string{keybindings.KeyEnter},
			Required: true, When: func(m Model) bool { return !m.ws.closed },
		},
		{
			Label: helpLabelClose, Actions: []string{"ws_close"}, Keys: []string{escKey},
			Required: true,
		},
		{Label: "scroll", Actions: []string{"ws_scroll"}, Keys: []string{"pgup", "pgdown"}},
		{
			Label: "latest", Actions: []string{"ws_latest"}, Keys: []string{"end"},
			When: func(m Model) bool { return m.ws.scroll > 0 },
		},
	},
	"overdue": {
		{Label: "choose", Actions: []string{"search_select"}, Required: true},
		{Label: "decide later", Actions: []string{"search_cancel"}, Required: true},
		{Label: "navigate", Actions: []string{"search_up", "search_down"}},
	},
	// The collection settings keys are fixed; see handleCollectionSettingsKey.
	"collection_settings": {
		{
			Label: hintSave, Actions: []string{"settings_save"}, Keys: []string{"s"},
			Required: true,
		},
		escCancel,
		{
			Label: hintEdit, Actions: []string{"settings_edit"},
			Keys: []string{keybindings.KeyEnter},
		},
		{
			Label: "type", Actions: []string{"settings_type"},
			Keys: []string{keybindings.KeyLeft, keybindings.KeyRight},
			When: func(m Model) bool { return m.collSettings.cursor == 0 },
		},
		{Label: "add header", Actions: []string{"settings_add"}, Keys: []string{"a"}},
		{
			Label: "delete header", Actions: []string{"settings_delete"}, Keys: []string{"d"},
			When: Model.onCollSettingsHeader,
		},
	},
	"collection_settings.edit": {
		pairRowDone,
		hintWhen(escCancel, Model.onCollSettingsHeader), // on an auth row Esc keeps the value
		hintWhen(pairRowNext, Model.onCollSettingsHeader),
	},

	// --- Field editors ---
	"url": append(textLine[:2:2], hintItem{
		Label: "complete", Actions: []string{"url_complete"}, Keys: []string{"tab"},
		When: func(m Model) bool { return m.urlSuggestion(m.editor.url.Value()) != "" },
	}),
	"method": textLine,
	"body": {
		{Label: hintSave, Actions: []string{"body_save"}, Required: true},
		escCancel,
		{Label: "newline", Actions: []string{"body_newline"}},
		{Label: "open in editor", Actions: []string{keybindings.ActionBodyExternalEditor}},
	},
	ctxHeaders:           pairToggleList,
	ctxHeaders + ".edit": pairRow,
	ctxCookies:           pairList,
	ctxCookies + ".edit": pairRow,
	"form":               pairList,
	"form.edit":          pairRow,
	"params":             pairToggleList,
	"params.edit":        pairRow,
	"path":               {pairSave, escCancel, pairEdit, pairMove},
	"path.edit":          {pairRowDone, escCancel},
	"auth": {
		{Label: hintSave, Actions: []string{"auth_save"}, Required: true},
		escCancel,
		{
			Label: hintChange, Actions: []string{"auth_option_prev", "auth_option_next"},
			When: Model.onAuthChoice,
		},
		{
			Label: hintEdit, Actions: []string{"auth_edit"},
			When: func(m Model) bool { return !m.onAuthChoice() },
		},
		{Label: hintMove, Actions: []string{"auth_up", "auth_down"}, When: Model.hasAuthRows},
	},
	"auth.edit": {pairRowDone, escCancel},
	ctxOptions: {
		{Label: hintSave, Actions: []string{"options_save"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{"options_cancel"}, Required: true},
		{
			Label: hintChange, Actions: []string{"options_option_prev", "options_option_next"},
			When: Model.onOptionChoice,
		},
		{
			Label: hintEdit, Actions: []string{"options_edit"},
			When: func(m Model) bool { return !m.onOptionChoice() },
		},
		{Label: hintMove, Actions: []string{"options_up", "options_down"}},
	},
	"options.edit": {pairRowDone, escCancel},
	ctxExtract:     ruleHints(ctxExtract, Model.extractRuleCount),
	"extract.edit": {
		{Label: helpLabelConfirm, Actions: []string{"extract_save"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{"extract_cancel"}, Required: true},
		{Label: "switch field", Actions: []string{"extract_switch_field"}},
	},
	ctxAssert: ruleHints(ctxAssert, Model.assertRuleCount),
	"assert.edit": {
		{Label: helpLabelConfirm, Actions: []string{"assert_save"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{"assert_cancel"}, Required: true},
	},
	"script": {
		{Label: hintSave, Actions: []string{"script_save"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{"script_cancel"}, Required: true},
		{Label: "switch script", Actions: []string{"script_switch"}},
	},
}

// confirmHints is the hint set of a one-line prompt.
func confirmHints(confirm, cancel string) []hintItem {
	return []hintItem{
		{Label: confirm, Actions: []string{keybindings.ActionImportConfirm}, Required: true},
		{Label: cancel, Actions: []string{keybindings.ActionImportCancel}, Required: true},
	}
}

// ruleHints is the hint set of the extraction and assertion lists, whose
// actions differ only in their prefix.
func ruleHints(prefix string, count func(Model) int) []hintItem {
	hasRule := func(m Model) bool { return count(m) > 0 }
	return []hintItem{
		{Label: hintSave, Actions: []string{prefix + "_save"}, Required: true},
		{Label: helpLabelCancel, Actions: []string{prefix + "_cancel"}, Required: true},
		{Label: hintAdd, Actions: []string{prefix + "_add"}},
		{Label: hintEdit, Actions: []string{prefix + "_edit"}, When: hasRule},
		{Label: deleteToken, Actions: []string{prefix + "_delete"}, When: hasRule},
		{
			Label: hintMove, Actions: []string{prefix + "_up", prefix + "_down"},
			When: func(m Model) bool { return count(m) > 1 },
		},
	}
}

func hintWhen(item hintItem, when func(Model) bool) hintItem {
	item.When = when
	return item
}

func keymapViewerFind(k textedit.Keymap) textedit.Binding { return k.ViewerFind[:1] }

func keymapViewerSave(k textedit.Keymap) textedit.Binding { return k.ViewerSave }

func viewerClose(label string) hintItem {
	return hintItem{
		Label: label, Actions: []string{"viewer_close"}, Required: true,
		TextKeys: func(k textedit.Keymap) textedit.Binding { return k.ViewerClose },
	}
}

// --- Availability ---

func (m Model) hasManyTabs() bool { return len(m.tabs.items) > 1 }

// canOpenTab reports whether the new tab key opens or shows another tab.
func (m Model) canOpenTab() bool {
	if m.focus == sidebarPane {
		if req, ok := m.sidebar.cursorRequest(); ok {
			idx, open := m.tabShowing(req)
			return !open || idx != m.tabs.active
		}
	}
	return !m.tabIsBlank()
}

func (m Model) hasRequest() bool { return m.activeRequest != nil }

// hasStoredRequest reports whether the pane actions that need a saved request
// have one: the sidebar's cursor row, or else the active request.
func (m Model) hasStoredRequest() bool {
	req := m.selectedStoredRequest()
	return req != nil && req.ID != ""
}

func (m Model) canSend() bool {
	return !m.loading && strings.TrimSpace(m.editor.url.Value()) != "" &&
		(m.activeRequest == nil || !m.activeRequest.Disabled)
}

func (m Model) hasPathParams() bool {
	return m.activeRequest != nil && len(domain.PathPlaceholders(m.editor.url.Value())) > 0
}

// hasEnvScope reports whether a collection is selected, which environments
// belong to.
func (m Model) hasEnvScope() bool { return m.activeCollectionID() != "" }

func (m Model) hasSidebarCollection() bool { return m.activeCollectionID() != "" }

func (m Model) hasSidebarRows() bool { return len(m.sidebar.collections) > 0 }

func (m Model) hasResponse() bool {
	return m.response.result != nil || m.selectedExecution() != nil
}

func (m Model) hasHistory() bool { return len(m.response.executions) > 1 }

func (m Model) canRetry() bool {
	return !m.loading &&
		(m.selectedExecution() != nil || strings.TrimSpace(m.editor.url.Value()) != "")
}

func (m Model) hasSearchRows() bool {
	if m.isCommandPalette() {
		return len(m.search.commands) > 0
	}
	return len(m.search.results) > 0
}

func (m Model) canEditEnv() bool { return !m.currentEnvTabReadOnly() }

func (m Model) hasEnvVars() bool { return len(m.envEditor.vars) > 0 }

func (m Model) hasCerts() bool { return len(m.certs.items) > 0 }

func (m Model) onCollSettingsHeader() bool {
	return m.isCollSettingsHeaderRow(m.collSettings.cursor)
}

func (m Model) hasPairs() bool { return len(m.pairs.items) > 0 }

func (m Model) hasManyPairs() bool { return len(m.pairs.items) > 1 }

func (m Model) hasAuthRows() bool { return len(m.editor.auth.rows()) > 1 }

// onAuthChoice reports whether the selected auth row cycles through choices.
func (m Model) onAuthChoice() bool {
	row := m.editor.auth.currentRow()
	return row == authRowType || row == authRowAPIKeyIn
}

// onOptionChoice reports whether the selected option cycles through choices.
func (m Model) onOptionChoice() bool {
	row := m.editor.options.currentRow()
	return row == optionRowFollow || row == optionRowSkipTLS
}

func (m Model) extractRuleCount() int { return len(m.editor.extract.rules) }

func (m Model) assertRuleCount() int { return len(m.editor.assert.rules) }
