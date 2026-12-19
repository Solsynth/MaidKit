import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';

import 'package:dartssh2/dartssh2.dart';
import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/services.dart';
import 'package:flutter_code_editor/flutter_code_editor.dart';
import 'package:highlight/highlight_core.dart' show Mode;
import 'package:highlight/languages/apache.dart' as apache_lang;
import 'package:highlight/languages/bash.dart' as bash;
import 'package:highlight/languages/cmake.dart' as cmake_lang;
import 'package:highlight/languages/cpp.dart' as cpp_lang;
import 'package:highlight/languages/cs.dart' as cs_lang;
import 'package:highlight/languages/css.dart' as css;
import 'package:highlight/languages/dart.dart' as dart;
import 'package:highlight/languages/diff.dart' as diff_lang;
import 'package:highlight/languages/dns.dart' as dns_lang;
import 'package:highlight/languages/dockerfile.dart' as dockerfile_lang;
import 'package:highlight/languages/dos.dart' as dos_lang;
import 'package:highlight/languages/go.dart' as go_lang;
import 'package:highlight/languages/graphql.dart' as graphql_lang;
import 'package:highlight/languages/groovy.dart' as groovy_lang;
import 'package:highlight/languages/ini.dart' as ini;
import 'package:highlight/languages/java.dart' as java_lang;
import 'package:highlight/languages/javascript.dart' as javascript;
import 'package:highlight/languages/json.dart' as json_lang;
import 'package:highlight/languages/kotlin.dart' as kotlin_lang;
import 'package:highlight/languages/lua.dart' as lua_lang;
import 'package:highlight/languages/makefile.dart' as makefile_lang;
import 'package:highlight/languages/markdown.dart' as markdown_lang;
import 'package:highlight/languages/nginx.dart' as nginx_lang;
import 'package:highlight/languages/nix.dart' as nix_lang;
import 'package:highlight/languages/perl.dart' as perl_lang;
import 'package:highlight/languages/php.dart' as php_lang;
import 'package:highlight/languages/plaintext.dart' as plaintext_lang;
import 'package:highlight/languages/powershell.dart' as powershell_lang;
import 'package:highlight/languages/properties.dart' as properties_lang;
import 'package:highlight/languages/protobuf.dart' as protobuf_lang;
import 'package:highlight/languages/python.dart' as python;
import 'package:highlight/languages/ruby.dart' as ruby_lang;
import 'package:highlight/languages/rust.dart' as rust_lang;
import 'package:highlight/languages/scss.dart' as scss_lang;
import 'package:highlight/languages/sql.dart' as sql_lang;
import 'package:highlight/languages/swift.dart' as swift_lang;
import 'package:highlight/languages/typescript.dart' as typescript;
import 'package:highlight/languages/vim.dart' as vim_lang;
import 'package:highlight/languages/xml.dart' as xml;
import 'package:highlight/languages/yaml.dart' as yaml_lang;
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/platform/platform_support.dart';
import 'package:maid_kit/shared/presentation/maidkit_alert.dart';
import 'package:maid_kit/theme.dart';

import 'external_file_sync_service.dart';
import 'file_preview_kind.dart';
import 'file_preview_views.dart';
import 'remote_file_client_resolver.dart';
import 'remote_file_system.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'structured_document.dart';
import 'terminal_tabs_provider.dart';

export 'file_preview_kind.dart'
    show
        FileViewKind,
        classifyFileViewKind,
        maximumEditableBytes,
        maximumPreviewBinaryBytes,
        validateEditableText,
        validateOpenableFileSize;

/// A stalled filesystem or SFTP write must not leave an editor tab locked.
const fileSaveTimeout = Duration(seconds: 30);

/// Offload parse/lint to a worker isolate above this size.
const _lintIsolateThresholdBytes = 12 * 1024;

/// View layout mode for dual-mode text files (Markdown, SVG, CSV/TSV).
enum _EditorDisplayMode { code, split, preview }

class FileEditorTabView extends ConsumerStatefulWidget {
  const FileEditorTabView({required this.tab, super.key});

  final FileEditorTab tab;

  @override
  ConsumerState<FileEditorTabView> createState() => _FileEditorTabViewState();
}

class _FileEditorTabViewState extends ConsumerState<FileEditorTabView> {
  late final CodeController _controller;
  late final UndoHistoryController _undoController;
  late final FocusNode _editorFocusNode;
  late final ValueNotifier<bool> _dirty;
  late final ValueNotifier<bool> _saving;
  late final ValueNotifier<String?> _status;
  late final ValueNotifier<List<StructuredDocumentIssue>> _issues;
  late final ValueNotifier<TextPositionInfo> _cursorPos;
  late final ValueNotifier<String> _previewText;
  late final Listenable _chromeListenable;

  // Find & Replace state.
  final TextEditingController _findController = TextEditingController();
  final TextEditingController _replaceController = TextEditingController();
  final FocusNode _findFocusNode = FocusNode(debugLabel: 'file-editor-find');
  final TextEditingController _gotoLineController = TextEditingController();
  final FocusNode _gotoLineFocusNode = FocusNode(
    debugLabel: 'file-editor-goto',
  );

  var _loading = true;
  var _reloading = false;
  var _wordWrap = false;
  var _fontSize = 13.0;
  var _showOutline = false;
  var _issuesExpanded = false;
  var _showFindBar = false;
  var _showReplaceRow = false;
  var _showGotoLineBar = false;
  var _findCaseSensitive = false;
  var _findUseRegex = false;
  String? _findRegexError;
  List<EditorMatchRange> _findMatches = const [];
  var _activeMatchIndex = -1;

  late FileViewKind _viewKind;
  _EditorDisplayMode _displayMode = _EditorDisplayMode.code;
  Uint8List? _rawBytes;
  String _savedText = '';
  int _fileByteLength = 0;
  List<DocumentOutlineItem> _outline = const [];
  Timer? _outlineDebounce;
  Timer? _previewDebounce;
  StreamSubscription<ExternalFileSyncedEvent>? _externalSyncSub;

  Future<RemoteFileClient>? _fileClient;
  AnalysisResult? _lastSyncedAnalysis;
  var _listening = false;

  StructuredDocumentKind? get _kind =>
      structuredKindForFileName(widget.tab.fileName);

  bool get _isBinaryOrImage =>
      _viewKind == FileViewKind.image || _viewKind == FileViewKind.binary;

  bool get _supportsDualMode =>
      _viewKind == FileViewKind.markdown ||
      _viewKind == FileViewKind.svg ||
      _viewKind == FileViewKind.csv;

  bool get _canFormat =>
      !_isBinaryOrImage && _kind != null && !_loading && !_saving.value;

  String get _sessionKey =>
      externalEditSessionKey(widget.tab.serverId, widget.tab.path);

  @override
  void initState() {
    super.initState();
    _viewKind = classifyFileViewKind(widget.tab.fileName);
    _displayMode = switch (_viewKind) {
      FileViewKind.svg => _EditorDisplayMode.split,
      FileViewKind.csv => _EditorDisplayMode.preview,
      _ => _EditorDisplayMode.code,
    };

    _dirty = ValueNotifier(false);
    _saving = ValueNotifier(false);
    _status = ValueNotifier<String?>(null);
    _issues = ValueNotifier<List<StructuredDocumentIssue>>(const []);
    _cursorPos = ValueNotifier<TextPositionInfo>(
      const TextPositionInfo(line: 1, column: 1),
    );
    _previewText = ValueNotifier<String>('');
    _chromeListenable = Listenable.merge([
      _dirty,
      _saving,
      _status,
      _issues,
      _cursorPos,
    ]);

    _undoController = UndoHistoryController();
    _editorFocusNode = FocusNode(
      debugLabel: 'file-editor-${widget.tab.id}',
      onKeyEvent: _handleEditorKeyEvent,
    );

    final language = languageForFileName(widget.tab.fileName);
    _controller = CodeController(
      language: language,
      analyzer: StructuredDocumentAnalyzer(kind: _kind),
    );

    _findController.addListener(_recomputeMatches);
    fileEditorCloseGuards[widget.tab.id] = _requestClose;

    _externalSyncSub = ref
        .read(externalFileSyncProvider.notifier)
        .syncedEvents
        .listen(_onExternalFileSynced);

    if (!kIsWeb || widget.tab.isRemote) unawaited(_load());
  }

  @override
  void dispose() {
    fileEditorCloseGuards.remove(widget.tab.id);
    _externalSyncSub?.cancel();
    _outlineDebounce?.cancel();
    _previewDebounce?.cancel();
    if (_listening) {
      _controller.removeListener(_onControllerChanged);
    }
    _findController
      ..removeListener(_recomputeMatches)
      ..dispose();
    _replaceController.dispose();
    _findFocusNode.dispose();
    _gotoLineController.dispose();
    _gotoLineFocusNode.dispose();
    _controller.dispose();
    _undoController.dispose();
    _editorFocusNode.dispose();
    _dirty.dispose();
    _saving.dispose();
    _status.dispose();
    _issues.dispose();
    _cursorPos.dispose();
    _previewText.dispose();
    super.dispose();
  }

  KeyEventResult _handleEditorKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    final primary = isApplePlatform
        ? HardwareKeyboard.instance.isMetaPressed
        : HardwareKeyboard.instance.isControlPressed;
    final shift = HardwareKeyboard.instance.isShiftPressed;
    final key = event.logicalKey;

