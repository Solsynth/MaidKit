package app

import (
	"src.solsynth.dev/islandui/iuf/ui"
)

// workspaceShortcuts installs the window-wide workspace chords. They run
// whenever the workspace is mounted, wherever focus sits — including a pane
// with no key handler — while focused terminals answer the same chords from
// their Options.OnKey hook before encoding them for the shell.
func (a *App) workspaceShortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyT, func() { a.workspaceOpenEmptyTab() })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { a.workspaceCloseFocusedPane(true) })
	ui.Shortcut(ui.Cmd, ui.KeyD, func() { a.workspaceSplitSelectedTab(axisHorizontal) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyD, func() { a.workspaceSplitSelectedTab(axisVertical) })
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() { a.workspaceCycleTab(1) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { a.workspaceCycleTab(-1) })
	for position := 1; position <= 9; position++ {
		pos := position
		ui.Shortcut(ui.Cmd, digitKey(pos), func() { a.workspaceSelectTabAt(pos) })
	}
}

func digitKey(position int) ui.Key {
	switch position {
	case 1:
		return ui.Key1
	case 2:
		return ui.Key2
	case 3:
		return ui.Key3
	case 4:
		return ui.Key4
	case 5:
		return ui.Key5
	case 6:
		return ui.Key6
	case 7:
		return ui.Key7
	case 8:
		return ui.Key8
	default:
		return ui.Key9
	}
}

func digitPosition(key ui.Key) int {
	switch key {
	case ui.Key1:
		return 1
	case ui.Key2:
		return 2
	case ui.Key3:
		return 3
	case ui.Key4:
		return 4
	case ui.Key5:
		return 5
	case ui.Key6:
		return 6
	case ui.Key7:
		return 7
	case ui.Key8:
		return 8
	case ui.Key9:
		return 9
	}
	return 0
}

// workspaceShortcutChord applies a workspace chord from the terminal key
// hook too, before the terminal encodes it for the remote shell. Modifiers
// follow workspace_shortcuts.dart: Cmd on macOS and Ctrl elsewhere for the
// command chords, Ctrl (never Cmd) for Ctrl+Tab, and Alt is never part of
// one. It reports whether the chord was handled.
func (a *App) workspaceShortcutChord(mods ui.Modifiers, key ui.Key) bool {
	if !a.unlocked.Peek() || mods&ui.Alt != 0 {
		return false
	}
	cmd := ui.Cmd
	switch {
	case mods == cmd && key == ui.KeyT:
		a.workspaceOpenEmptyTab()
		return true
	case mods == cmd && key == ui.KeyW:
		a.workspaceCloseFocusedPane(true)
		return true
	case mods == cmd && key == ui.KeyD:
		a.workspaceSplitSelectedTab(axisHorizontal)
		return true
	case mods == cmd|ui.Shift && key == ui.KeyD:
		a.workspaceSplitSelectedTab(axisVertical)
		return true
	case mods == ui.Ctrl && key == ui.KeyTab:
		a.workspaceCycleTab(1)
		return true
	case mods == ui.Ctrl|ui.Shift && key == ui.KeyTab:
		a.workspaceCycleTab(-1)
		return true
	case mods == cmd:
		if pos := digitPosition(key); pos > 0 {
			a.workspaceSelectTabAt(pos)
			return true
		}
	}
	return false
}

// focusPaneOfSession marks the pane holding sessionID as focused when the
// user types in its terminal, so split focus follows the keyboard.
func (a *App) focusPaneOfSession(sessionID string) {
	tabID, paneID, ok := a.workspacePaneForSession(sessionID)
	if !ok {
		return
	}
	tab := a.workspaceTabByID(tabID)
	if tab == nil {
		return
	}
	if a.workspaceSelected.Peek() == tabID && tab.focusedPaneID() == paneID {
		return
	}
	a.workspaceFocusPane(tabID, paneID)
}
