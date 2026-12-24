package keybindings

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Entry is a single configurable keybinding for display/editing.
type Entry struct {
	Action string // toml tag name, e.g. "quit"
	Key    string // current key, e.g. "q"
	Group  string // "Global", "Sidebar", ...
}

// groups defines the display order and membership of every configurable action.
// Order here is the order shown in the help editor.
var groups = []struct {
	Name    string
	Actions []string
}{
	{"Global", []string{
		"quit", "help", ActionSearch,
		ActionFocusSidebar, ActionFocusRequest, ActionFocusResponse,
		"pane_next", "pane_prev", ActionClientCerts, ActionImportCurl, ActionJumpMode,
		ActionPaneWider, ActionPaneNarrower, ActionPaneTaller, ActionPaneShorter, ActionPaneReset,
	}},
	{"Request Tabs", []string{
		ActionRequestTabOpen, ActionRequestTabPrev, ActionRequestTabNext, ActionRequestTabClose,
	}},
	{"Client Certificates", []string{
		"cert_down", "cert_up", "cert_add", "cert_edit", "cert_delete", "cert_close",
		"cert_next_field", "cert_prev_field", "cert_save",
	}},
	{"Sidebar", []string{
		"sidebar_down", "sidebar_up", "sidebar_expand", "sidebar_collapse",
		"sidebar_add_request", "sidebar_add", "sidebar_delete", "sidebar_rename",
		ActionImportPostman, ActionImportOpenAPI, ActionSidebarCollectionSettings,
	}},
	{"Env Editor", []string{
		"env_save", "env_cancel", "env_create",
		"env_tab_next", "env_tab_prev",
		"env_down", "env_up",
		"env_add", "env_delete", "env_edit",
		"env_edit_confirm", "env_edit_switch_field",
	}},
	{"Text Selection", []string{
		ActionSelectCharLeft, ActionSelectCharRight, ActionSelectWordLeft, ActionSelectWordRight,
		ActionSelectLineStart, ActionSelectLineEnd, ActionSelectAll, ActionCopy, ActionCut,
	}},
	{
		"Request",
		[]string{
			ActionEditURL,
			ActionMethodNext,
			ActionMethodPrev,
			ActionEditMethod,
			ActionSendRequest,
			ActionScheduleRun,
			ActionDuplicateRequest,
			ActionToggleRequest,
			ActionExportCurl,
			ActionEditBody,
			ActionBodyTypeNext,
			ActionBodyTypeNext,
			ActionEditHeaders,
			ActionEditParams,
			ActionEditPath,
			ActionDeleteRequest,
			ActionMoveRequest,
			"edit_auth", ActionEditExtract, ActionEditAssert, ActionEditScripts, ActionEditOptions,
			ActionEditCookies,
			ActionClearCookies,
		},
	},
	{"Body Editor", []string{
		"body_save", "body_newline", "body_cancel", ActionBodyExternalEditor,
	}},
	{"Header Editor", []string{
		"header_down", "header_up", "header_add", "header_delete",
		"header_edit", "header_save", "header_cancel", "header_switch_field",
		"param_toggle",
	}},
	{"Options Editor", []string{
		"options_down", "options_up", "options_edit", "options_save",
		"options_cancel", "options_option_next", "options_option_prev",
	}},
	{"Script Editor", []string{
		"script_save", "script_cancel", "script_switch",
	}},
	{"Assertion Editor", []string{
		"assert_down", "assert_up", "assert_add", "assert_delete",
		"assert_edit", "assert_save", "assert_cancel",
	}},
	{"Extraction Editor", []string{
		"extract_down", "extract_up", "extract_add", "extract_delete",
		"extract_edit", "extract_save", "extract_cancel", "extract_switch_field",
	}},
	{"Auth Editor", []string{
		"auth_down", "auth_up", "auth_edit", "auth_save",
		"auth_cancel", "auth_option_next", "auth_option_prev",
	}},
	{"Response", []string{
		"response_down", "response_up", "response_retry", "response_mark", "response_diff",
		ActionResponseSave, ActionResponsePager, ActionResponseFold, ActionResponseFoldAll,
		"tab_body", "tab_headers", "tab_raw", "tab_next", "tab_prev",
	}},
	{"Search", []string{
		"search_select", "search_down", "search_up", "search_cancel",
	}},
	{"Help", []string{
		"help_close", "help_down", "help_up",
		"help_edit", "help_reset", "help_reset_all", "help_unbind",
	}},
	{"Import", []string{
		ActionImportParse, "import_confirm", ActionImportCancel, ActionImportEdit,
	}},
}

// ListEntries returns all keybindings as a flat, ordered list of entries.
func ListEntries(binds Keybindings) []Entry {
	var entries []Entry
	v := reflect.ValueOf(binds)
	t := v.Type()

	for _, g := range groups {
		for _, action := range g.Actions {
			key := GetAction(binds, action)
			entries = append(entries, Entry{
				Action: action,
				Key:    key,
				Group:  g.Name,
			})
		}
	}

	// Populate from struct fields for any actions not in the hardcoded list.
	// This ensures new fields are visible even if groups isn't updated.
	for i := 0; i < v.NumField(); i++ {
		action := t.Field(i).Tag.Get("toml")
		if action == "" {
			continue
		}
		// Skip if already in entries.
		found := false
		for _, e := range entries {
			if e.Action == action {
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, Entry{
				Action: action,
				Key:    v.Field(i).String(),
				Group:  "Other",
			})
		}
	}

	return entries
}

// GetAction returns the key string for a given action name.
// Returns "" if the action is unknown.
func GetAction(binds Keybindings, action string) string {
	v := reflect.ValueOf(binds)
	for i := 0; i < v.NumField(); i++ {
		tag := v.Type().Field(i).Tag.Get("toml")
		if tag == action {
			return v.Field(i).String()
		}
	}
	return ""
}

// SetAction sets the key for a given action name.
func SetAction(binds *Keybindings, action, key string) error {
	v := reflect.ValueOf(binds).Elem()
	for i := 0; i < v.NumField(); i++ {
		tag := v.Type().Field(i).Tag.Get("toml")
		if tag == action {
			v.Field(i).SetString(key)
			return nil
		}
	}
	return fmt.Errorf("unknown action: %s", action)
}

// RecordBinding clones binds, sets action to key, validates, and returns the clone.
// If validation fails, the original bindings are returned along with a conflict error.
func RecordBinding(binds Keybindings, action, key string) (Keybindings, error) {
	clone := binds
	if err := SetAction(&clone, action, key); err != nil {
		return binds, err
	}
	conflicts := Validate(clone)
	if len(conflicts) > 0 {
		return binds, fmt.Errorf("conflict: %s", formatConflicts(conflicts))
	}
	return clone, nil
}

// formatConflicts describes each conflicting key as a sentence, with keys and
// actions in a stable order and no repeats, e.g.
// "j is bound to quit and sidebar_down; k is bound to ...".
func formatConflicts(c map[string][]string) string {
	keys := make([]string, 0, len(c))
	for key := range c {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		seen := make(map[string]bool, len(c[key]))
		var actions []string
		for _, action := range c[key] {
			if !seen[action] {
				seen[action] = true
				actions = append(actions, action)
			}
		}
		sort.Strings(actions)
		parts = append(parts, fmt.Sprintf("%s is bound to %s", key, strings.Join(actions, " and ")))
	}
	return strings.Join(parts, "; ")
}