    if (primary && key == LogicalKeyboardKey.keyF && !shift) {
      _openFindBar(withReplace: false);
      return KeyEventResult.handled;
    }
    if (primary && key == LogicalKeyboardKey.keyH) {
      _openFindBar(withReplace: true);
      return KeyEventResult.handled;
    }
    if (primary && key == LogicalKeyboardKey.keyG) {
      _openGotoLineBar();
      return KeyEventResult.handled;
    }
    if (primary && key == LogicalKeyboardKey.keyS && !shift) {
      unawaited(_save());
      return KeyEventResult.handled;
    }
    if (primary &&
        shift &&
        (key == LogicalKeyboardKey.keyS || key == LogicalKeyboardKey.keyF)) {
      _format();
      return KeyEventResult.handled;
    }
    if (key == LogicalKeyboardKey.escape &&
        (_showFindBar || _showGotoLineBar)) {
      _closeOverlayBars();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  Future<bool> _requestClose() async {
    if (_saving.value) return false;
    if (_dirty.value) {
      final discard = await showMaidKitConfirmAlert(
        'fileManagerDiscardChangesMessage'.tr(args: [widget.tab.fileName]),
        'fileManagerDiscardChangesTitle'.tr(),
        isDanger: true,
      );
      if (!discard) return false;
    }
    if (widget.tab.isRemote) {
      final session = ref.read(externalFileSyncProvider)[_sessionKey];
      if (session != null && session.isActive) {
        await ref
            .read(externalFileSyncProvider.notifier)
            .stopSession(_sessionKey);
      }
    }
    return true;
  }

  Future<void> _load({bool isReload = false}) async {
    if (isReload) {
      setState(() => _reloading = true);
    }
    try {
      final bytes = await _readBytes();
      if (!mounted) return;
      _applyLoadedBytes(bytes);
      setState(() {
        _loading = false;
        _reloading = false;
      });
      if (!_isBinaryOrImage) {
        unawaited(_controller.analyzeCode());
      }
    } catch (error) {
      if (!mounted) return;
      if (isReload) {
        setState(() => _reloading = false);
        showMaidKitErrorAlert(
          error,
          title: 'fileManagerCouldNotOpen'.tr(args: [widget.tab.fileName]),
        );
      } else {
        showMaidKitErrorAlert(
          error,
          title: 'fileManagerCouldNotOpen'.tr(args: [widget.tab.fileName]),
        );
        await ref.read(terminalTabsProvider.notifier).close(widget.tab.id);
      }
    }
  }

  void _applyLoadedBytes(Uint8List bytes) {
    _fileByteLength = bytes.length;
    var kind = classifyFileViewKind(widget.tab.fileName);

    if (kind == FileViewKind.image || kind == FileViewKind.binary) {
      _viewKind = kind;
      _rawBytes = bytes;
      _dirty.value = false;
      _status.value = null;
      return;
    }

    // Attempt UTF-8 decode; fall back to read-only binary hex preview instead
    // of failing with a FormatException.
    String? decoded;
    if (!looksLikeBinaryBytes(bytes)) {
      try {
        decoded = utf8.decode(bytes);
      } on FormatException {
        decoded = null;
      }
    }

    if (decoded == null) {
      _viewKind = FileViewKind.binary;
      _rawBytes = bytes;
      _dirty.value = false;
      _status.value = null;
      return;
    }

    _viewKind = kind;
    _rawBytes = null;
    _controller.text = decoded;
    _savedText = decoded;
    _previewText.value = decoded;
    _dirty.value = false;
    _status.value = null;
    _issues.value = const [];
    _lastSyncedAnalysis = null;
    _outline = extractDocumentOutline(decoded, widget.tab.fileName);
    _cursorPos.value = const TextPositionInfo(line: 1, column: 1);

    if (!_listening) {
      _controller.addListener(_onControllerChanged);
      _listening = true;
    }
    if (_showFindBar) {
      _recomputeMatches();
    }
  }

  Future<Uint8List> _readBytes() async {
    if (widget.tab.isRemote) {
      final files = await _files();
      final file = await files.open(
        widget.tab.path,
        mode: SftpFileOpenMode.read,
      );
      try {
        final raw = await file.readBytes();
        validateOpenableFileSize(
          raw.length,
          widget.tab.path,
          fileName: widget.tab.fileName,
        );
        return raw is Uint8List ? raw : Uint8List.fromList(raw);
      } finally {
        await file.close();
      }
    }

    final file = File(widget.tab.path);
    final raw = await file.readAsBytes();
    validateOpenableFileSize(
      raw.length,
      widget.tab.path,
      fileName: widget.tab.fileName,
    );
    return raw;
  }

  Future<void> _writeFile(String text) async {
    final encoded = utf8.encode(text);
    if (widget.tab.isRemote) {
      final files = await _files();
      final file = await files.open(
        widget.tab.path,
        mode:
            SftpFileOpenMode.write |
            SftpFileOpenMode.create |
            SftpFileOpenMode.truncate,
      );
      try {
        await file.writeBytes(Uint8List.fromList(encoded));
      } finally {
        await file.close();
      }
      await ref
          .read(externalFileSyncProvider.notifier)
          .syncFromInAppSave(
            serverId: widget.tab.serverId,
            remotePath: widget.tab.path,
            bytes: encoded,
          );
      return;
    }
    await File(widget.tab.path).writeAsBytes(encoded, flush: true);
  }

  Future<RemoteFileClient> _files() => _fileClient ??= _openClient();

  Future<Server?> _resolveServer() async {
    final servers = await ref.read(serverRepositoryProvider).all();
    return servers.where((s) => s.id == widget.tab.serverId).firstOrNull;
  }

  Future<RemoteFileClient> _openClient() async {
    final server = await _resolveServer();
    if (server == null) throw const ServerConnectionRequiredException();
    return resolveRemoteFileClient(
      manager: ref.read(connectionManagerProvider),
      registry: ref.read(maidCafeSessionRegistryProvider),
      server: server,
      daemonAllowed: kIsWeb,
    );
  }

  void _onExternalFileSynced(ExternalFileSyncedEvent event) {
    if (!mounted) return;
    if (!widget.tab.isRemote || event.key != _sessionKey) return;

    final bytes = event.bytes is Uint8List
        ? event.bytes as Uint8List
        : Uint8List.fromList(event.bytes);

    if (_isBinaryOrImage) {
      setState(() {
        _rawBytes = bytes;
        _fileByteLength = bytes.length;
      });
      return;
    }

    if (_dirty.value) {
      _status.value = 'fileEditorExternalUpdated'.tr();
      return;
    }

    try {
      final decoded = utf8.decode(bytes);
      final prevOffset = _controller.selection.baseOffset;
      _savedText = decoded;
      _fileByteLength = bytes.length;
      _controller.value = TextEditingValue(
        text: decoded,
        selection: TextSelection.collapsed(
          offset: prevOffset.clamp(0, decoded.length),
        ),
      );
      _previewText.value = decoded;
      _dirty.value = false;
      _status.value = 'fileEditorExternalSynced'.tr();
      _refreshOutline();
      unawaited(_controller.analyzeCode());
    } on FormatException {
      // File changed to binary externally.
      setState(() {
        _viewKind = FileViewKind.binary;
        _rawBytes = bytes;
        _fileByteLength = bytes.length;
      });
    }
  }

  void _onControllerChanged() {
    if (_loading || _isBinaryOrImage) return;

    final text = _controller.text;
    final dirty = _computeDirty();
    if (_dirty.value != dirty) {
      _dirty.value = dirty;
    }

    final status = _status.value;
    if (status != null && _isTransientStatus(status)) {
      _status.value = null;
    }

    final offset = _controller.selection.baseOffset;
    if (offset >= 0) {
      final pos = lineColForOffset(text, offset);
      final cur = _cursorPos.value;
      if (pos.line != cur.line || pos.column != cur.column) {
        _cursorPos.value = pos;
      }
    }

    if (_supportsDualMode && _displayMode != _EditorDisplayMode.code) {
      _previewDebounce?.cancel();
      _previewDebounce = Timer(const Duration(milliseconds: 180), () {
        if (mounted) _previewText.value = _controller.text;
      });
    }

    if (_showOutline) {
      _outlineDebounce?.cancel();
      _outlineDebounce = Timer(const Duration(milliseconds: 350), () {
        if (mounted) _refreshOutline();
      });
    }

    if (_showFindBar && _findController.text.isNotEmpty) {
      _recomputeMatches(keepIndex: true);
    }

    final analysis = _controller.analysisResult;
    if (!identical(analysis, _lastSyncedAnalysis)) {
      _lastSyncedAnalysis = analysis;
      _issues.value = [
        for (final issue in analysis.issues)
          if (issue.type == IssueType.error)
            StructuredDocumentIssue(line: issue.line, message: issue.message),
      ];
    }
  }

  void _refreshOutline() {
    final next = extractDocumentOutline(_controller.text, widget.tab.fileName);
    if (mounted) {
      setState(() => _outline = next);
    }
  }

  bool _computeDirty() {
    final text = _controller.text;
    if (identical(text, _savedText)) return false;
    if (text.length != _savedText.length) return true;
    return text != _savedText;
  }

  bool _isTransientStatus(String status) =>
      status == 'fileManagerSaved'.tr() ||
      status == 'fileEditorFormatted'.tr() ||
      status == 'fileEditorAlreadyFormatted'.tr() ||
      status == 'fileEditorLintClean'.tr() ||
      status == 'fileEditorExternalSynced'.tr() ||
      status == 'fileEditorReloaded'.tr();

  Future<void> _save() async {
    if (_loading || _saving.value || !_dirty.value || _isBinaryOrImage) return;
    _saving.value = true;
    try {
      final text = _controller.text;
      await _writeFile(text).timeout(fileSaveTimeout);
      if (!mounted) return;
      _savedText = text;
      _fileByteLength = utf8.encode(text).length;
      _dirty.value = false;
      _status.value = 'fileManagerSaved'.tr();
      showStyledSnackBar(
        message: widget.tab.fileName,
        title: 'fileManagerSaved'.tr(),
        icon: Symbols.check_circle,
        accentColor: Theme.of(context).colorScheme.primary,
      );
    } catch (error) {
      if (!mounted) return;
      _saving.value = false;
      showMaidKitErrorAlert(
        error,
        title: 'fileManagerCouldNotSave'.tr(args: [widget.tab.fileName]),
      );
    } finally {
      if (mounted) _saving.value = false;
    }
  }

  Future<void> _reload() async {
    if (_loading || _reloading || _saving.value) return;
    if (_dirty.value) {
      final confirmed = await showMaidKitConfirmAlert(
        'fileEditorReloadDiscardMessage'.tr(args: [widget.tab.fileName]),
        'fileEditorReload'.tr(),
        isDanger: true,
      );
      if (!confirmed) return;
    }
    await _load(isReload: true);
    if (mounted) {
      _status.value = 'fileEditorReloaded'.tr();
    }
  }

  void _format() {
    final kind = _kind;
    if (kind == null || _loading || _saving.value || _isBinaryOrImage) return;
    try {
      final formatted = formatStructuredDocument(_controller.text, kind);
      if (formatted == _controller.text) {
        _issues.value = const [];
        _status.value = 'fileEditorAlreadyFormatted'.tr();
        return;
      }
      final selection = _controller.selection;
      _controller.value = TextEditingValue(
        text: formatted,
        selection: TextSelection.collapsed(
          offset: selection.baseOffset.clamp(0, formatted.length),
        ),
      );
      _dirty.value = _computeDirty();
      _issues.value = const [];
      _status.value = 'fileEditorFormatted'.tr();
      _refreshOutline();
    } catch (error) {
      _status.value = 'fileEditorFormatFailed'.tr();
      unawaited(_controller.analyzeCode());
      showMaidKitErrorAlert(error, title: 'fileEditorFormatFailed'.tr());
    }
  }

  Future<void> _lint() async {
    if (_loading || _isBinaryOrImage) return;
    final kind = _kind;
    if (kind == null) {
      _issues.value = const [];
      _status.value = 'fileEditorLintUnsupported'.tr();
      return;
    }
    final issues = lintStructuredDocument(_controller.text, kind);
    await _controller.analyzeCode();
    if (!mounted) return;
    _issues.value = issues;
    _status.value = issues.isEmpty
        ? 'fileEditorLintClean'.tr()
        : 'fileEditorLintIssues'.tr(args: ['${issues.length}']);
  }

  void _jumpToLine(int zeroBasedLine) {
    if (_isBinaryOrImage) return;
    final text = _controller.text;
    final offset = offsetForLine(text, zeroBasedLine);
    if (_displayMode == _EditorDisplayMode.preview && _supportsDualMode) {
      setState(() => _displayMode = _EditorDisplayMode.split);
    }
    _controller.selection = TextSelection.collapsed(offset: offset);
    _editorFocusNode.requestFocus();
  }

  void _openFindBar({required bool withReplace}) {
    if (_isBinaryOrImage) return;
    // Seed query from current single-line selection if non-empty.
    final sel = _controller.selection;
    if (sel.isValid && !sel.isCollapsed) {
      final selected = sel.textInside(_controller.text);
      if (selected.isNotEmpty && !selected.contains('\n')) {
        _findController.text = selected;
      }
    }
    setState(() {
      _showGotoLineBar = false;
      _showFindBar = true;
      _showReplaceRow = withReplace;
      if (_displayMode == _EditorDisplayMode.preview && _supportsDualMode) {
        _displayMode = _EditorDisplayMode.split;
      }
    });
    _recomputeMatches();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _findFocusNode.requestFocus();
    });
  }

  void _openGotoLineBar() {
    if (_isBinaryOrImage) return;
    _gotoLineController.text = '${_cursorPos.value.line}';
    _gotoLineController.selection = TextSelection(
      baseOffset: 0,
      extentOffset: _gotoLineController.text.length,
    );
    setState(() {
      _showFindBar = false;
      _showGotoLineBar = true;
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _gotoLineFocusNode.requestFocus();
    });
  }

  void _closeOverlayBars() {
    setState(() {
      _showFindBar = false;
      _showGotoLineBar = false;
    });
    _editorFocusNode.requestFocus();
  }

  void _recomputeMatches({bool keepIndex = false}) {
    final query = _findController.text;
    if (query.isEmpty) {
      if (mounted) {
        setState(() {
          _findMatches = const [];
          _activeMatchIndex = -1;
          _findRegexError = null;
        });
      }
      return;
    }
    try {
      final matches = findEditorMatches(
        _controller.text,
        query,
        caseSensitive: _findCaseSensitive,
        useRegex: _findUseRegex,
      );
      var nextIndex = -1;
      if (matches.isNotEmpty) {
        if (keepIndex && _activeMatchIndex >= 0) {
          nextIndex = _activeMatchIndex.clamp(0, matches.length - 1);
        } else {
          final cursor = _controller.selection.baseOffset.clamp(
            0,
            _controller.text.length,
          );
          nextIndex = matches.indexWhere((m) => m.start >= cursor);
          if (nextIndex == -1) nextIndex = 0;
        }
      }
      if (mounted) {
        setState(() {
          _findMatches = matches;
          _activeMatchIndex = nextIndex;
          _findRegexError = null;
        });
      }
    } on FormatException catch (e) {
      if (mounted) {
        setState(() {
          _findMatches = const [];
          _activeMatchIndex = -1;
          _findRegexError = e.message;
        });
      }
    }
  }

  void _stepMatch(int delta) {
    if (_findMatches.isEmpty) return;
    final next = (_activeMatchIndex + delta) % _findMatches.length;
    final match = _findMatches[next];
    setState(() => _activeMatchIndex = next);
    _controller.selection = TextSelection(
      baseOffset: match.start,
      extentOffset: match.end,
    );
  }

  void _replaceCurrent() {
    if (_findMatches.isEmpty || _activeMatchIndex < 0) return;
    final match = _findMatches[_activeMatchIndex];
    final replacement = _replaceController.text;
    final text = _controller.text;
    final updated = text.replaceRange(match.start, match.end, replacement);
    _controller.value = TextEditingValue(
      text: updated,
      selection: TextSelection.collapsed(
        offset: match.start + replacement.length,
      ),
    );
    _recomputeMatches();
    if (_findMatches.isNotEmpty) {
      final next = _findMatches[_activeMatchIndex];
      _controller.selection = TextSelection(
        baseOffset: next.start,
        extentOffset: next.end,
      );
    }
  }

  void _replaceAll() {
    if (_findMatches.isEmpty) return;
    final replacement = _replaceController.text;
    final text = _controller.text;
    final buffer = StringBuffer();
    var lastEnd = 0;
    for (final match in _findMatches) {
      buffer
        ..write(text.substring(lastEnd, match.start))
        ..write(replacement);
      lastEnd = match.end;
    }
    buffer.write(text.substring(lastEnd));
    final count = _findMatches.length;
    final updated = buffer.toString();
    _controller.value = TextEditingValue(
      text: updated,
      selection: TextSelection.collapsed(
        offset: _controller.selection.baseOffset.clamp(0, updated.length),
      ),
    );
    _recomputeMatches();
    _status.value = 'fileEditorReplacedCount'.tr(args: ['$count']);
  }

  Future<void> _openInExternalEditor({String? editorCommand}) async {
    if (!isDesktopPlatform) return;
    try {
      if (!widget.tab.isRemote) {
        final cmd =
            editorCommand ??
            (await loadExternalEditorConfig()).effectiveCommand();
        await launchLocalFileInExternalEditor(
          widget.tab.path,
          editorCommand: cmd,
        );
        return;
      }

      if (_dirty.value) {
        await _save();
      }
      final server = await _resolveServer();
      if (server == null) {
        throw const ServerConnectionRequiredException();
      }
      final initialBytes = _rawBytes ?? utf8.encode(_controller.text);
      await ref
          .read(externalFileSyncProvider.notifier)
          .openAndWatch(
            server: server,
            remotePath: widget.tab.path,
            fileName: widget.tab.fileName,
            editorCommand: editorCommand,
            initialBytes: initialBytes,
          );
    } catch (error) {
      if (!mounted) return;
      showMaidKitErrorAlert(error, title: 'fileEditorExternalOpenFailed'.tr());
    }
  }

  Future<void> _showExternalEditorConfigDialog() async {
    final current = await loadExternalEditorConfig();
    if (!mounted) return;
    var selectedPreset = current.preset;
    final customController = TextEditingController(text: current.customCommand);

    final saved = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setDialogState) => AlertDialog(
          title: Text('fileEditorChooseExternalEditor'.tr()),
          content: SizedBox(
            width: 380,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                for (final preset in ExternalEditorPreset.values)
                  ListTile(
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    leading: Icon(
                      selectedPreset == preset
                          ? Symbols.radio_button_checked
                          : Symbols.radio_button_unchecked,
                      size: 18,
                    ),
                    title: Text(preset.label),
                    subtitle: preset.cliCommand != null
                        ? Text(
                            preset.cliCommand!,
                            style: const TextStyle(
                              fontFamily: MaidKitFonts.mono,
                              fontSize: 12,
                            ),
                          )
                        : null,
                    onTap: () => setDialogState(() => selectedPreset = preset),
                  ),
                if (selectedPreset == ExternalEditorPreset.custom) ...[
                  const SizedBox(height: 8),
                  TextField(
                    controller: customController,
                    autofocus: true,
                    decoration: InputDecoration(
                      labelText: 'fileEditorCustomCommandLabel'.tr(),
                      hintText: 'code --wait',
                      isDense: true,
                    ),
                  ),
                ],
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(context).pop(false),
              child: Text('commonCancel'.tr()),
            ),
            FilledButton(
              onPressed: () => Navigator.of(context).pop(true),
              child: Text('fileEditorOpenExternal'.tr()),
            ),
          ],
        ),
      ),
    );

    final customCmd = customController.text.trim();
    customController.dispose();
    if (saved != true || !mounted) return;

    final nextConfig = ExternalEditorConfig(
      preset: selectedPreset,
      customCommand: customCmd,
    );
    await saveExternalEditorConfig(nextConfig);
    await _openInExternalEditor(editorCommand: nextConfig.effectiveCommand());
  }

  @override
  Widget build(BuildContext context) {
    if (kIsWeb && !widget.tab.isRemote) {
      return Center(child: Text('commonUnavailable'.tr()));
    }
    final scheme = Theme.of(context).colorScheme;
    final theme = Theme.of(context);
    final kind = _kind;
    final externalSession = widget.tab.isRemote
        ? ref.watch(externalFileSyncProvider)[_sessionKey]
        : null;

    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.keyS, meta: true): () {
          unawaited(_save());
        },
        const SingleActivator(LogicalKeyboardKey.keyS, control: true): () {
          unawaited(_save());
        },
        const SingleActivator(LogicalKeyboardKey.keyS, meta: true, shift: true):
            _format,
        const SingleActivator(
          LogicalKeyboardKey.keyS,
          control: true,
          shift: true,
        ): _format,
        const SingleActivator(LogicalKeyboardKey.keyF, meta: true): () =>
            _openFindBar(withReplace: false),
        const SingleActivator(LogicalKeyboardKey.keyF, control: true): () =>
            _openFindBar(withReplace: false),
        const SingleActivator(LogicalKeyboardKey.keyH, meta: true): () =>
            _openFindBar(withReplace: true),
        const SingleActivator(LogicalKeyboardKey.keyH, control: true): () =>
            _openFindBar(withReplace: true),
        const SingleActivator(LogicalKeyboardKey.keyG, meta: true):
            _openGotoLineBar,
        const SingleActivator(LogicalKeyboardKey.keyG, control: true):
            _openGotoLineBar,
      },
      child: Focus(
        autofocus: true,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            ListenableBuilder(
              listenable: _chromeListenable,
              builder: (context, _) => _EditorToolbar(
                path: widget.tab.path,
                fileName: widget.tab.fileName,
                isRemote: widget.tab.isRemote,
                viewKind: _viewKind,
                displayMode: _displayMode,
                supportsDualMode: _supportsDualMode,
                kind: kind,
                loading: _loading,
                reloading: _reloading,
                saving: _saving.value,
                dirty: _dirty.value,
                canFormat: _canFormat,
                hasOutline: _outline.isNotEmpty && !_isBinaryOrImage,
                showOutline: _showOutline,
                wordWrap: _wordWrap,
                issueCount: _issues.value.length,
                externalWatching: externalSession?.isActive ?? false,
                onDisplayModeChanged: (mode) {
                  setState(() => _displayMode = mode);
                  if (mode != _EditorDisplayMode.code) {
                    _previewText.value = _controller.text;
                  }
                },
                onSave: () => unawaited(_save()),
                onReload: () => unawaited(_reload()),
                onFormat: _format,
                onLint: () => unawaited(_lint()),
                onFind: () => _openFindBar(withReplace: false),
                onToggleOutline: () {
                  setState(() => _showOutline = !_showOutline);
                  if (_showOutline) _refreshOutline();
                },
                onToggleWordWrap: () => setState(() => _wordWrap = !_wordWrap),
                onGotoLine: _openGotoLineBar,
                onZoomIn: () => setState(
                  () => _fontSize = (_fontSize + 1).clamp(10.0, 24.0),
                ),
                onZoomOut: () => setState(
                  () => _fontSize = (_fontSize - 1).clamp(10.0, 24.0),
                ),
                onZoomReset: () => setState(() => _fontSize = 13.0),
                onOpenExternal: isDesktopPlatform
                    ? () => unawaited(_openInExternalEditor())
                    : null,
                onChooseExternalEditor: isDesktopPlatform
                    ? () => unawaited(_showExternalEditorConfigDialog())
                    : null,
              ),
            ),
            if (externalSession != null && externalSession.isActive)
              _ExternalSyncBanner(
                session: externalSession,
                onReopen: () => unawaited(
                  ref
                      .read(externalFileSyncProvider.notifier)
                      .relaunchEditor(_sessionKey),
                ),
                onReveal: () => unawaited(
                  revealLocalFileInFileManager(externalSession.localPath),
                ),
                onRetrySync: () => unawaited(
                  ref
                      .read(externalFileSyncProvider.notifier)
                      .forceSyncNow(_sessionKey),
                ),
                onStop: () => unawaited(
                  ref
                      .read(externalFileSyncProvider.notifier)
                      .stopSession(_sessionKey),
                ),
              ),
            if (_showFindBar && !_isBinaryOrImage)
              _FindReplaceBar(
                findController: _findController,
                replaceController: _replaceController,
                findFocusNode: _findFocusNode,
                showReplace: _showReplaceRow,
                caseSensitive: _findCaseSensitive,
                useRegex: _findUseRegex,
                regexError: _findRegexError,
                matchCount: _findMatches.length,
                activeIndex: _activeMatchIndex,
                onToggleReplace: () =>
                    setState(() => _showReplaceRow = !_showReplaceRow),
                onToggleCaseSensitive: () {
                  setState(() => _findCaseSensitive = !_findCaseSensitive);
                  _recomputeMatches();
                },
                onToggleRegex: () {
                  setState(() => _findUseRegex = !_findUseRegex);
                  _recomputeMatches();
                },
                onPrevious: () => _stepMatch(-1),
                onNext: () => _stepMatch(1),
                onReplace: _replaceCurrent,
                onReplaceAll: _replaceAll,
                onClose: _closeOverlayBars,
              ),
            if (_showGotoLineBar && !_isBinaryOrImage)
              _GotoLineBar(
                controller: _gotoLineController,
                focusNode: _gotoLineFocusNode,
                maxLines: '\n'.allMatches(_controller.text).length + 1,
                onSubmit: (lineNumber) {
                  _jumpToLine((lineNumber - 1).clamp(0, 1 << 24));
                  setState(() => _showGotoLineBar = false);
                },
                onClose: _closeOverlayBars,
              ),
            if (!_isBinaryOrImage)
              ListenableBuilder(
                listenable: _issues,
                builder: (context, _) {
                  final issues = _issues.value;
                  if (issues.isEmpty) return const SizedBox.shrink();
                  return _IssuesBanner(
                    issues: issues,
                    expanded: _issuesExpanded,
                    onToggleExpand: issues.length > 1
                        ? () =>
                              setState(() => _issuesExpanded = !_issuesExpanded)
                        : null,
                    onJumpToLine: _jumpToLine,
                    onDismiss: () {
                      _issuesExpanded = false;
                      _issues.value = const [];
                    },
                  );
                },
              ),
            Expanded(child: _buildBody(context)),
            ListenableBuilder(
              listenable: _chromeListenable,
              builder: (context, _) => _EditorStatusBar(
                footerLabel: _footerLabel(),
                isBinaryOrImage: _isBinaryOrImage,
                cursorPos: _cursorPos.value,
                lineCount: _isBinaryOrImage
                    ? null
                    : '\n'.allMatches(_controller.text).length + 1,
                byteLength: _fileByteLength,
                lineEnding: _isBinaryOrImage
                    ? null
                    : (_controller.text.contains('\r\n') ? 'CRLF' : 'LF'),
                wordWrap: _wordWrap,
                languageLabel: _languageBadgeLabel(),
                theme: theme,
                scheme: scheme,
              ),
            ),
          ],
        ),
      ),
    );
  }

  String _footerLabel() {
    if (_saving.value) return 'fileManagerSaving'.tr();
    if (_reloading) return 'fileEditorReloading'.tr();
    if (_status.value != null) return _status.value!;
    if (_isBinaryOrImage) {
      return _viewKind == FileViewKind.image
          ? 'fileEditorImagePreview'.tr()
          : 'fileEditorBinaryPreview'.tr();
    }
    if (_dirty.value) return 'fileManagerUnsavedChanges'.tr();
    if (_loading) return '…';
    return 'fileManagerSaved'.tr();
  }

  String _languageBadgeLabel() {
    if (_viewKind == FileViewKind.image) {
      return fileExtensionOf(widget.tab.fileName).toUpperCase();
    }
    if (_viewKind == FileViewKind.binary) return 'BINARY';
    return languageDisplayNameForFileName(widget.tab.fileName);
  }

  Widget _buildBody(BuildContext context) {
    if (_loading) return const Center(child: CircularProgressIndicator());

    if (_viewKind == FileViewKind.image && _rawBytes != null) {
      return ImageFilePreview(bytes: _rawBytes!, fileName: widget.tab.fileName);
    }

    if (_viewKind == FileViewKind.binary && _rawBytes != null) {
      return BinaryHexPreview(
        bytes: _rawBytes!,
        fileName: widget.tab.fileName,
        onOpenExternal: isDesktopPlatform
            ? () => unawaited(_openInExternalEditor())
            : null,
      );
    }

    final editorWidget = _buildCodeEditor(context);

    Widget mainArea;
    if (_supportsDualMode && _displayMode == _EditorDisplayMode.preview) {
      mainArea = ValueListenableBuilder<String>(
        valueListenable: _previewText,
        builder: (context, source, _) => _buildPreviewWidget(source),
      );
    } else if (_supportsDualMode && _displayMode == _EditorDisplayMode.split) {
      final dividerColor = Theme.of(context).colorScheme.outlineVariant
          .withValues(alpha: 0.35);
      mainArea = Row(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Expanded(child: editorWidget),
          Container(width: 1, color: dividerColor),
          Expanded(
            child: ValueListenableBuilder<String>(
              valueListenable: _previewText,
              builder: (context, source, _) => _buildPreviewWidget(source),
            ),
          ),
        ],
      );
    } else {
      mainArea = editorWidget;
    }

    if (!_showOutline || _outline.isEmpty) return mainArea;

    final dividerColor = Theme.of(context).colorScheme.outlineVariant
        .withValues(alpha: 0.35);
    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SizedBox(
          width: 220,
          child: _OutlineSidebar(
            items: _outline,
            onSelect: _jumpToLine,
            onClose: () => setState(() => _showOutline = false),
          ),
        ),
        Container(width: 1, color: dividerColor),
        Expanded(child: mainArea),
      ],
    );
  }

  Widget _buildPreviewWidget(String source) {
    return switch (_viewKind) {
      FileViewKind.svg => SvgFilePreview(source: source),
      FileViewKind.markdown => MarkdownFilePreview(source: source),
      FileViewKind.csv => CsvTablePreview(
        source: source,
        isTsv: fileExtensionOf(widget.tab.fileName) == 'tsv',
      ),
      _ => const SizedBox.shrink(),
    };
  }

  Widget _buildCodeEditor(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainerLowest),
      child: CodeTheme(
        data: CodeThemeData(
          styles: buildEditorSyntaxStyles(scheme, theme.brightness),
        ),
        child: CodeField(
          controller: _controller,
          undoController: _undoController,
          focusNode: _editorFocusNode,
          expands: true,
          wrap: _wordWrap,
          padding: const EdgeInsets.all(12),
          textStyle: TextStyle(
            fontFamily: MaidKitFonts.mono,
            fontSize: _fontSize,
            height: 1.48,
          ),
          gutterStyle: GutterStyle(
            textStyle: TextStyle(
              color: scheme.onSurfaceVariant,
              fontFamily: MaidKitFonts.mono,
              fontSize: (_fontSize - 1).clamp(10.0, 20.0),
            ),
            showErrors: true,
            showFoldingHandles: false,
            errorPopupTextStyle: TextStyle(
              color: scheme.onErrorContainer,
              backgroundColor: scheme.errorContainer,
              fontSize: 12,
            ),
          ),
        ),
      ),
    );
  }
}

