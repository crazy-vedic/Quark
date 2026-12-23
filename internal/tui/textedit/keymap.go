package textedit

import (
	"runtime"

	"github.com/crazy-vedic/quark/internal/keybindings"
)

// Binding is the set of key strings (as reported by tea.KeyMsg.String()) for
// one action.
type Binding []string

// Match reports whether key is one of the binding's strings.
func (b Binding) Match(key string) bool {
	for _, k := range b {
		if k == key {
			return true
		}
	}
	return false
}

// Keymap maps editor actions to key strings. It is plain data so that config
// overrides can replace any entry.
type Keymap struct {
	CharLeft, CharRight  Binding
	WordLeft, WordRight  Binding
	LineStart, LineEnd   Binding
	SelectCharLeft       Binding
	SelectCharRight      Binding
	SelectWordLeft       Binding
	SelectWordRight      Binding
	SelectLineStart      Binding
	SelectLineEnd        Binding
	LineUp, LineDown     Binding
	SelectLineUp         Binding
	SelectLineDown       Binding
	SelectAll, Copy, Cut Binding
	Paste, DeleteWord    Binding
	// Emacs-style deletes. They edit the text, so with a selection they remove
	// the selection, like Backspace and Delete do.
	DeleteCharForward, DeleteWordForward Binding
	DeleteToLineStart, DeleteToLineEnd   Binding

	// Find and viewer keys, used by the response viewer and its find field.
	FindOpen           Binding
	FindNext, FindPrev Binding
	ViewerFind         Binding
	ViewerCopy         Binding
	ViewerFilter       Binding
	ViewerClose        Binding
	ViewerSave         Binding
	ViewerPager        Binding
	ViewerFold         Binding
	ViewerFoldAll      Binding
	ViewerLineDown     Binding
	ViewerLineUp       Binding
	HistoryNext        Binding
	HistoryPrev        Binding
}

// DefaultKeymap returns the built-in bindings for the host platform.
func DefaultKeymap() Keymap {
	return DefaultKeymapFor(runtime.GOOS)
}

// DefaultKeymapFor returns the built-in bindings for the platform goos (a
// runtime.GOOS value). Only strings that bubbletea reports are listed: alt+shift
// variants are omitted because bubbletea has no key for them. cmd+f is bound
// only on macOS; other platforms never report the Command key.
func DefaultKeymapFor(goos string) Keymap {
	findOpen := Binding{"ctrl+f"}
	if goos == keybindings.GOOSDarwin {
		findOpen = Binding{"ctrl+f", "cmd+f"}
	}
	return Keymap{
		CharLeft:          Binding{"left"},
		CharRight:         Binding{"right"},
		WordLeft:          Binding{"ctrl+left", "alt+left"},
		WordRight:         Binding{"ctrl+right", "alt+right"},
		LineStart:         Binding{"home"},
		LineEnd:           Binding{"end"},
		SelectCharLeft:    Binding{"shift+left"},
		SelectCharRight:   Binding{"shift+right"},
		SelectWordLeft:    Binding{"ctrl+shift+left"},
		SelectWordRight:   Binding{"ctrl+shift+right"},
		SelectLineStart:   Binding{"shift+home"},
		SelectLineEnd:     Binding{"shift+end"},
		LineUp:            Binding{"up"},
		LineDown:          Binding{"down"},
		SelectLineUp:      Binding{"shift+up"},
		SelectLineDown:    Binding{"shift+down"},
		SelectAll:         Binding{"ctrl+a"},
		Copy:              Binding{"ctrl+c"},
		Cut:               Binding{"ctrl+x"},
		Paste:             Binding{"ctrl+v"},
		DeleteWord:        Binding{"ctrl+w", "alt+backspace"},
		DeleteCharForward: Binding{"ctrl+d"},
		DeleteWordForward: Binding{"alt+d"},
		DeleteToLineStart: Binding{"ctrl+u"},
		DeleteToLineEnd:   Binding{"ctrl+k"},

		FindOpen:     findOpen,
		FindNext:     Binding{"enter"},
		FindPrev:     Binding{"shift+enter", "shift+return", "alt+enter"},
		ViewerFind:   Binding{"f"},
		ViewerCopy:   Binding{"c"},
		ViewerFilter: Binding{"|"},
		ViewerClose:  Binding{"esc", "tab", "shift+tab"},
		HistoryNext:  Binding{"shift+down", "shift+pgdown", "shift+pagedown", "alt+pgdown"},
		HistoryPrev:  Binding{"shift+up", "shift+pgup", "shift+pageup", "alt+pgup"},

		ViewerSave:     Binding{"w"},
		ViewerPager:    Binding{"o"},
		ViewerFold:     Binding{"z"},
		ViewerFoldAll:  Binding{"Z"},
		ViewerLineDown: Binding{"j"},
		ViewerLineUp:   Binding{"k"},
	}
}

