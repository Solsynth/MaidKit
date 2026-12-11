import 'package:shared_preferences/shared_preferences.dart';

/// Whether terminals run inside tmux, and what closing one does.
///
/// All switches are app-wide: tmux is how a terminal survives its transport,
/// so it belongs to the client rather than to a single server.
abstract interface class TmuxSettings {
  /// Open every terminal inside a tmux session.
  bool get tmuxEnabled;

  /// Closing a tmux terminal detaches from the session instead of killing it.
  bool get detachOnClose;

  /// MaidKit turns mouse reporting on in tmux sessions it creates itself. Off
  /// leaves the host's own `mouse` option untouched, so a user who set
  /// `set -g mouse off` keeps it.
  bool get tmuxMouseEnabled;

  Future<void> saveTmuxEnabled(bool value);
  Future<void> saveDetachOnClose(bool value);
  Future<void> saveTmuxMouseEnabled(bool value);
}

class TmuxPreferences implements TmuxSettings {
  TmuxPreferences(
    this._preferences,
    this.tmuxEnabled,
    this.detachOnClose,
    this.tmuxMouseEnabled,
  );

  static const _tmuxEnabledKey = 'tmux_enabled';
  static const _detachOnCloseKey = 'tmux_detach_on_close';
  static const _tmuxMouseEnabledKey = 'tmux_mouse_enabled';
  static const defaultTmuxEnabled = true;
  static const defaultDetachOnClose = true;
  static const defaultTmuxMouseEnabled = true;

  final SharedPreferencesAsync _preferences;

  @override
  final bool tmuxEnabled;
  @override
  final bool detachOnClose;
  @override
  final bool tmuxMouseEnabled;

  static Future<TmuxPreferences> load({
    SharedPreferencesAsync? preferences,
  }) async {
    final store = preferences ?? SharedPreferencesAsync();
    return TmuxPreferences(
      store,
      await store.getBool(_tmuxEnabledKey) ?? defaultTmuxEnabled,
      await store.getBool(_detachOnCloseKey) ?? defaultDetachOnClose,
      await store.getBool(_tmuxMouseEnabledKey) ?? defaultTmuxMouseEnabled,
    );
  }

  @override
  Future<void> saveTmuxEnabled(bool value) =>
      _preferences.setBool(_tmuxEnabledKey, value);

  @override
  Future<void> saveDetachOnClose(bool value) =>
      _preferences.setBool(_detachOnCloseKey, value);

  @override
  Future<void> saveTmuxMouseEnabled(bool value) =>
      _preferences.setBool(_tmuxMouseEnabledKey, value);
}

/// The provider default: all switches on, changes kept in memory.
class InMemoryTmuxSettings implements TmuxSettings {
  InMemoryTmuxSettings({
    this.tmuxEnabled = TmuxPreferences.defaultTmuxEnabled,
    this.detachOnClose = TmuxPreferences.defaultDetachOnClose,
    this.tmuxMouseEnabled = TmuxPreferences.defaultTmuxMouseEnabled,
  });

  @override
  bool tmuxEnabled;
  @override
  bool detachOnClose;
  @override
  bool tmuxMouseEnabled;

  @override
  Future<void> saveTmuxEnabled(bool value) async {
    tmuxEnabled = value;
  }

  @override
  Future<void> saveDetachOnClose(bool value) async {
    detachOnClose = value;
  }

  @override
  Future<void> saveTmuxMouseEnabled(bool value) async {
    tmuxMouseEnabled = value;
  }
}
