package settings

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

type memStore struct {
	values map[string]any
}

func newMemStore() *memStore { return &memStore{values: map[string]any{}} }

func (m *memStore) Get(key string, v any) bool {
	raw, ok := m.values[key]
	if !ok {
		return false
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, v) == nil
}

func (m *memStore) Set(key string, v any) error {
	// Store JSON-round-tripped values, like the preferences plugin.
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	m.values[key] = out
	return nil
}

func (m *memStore) Delete(key string) error {
	delete(m.values, key)
	return nil
}

func TestDefaultsMatchFlutter(t *testing.T) {
	s := Load(newMemStore()).Snapshot()
	if s.ThemeMode != ThemeSystem || s.SeedColor != DefaultSeedColor ||
		s.UIScale != 1.0 || s.UIFontFamily != "IBM Plex Sans" {
		t.Fatalf("appearance defaults = %+v", s)
	}
	if !s.ConnectOnStartup || s.RestoreWorkspaceOnStartup || !s.ServerMetricsEnabled {
		t.Fatalf("connection defaults = connect:%v restore:%v metrics:%v",
			s.ConnectOnStartup, s.RestoreWorkspaceOnStartup, s.ServerMetricsEnabled)
	}
	if !s.CursorAnimationEnabled || s.SelectToCopy || !s.ShiftInsertPaste ||
		s.ShortcutMode != ShortcutPlain || !s.KeywordHighlight || !s.SudoAutofill {
		t.Fatalf("terminal defaults = %+v", s)
	}
	if s.BackgroundMetricsInterval != 30 || s.FocusedDetailInterval != 3 ||
		s.TransferConflictMode != ConflictRename {
		t.Fatalf("metrics defaults = %+v", s)
	}
	if s.AgentRunPolicy != RunAlwaysAsk || s.LocalMCPPort != 8746 ||
		s.AgentPersonalityAgent != "server-maid" || s.AgentReasoning != "modelDefault" {
		t.Fatalf("agent defaults = %+v", s)
	}
	if s.TerminalLightTheme.ID != "default-light" || s.TerminalDarkTheme.ID != "default" {
		t.Fatalf("terminal themes = %q / %q", s.TerminalLightTheme.ID, s.TerminalDarkTheme.ID)
	}
}

func TestSetPersistsAndLoadRestores(t *testing.T) {
	store := newMemStore()
	m := Load(store)
	if err := m.SetThemeMode(ThemeDark); err != nil {
		t.Fatal(err)
	}
	if err := m.SetBoolean(KeyHideServerAddresses, true); err != nil {
		t.Fatal(err)
	}
	if err := m.SetThemeScheme(KeyTerminalDarkTheme, Dracula()); err != nil {
		t.Fatal(err)
	}
	if err := m.SetVaultFiles([]string{"a.maidkit", " b.maidkit "}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetVaultLabels(map[string]string{"a.maidkit": "Work"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetString(KeyShortcutMode, "shifted"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSeedColor(0xFF123456); err != nil {
		t.Fatal(err)
	}

	reloaded := Load(store).Snapshot()
	if reloaded.ThemeMode != ThemeDark || !reloaded.HideServerAddresses ||
		reloaded.TerminalDarkTheme != Dracula() || reloaded.SeedColor != 0xFF123456 {
		t.Fatalf("reloaded = %+v", reloaded)
	}
	if !reflect.DeepEqual(reloaded.VaultFiles, []string{"a.maidkit", "b.maidkit"}) {
		t.Fatalf("vault files = %v", reloaded.VaultFiles)
	}
	if reloaded.VaultLabels["a.maidkit"] != "Work" {
		t.Fatalf("vault labels = %v", reloaded.VaultLabels)
	}
	if reloaded.ShortcutMode != ShortcutShifted {
		t.Fatalf("shortcut mode = %q", reloaded.ShortcutMode)
	}
}

func TestNormalizationAndBounds(t *testing.T) {
	store := newMemStore()
	store.Set(KeyUIScale, 99.0)
	store.Set(KeyWindowOpacity, -3.0)
	store.Set(KeyThemeMode, "neon")
	store.Set(KeyTransferConflictMode, "explode")
	store.Set(KeyAgentRunPolicy, "yolo")
	store.Set(KeyLocalMCPReviewMode, "auto_review")
	store.Set(KeyTerminalFontFamily, "   ")
	m := Load(store)
	s := m.Snapshot()
	if s.UIScale != MaxUIScale || s.WindowOpacity != MinWindowOpacity {
		t.Fatalf("clamped scale/opacity = %v / %v", s.UIScale, s.WindowOpacity)
	}
	if s.ThemeMode != ThemeSystem || s.TransferConflictMode != ConflictRename ||
		s.AgentRunPolicy != RunAlwaysAsk {
		t.Fatalf("normalized enums = %v %v %v", s.ThemeMode, s.TransferConflictMode, s.AgentRunPolicy)
	}
	if s.LocalMCPReviewMode != MCPAutoReview {
		t.Fatalf("MCP review = %q", s.LocalMCPReviewMode)
	}
	if s.TerminalFontFamily != DefaultTerminalFontFamily {
		t.Fatalf("font fallback = %q", s.TerminalFontFamily)
	}
	if err := m.SetString(KeyAgentPersonality, "   "); err != nil {
		t.Fatal(err)
	}
	if _, present := store.values[KeyAgentPersonality]; present {
		t.Fatal("empty personality should delete the key")
	}
	if err := m.SetBoolean("nope", true); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown key error = %v", err)
	}
}

func TestDismissedSnapshot(t *testing.T) {
	store := newMemStore()
	m := Load(store)
	if m.DismissedSnapshotAt() != 0 {
		t.Fatal("default dismissed snapshot should be 0")
	}
	ms := int64(1234567890)
	if err := m.SetDismissedSnapshotAt(&ms); err != nil {
		t.Fatal(err)
	}
	if got := Load(store).DismissedSnapshotAt(); got != ms {
		t.Fatalf("dismissed at = %d, want %d", got, ms)
	}
	if err := m.SetDismissedSnapshotAt(nil); err != nil {
		t.Fatal(err)
	}
	if got := Load(store).DismissedSnapshotAt(); got != 0 {
		t.Fatalf("dismissed at after clear = %d", got)
	}
}