// KeymapFromConfigFor starts from DefaultKeymapFor(goos) and replaces each
// action whose config value is set and differs from the config default. An
// unset action, or one left at its config default, keeps the editor's own
// bindings.
func KeymapFromConfigFor(goos string, cfg keybindings.Keybindings) Keymap {
	k := DefaultKeymapFor(goos)
	defs := keybindings.DefaultKeybindings()
	override := func(dst *Binding, value, def string) {
		if value != "" && value != def {
			*dst = Binding{value}
		}
	}
	override(&k.SelectCharLeft, cfg.SelectCharLeft, defs.SelectCharLeft)
	override(&k.SelectCharRight, cfg.SelectCharRight, defs.SelectCharRight)
	override(&k.SelectWordLeft, cfg.SelectWordLeft, defs.SelectWordLeft)
	override(&k.SelectWordRight, cfg.SelectWordRight, defs.SelectWordRight)
	override(&k.SelectLineStart, cfg.SelectLineStart, defs.SelectLineStart)
	override(&k.SelectLineEnd, cfg.SelectLineEnd, defs.SelectLineEnd)
	override(&k.SelectAll, cfg.SelectAll, defs.SelectAll)
	override(&k.Copy, cfg.Copy, defs.Copy)
	override(&k.Cut, cfg.Cut, defs.Cut)
	override(&k.Paste, cfg.Paste, defs.Paste)
	override(&k.CharLeft, cfg.CharLeft, defs.CharLeft)
	override(&k.CharRight, cfg.CharRight, defs.CharRight)
	override(&k.WordLeft, cfg.WordLeft, defs.WordLeft)
	override(&k.WordRight, cfg.WordRight, defs.WordRight)
	override(&k.LineStart, cfg.LineStart, defs.LineStart)
	override(&k.LineEnd, cfg.LineEnd, defs.LineEnd)
	override(&k.LineUp, cfg.LineUp, defs.LineUp)
	override(&k.LineDown, cfg.LineDown, defs.LineDown)
	override(&k.SelectLineUp, cfg.SelectLineUp, defs.SelectLineUp)
	override(&k.SelectLineDown, cfg.SelectLineDown, defs.SelectLineDown)
	override(&k.DeleteWord, cfg.DeleteWord, defs.DeleteWord)
	override(&k.FindOpen, cfg.FindOpen, defs.FindOpen)
	override(&k.FindNext, cfg.FindNext, defs.FindNext)
	override(&k.FindPrev, cfg.FindPrev, defs.FindPrev)
	override(&k.ViewerFind, cfg.ViewerFind, defs.ViewerFind)
	override(&k.ViewerCopy, cfg.ViewerCopy, defs.ViewerCopy)
	override(&k.ViewerFilter, cfg.ViewerFilter, defs.ViewerFilter)
	override(&k.ViewerClose, cfg.ViewerClose, defs.ViewerClose)
	override(&k.ViewerSave, cfg.ResponseSave, defs.ResponseSave)
	override(&k.ViewerPager, cfg.ResponsePager, defs.ResponsePager)
	override(&k.ViewerFold, cfg.ResponseFold, defs.ResponseFold)
	override(&k.ViewerFoldAll, cfg.ResponseFoldAll, defs.ResponseFoldAll)
	override(&k.ViewerLineDown, cfg.ResponseDown, defs.ResponseDown)
	override(&k.ViewerLineUp, cfg.ResponseUp, defs.ResponseUp)
	override(&k.HistoryNext, cfg.HistoryNext, defs.HistoryNext)
	override(&k.HistoryPrev, cfg.HistoryPrev, defs.HistoryPrev)
	return k
}
