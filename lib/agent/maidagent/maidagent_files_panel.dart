import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/services.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_models.dart';
import 'maidagent_service.dart';

/// Shows an inline image at a comfortable size; tapping opens a zoomable view.
class MaidAgentImageCard extends StatelessWidget {
  const MaidAgentImageCard({
    super.key,
    required this.image,
    this.maxHeight = 220,
    this.onRemove,
  });

  final MaidAgentImage image;
  final double maxHeight;
  final VoidCallback? onRemove;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Stack(
      children: [
        ClipRRect(
          borderRadius: BorderRadius.circular(MaidKitRadius.md),
          child: Material(
            color: scheme.surfaceContainerHigh,
            child: InkWell(
              onTap: () => showMaidAgentImageDialog(context, image),
              child: ConstrainedBox(
                constraints: BoxConstraints(
                  maxHeight: maxHeight,
                  maxWidth: 420,
                ),
                child: Image.memory(
                  image.bytes,
                  fit: BoxFit.contain,
                  gaplessPlayback: true,
                  errorBuilder: (context, error, stack) => Padding(
                    padding: const EdgeInsets.all(MaidKitSpace.lg),
                    child: Text(
                      'agentHostImageFailed'.tr(),
                      style: Theme.of(context).textTheme.bodySmall,
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
        if (onRemove != null)
          Positioned(
            top: 4,
            right: 4,
            child: IconButton(
              tooltip: 'agentHostRemove'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onRemove,
              icon: const Icon(Symbols.close, size: 16),
            ),
          ),
      ],
    );
  }
}

Future<void> showMaidAgentImageDialog(
  BuildContext context,
  MaidAgentImage image,
) {
  return showDialog<void>(
    context: context,
    builder: (dialogContext) => Dialog(
      insetPadding: const EdgeInsets.all(MaidKitSpace.xxl),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.lg,
              MaidKitSpace.sm,
              MaidKitSpace.sm,
              MaidKitSpace.sm,
            ),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    image.name?.isNotEmpty == true
                        ? image.name!
                        : '${image.mimeType} · ${_formatBytes(image.byteLength)}',
                    style: Theme.of(dialogContext).textTheme.titleSmall,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                IconButton(
                  tooltip: 'agentHostClose'.tr(),
                  onPressed: () => Navigator.of(dialogContext).pop(),
                  icon: const Icon(Symbols.close),
                ),
              ],
            ),
          ),
          Flexible(
            child: InteractiveViewer(
              maxScale: 8,
              minScale: 0.5,
              child: Image.memory(
                image.bytes,
                fit: BoxFit.contain,
                gaplessPlayback: true,
              ),
            ),
          ),
        ],
      ),
    ),
  );
}

String _formatBytes(int bytes) {
  if (bytes < 1024) return '$bytes B';
  if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
  return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
}

/// Session working-directory browser with text/image preview and upload.
class MaidAgentFilesPanel extends StatefulWidget {
  const MaidAgentFilesPanel({
    super.key,
    required this.session,
    required this.service,
    required this.onUploaded,
    this.onMentionPath,
    this.onClose,
    this.expand = false,
  });

  final MaidAgentSession session;
  final MaidAgentService service;
  final ValueChanged<String> onUploaded;
  final ValueChanged<String>? onMentionPath;
  final VoidCallback? onClose;
  final bool expand;

  @override
  State<MaidAgentFilesPanel> createState() => _MaidAgentFilesPanelState();
}

