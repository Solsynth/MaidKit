import 'dart:async';
import 'dart:convert';

import 'package:maidterm/maidterm.dart' as maidterm;
import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';
import 'package:window_manager/window_manager.dart';

import 'package:maid_kit/shared/presentation/app_context_menu.dart';
import 'package:maid_kit/theme.dart';

import 'maidcafe_push.dart';
import 'terminal_color_scheme.dart';
import 'terminal_session_adapter.dart';
import 'terminal_keyword_highlight.dart';
import 'terminal_shortcut_mode.dart';

/// Terminal renderer for native platforms, backed by MaidTerm's
/// libghostty-vt renderer.
///
/// MaidTerm owns terminal rendering and interaction while this adapter bridges
/// its controller to MaidKit's SSH transport and terminal-find host.
class TerminalRendererFactory implements TerminalSessionAdapterFactory {
  const TerminalRendererFactory({
    required this.cursorAnimationEnabled,
    required this.colorScheme,
    this.transparentBackground = false,
    this.fontFamily = MaidKitFonts.mono,
    this.selectToCopyEnabled = false,
    this.shiftInsertPasteEnabled = true,
    this.shortcutMode = TerminalShortcutMode.plain,
    this.shortcutModeReader,
    this.keywordHighlightEnabled = true,
  });

  final bool cursorAnimationEnabled;
  final TerminalColorScheme colorScheme;
  final bool transparentBackground;
  final String fontFamily;
  final bool selectToCopyEnabled;
  final bool shiftInsertPasteEnabled;
  final TerminalShortcutMode shortcutMode;

  /// Reads the current shortcut mode when the adapter is already running.
  ///
  /// A live terminal keeps its adapter across a settings change, so the mode
  /// the adapter was created with is only a fallback: this reader is consulted
  /// for every key event so toggling the setting applies without reconnecting.
  final TerminalShortcutMode Function()? shortcutModeReader;
  final bool keywordHighlightEnabled;

  @override
  TerminalSessionAdapter create() => MaidTermSessionAdapter(
    cursorAnimationEnabled: cursorAnimationEnabled,
    colorScheme: colorScheme,
    transparentBackground: transparentBackground,
    fontFamily: fontFamily,
    selectToCopyEnabled: selectToCopyEnabled,
    shiftInsertPasteEnabled: shiftInsertPasteEnabled,
    shortcutMode: shortcutMode,
    shortcutModeReader: shortcutModeReader,
    keywordHighlightEnabled: keywordHighlightEnabled,
  );
}