class _EditorToolbar extends StatelessWidget {
  const _EditorToolbar({
    required this.path,
    required this.fileName,
    required this.isRemote,
    required this.viewKind,
    required this.displayMode,
    required this.supportsDualMode,
    required this.kind,
    required this.loading,
    required this.reloading,
    required this.saving,
    required this.dirty,
    required this.canFormat,
    required this.hasOutline,
    required this.showOutline,
    required this.wordWrap,
    required this.issueCount,
    required this.externalWatching,
    required this.onDisplayModeChanged,
    required this.onSave,
    required this.onReload,
    required this.onFormat,
    required this.onLint,
    required this.onFind,
    required this.onToggleOutline,
    required this.onToggleWordWrap,
    required this.onGotoLine,
    required this.onZoomIn,
    required this.onZoomOut,
    required this.onZoomReset,
    this.onOpenExternal,
    this.onChooseExternalEditor,
  });

  final String path;
  final String fileName;
  final bool isRemote;
  final FileViewKind viewKind;
  final _EditorDisplayMode displayMode;
  final bool supportsDualMode;
  final StructuredDocumentKind? kind;
  final bool loading;
  final bool reloading;
  final bool saving;
  final bool dirty;
  final bool canFormat;
  final bool hasOutline;
  final bool showOutline;
  final bool wordWrap;
  final int issueCount;
  final bool externalWatching;
  final ValueChanged<_EditorDisplayMode> onDisplayModeChanged;
  final VoidCallback onSave;
  final VoidCallback onReload;
  final VoidCallback onFormat;
  final VoidCallback onLint;
  final VoidCallback onFind;
  final VoidCallback onToggleOutline;
  final VoidCallback onToggleWordWrap;
  final VoidCallback onGotoLine;
  final VoidCallback onZoomIn;
  final VoidCallback onZoomOut;
  final VoidCallback onZoomReset;
  final VoidCallback? onOpenExternal;
  final VoidCallback? onChooseExternalEditor;