class _MaidAgentFilesPanelState extends State<MaidAgentFilesPanel> {
  final List<String> _crumbs = [];
  List<MaidAgentFileEntry> _entries = const [];
  MaidAgentFilePreview? _preview;
  var _loading = false;
  var _uploading = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _loadDir('');
  }

  String get _dir => _crumbs.join('/');

  Future<void> _loadDir(String dir) async {
    setState(() {
      _loading = true;
      _error = null;
      _preview = null;
      _crumbs
        ..clear()
        ..addAll(dir.split('/').where((part) => part.isNotEmpty));
    });
    try {
      final entries = await widget.service.complete(widget.session, _dir);
      if (!mounted) return;
      setState(() {
        _entries = entries;
        _loading = false;
      });
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _error = '$error';
        _loading = false;
      });
    }
  }

  Future<void> _openEntry(MaidAgentFileEntry entry) async {
    if (entry.isDir) {
      await _loadDir(entry.path);
      return;
    }
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final preview = await widget.service.preview(widget.session, entry.path);
      if (!mounted) return;
      setState(() {
        _preview = preview;
        _loading = false;
      });
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _error = '$error';
        _loading = false;
      });
    }
  }

  Future<void> _upload() async {
    if (_uploading) return;
    final files = await FilePicker.pickFiles();
    if (files.isEmpty || !mounted) return;
    final file = files.first;
    final bytes = await file.readAsBytes();
    if (!mounted) return;
    if (bytes.length > 8 * 1024 * 1024) {
      setState(() => _error = 'agentHostUploadTooLarge'.tr());
      return;
    }
    setState(() {
      _uploading = true;
      _error = null;
    });
    try {
      final path = await widget.service.upload(
        widget.session,
        file.name,
        bytes,
        dir: _dir,
      );
      if (!mounted) return;
      widget.onUploaded(path);
      setState(() => _uploading = false);
      await _loadDir(_dir);
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _uploading = false;
        _error = '$error';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      width: widget.expand ? null : 320,
      decoration: BoxDecoration(
        color: widget.expand
            ? scheme.surfaceContainer
            : scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(
          widget.expand ? MaidKitRadius.sm : MaidKitRadius.md,
        ),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.md,
              MaidKitSpace.sm,
              MaidKitSpace.xs,
              MaidKitSpace.sm,
            ),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    'agentHostFiles'.tr(),
                    style: theme.textTheme.titleSmall?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
                IconButton(
                  tooltip: 'agentHostUpload'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: _uploading ? null : _upload,
                  icon: _uploading
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Symbols.upload, size: 18),
                ),
                if (widget.onClose != null)
                  IconButton(
                    tooltip: 'agentHostClose'.tr(),
                    visualDensity: VisualDensity.compact,
                    onPressed: widget.onClose,
                    icon: const Icon(Symbols.close, size: 18),
                  ),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.md),
            child: Wrap(
              spacing: MaidKitSpace.xxs,
              runSpacing: MaidKitSpace.xxs,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                _Crumb(
                  label: widget.session.cwd ?? '/',
                  onTap: () => _loadDir(''),
                ),
                for (var i = 0; i < _crumbs.length; i++)
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(
                        Symbols.chevron_right,
                        size: 14,
                        color: scheme.onSurfaceVariant,
                      ),
                      _Crumb(
                        label: _crumbs[i],
                        onTap: () =>
                            _loadDir(_crumbs.sublist(0, i + 1).join('/')),
                      ),
                    ],
                  ),
              ],
            ),
          ),
          const SizedBox(height: MaidKitSpace.sm),
          if (_error != null)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.md),
              child: Text(
                _error!,
                style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
              ),
            ),
          if (_preview != null)
            Expanded(child: _buildPreview(context, _preview!))
          else if (_loading)
            const Expanded(
              child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
            )
          else if (_entries.isEmpty)
            Expanded(
              child: MaidKitEmptyState(
                compact: true,
                icon: Symbols.folder_open,
                title: 'agentHostNoFiles'.tr(),
              ),
            )
          else
            Expanded(
              child: ListView.builder(
                padding: const EdgeInsets.only(bottom: MaidKitSpace.md),
                itemCount: _entries.length,
                itemBuilder: (context, index) {
                  final entry = _entries[index];
                  return ListTile(
                    dense: true,
                    visualDensity: VisualDensity.compact,
                    leading: Icon(
                      entry.isDir ? Symbols.folder : Symbols.description,
                      size: 18,
                      color: entry.isDir
                          ? scheme.primary
                          : scheme.onSurfaceVariant,
                    ),
                    title: Text(
                      entry.name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodyMedium,
                    ),
                    trailing: widget.onMentionPath == null
                        ? null
                        : IconButton(
                            tooltip: 'agentHostMentionFile'.tr(),
                            visualDensity: VisualDensity.compact,
                            onPressed: () =>
                                widget.onMentionPath?.call('@${entry.path}'),
                            icon: Icon(
                              Symbols.alternate_email,
                              size: 16,
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                    onTap: () => _openEntry(entry),
                  );
                },
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildPreview(BuildContext context, MaidAgentFilePreview preview) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(
            MaidKitSpace.md,
            MaidKitSpace.xs,
            MaidKitSpace.xs,
            MaidKitSpace.xs,
          ),
          child: Row(
            children: [
              IconButton(
                tooltip: 'agentHostBack'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: () => setState(() => _preview = null),
                icon: const Icon(Symbols.arrow_back, size: 18),
              ),
              Expanded(
                child: Text(
                  preview.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.labelLarge,
                ),
              ),
              if (widget.onMentionPath != null)
                IconButton(
                  tooltip: 'agentHostMentionFile'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () =>
                      widget.onMentionPath?.call('@${preview.path}'),
                  icon: const Icon(Symbols.alternate_email, size: 16),
                ),
              IconButton(
                tooltip: 'agentHostCopyPath'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: () {
                  Clipboard.setData(ClipboardData(text: preview.path));
                },
                icon: const Icon(Symbols.content_copy, size: 16),
              ),
            ],
          ),
        ),
        Expanded(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.md,
              0,
              MaidKitSpace.md,
              MaidKitSpace.md,
            ),
            child: switch (preview.kind) {
              'image' when preview.bytes != null => InteractiveViewer(
                maxScale: 8,
                child: Image.memory(
                  preview.bytes!,
                  fit: BoxFit.contain,
                  gaplessPlayback: true,
                ),
              ),
              'text' => Container(
                decoration: BoxDecoration(
                  color: scheme.surfaceContainerHigh.withValues(alpha: 0.5),
                  borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                ),
                padding: const EdgeInsets.all(MaidKitSpace.sm),
                child: SingleChildScrollView(
                  child: SelectableText(
                    preview.text ?? '',
                    style: theme.textTheme.bodySmall?.copyWith(
                      fontFamily: MaidKitFonts.mono,
                      height: 1.4,
                    ),
                  ),
                ),
              ),
              _ => MaidKitEmptyState(
                compact: true,
                icon: Symbols.insert_drive_file,
                title: 'agentHostPreviewBinary'.tr(),
              ),
            },
          ),
        ),
        if (preview.truncated)
          Padding(
            padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
            child: Text(
              'agentHostPreviewTruncated'.tr(),
              textAlign: TextAlign.center,
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
          ),
      ],
    );
  }
}

class _Crumb extends StatelessWidget {
  const _Crumb({required this.label, required this.onTap});
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
        child: Text(label, style: Theme.of(context).textTheme.labelSmall),
      ),
    );
  }
}
