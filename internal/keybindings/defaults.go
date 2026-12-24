// Package keybindings implements dynamic keybinding resolution and capture.
package keybindings

// KeyEnter is the canonical key name for the Enter/Return key.
const KeyEnter = "enter"

// KeyCtrlS is the save chord shared by several editors.
const KeyCtrlS = "ctrl+s"

// DefaultKeybindings returns the built-in keybindings that match the current
// hardcoded behaviour in the TUI.
func DefaultKeybindings() Keybindings {
	return Keybindings{
		// Global (normal mode, always available)
		Quit:          "q",
		Help:          "?",
		Search:        "/",
		FocusSidebar:  "1",
		FocusRequest:  "2",
		FocusResponse: "3",
		PaneNext:      "tab",
		PanePrev:      KeyShiftTab,
		ImportCurl:    "i",
		JumpMode:      "g",
		PaneWider:     ">",
		PaneNarrower:  "<",
		PaneTaller:    "+",
		PaneShorter:   "-",
		PaneReset:     "=",

		// Request tabs (normal mode, any pane)
		RequestTabOpen:  "ctrl+t",
		RequestTabPrev:  "[",
		RequestTabNext:  "]",
		RequestTabClose: "W",

		// Sidebar
		SidebarDown:               "j",
		SidebarUp:                 "k",
		SidebarExpand:             "l",
		SidebarCollapse:           "h",
		SidebarAdd:                "A",
		SidebarDelete:             "D",
		SidebarRename:             "r",
		SidebarAddRequest:         "a",
		SidebarImportPostman:      "I",
		SidebarImportOpenAPI:      "O",
		SidebarCollectionSettings: "o",

		// Request pane
		EditURL:          "u",
		MethodNext:       "m",
		MethodPrev:       "M",
		EditMethod:       "t",
		SendRequest:      "s",
		EditBody:         "b",
		BodyTypeNext:     "Y",
		EditHeaders:      "h",
		EditParams:       "p",
		EditPath:         "P",
		RequestDelete:    "d",
		MoveRequest:      "v",
		DuplicateRequest: "c",
		ExportCurl:       "x",
		EditAuth:         "a",
		EditExtract:      "V",
		EditAssert:       "A",
		EditScripts:      "J",
		EditOptions:      "O",
		EditCookies:      "K",
		ClearCookies:     "X",
		ScheduleRun:      "S",
		ToggleRequest:    "T",
		EnvOpen:          "e",
		ClientCerts:      "C",
		CertDown:         "j",
		CertUp:           "k",
		CertAdd:          "a",
		CertEdit:         "e",
		CertDelete:       "d",
		CertClose:        "esc",
		CertNextField:    "tab",
		CertPrevField:    KeyShiftTab,
		CertSave:         KeyEnter,
		EnvNext:          "shift+right",
		EnvPrev:          "shift+left",

		// Env editor
		EnvSave:            "s",
		EnvCancel:          "esc",
		EnvCreate:          "A",
		EnvTabNext:         "tab",
		EnvTabPrev:         KeyShiftTab,
		EnvDown:            "j",
		EnvUp:              "k",
		EnvAdd:             "a",
		EnvDelete:          "d",
		EnvEdit:            "e",
		EnvEditConfirm:     KeyEnter,
		EnvEditSwitchField: "tab",

		// Body editor
		BodySave:    KeyEnter,
		BodyNewline: KeyCtrlJ,
		BodyCancel:  "esc",
		// Ctrl+O ("open"): the text editor does not use it.
		BodyExternalEditor: "ctrl+o",

		// Header editor
		HeaderDown:        "j",
		HeaderUp:          "k",
		HeaderAdd:         "a",
		HeaderDelete:      "d",
		HeaderEdit:        "e",
		HeaderSave:        KeyEnter,
		HeaderCancel:      "esc",
		HeaderSwitchField: "ctrl+e",
		ParamToggle:       "t",

		// Auth editor
		AuthDown:       "j",
		AuthUp:         "k",
		AuthEdit:       "e",
		AuthSave:       KeyEnter,
		AuthCancel:     "esc",
		AuthOptionNext: KeyRight,
		AuthOptionPrev: KeyLeft,

		// Extraction editor
		ExtractDown:        "j",
		ExtractUp:          "k",
		ExtractAdd:         "a",
		ExtractDelete:      "d",
		ExtractEdit:        "e",
		ExtractSave:        KeyEnter,
		ExtractCancel:      "esc",
		ExtractSwitchField: "ctrl+e",

		// Assertion editor
		AssertDown:   "j",
		AssertUp:     "k",
		AssertAdd:    "a",
		AssertDelete: "d",
		AssertEdit:   "e",
		AssertSave:   KeyEnter,
		AssertCancel: "esc",

		// Script editor
		ScriptSave:   KeyCtrlS,
		ScriptCancel: "esc",
		ScriptSwitch: "tab",

		// Options editor
		OptionsDown:       "j",
		OptionsUp:         "k",
		OptionsEdit:       "e",
		OptionsSave:       KeyEnter,
		OptionsCancel:     "esc",
		OptionsOptionNext: KeyRight,
		OptionsOptionPrev: KeyLeft,

		// Response pane
		ResponseDown:  "j",
		ResponseUp:    "k",
		ResponseRetry: "R",
		ResponseMark:  "m",
		ResponseDiff:  "D",
		TabBody:       "b",
		TabHeaders:    "h",
		TabRaw:        "r",
		TabNext:       KeyRight,
		TabPrev:       KeyLeft,

		ResponseSave:    "w",
		ResponseFold:    "z",
		ResponseFoldAll: "Z",
		ResponsePager:   "o",

		// Search modal
		SearchSelect: KeyEnter,
		SearchDown:   "down",
		SearchUp:     "up",
		SearchCancel: "esc",

		// Help overlay
		HelpClose:    "esc",
		HelpDown:     "j",
		HelpUp:       "k",
		HelpEdit:     KeyEnter,
		HelpReset:    "r",
		HelpResetAll: "R",
		HelpUnbind:   "backspace",

		// Import modal
		ImportConfirm: KeyEnter,
		ImportParse:   KeyCtrlS,
		ImportCancel:  "esc",
		ImportEdit:    "ctrl+e",

		// Text selection
		SelectCharLeft:  "shift+left",
		SelectCharRight: "shift+right",
		SelectWordLeft:  "ctrl+shift+left",
		SelectWordRight: "ctrl+shift+right",
		SelectLineStart: "shift+home",
		SelectLineEnd:   "shift+end",
		SelectAll:       "ctrl+a",
		Copy:            "ctrl+c",
		Cut:             "ctrl+x",

		CharLeft:       KeyLeft,
		CharRight:      KeyRight,
		WordLeft:       "ctrl+left", // alt+left is also bound by the editor
		WordRight:      "ctrl+right",
		LineStart:      "home",
		LineEnd:        "end",
		LineUp:         "up",
		LineDown:       "down",
		SelectLineUp:   "shift+up",
		SelectLineDown: "shift+down",
		DeleteWord:     "ctrl+w", // alt+backspace is also bound by the editor
		Paste:          "ctrl+v",

		FindOpen:     "ctrl+f", // cmd+f is also bound by the editor
		FindNext:     KeyEnter,
		FindPrev:     KeyShiftEnter, // shift+return and alt+enter are also bound
		ViewerFind:   "f",
		ViewerCopy:   "c",
		ViewerFilter: "|",
		ViewerClose:  "esc", // tab and shift+tab are also bound
		HistoryNext:  "shift+pgdown",
		HistoryPrev:  "shift+pgup",
	}
}