  bool get _isBinaryOrImage =>
      viewKind == FileViewKind.image || viewKind == FileViewKind.binary;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final theme = Theme.of(context);
    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainer),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(12, 6, 12, 6),
        child: Row(
          children: [
            Icon(
              isRemote ? Symbols.cloud : Symbols.computer,
              size: 17,
              color: scheme.onSurfaceVariant,
            ),
            const SizedBox(width: 8),
            Expanded(
              child: Tooltip(
                message: path,
                child: Row(
                  children: [
                    if (dirty)
                      Padding(
                        padding: const EdgeInsets.only(right: 6),
                        child: Container(
                          width: 7,
                          height: 7,
                          decoration: BoxDecoration(
                            color: scheme.primary,
                            shape: BoxShape.circle,
                          ),
                        ),
                      ),
                    Expanded(
                      child: Text(
                        path,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                          fontFamily: MaidKitFonts.mono,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
            if (supportsDualMode && !loading) ...[
              const SizedBox(width: 8),
              SegmentedButton<_EditorDisplayMode>(
                showSelectedIcon: false,
                style: const ButtonStyle(
                  visualDensity: VisualDensity.compact,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  padding: WidgetStatePropertyAll(
                    EdgeInsets.symmetric(horizontal: 8),
                  ),
                ),
                segments: [
                  ButtonSegment(
                    value: _EditorDisplayMode.code,
                    tooltip: 'fileEditorModeCode'.tr(),
                    icon: const Icon(Symbols.code, size: 16),
                  ),
                  if (viewKind != FileViewKind.csv)
                    ButtonSegment(
                      value: _EditorDisplayMode.split,
                      tooltip: 'fileEditorModeSplit'.tr(),
                      icon: const Icon(Symbols.vertical_split, size: 16),
                    ),
                  ButtonSegment(
                    value: _EditorDisplayMode.preview,
                    tooltip: viewKind == FileViewKind.csv
                        ? 'fileEditorModeTable'.tr()
                        : 'fileEditorModePreview'.tr(),
                    icon: Icon(
                      viewKind == FileViewKind.csv
                          ? Symbols.table_chart
                          : Symbols.preview,
                      size: 16,
                    ),
                  ),
                ],
                selected: {displayMode},
                onSelectionChanged: (values) {
                  if (values.isNotEmpty) onDisplayModeChanged(values.first);
                },
              ),
            ],
            if (!_isBinaryOrImage && !loading) ...[
              const SizedBox(width: 6),
              IconButton(
                tooltip: 'fileEditorFind'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: onFind,
                icon: const Icon(Symbols.search, size: 18),
              ),
              if (hasOutline)
                IconButton(
                  tooltip: 'fileEditorOutline'.tr(),
                  visualDensity: VisualDensity.compact,
                  isSelected: showOutline,
                  onPressed: onToggleOutline,
                  icon: Icon(
                    Symbols.toc,
                    size: 18,
                    color: showOutline ? scheme.primary : null,
                  ),
                ),
            ],
            if (kind != null && !_isBinaryOrImage) ...[
              IconButton(
                tooltip: 'fileEditorFormat'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: canFormat ? onFormat : null,
                icon: const Icon(Symbols.data_object, size: 18),
              ),
              IconButton(
                tooltip: issueCount > 0
                    ? 'fileEditorLintCount'.tr(args: ['$issueCount'])
                    : 'fileEditorLint'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: loading || saving ? null : onLint,
                icon: Badge.count(
                  count: issueCount,
                  isLabelVisible: issueCount > 0,
                  child: Icon(
                    issueCount > 0 ? Symbols.error : Symbols.checklist,
                    size: 18,
                    color: issueCount > 0 ? scheme.error : null,
                  ),
                ),
              ),
            ],
            if (onOpenExternal != null)
              IconButton(
                tooltip: 'fileEditorOpenExternal'.tr(),
                visualDensity: VisualDensity.compact,
                isSelected: externalWatching,
                onPressed: loading ? null : onOpenExternal,
                icon: Icon(
                  externalWatching ? Symbols.sync : Symbols.open_in_new,
                  size: 18,
                  color: externalWatching ? scheme.primary : null,
                ),
              ),
            PopupMenuButton<String>(
              tooltip: 'fileEditorMoreOptions'.tr(),
              icon: const Icon(Symbols.more_vert, size: 18),
              onSelected: (value) {
                switch (value) {
                  case 'reload':
                    onReload();
                  case 'wrap':
                    onToggleWordWrap();
                  case 'goto':
                    onGotoLine();
                  case 'zoomIn':
                    onZoomIn();
                  case 'zoomOut':
                    onZoomOut();
                  case 'zoomReset':
                    onZoomReset();
                  case 'chooseExternal':
                    onChooseExternalEditor?.call();
                }
              },
              itemBuilder: (context) => [
                PopupMenuItem(
                  value: 'reload',
                  enabled: !loading && !reloading && !saving,
                  child: ListTile(
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    leading: const Icon(Symbols.refresh, size: 18),
                    title: Text('fileEditorReload'.tr()),
                  ),
                ),
                if (!_isBinaryOrImage) ...[
                  PopupMenuItem(
                    value: 'wrap',
                    child: ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: Icon(
                        wordWrap ? Symbols.check : Symbols.wrap_text,
                        size: 18,
                      ),
                      title: Text('fileEditorWordWrap'.tr()),
                    ),
                  ),
                  PopupMenuItem(
                    value: 'goto',
                    child: ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: const Icon(
                        Symbols.format_list_numbered,
                        size: 18,
                      ),
                      title: Text('fileEditorGotoLine'.tr()),
                    ),
                  ),
                  const PopupMenuDivider(),
                  PopupMenuItem(
                    value: 'zoomIn',
                    child: ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: const Icon(Symbols.text_increase, size: 18),
                      title: Text('fileEditorFontIncrease'.tr()),
                    ),
                  ),
                  PopupMenuItem(
                    value: 'zoomOut',
                    child: ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: const Icon(Symbols.text_decrease, size: 18),
                      title: Text('fileEditorFontDecrease'.tr()),
                    ),
                  ),
                  PopupMenuItem(
                    value: 'zoomReset',
                    child: ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: const Icon(Symbols.restart_alt, size: 18),
                      title: Text('fileEditorFontReset'.tr()),
                    ),
                  ),
                ],
                if (onChooseExternalEditor != null) ...[
                  const PopupMenuDivider(),
                  PopupMenuItem(
                    value: 'chooseExternal',
                    child: ListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      leading: const Icon(Symbols.edit_square, size: 18),
                      title: Text('fileEditorChooseExternalEditor'.tr()),
                    ),
                  ),
                ],
              ],
            ),
            if (!_isBinaryOrImage) ...[
              const SizedBox(width: 4),
              IconButton.filled(
                tooltip: 'commonSave'.tr(),
                style: IconButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                ),
                onPressed: loading || saving || !dirty ? null : onSave,
                icon: saving
                    ? SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(
                          strokeWidth: 2,
                          color: scheme.onPrimary,
                        ),
                      )
                    : const Icon(Symbols.save, size: 18),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _ExternalSyncBanner extends StatelessWidget {
  const _ExternalSyncBanner({
    required this.session,
    required this.onReopen,
    required this.onReveal,
    required this.onRetrySync,
    required this.onStop,
  });

  final ExternalEditSession session;
  final VoidCallback onReopen;
  final VoidCallback onReveal;
  final VoidCallback onRetrySync;
  final VoidCallback onStop;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isError = session.status == ExternalSyncStatus.error;
    final isBusy =
        session.status == ExternalSyncStatus.downloading ||
        session.status == ExternalSyncStatus.syncing;

    final bgColor = isError
        ? scheme.errorContainer
        : scheme.surfaceContainerHigh;
    final fgColor = isError ? scheme.onErrorContainer : scheme.onSurface;

    String statusText() {
      return switch (session.status) {
        ExternalSyncStatus.downloading => 'fileEditorExternalDownloading'.tr(),
        ExternalSyncStatus.watching => 'fileEditorExternalWatching'.tr(),
        ExternalSyncStatus.syncing => 'fileEditorExternalSyncing'.tr(),
        ExternalSyncStatus.synced => () {
          final ts = session.lastSyncedAt;
          final time = ts == null
              ? ''
              : '${ts.hour.toString().padLeft(2, '0')}:'
                    '${ts.minute.toString().padLeft(2, '0')}:'
                    '${ts.second.toString().padLeft(2, '0')}';
          return 'fileEditorExternalSyncedAt'.tr(args: [time]);
        }(),
        ExternalSyncStatus.error =>
          session.lastError ?? 'fileEditorExternalSyncFailed'.tr(),
        ExternalSyncStatus.stopped => '',
      };
    }

    return Material(
      color: bgColor,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        child: Row(
          children: [
            if (isBusy)
              SizedBox(
                width: 14,
                height: 14,
                child: CircularProgressIndicator(
                  strokeWidth: 2,
                  color: fgColor,
                ),
              )
            else
              Icon(
                isError
                    ? Symbols.sync_problem
                    : (session.status == ExternalSyncStatus.synced
                          ? Symbols.cloud_done
                          : Symbols.visibility),
                size: 16,
                color: fgColor,
              ),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                statusText(),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(color: fgColor),
              ),
            ),
            if (isError)
              IconButton(
                tooltip: 'fileEditorRetrySync'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: onRetrySync,
                icon: Icon(Symbols.sync, size: 16, color: fgColor),
              ),
            IconButton(
              tooltip: 'fileEditorOpenAgain'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onReopen,
              icon: Icon(Symbols.open_in_new, size: 16, color: fgColor),
            ),
            IconButton(
              tooltip: 'fileEditorRevealLocal'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onReveal,
              icon: Icon(Symbols.folder_open, size: 16, color: fgColor),
            ),
            IconButton(
              tooltip: 'fileEditorStopWatching'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onStop,
              icon: Icon(Symbols.close, size: 16, color: fgColor),
            ),
          ],
        ),
      ),
    );
  }
}