class MaidTermSessionAdapter
    implements TerminalSessionAdapter, TerminalDirectoryChanges {
  MaidTermSessionAdapter({
    this.cursorAnimationEnabled = true,
    this.colorScheme = TerminalColorSchemes.defaultScheme,
    this.transparentBackground = false,
    this.fontFamily = MaidKitFonts.mono,
    bool selectToCopyEnabled = false,
    this.shortcutMode = TerminalShortcutMode.plain,
    this.shortcutModeReader,
    this._shiftInsertPasteEnabled = true,
    this._keywordHighlightEnabled = true,
  }) : _selectToCopyEnabled = selectToCopyEnabled,
       _controller = maidterm.TerminalController(
         config: maidterm.TerminalConfig(
           scrollbackLimit: 10 * 1024 * 1024,
           cursorBlink: cursorAnimationEnabled,
         ),
       ) {
    _clipboard = createHostClipboardBridge(sendResponse: sendInput);
    _controller.onOutput = (bytes) {
      if (!_disposed) {
        _activity.sentInput(utf8.decode(bytes, allowMalformed: true));
        _outgoingBytes.add(Uint8List.fromList(bytes));
      }
    };
    _controller.onResize = _onResize;
    _controller.onNotification = _handleNotification;
    _controller.onPwdChanged = _onPwdChanged;
    if (selectToCopyEnabled) {
      _controller.addListener(_onSelectionMaybeChanged);
    }
    if (_platformRendererClaimsPlainChords) {
      HardwareKeyboard.instance.addHandler(_handleReleasedChord);
    }
  }

  final bool cursorAnimationEnabled;
  final TerminalColorScheme colorScheme;
  final bool transparentBackground;
  final String fontFamily;
  final bool _selectToCopyEnabled;
  final TerminalShortcutMode shortcutMode;

  /// Live shortcut mode reader, when one was supplied.
  ///
  /// Adapters outlive a settings change: a terminal keeps the adapter it was
  /// connected with, so the mode has to be read per key event rather than
  /// frozen at construction.
  final TerminalShortcutMode Function()? shortcutModeReader;
  final bool _shiftInsertPasteEnabled;
  final bool _keywordHighlightEnabled;
  final maidterm.TerminalController _controller;
  late final TerminalClipboardBridge _clipboard;
  final _terminalViewKey = GlobalKey<maidterm.TerminalViewState>();

  /// Tracks pointer presses over the terminal so select-to-copy copies once
  /// per completed selection rather than on every drag update.
  Widget _withSelectionPointerGate(Widget child) => Listener(
    behavior: HitTestBehavior.translucent,
    onPointerDown: (event) => _selectionPointers.add(event.pointer),
    onPointerUp: _handleSelectionPointerEnd,
    onPointerCancel: _handleSelectionPointerEnd,
    child: child,
  );

  /// The focus node the renderer's view is attached to.
  ///
  /// The adapter owns it so the toolbar can hand the keyboard back without
  /// reaching into a mounted view state, and so [unfocus] releases real focus
  /// instead of only closing the IME: focus gain is what raises the keyboard
  /// again on the next tap.
  final _focusNode = FocusNode(debugLabel: 'maidterm-terminal');

  final maidterm.TerminalScrollController _scrollController =
      maidterm.TerminalScrollController();
  final _outgoingBytes = StreamController<Uint8List>.broadcast();
  final _screenTitles = TerminalScreenTitleRewriter();
  final _resizeEvents = StreamController<TerminalResize>.broadcast();
  final _directoryChanges = StreamController<String?>.broadcast();
  String? _directory;
  final _matches = <_MaidTermMatch>[];
  final _activity = TerminalActivityTracker();
  StreamSubscription<SudoPromptReason?>? _sudoSub;

  /// Tracks the last text written to the clipboard by select-to-copy so a
  /// settled selection is written only once.
  String? _lastAutoCopiedSelection;

  /// Pointers currently down on the terminal surface. While any is held,
  /// select-to-copy waits for the release instead of streaming every
  /// intermediate drag selection into the clipboard.
  final _selectionPointers = <int>{};

  /// Pending copy scheduled after the last pointer lifts, so a release that
  /// leaves the selection unchanged still reaches the clipboard.
  Timer? _autoCopyFlush;

  var _disposed = false;
  var _lastColumns = 80;
  var _lastRows = 24;

  @override
  Stream<Uint8List> get outgoingBytes => _outgoingBytes.stream;

  @override
  Stream<TerminalResize> get resizeEvents => _resizeEvents.stream;

  @override
  Stream<bool> get taskRunning => _activity.runningChanges;

  @override
  Stream<TerminalTaskActivity> get taskActivity => _activity.changes;

  @override
  bool get isTaskRunning => _activity.isRunning;

  @override
  TerminalTaskActivity get currentTaskActivity => _activity.current;
  @override
  String? get currentDirectory =>
      TerminalWorkingDirectoryTracker.decode(_controller.pwd);

  @override
  Stream<String?> get directoryChanges => _directoryChanges.stream;

  @override
  int get bufferRows => _disposed ? 0 : _controller.totalRows;

  @override
  String? dumpHistory({int maxLines = 4000}) {
    if (_disposed) return null;
    try {
      // The plain formatter covers scrollback plus the visible grid, so a
      // restored session shows its prior output as scrollback history.
      final formatter = _controller.createFormatter(
        format: maidterm.FormatterFormat.plain,
        unwrap: false,
        trim: true,
      );
      final text = formatter.format();
      formatter.dispose();
      if (maxLines <= 0 || text.isEmpty) return text;
      final lines = text.split('\n');
      if (lines.length <= maxLines) return text;
      return lines.sublist(lines.length - maxLines).join('\n');
    } catch (_) {
      // Renderer not available (tests, disposed native handle): no capture.
      return null;
    }
  }

  @override
  void replayHistory(String text) {
    if (_disposed || text.isEmpty) return;
    // Feed the renderer directly, bypassing the activity tracker and
    // clipboard bridge: restored content is not live program output.
    _controller.write(utf8.encode(text));
  }

  /// Latest sudo autofill reason, driven by the session binding when one is
  /// attached (SSH sessions). Local and serial sessions have no secret and
  /// never arm.
  @override
  SudoPromptReason? get sudoAutofillReady => _sudoAutofillReady;

  SudoPromptReason? _sudoAutofillReady;

  /// Attaches the binding's autofill reason stream to this adapter.
  ///
  /// Called by the connection managers when a terminal session is wired, so
  /// the terminal UI can show an autofill hint at the cursor.
  @override
  void bindSudoAutofill(Stream<SudoPromptReason?> reasons) {
    _sudoSub?.cancel();
    _sudoSub = reasons.listen((reason) => _sudoAutofillReady = reason);
  }

  @override
  void write(Uint8List bytes) {
    if (_disposed) return;
    final normalized = _screenTitles.rewrite(bytes);
    if (normalized.isEmpty) return;
    _clipboard.add(normalized);
    _activity.receivedOutput(normalized);
    _controller.write(normalized);
  }

  @override
  void sendInput(String text) {
    if (!_disposed && text.isNotEmpty) {
      _activity.sentInput(text);
      _controller.sendText(text);
    }
  }

  @override
  void showKeyboard() {
    if (_disposed) return;
    // Focus gain is what raises the keyboard. The platform can dismiss the IME
    // while the terminal keeps focus (Android's hide key, the back gesture),
    // leaving MaidTerm's `KeyboardState` stale, so dropping through `hidden`
    // first makes the follow-up `showKeyboard` reopen the text input
    // connection and raise the IME again.
    _focusNode.requestFocus();
    if (_platformDismissesImeSilently &&
        _imeHeight == 0 &&
        _controller.keyboardState == maidterm.KeyboardState.showing) {
      _controller.hideKeyboard();
    }
    _controller.showKeyboard();
  }

  /// Whether the platform can hide the IME out from under a still-focused
  /// view, leaving MaidTerm's `KeyboardState` stale.
  ///
  /// Android — and Android-compatible builds such as HarmonyOS — dismiss the
  /// soft keyboard without changing focus. Every other platform we ship moves
  /// focus instead, which MaidTerm already handles.
  static bool get _platformDismissesImeSilently =>
      !kIsWeb && defaultTargetPlatform == TargetPlatform.android;

  /// Height of the platform IME in logical pixels, or null when no view is
  /// attached to report it.
  ///
  /// Read from the platform rather than [MediaQuery]: the window scaffold
  /// rescales its insets, and this needs the device's own value.
  static double? get _imeHeight => WidgetsBinding
      .instance
      .platformDispatcher
      .implicitView
      ?.viewInsets
      .bottom;

  @override
  void unfocus() {
    if (_disposed) return;
    // Release focus, not only the IME: the renderer raises the keyboard again
    // on focus gain, so a hide that kept focus would leave the terminal unable
    // to bring it back by tapping its content.
    _focusNode.unfocus();
  }

  @override
  Rect? get cursorGlobalRect => _terminalViewKey.currentState?.globalCursorRect;

  /// Exposes MaidTerm's key encoder for the adapter integration tests and for
  /// callers that need to send a non-text terminal key programmatically.
  void sendKey(maidterm.Key key) {
    if (!_disposed) _controller.sendKey(key);
  }

  void _onPwdChanged() {
    if (_disposed) return;
    final directory = TerminalWorkingDirectoryTracker.decode(_controller.pwd);
    if (_directory == directory) return;
    _directory = directory;
    if (!_directoryChanges.isClosed) _directoryChanges.add(directory);
  }

  void _onResize(int columns, int rows, int pixelWidth, int pixelHeight) {
    if (_disposed || (columns == _lastColumns && rows == _lastRows)) return;
    _lastColumns = columns;
    _lastRows = rows;
    _resizeEvents.add(
      TerminalResize(
        columns: columns,
        rows: rows,
        // Physical-pixel viewport size reported by the renderer, matching
        // what a native terminal exposes through TIOCGWINSZ so remote
        // kitty-graphics clients size images correctly.
        pixelWidth: pixelWidth,
        pixelHeight: pixelHeight,
      ),
    );
  }

  /// Surfaces OSC 9 / OSC 777;notify / OSC 99 desktop notification requests
  /// from the remote shell as system notifications, mirroring MaidTerm's own
  /// local-session behavior. Suppressed while the user is attending the app.
  Future<void> _handleNotification(String title, String body) async {
    if (_disposed || await _userAttending()) return;
    try {
      await showSystemNotification(
        // OSC 9 carries no title; fall back to the app name like MaidTerm.
        title: title.trim().isEmpty ? 'MaidKit' : title.trim(),
        body: body,
        channelId: 'maidterm_session',
        channelName: 'Terminal sessions',
        channelDescription: 'Notifications from remote terminal sessions',
      );
    } catch (_) {
      // No notification plugin (tests, web): drop the request quietly.
    }
  }

  /// Whether the user is currently looking at the app: window focus on
  /// desktop, lifecycle state elsewhere. A missing window manager (tests)
  /// counts as attended so notifications are never shown from a surface that
  /// cannot see the terminal.
  Future<bool> _userAttending() async {
    if (!kIsWeb &&
        (defaultTargetPlatform == TargetPlatform.macOS ||
            defaultTargetPlatform == TargetPlatform.windows ||
            defaultTargetPlatform == TargetPlatform.linux)) {
      try {
        return await windowManager.isFocused();
      } catch (_) {
        return true;
      }
    }
    return WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;
  }

  @override
  Widget buildView({
    bool autofocus = false,
    bool readOnly = false,
    bool showCursor = true,
    VoidCallback? onOpenFileManagement,
    bool? transparentBackground,
    TerminalColorScheme? colorScheme,
    FocusOnKeyEventCallback? onKeyEvent,
  }) {
    final palette = colorScheme ?? this.colorScheme;
    if (!showCursor) {
      _controller.modeSet(maidterm.TerminalMode.cursorVisible(), value: false);
    }

    final effectiveKeyEvent = readOnly
        ? onKeyEvent
        : _wrapKeyEventForClipboard(onKeyEvent);

    final theme = maidterm.TerminalTheme(
      palette: maidterm.ColorPalette(
        ansiColors: palette.ansiColors,
        // Keep an opaque palette color for libghostty's color resolution.
        // Transparency belongs to TerminalTheme.backgroundOpacity; passing
        // an alpha-zero palette color is flattened to black by the renderer.
        background: palette.background,
        foreground: palette.foreground,
      ),
      cursor: maidterm.CursorTheme(
        color: maidterm.DynamicColor.fixed(palette.cursor),
      ),
      cursorMotionDuration: cursorAnimationEnabled
          ? const Duration(milliseconds: 90)
          : Duration.zero,
      selection: maidterm.SelectionTheme(
        background: maidterm.DynamicColor.fixed(palette.selection),
      ),
      backgroundOpacity: (transparentBackground ?? this.transparentBackground)
          ? 0
          : 1,
      fontFamily: fontFamily,
      // Underline keyword matches without touching their ANSI colors.
      hyperlink: _keywordHighlightEnabled
          ? _keywordHyperlinkTheme
          : const maidterm.HyperlinkTheme(),
    );

    final links = _keywordHighlightEnabled
        ? _buildKeywordLinkSettings()
        : const maidterm.LinkSettings(detectFilePaths: false);
    Widget terminal = Builder(
      builder: (context) => maidterm.TerminalView(
        key: _terminalViewKey,
        controller: _controller,
        // The adapter owns the node so [unfocus] can release focus from the
        // toolbar, whose button the renderer never sees.
        focusNode: readOnly ? null : _focusNode,
        scrollController: _scrollController,
        autofocus: autofocus && !readOnly,
        showKeyboard: !readOnly,
        onKeyEvent: effectiveKeyEvent,
        // MaidTerm scans visible rows for idle link styles on new output.
        // Re-enable the scan on return with the current buffer and viewport.
        linkSettings: TerminalViewportVisibility.of(context)
            ? links
            : const maidterm.LinkSettings(types: {}),
        theme: theme,
      ),
    );
    // Both live and read-only surfaces get the gate: a read-only log viewer
    // with select-to-copy floods clipboard managers exactly the same way.
    if (_selectToCopyEnabled) {
      terminal = _withSelectionPointerGate(terminal);
    }
    if (readOnly) {
      terminal = _ReadOnlyLogSurface(
        onCopy: _copySelectionToClipboard,
        onSelectAll: _controller.selectAll,
        child: terminal,
      );
    }
    if (readOnly) return terminal;
    return AppContextMenuRegion(
      menuBuilder: () => terminalContextMenu(
        onOpenFileManagement: onOpenFileManagement,
        hasSelection: _controller.hasSelection,
        canPaste: true,
        onCopy: _copySelectionToClipboard,
        onPaste: () => unawaited(_pasteFromClipboard()),
        onSelectAll: _controller.selectAll,
      ),
      // Tapping a terminal whose IME the platform dismissed must bring the
      // keyboard back; nothing else can, since focus never moved.
      child: _platformDismissesImeSilently
          ? _SoftKeyboardTapReveal(onTap: showKeyboard, child: terminal)
          : terminal,
    );
  }

  /// Underline style for built-in links (OSC 8 and detected URLs). Keyword
  /// rules carry their own per-category background styles.
  static const _keywordHyperlinkTheme = maidterm.HyperlinkTheme(
    idle: maidterm.HyperlinkStyle(
      underline: maidterm.UnderlineStyle.single,
      underlineColor: Color(0xFF80D8FF),
    ),
    highlighted: maidterm.HyperlinkStyle(
      underline: maidterm.UnderlineStyle.single,
      underlineColor: Color(0xFF80D8FF),
    ),
  );

  /// Keyword rules ride on top of MaidTerm's built-in recognizers: OSC 8
  /// hyperlinks and text URLs stay enabled (file paths are off — remote
  /// paths are meaningless on this device), with custom rules winning
  /// overlap resolution (priority 0 beats the built-in text detector's -1).
  ///
  /// Each category paints its own semi-transparent background tint; hovering
  /// adds a matching full-opacity underline.
  maidterm.LinkSettings _buildKeywordLinkSettings() => maidterm.LinkSettings(
    types: {
      maidterm.LinkType.osc8,
      maidterm.LinkType.text,
      maidterm.LinkType.custom,
    },
    detectFilePaths: false,
    modifier: maidterm.ActivationModifier.primary,
    onActivate: _activateLink,
    rules: [
      for (final rule in terminalKeywordRules)
        maidterm.LinkRule.regex(
          id: rule.category.name,
          pattern: rule.pattern,
          highlightMode: maidterm.LinkHighlightMode.always,
          idleStyle: maidterm.HyperlinkStyle(backgroundColor: rule.color),
          highlightedStyle: maidterm.HyperlinkStyle(
            backgroundColor: rule.color,
            underline: maidterm.UnderlineStyle.single,
            underlineColor: rule.accentColor,
          ),
        ),
    ],
  );

  /// Opens built-in links (OSC 8 and text-detected URLs/paths) with the
  /// platform handler. Keyword-highlight matches are visual only and never
  /// activate — clicking "error" must not try to launch a URL.
  Future<void> _activateLink(maidterm.ActivatedLink link) async {
    if (_disposed || link.type == maidterm.LinkType.custom) return;
    try {
      final uri = link.uri;
      if (uri != null) {
        await launchUrl(uri, mode: LaunchMode.externalApplication);
        return;
      }
      final file = link.file;
      if (file != null) {
        final path = file.resolvedPath ?? file.path;
        if (path.isNotEmpty) {
          await launchUrl(Uri.file(path), mode: LaunchMode.externalApplication);
        }
      }
    } catch (_) {
      // No handler for this scheme or path on the host platform.
    }
  }

  /// The shortcut mode in force right now.
  ///
  /// Falls back to the construction-time [shortcutMode] when no live reader
  /// was supplied (tests, embedders outside the settings provider).
  TerminalShortcutMode get _effectiveShortcutMode =>
      shortcutModeReader?.call() ?? shortcutMode;

  /// Platforms whose renderer binds the plain Ctrl+C/V/A chords to clipboard
  /// actions, and therefore needs them answered ahead of focus in shifted
  /// mode.
  ///
  /// Registration follows the platform only, not the mode: the handler reads
  /// the live mode per event so switching either way takes effect on a
  /// terminal that is already open.
  static bool get _platformRendererClaimsPlainChords =>
      defaultTargetPlatform == TargetPlatform.windows ||
      defaultTargetPlatform == TargetPlatform.android;

  static final Map<LogicalKeyboardKey, maidterm.Key> _plainChordKeys = {
    LogicalKeyboardKey.keyC: maidterm.Key.c,
    LogicalKeyboardKey.keyV: maidterm.Key.v,
    LogicalKeyboardKey.keyA: maidterm.Key.a,
  };

  /// Encodes shifted mode's plain Ctrl+C/V/A chords for the remote shell.
  ///
  /// The renderer's shortcut scope runs ahead of its encoder and would claim
  /// these chords for clipboard actions, so they are answered from the global
  /// handler instead: [HardwareKeyboard] dispatches to registered handlers
  /// before focus, which is the only point ahead of that scope.
  bool _handleReleasedChord(KeyEvent event) {
    if (_disposed || !_focusNode.hasFocus) return false;
    if (_effectiveShortcutMode != TerminalShortcutMode.shifted) return false;
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) return false;
    final keyboard = HardwareKeyboard.instance;
    if (!keyboard.isControlPressed ||
        keyboard.isShiftPressed ||
        keyboard.isAltPressed ||
        keyboard.isMetaPressed) {
      return false;
    }
    final key = _plainChordKeys[event.logicalKey];
    if (key == null) return false;
    _controller.sendKey(key, mods: const maidterm.Mods.ctrl());
    return true;
  }

  /// Answers the clipboard chords before the renderer's own shortcut scope
  /// sees them: Ctrl+Shift+C/V/A copy, paste and select all in shifted mode,
  /// and Shift+Insert pastes when enabled.
  FocusOnKeyEventCallback _wrapKeyEventForClipboard(
    FocusOnKeyEventCallback? delegate,
  ) => (node, event) {
    if (_shiftInsertPasteEnabled &&
        event is KeyDownEvent &&
        event.logicalKey == LogicalKeyboardKey.insert &&
        HardwareKeyboard.instance.isShiftPressed) {
      unawaited(_pasteForShiftInsert());
      return KeyEventResult.handled;
    }
    if (_effectiveShortcutMode == TerminalShortcutMode.shifted) {
      final chord = shiftedClipboardChord(event);
      if (chord != null) {
        switch (chord) {
          case TerminalClipboardChord.copy:
            _copySelectionToClipboard();
          case TerminalClipboardChord.paste:
            unawaited(_pasteFromClipboard());
          case TerminalClipboardChord.selectAll:
            _controller.selectAll();
        }
        return KeyEventResult.handled;
      }
    }
    return delegate?.call(node, event) ?? KeyEventResult.ignored;
  };

  /// Pastes the current selection when select-to-copy is enabled, otherwise
  /// the system clipboard. Triggered by Shift+Insert.
  Future<void> _pasteForShiftInsert() async {
    if (_disposed) return;
    String? text;
    if (_selectToCopyEnabled && _controller.hasSelection) {
      final selected = _controller.selectedText();
      if (selected.isNotEmpty) text = selected;
    }
    if (text == null) {
      final data = await Clipboard.getData(Clipboard.kTextPlain);
      text = data?.text;
    }
    if (text != null && text.isNotEmpty && !_disposed) {
      _controller.paste(text);
    }
  }

  /// Auto-copies the active selection to the clipboard (select-to-copy).
  ///
  /// The controller fires this on every state change, including every cell
  /// a drag passes over, so writing eagerly floods clipboard managers with
  /// intermediate selections. A held pointer defers the copy to its release;
  /// the settled selection is then written once, and unchanged text is never
  /// rewritten.
  void _onSelectionMaybeChanged() {
    if (_disposed || !_selectToCopyEnabled) return;
    if (!_controller.hasSelection) {
      _lastAutoCopiedSelection = null;
      _autoCopyFlush?.cancel();
      return;
    }
    final text = _controller.selectedText();
    if (text.isEmpty) {
      _lastAutoCopiedSelection = null;
      _autoCopyFlush?.cancel();
      return;
    }
    if (text == _lastAutoCopiedSelection) return;
    // The pointer release settles the selection and flushes it; copying mid-
    // drag would push a partial selection the user never finished making.
    if (_selectionPointers.isNotEmpty) return;
    _commitAutoCopy(text);
  }

  void _handleSelectionPointerEnd(PointerEvent event) {
    if (!_selectionPointers.remove(event.pointer)) return;
    if (_selectionPointers.isNotEmpty) return;
    // Deferred to the next turn: the controller reports the final selection
    // after the gesture arena resolves the release, later in this dispatch.
    _autoCopyFlush?.cancel();
    _autoCopyFlush = Timer(Duration.zero, _flushAutoCopy);
  }

  /// Copies the released selection, or drops the schedule when the release
  /// already cleared or rewrote it.
  void _flushAutoCopy() {
    _autoCopyFlush = null;
    if (_disposed || !_selectToCopyEnabled || !_controller.hasSelection) return;
    final text = _controller.selectedText();
    if (text.isEmpty || text == _lastAutoCopiedSelection) return;
    _commitAutoCopy(text);
  }

  void _commitAutoCopy(String text) {
    _lastAutoCopiedSelection = text;
    unawaited(Clipboard.setData(ClipboardData(text: text)));
  }

  void _copySelectionToClipboard() {
    if (_disposed) return;
    final text = _controller.selectedText();
    if (text.isNotEmpty) {
      unawaited(Clipboard.setData(ClipboardData(text: text)));
    }
  }

  Future<void> _pasteFromClipboard() async {
    if (_disposed) return;
    final data = await Clipboard.getData(Clipboard.kTextPlain);
    final text = data?.text;
    if (text != null && text.isNotEmpty && !_disposed) {
      _controller.paste(text);
    }
  }

  @override
  int find(String query, {bool caseSensitive = false}) {
    findClear();
    if (_disposed || query.isEmpty) return 0;

    final formatter = _controller.createFormatter(
      format: maidterm.FormatterFormat.plain,
      unwrap: false,
      trim: false,
    );
    try {
      final needle = caseSensitive ? query : query.toLowerCase();
      final lines = formatter.format().split('\n');
      for (var row = 0; row < lines.length; row++) {
        final line = lines[row];
        final haystack = caseSensitive ? line : line.toLowerCase();
        var from = 0;
        while (true) {
          final start = haystack.indexOf(needle, from);
          if (start < 0) break;
          _matches.add(_MaidTermMatch(row, start, start + needle.length));
          from = start + 1;
        }
      }
    } finally {
      formatter.dispose();
    }
    if (_matches.isNotEmpty) findJump(0);
    return _matches.length;
  }

  @override
  void findJump(int index) {
    if (_disposed || _matches.isEmpty) return;
    final match = _matches[index.clamp(0, _matches.length - 1)];
    _controller.selectRange(
      start: maidterm.Position(row: match.row, col: match.start),
      end: maidterm.Position(row: match.row, col: match.end - 1),
    );
    if (_scrollController.hasClients) {
      _scrollController.jumpTo(
        (match.row * 18.0).clamp(
          0.0,
          _scrollController.position.maxScrollExtent,
        ),
      );
    }
  }

  @override
  void findClear() {
    _matches.clear();
    if (!_disposed) _controller.clearSelection();
  }

  @override
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    if (_selectToCopyEnabled) {
      _controller.removeListener(_onSelectionMaybeChanged);
    }
    if (_platformRendererClaimsPlainChords) {
      HardwareKeyboard.instance.removeHandler(_handleReleasedChord);
    }
    _autoCopyFlush?.cancel();
    await _sudoSub?.cancel();
    _clipboard.dispose();
    _matches.clear();
    _controller.dispose();
    _focusNode.dispose();
    _scrollController.dispose();
    await _outgoingBytes.close();
    await _resizeEvents.close();
    await _directoryChanges.close();
    await _activity.dispose();
  }
}

