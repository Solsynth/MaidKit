// The legacy tray API is the 0.5.x-compatible bridge Solian also builds on;
// the nativeapi rewrite has no global listener and different Linux quirks.
// ignore_for_file: deprecated_member_use
import 'dart:async';
import 'dart:io';

import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:tray_manager/legacy.dart';
import 'package:window_manager/window_manager.dart';

import 'window_chrome.dart';

export 'package:tray_manager/legacy.dart' show MenuItem;

const _closeToTrayKey = 'maidkit_close_to_tray';
const defaultMaidKitCloseToTray = false;

/// Menu item keys of the tray context menu.
const kMaidKitTrayShowWindow = 'show_window';
const kMaidKitTrayQuit = 'quit_app';

/// Loads whether closing the desktop window parks it in the tray instead of
/// quitting the app.
Future<bool> loadMaidKitCloseToTray() async =>
    (await SharedPreferencesAsync().getBool(_closeToTrayKey)) ??
    defaultMaidKitCloseToTray;

Future<void> saveMaidKitCloseToTray(bool value) =>
    SharedPreferencesAsync().setBool(_closeToTrayKey, value);

final maidKitCloseToTrayProvider = FutureProvider<bool>((ref) async {
  return loadMaidKitCloseToTray();
});

/// Persists the close-to-tray switch and applies it to the running window.
///
/// Applying it means two things: the window chrome stops quitting on close
/// (the [isMaidKitCloseToTrayEnabled] mirror), and the native window blocks
/// its own close paths — the macOS traffic lights, Alt+F4 — so they can hide
/// into the tray too.
Future<void> setMaidKitCloseToTray(WidgetRef ref, bool enabled) async {
  await saveMaidKitCloseToTray(enabled);
  isMaidKitCloseToTrayEnabled = enabled;
  if (isMaidKitDesktop) {
    try {
      await windowManager.setPreventClose(enabled);
    } catch (_) {
      // A platform without the close guard still honors the switch through
      // the in-app close button; the native paths just quit.
    }
  }
  ref.invalidate(maidKitCloseToTrayProvider);
}

/// The system tray entry: the always-available icon in the macOS menu bar,
/// Windows notification area or Linux status area.
///
/// It exists even with close-to-tray off: it is the only way back into a
/// window parked there, and the only clean exit while the window is hidden.
/// The context menu is English because it is built once at startup, before
/// the localization machinery in the widget tree exists.
class MaidKitTrayService {
  MaidKitTrayService._();

  static final MaidKitTrayService instance = MaidKitTrayService._();

  bool _initialized = false;
  TrayListener? _listener;

  /// Sets the icon and context menu and starts routing events to [listener].
  ///
  /// macOS asks for a monochrome template image so the entry follows the
  /// menu bar's appearance; Windows gets the padded color icon, which reads
  /// better against dark and light taskbars alike.
  Future<void> initialize(TrayListener listener) async {
    if (!isMaidKitDesktop || _initialized) return;
    _initialized = true;
    _listener = listener;
    await trayManager.setIcon(
      Platform.isWindows
          ? 'assets/icons/icon-padded.png'
          : 'assets/icons/icon-tray.png',
      isTemplate: Platform.isMacOS,
    );
    await trayManager.setContextMenu(
      Menu(
        items: [
          MenuItem(key: kMaidKitTrayShowWindow, label: 'Open MaidKit'),
          MenuItem.separator(),
          MenuItem(key: kMaidKitTrayQuit, label: 'Quit MaidKit'),
        ],
      ),
    );
    trayManager.addListener(listener);
  }

  /// Removes the tray icon and listener before the process exits.
  Future<void> dispose() async {
    if (!isMaidKitDesktop || !_initialized) return;
    _initialized = false;
    final listener = _listener;
    _listener = null;
    if (listener != null) {
      trayManager.removeListener(listener);
    }
    await trayManager.destroy();
  }

  /// Runs the tray menu item the user picked.
  Future<void> handleAction(MenuItem item) async {
    switch (item.key) {
      case kMaidKitTrayShowWindow:
        await showMaidKitWindow();
      case kMaidKitTrayQuit:
        // Leave the native tray menu callback before removing the tray icon
        // and closing the window; tearing them down re-entrantly can corrupt
        // Windows shutdown.
        Timer.run(() => unawaited(closeMaidKitWindow(force: true)));
    }
  }
}

/// Routes tray interaction into the service.
///
/// A left click brings the window back on screen; a right click opens the
/// context menu. Linux panels open the menu themselves and report no click
/// events at all, so only the menu items matter there.
class MaidKitTrayListener with TrayListener {
  const MaidKitTrayListener();

  @override
  void onTrayIconMouseDown() {
    showMaidKitWindow();
  }

  @override
  void onTrayIconRightMouseUp() {
    trayManager.popUpContextMenu();
  }

  @override
  void onTrayMenuItemClick(MenuItem menuItem) {
    unawaited(MaidKitTrayService.instance.handleAction(menuItem));
  }
}

/// Parks the window into the tray when a native close path — the macOS
/// traffic lights, Alt+F4 — is intercepted by the close-to-tray guard.
class MaidKitTrayWindowListener with WindowListener {
  const MaidKitTrayWindowListener();

  @override
  void onWindowClose() {
    // A forced quit may also surface here on platforms whose destroy emits a
    // close event; hiding a window that is already going away must not raise.
    if (isMaidKitCloseToTrayEnabled) {
      windowManager.hide().catchError((_) {});
    }
  }
}