class _FindReplaceBar extends StatelessWidget {
  const _FindReplaceBar({
    required this.findController,
    required this.replaceController,
    required this.findFocusNode,
    required this.showReplace,
    required this.caseSensitive,
    required this.useRegex,
    required this.regexError,
    required this.matchCount,
    required this.activeIndex,
    required this.onToggleReplace,
    required this.onToggleCaseSensitive,
    required this.onToggleRegex,
    required this.onPrevious,
    required this.onNext,
    required this.onReplace,
    required this.onReplaceAll,
    required this.onClose,
  });

  final TextEditingController findController;
  final TextEditingController replaceController;
  final FocusNode findFocusNode;
  final bool showReplace;
  final bool caseSensitive;
  final bool useRegex;
  final String? regexError;
  final int matchCount;
  final int activeIndex;
  final VoidCallback onToggleReplace;
  final VoidCallback onToggleCaseSensitive;
  final VoidCallback onToggleRegex;
  final VoidCallback onPrevious;
  final VoidCallback onNext;
  final VoidCallback onReplace;
  final VoidCallback onReplaceAll;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final countLabel = regexError != null
        ? 'fileEditorInvalidRegex'.tr()
        : (findController.text.isEmpty
              ? ''
              : (matchCount == 0
                    ? 'fileEditorNoMatches'.tr()
                    : '${activeIndex + 1} / $matchCount'));

    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        border: Border(
          bottom: BorderSide(
            color: scheme.outlineVariant.withValues(alpha: 0.35),
          ),
        ),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Row(
              children: [
                IconButton(
                  tooltip: 'fileEditorReplace'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: onToggleReplace,
                  icon: Icon(
                    showReplace ? Symbols.expand_more : Symbols.chevron_right,
                    size: 18,
                  ),
                ),
                SizedBox(
                  width: 240,
                  child: TextField(
                    controller: findController,
                    focusNode: findFocusNode,
                    style: const TextStyle(
                      fontFamily: MaidKitFonts.mono,
                      fontSize: 13,
                    ),
                    decoration: InputDecoration(
                      hintText: 'fileEditorFindHint'.tr(),
                      isDense: true,
                      contentPadding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 8,
                      ),
                    ),
                    onSubmitted: (_) => onNext(),
                  ),
                ),
                const SizedBox(width: 6),
                IconButton(
                  tooltip: 'fileEditorMatchCase'.tr(),
                  visualDensity: VisualDensity.compact,
                  isSelected: caseSensitive,
                  onPressed: onToggleCaseSensitive,
                  icon: Text(
                    'Aa',
                    style: theme.textTheme.labelMedium?.copyWith(
                      fontFamily: MaidKitFonts.mono,
                      color: caseSensitive
                          ? scheme.primary
                          : scheme.onSurfaceVariant,
                      fontWeight: caseSensitive
                          ? FontWeight.w700
                          : FontWeight.w400,
                    ),
                  ),
                ),
                IconButton(
                  tooltip: 'fileEditorUseRegex'.tr(),
                  visualDensity: VisualDensity.compact,
                  isSelected: useRegex,
                  onPressed: onToggleRegex,
                  icon: Text(
                    '.*',
                    style: theme.textTheme.labelMedium?.copyWith(
                      fontFamily: MaidKitFonts.mono,
                      color: useRegex
                          ? scheme.primary
                          : scheme.onSurfaceVariant,
                      fontWeight: useRegex ? FontWeight.w700 : FontWeight.w400,
                    ),
                  ),
                ),
                if (countLabel.isNotEmpty) ...[
                  const SizedBox(width: 6),
                  Text(
                    countLabel,
                    style: theme.textTheme.labelSmall?.copyWith(
                      fontFamily: MaidKitFonts.mono,
                      color: regexError != null
                          ? scheme.error
                          : scheme.onSurfaceVariant,
                    ),
                  ),
                ],
                const SizedBox(width: 6),
                IconButton(
                  tooltip: 'fileEditorPrevMatch'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: matchCount > 0 ? onPrevious : null,
                  icon: const Icon(Symbols.keyboard_arrow_up, size: 18),
                ),
                IconButton(
                  tooltip: 'fileEditorNextMatch'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: matchCount > 0 ? onNext : null,
                  icon: const Icon(Symbols.keyboard_arrow_down, size: 18),
                ),
                const Spacer(),
                IconButton(
                  tooltip: 'commonClose'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: onClose,
                  icon: const Icon(Symbols.close, size: 16),
                ),
              ],
            ),
            if (showReplace) ...[
              const SizedBox(height: 6),
              Row(
                children: [
                  const SizedBox(width: 36),
                  SizedBox(
                    width: 240,
                    child: TextField(
                      controller: replaceController,
                      style: const TextStyle(
                        fontFamily: MaidKitFonts.mono,
                        fontSize: 13,
                      ),
                      decoration: InputDecoration(
                        hintText: 'fileEditorReplaceHint'.tr(),
                        isDense: true,
                        contentPadding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 8,
                        ),
                      ),
                      onSubmitted: (_) => onReplace(),
                    ),
                  ),
                  const SizedBox(width: 6),
                  IconButton(
                    tooltip: 'fileEditorReplace'.tr(),
                    visualDensity: VisualDensity.compact,
                    onPressed: matchCount > 0 ? onReplace : null,
                    icon: const Icon(Symbols.find_replace, size: 18),
                  ),
                  IconButton(
                    tooltip: 'fileEditorReplaceAll'.tr(),
                    visualDensity: VisualDensity.compact,
                    onPressed: matchCount > 0 ? onReplaceAll : null,
                    icon: const Icon(Symbols.published_with_changes, size: 18),
                  ),
                ],
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _GotoLineBar extends StatelessWidget {
  const _GotoLineBar({
    required this.controller,
    required this.focusNode,
    required this.maxLines,
    required this.onSubmit,
    required this.onClose,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final int maxLines;
  final ValueChanged<int> onSubmit;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        border: Border(
          bottom: BorderSide(
            color: scheme.outlineVariant.withValues(alpha: 0.35),
          ),
        ),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        child: Row(
          children: [
            const Icon(Symbols.format_list_numbered, size: 16),
            const SizedBox(width: 8),
            SizedBox(
              width: 180,
              child: TextField(
                controller: controller,
                focusNode: focusNode,
                keyboardType: TextInputType.number,
                style: const TextStyle(
                  fontFamily: MaidKitFonts.mono,
                  fontSize: 13,
                ),
                decoration: InputDecoration(
                  hintText: 'fileEditorGotoLineHint'.tr(args: ['$maxLines']),
                  isDense: true,
                  contentPadding: const EdgeInsets.symmetric(
                    horizontal: 10,
                    vertical: 8,
                  ),
                ),
                onSubmitted: (raw) {
                  final parsed = int.tryParse(raw.trim());
                  if (parsed != null && parsed >= 1) {
                    onSubmit(parsed.clamp(1, maxLines));
                  }
                },
              ),
            ),
            const SizedBox(width: 6),
            IconButton.filledTonal(
              tooltip: 'fileEditorJump'.tr(),
              style: IconButton.styleFrom(visualDensity: VisualDensity.compact),
              onPressed: () {
                final parsed = int.tryParse(controller.text.trim());
                if (parsed != null && parsed >= 1) {
                  onSubmit(parsed.clamp(1, maxLines));
                }
              },
              icon: const Icon(Symbols.keyboard_return, size: 18),
            ),
            const Spacer(),
            IconButton(
              tooltip: 'commonClose'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onClose,
              icon: const Icon(Symbols.close, size: 16),
            ),
          ],
        ),
      ),
    );
  }
}