class _MaidTermMatch {
  const _MaidTermMatch(this.row, this.start, this.end);

  final int row;
  final int start;
  final int end;
}

/// Raw pointer observer that re-raises the soft keyboard on a tap.
///
/// Android dismisses the IME — through its hide key or the back gesture —
/// without moving focus, so [maidterm.TerminalView]'s focus-only tap handler
/// has nothing left to re-trigger. Raw pointer events are the one hook that
/// stays out of the gesture arena [maidterm.TerminalView]'s own tap
/// recognizer has to win, so this never competes with selection, links, or
/// the scrollable above.
///
/// Only a single pointer that travels less than [kTouchSlop] counts, so
/// scrolling the scrollback never summons the keyboard mid-swipe.
class _SoftKeyboardTapReveal extends StatefulWidget {
  const _SoftKeyboardTapReveal({required this.onTap, required this.child});

  final VoidCallback onTap;
  final Widget child;

  @override
  State<_SoftKeyboardTapReveal> createState() => _SoftKeyboardTapRevealState();
}

class _SoftKeyboardTapRevealState extends State<_SoftKeyboardTapReveal> {
  int? _pointer;
  Offset _origin = Offset.zero;
  bool _travelled = false;

  void _handlePointerDown(PointerDownEvent event) {
    if (_pointer != null) {
      // A second finger is a pinch or two-finger scroll, never a tap.
      _travelled = true;
      return;
    }
    _pointer = event.pointer;
    _origin = event.position;
    _travelled = false;
  }