class _OutlineSidebar extends StatelessWidget {
  const _OutlineSidebar({
    required this.items,
    required this.onSelect,
    required this.onClose,
  });

  final List<DocumentOutlineItem> items;
  final ValueChanged<int> onSelect;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainerLow),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 8, 4, 4),
            child: Row(
              children: [
                Text(
                  'fileEditorOutline'.tr(),
                  style: theme.textTheme.labelMedium?.copyWith(
                    color: scheme.onSurfaceVariant,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const Spacer(),
                IconButton(
                  tooltip: 'commonClose'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: onClose,
                  icon: const Icon(Symbols.close, size: 15),
                ),
              ],
            ),
          ),
          Expanded(
            child: ListView.builder(
              padding: const EdgeInsets.only(bottom: 8),
              itemCount: items.length,
              itemBuilder: (context, index) {
                final item = items[index];
                return InkWell(
                  onTap: () => onSelect(item.line),
                  child: Padding(
                    padding: EdgeInsets.fromLTRB(
                      12.0 + item.depth * 12.0,
                      5,
                      10,
                      5,
                    ),
                    child: Row(
                      children: [
                        if (item.detail != null) ...[
                          Text(
                            item.detail!,
                            style: theme.textTheme.labelSmall?.copyWith(
                              fontFamily: MaidKitFonts.mono,
                              fontSize: 10,
                              color: scheme.primary,
                            ),
                          ),
                          const SizedBox(width: 6),
                        ],
                        Expanded(
                          child: Text(
                            item.label,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.bodySmall?.copyWith(
                              fontFamily: MaidKitFonts.mono,
                              fontSize: 12,
                              color: scheme.onSurface,
                            ),
                          ),
                        ),
                        const SizedBox(width: 6),
                        Text(
                          '${item.line + 1}',
                          style: theme.textTheme.labelSmall?.copyWith(
                            fontFamily: MaidKitFonts.mono,
                            fontSize: 10,
                            color: scheme.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                  ),
                );
              },
            ),
          ),
        ],
      ),
    );
  }
}