  void _handlePointerMove(PointerMoveEvent event) {
    if (event.pointer != _pointer) return;
    if ((event.position - _origin).distance > kTouchSlop) _travelled = true;
  }

  void _handlePointerUp(PointerUpEvent event) {
    if (event.pointer != _pointer) return;
    final tapped = !_travelled;
    _pointer = null;
    if (tapped) widget.onTap();
  }

  void _handlePointerCancel(PointerCancelEvent event) {
    if (event.pointer == _pointer) _pointer = null;
  }

  @override
  Widget build(BuildContext context) => Listener(
    behavior: HitTestBehavior.translucent,
    onPointerDown: _handlePointerDown,
    onPointerMove: _handlePointerMove,
    onPointerUp: _handlePointerUp,
    onPointerCancel: _handlePointerCancel,
    child: widget.child,
  );
}

/// Focus host for read-only log surfaces on the ghostty renderer.
///
/// MaidTerm's [maidterm.TerminalView] has no read-only keyboard mode: any focused
/// view encodes keystrokes into the terminal buffer. Like the xterm adapter's
/// read-only path, the view stays excluded from focus so typing never mutates
/// the log, while this host owns the focus and routes copy/select-all.
///
/// Other keys are intentionally left to bubble: the excluded view can never
/// receive them, and ancestors (find shortcuts, app shortcuts) still work.
class _ReadOnlyLogSurface extends StatefulWidget {
  const _ReadOnlyLogSurface({
    required this.onCopy,
    required this.onSelectAll,
    required this.child,
  });