class _IssuesBanner extends StatelessWidget {
  const _IssuesBanner({
    required this.issues,
    required this.expanded,
    required this.onJumpToLine,
    required this.onDismiss,
    this.onToggleExpand,
  });

  final List<StructuredDocumentIssue> issues;
  final bool expanded;
  final ValueChanged<int> onJumpToLine;
  final VoidCallback onDismiss;
  final VoidCallback? onToggleExpand;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final theme = Theme.of(context);
    final first = issues.first;
    final extra = issues.length - 1;

    return Material(
      color: scheme.errorContainer,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          InkWell(
            onTap: () => onJumpToLine(first.line),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
              child: Row(
                children: [
                  Icon(Symbols.error, size: 16, color: scheme.onErrorContainer),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      extra > 0
                          ? 'fileEditorIssueSummaryMany'.tr(
                              args: [
                                '${first.line + 1}',
                                first.message,
                                '$extra',
                              ],
                            )
                          : 'fileEditorIssueSummary'.tr(
                              args: ['${first.line + 1}', first.message],
                            ),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onErrorContainer,
                      ),
                    ),
                  ),
                  if (onToggleExpand != null)
                    IconButton(
                      visualDensity: VisualDensity.compact,
                      onPressed: onToggleExpand,
                      icon: Icon(
                        expanded
                            ? Symbols.keyboard_arrow_up
                            : Symbols.keyboard_arrow_down,
                        size: 16,
                        color: scheme.onErrorContainer,
                      ),
                    ),
                  IconButton(
                    tooltip: 'commonClose'.tr(),
                    visualDensity: VisualDensity.compact,
                    onPressed: onDismiss,
                    icon: Icon(
                      Symbols.close,
                      size: 16,
                      color: scheme.onErrorContainer,
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (expanded && issues.length > 1)
            ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 140),
              child: ListView.builder(
                shrinkWrap: true,
                itemCount: issues.length - 1,
                itemBuilder: (context, index) {
                  final issue = issues[index + 1];
                  return InkWell(
                    onTap: () => onJumpToLine(issue.line),
                    child: Padding(
                      padding: const EdgeInsets.fromLTRB(36, 4, 12, 4),
                      child: Text(
                        'fileEditorIssueSummary'.tr(
                          args: ['${issue.line + 1}', issue.message],
                        ),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onErrorContainer,
                        ),
                      ),
                    ),
                  );
                },
              ),
            ),
        ],
      ),
    );
  }
}

class _EditorStatusBar extends StatelessWidget {
  const _EditorStatusBar({
    required this.footerLabel,
    required this.isBinaryOrImage,
    required this.cursorPos,
    required this.lineCount,
    required this.byteLength,
    required this.lineEnding,
    required this.wordWrap,
    required this.languageLabel,
    required this.theme,
    required this.scheme,
  });

  final String footerLabel;
  final bool isBinaryOrImage;
  final TextPositionInfo cursorPos;
  final int? lineCount;
  final int byteLength;
  final String? lineEnding;
  final bool wordWrap;
  final String languageLabel;
  final ThemeData theme;
  final ColorScheme scheme;

  @override
  Widget build(BuildContext context) {
    final metaStyle = theme.textTheme.labelSmall?.copyWith(
      color: scheme.onSurfaceVariant,
      fontFamily: MaidKitFonts.mono,
    );
    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainer),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
        child: Row(
          children: [
            Expanded(
              child: Text(
                footerLabel,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
            if (!isBinaryOrImage) ...[
              Text(
                'Ln ${cursorPos.line}, Col ${cursorPos.column}',
                style: metaStyle,
              ),
              const SizedBox(width: 12),
              if (lineCount != null) ...[
                Text('$lineCount L', style: metaStyle),
                const SizedBox(width: 12),
              ],
            ],
            if (byteLength > 0) ...[
              Text(formatFileSize(byteLength), style: metaStyle),
              const SizedBox(width: 12),
            ],
            if (lineEnding != null) ...[
              Text(lineEnding!, style: metaStyle),
              const SizedBox(width: 12),
            ],
            if (!isBinaryOrImage && wordWrap) ...[
              Text('WRAP', style: metaStyle),
              const SizedBox(width: 12),
            ],
            Text(languageLabel, style: metaStyle),
          ],
        ),
      ),
    );
  }
}

/// Local analyzer that validates JSON / YAML / TOML for the code editor gutter.
class StructuredDocumentAnalyzer extends AbstractAnalyzer {
  const StructuredDocumentAnalyzer({this.kind});

  final StructuredDocumentKind? kind;

  @override
  Future<AnalysisResult> analyze(Code code) async {
    final foldIssues = code.invalidBlocks
        .map((e) => e.issue)
        .toList(growable: false);
    if (kind == null) {
      return AnalysisResult(issues: foldIssues);
    }

    final text = code.text;
    final documentKind = kind!;
    await Future<void>.delayed(Duration.zero);
    if (text.length >= _lintIsolateThresholdBytes) {
      final lintIssues = await Isolate.run(
        () => lintStructuredDocument(text, documentKind),
      );
      return AnalysisResult(
        issues: [
          ...foldIssues,
          for (final issue in lintIssues)
            Issue(
              line: issue.line,
              message: issue.message,
              type: IssueType.error,
            ),
        ],
      );
    }

    final lintIssues = lintStructuredDocument(text, documentKind);
    return AnalysisResult(
      issues: [
        ...foldIssues,
        for (final issue in lintIssues)
          Issue(
            line: issue.line,
            message: issue.message,
            type: IssueType.error,
          ),
      ],
    );
  }
}