  final VoidCallback onCopy;
  final VoidCallback onSelectAll;
  final Widget child;

  @override
  State<_ReadOnlyLogSurface> createState() => _ReadOnlyLogSurfaceState();
}

class _ReadOnlyLogSurfaceState extends State<_ReadOnlyLogSurface> {
  final _focusNode = FocusNode();

  @override
  void dispose() {
    _focusNode.dispose();
    super.dispose();
  }

  KeyEventResult _handleKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }

    final apple =
        defaultTargetPlatform == TargetPlatform.macOS ||
        defaultTargetPlatform == TargetPlatform.iOS;
    final command = apple
        ? HardwareKeyboard.instance.isMetaPressed
        : HardwareKeyboard.instance.isControlPressed;

    if (command && event.logicalKey == LogicalKeyboardKey.keyC) {
      widget.onCopy();
      return KeyEventResult.handled;
    }
    if (command && event.logicalKey == LogicalKeyboardKey.keyA) {
      widget.onSelectAll();
      return KeyEventResult.handled;
    }

    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    return Focus(
      focusNode: _focusNode,
      onKeyEvent: _handleKeyEvent,
      child: Listener(
        behavior: HitTestBehavior.translucent,
        // MaidTerm's own tap handler cannot focus an ExcludeFocus'd subtree, so
        // focus this host on any pointer press inside the log surface.
        onPointerDown: (_) => _focusNode.requestFocus(),
        child: ExcludeFocus(child: widget.child),
      ),
    );
  }
}