/// Dedicated TOML highlight grammar supporting indented/dotted/quoted keys,
/// `[[array]]` and `[table]` headers, triple-quoted strings, ISO-8601
/// datetimes, booleans, hex/octal/binary/float numbers, and `#` comments.
final Mode tomlHighlightMode = Mode(
  aliases: ['toml'],
  contains: [
    Mode(
      className: 'comment',
      begin: '#',
      end: r'$',
      contains: [
        Mode(
          className: 'doctag',
          begin: r'(?:TODO|FIXME|NOTE|BUG|XXX):',
          relevance: 0,
        ),
      ],
    ),
    // Array of tables [[a.b]] and standard tables [a.b].
    Mode(className: 'section', begin: r'^\s*\[\[[^\]]+\]\]'),
    Mode(className: 'section', begin: r'^\s*\[[^\[\]]+\]'),
    // Triple-quoted multiline strings.
    Mode(className: 'string', begin: '"""', end: '"""', relevance: 10),
    Mode(className: 'string', begin: "'''", end: "'''", relevance: 10),
    // Keys before `=` (bare, dotted, or quoted, with optional indentation).
    Mode(
      className: 'attr',
      begin: r'''^\s*(?:[A-Za-z0-9_.\-]+|"[^"\n]+"|'[^'\n]+')(?=\s*=)''',
    ),
    // Basic and literal strings.
    Mode(
      className: 'string',
      begin: '"',
      end: '"',
      contains: [Mode(begin: r'\\.?', relevance: 0)],
    ),
    Mode(className: 'string', begin: "'", end: "'"),
    // ISO-8601 dates and times.
    Mode(
      className: 'meta',
      begin: r'\b\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?)?\b',
    ),
    // Booleans.
    Mode(className: 'literal', begin: r'\b(?:true|false)\b'),
    // Numbers (hex, octal, binary, float, int with underscores, inf/nan).
    Mode(
      className: 'number',
      begin: r'\b(?:0x[0-9a-fA-F_]+|0o[0-7_]+|0b[01_]+|[+-]?(?:inf|nan)|[+-]?\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d[\d_]*)?)\b',
    ),
  ],
);

/// Calm, high-contrast syntax palette aligned with MaidKit's Material 3 theme.
Map<String, TextStyle> buildEditorSyntaxStyles(
  ColorScheme scheme,
  Brightness brightness,
) {
  final isDark = brightness == Brightness.dark;
  final keyColor = isDark ? const Color(0xFF8AB4F8) : const Color(0xFF1A56A8);
  final sectionColor = scheme.primary;
  final stringColor = isDark
      ? const Color(0xFF9CCC9C)
      : const Color(0xFF2E6F40);
  final numberColor = isDark
      ? const Color(0xFFE5B567)
      : const Color(0xFF9A5B13);
  final keywordColor = isDark
      ? const Color(0xFFC594F9)
      : const Color(0xFF6B3FA0);
  final typeColor = isDark ? const Color(0xFF7DC4E4) : const Color(0xFF0E6A7A);
  final metaColor = isDark ? const Color(0xFFE09F7D) : const Color(0xFF8C4A27);
  final commentColor = scheme.onSurfaceVariant.withValues(alpha: 0.78);

  return {
    'root': TextStyle(
      color: scheme.onSurface,
      backgroundColor: scheme.surfaceContainerLowest,
      fontFamily: MaidKitFonts.mono,
    ),
    'comment': TextStyle(color: commentColor, fontStyle: FontStyle.italic),
    'quote': TextStyle(color: commentColor, fontStyle: FontStyle.italic),
    'doctag': TextStyle(color: metaColor, fontWeight: FontWeight.w600),
    'section': TextStyle(color: sectionColor, fontWeight: FontWeight.w600),
    'attr': TextStyle(color: keyColor),
    'attribute': TextStyle(color: keyColor),
    'keyword': TextStyle(color: keywordColor, fontWeight: FontWeight.w500),
    'selector-tag': TextStyle(color: keywordColor),
    'meta-keyword': TextStyle(color: keywordColor),
    'built_in': TextStyle(color: typeColor),
    'type': TextStyle(color: typeColor),
    'title': TextStyle(color: sectionColor, fontWeight: FontWeight.w600),
    'class': TextStyle(color: typeColor),
    'tag': TextStyle(color: sectionColor),
    'name': TextStyle(color: sectionColor),
    'string': TextStyle(color: stringColor),
    'meta-string': TextStyle(color: stringColor),
    'regexp': TextStyle(color: stringColor),
    'link': TextStyle(color: keyColor, decoration: TextDecoration.underline),
    'number': TextStyle(color: numberColor),
    'literal': TextStyle(color: numberColor, fontWeight: FontWeight.w500),
    'symbol': TextStyle(color: numberColor),
    'bullet': TextStyle(color: numberColor),
    'variable': TextStyle(color: metaColor),
    'template-variable': TextStyle(color: metaColor),
    'meta': TextStyle(color: metaColor),
    'params': TextStyle(color: scheme.onSurface),
    'subst': TextStyle(color: scheme.onSurface),
    'addition': TextStyle(color: stringColor),
    'deletion': TextStyle(color: scheme.error),
    'emphasis': const TextStyle(fontStyle: FontStyle.italic),
    'strong': const TextStyle(fontWeight: FontWeight.w700),
  };
}

Mode? languageForFileName(String name) {
  final slash = name.lastIndexOf('/');
  final base = (slash == -1 ? name : name.substring(slash + 1)).toLowerCase();

  if (base == 'dockerfile' || base.startsWith('dockerfile.')) {
    return dockerfile_lang.dockerfile;
  }
  if (base == 'makefile' || base == 'gnumakefile') {
    return makefile_lang.makefile;
  }
  if (base == 'cmakelists.txt') {
    return cmake_lang.cmake;
  }
  if (base == 'nginx.conf' || base.endsWith('.nginx')) {
    return nginx_lang.nginx;
  }
  if (base == 'caddyfile') {
    return nginx_lang.nginx;
  }
  if (base == '.bashrc' ||
      base == '.zshrc' ||
      base == '.profile' ||
      base == '.bash_profile' ||
      base.startsWith('.env')) {
    return bash.bash;
  }
  if (base == '.vimrc') {
    return vim_lang.vim;
  }

  final extension = fileExtensionOf(name);
  return switch (extension) {
    'toml' => tomlHighlightMode,
    'ini' ||
    'cfg' ||
    'service' ||
    'timer' ||
    'socket' ||
    'mount' ||
    'unit' ||
    'target' => ini.ini,
    'conf' => nginx_lang.nginx,
    'htaccess' => apache_lang.apache,
    'dart' => dart.dart,
    'html' || 'htm' || 'xml' || 'svg' || 'plist' || 'xhtml' => xml.xml,
    'css' => css.css,
    'scss' || 'sass' => scss_lang.scss,
    'js' || 'mjs' || 'cjs' || 'jsx' => javascript.javascript,
    'ts' || 'tsx' || 'mts' || 'cts' => typescript.typescript,
    'json' || 'jsonc' || 'jsonl' => json_lang.json,
    'py' || 'pyi' || 'pyw' => python.python,
    'yaml' || 'yml' => yaml_lang.yaml,
    'sh' || 'bash' || 'zsh' || 'fish' || 'env' => bash.bash,
    'md' || 'markdown' || 'mdx' => markdown_lang.markdown,
    'rs' => rust_lang.rust,
    'go' => go_lang.go,
    'sql' => sql_lang.sql,
    'diff' || 'patch' => diff_lang.diff,
    'c' || 'h' || 'cpp' || 'cc' || 'cxx' || 'hpp' || 'hh' => cpp_lang.cpp,
    'cs' => cs_lang.cs,
    'java' => java_lang.java,
    'kt' || 'kts' => kotlin_lang.kotlin,
    'swift' => swift_lang.swift,
    'php' => php_lang.php,
    'rb' => ruby_lang.ruby,
    'lua' => lua_lang.lua,
    'pl' || 'pm' => perl_lang.perl,
    'ps1' || 'psm1' => powershell_lang.powershell,
    'bat' || 'cmd' => dos_lang.dos,
    'properties' => properties_lang.properties,
    'proto' => protobuf_lang.protobuf,
    'graphql' || 'gql' => graphql_lang.graphql,
    'groovy' || 'gradle' => groovy_lang.groovy,
    'nix' => nix_lang.nix,
    'zone' => dns_lang.dns,
    'vim' => vim_lang.vim,
    'cmake' => cmake_lang.cmake,
    'mk' => makefile_lang.makefile,
    'txt' || 'log' || 'csv' || 'tsv' => plaintext_lang.plaintext,
    _ => null,
  };
}

String languageDisplayNameForFileName(String name) {
  final slash = name.lastIndexOf('/');
  final base = (slash == -1 ? name : name.substring(slash + 1)).toLowerCase();
  if (base == 'dockerfile' || base.startsWith('dockerfile.')) {
    return 'DOCKERFILE';
  }
  if (base == 'makefile' || base == 'gnumakefile') return 'MAKEFILE';
  if (base == 'caddyfile') return 'CADDYFILE';
  if (base == 'nginx.conf') return 'NGINX';
  final ext = fileExtensionOf(name);
  if (ext.isEmpty) return 'TEXT';
  return switch (ext) {
    'yml' => 'YAML',
    'md' || 'markdown' || 'mdx' => 'MARKDOWN',
    'rs' => 'RUST',
    'py' || 'pyi' => 'PYTHON',
    'ts' || 'tsx' => 'TYPESCRIPT',
    'js' || 'jsx' || 'mjs' || 'cjs' => 'JAVASCRIPT',
    'sh' || 'bash' || 'zsh' || 'fish' => 'SHELL',
    'rb' => 'RUBY',
    'kt' || 'kts' => 'KOTLIN',
    'cs' => 'C#',
    'cpp' || 'cc' || 'cxx' || 'hpp' => 'C++',
    'ps1' => 'POWERSHELL',
    _ => ext.toUpperCase(),
  };
}
