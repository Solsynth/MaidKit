import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter_svg/flutter_svg.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/markdown_content.dart';
import 'package:maid_kit/theme.dart';

import 'file_preview_kind.dart';

/// Canvas backdrop options for transparent raster images and SVGs.
enum PreviewCanvasBackground { checkerboard, light, dark }

/// Zoomable, pannable raster image preview with dimension readout and canvas
/// background toggle.
class ImageFilePreview extends StatefulWidget {
  const ImageFilePreview({
    required this.bytes,
    required this.fileName,
    super.key,
  });

  final Uint8List bytes;
  final String fileName;

  @override
  State<ImageFilePreview> createState() => _ImageFilePreviewState();
}

class _ImageFilePreviewState extends State<ImageFilePreview> {
  final TransformationController _transform = TransformationController();
  PreviewCanvasBackground _background = PreviewCanvasBackground.checkerboard;
  int? _width;
  int? _height;
  String? _decodeError;
  double _scale = 1.0;

  @override
  void initState() {
    super.initState();
    _transform.addListener(_onTransformChanged);
    _decodeDimensions(widget.bytes);
  }

  @override
  void didUpdateWidget(covariant ImageFilePreview oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!listEquals(oldWidget.bytes, widget.bytes)) {
      _decodeDimensions(widget.bytes);
    }
  }

  @override
  void dispose() {
    _transform.removeListener(_onTransformChanged);
    _transform.dispose();
    super.dispose();
  }

  void _onTransformChanged() {
    final next = _transform.value.getMaxScaleOnAxis();
    if ((next - _scale).abs() > 0.01 && mounted) {
      setState(() => _scale = next);
    }
  }

  void _decodeDimensions(Uint8List bytes) {
    _decodeError = null;
    ui.decodeImageFromList(bytes, (image) {
      if (!mounted) {
        image.dispose();
        return;
      }
      setState(() {
        _width = image.width;
        _height = image.height;
        _decodeError = null;
      });
      image.dispose();
    });
  }

  void _zoomBy(double factor) {
    final next = (_scale * factor).clamp(0.1, 16.0);
    _transform.value = Matrix4.diagonal3Values(next, next, 1.0);
  }

  void _resetZoom() {
    _transform.value = Matrix4.identity();
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final dimensions = (_width != null && _height != null)
        ? '$_width × $_height px'
        : null;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _PreviewControlsBar(
          scale: _scale,
          background: _background,
          metaLabel: dimensions,
          onZoomOut: () => _zoomBy(0.8),
          onZoomIn: () => _zoomBy(1.25),
          onResetZoom: _resetZoom,
          onBackgroundChanged: (bg) => setState(() => _background = bg),
        ),
        Expanded(
          child: _PreviewCanvas(
            background: _background,
            child: _decodeError != null
                ? _PreviewErrorState(
                    message: _decodeError!,
                    color: scheme.error,
                  )
                : InteractiveViewer(
                    transformationController: _transform,
                    minScale: 0.1,
                    maxScale: 16.0,
                    boundaryMargin: const EdgeInsets.all(256),
                    child: Center(
                      child: Padding(
                        padding: const EdgeInsets.all(24),
                        child: Image.memory(
                          widget.bytes,
                          fit: BoxFit.contain,
                          gaplessPlayback: true,
                          filterQuality: FilterQuality.medium,
                          errorBuilder: (context, error, _) =>
                              _PreviewErrorState(
                                message: 'fileEditorImageDecodeFailed'.tr(),
                                color: scheme.error,
                              ),
                        ),
                      ),
                    ),
                  ),
          ),
        ),
      ],
    );
  }
}

/// Live-updating, zoomable SVG preview with canvas background toggle.
class SvgFilePreview extends StatefulWidget {
  const SvgFilePreview({required this.source, super.key});

  final String source;

  @override
  State<SvgFilePreview> createState() => _SvgFilePreviewState();
}

class _SvgFilePreviewState extends State<SvgFilePreview> {
  final TransformationController _transform = TransformationController();
  PreviewCanvasBackground _background = PreviewCanvasBackground.checkerboard;
  double _scale = 1.0;

  @override
  void initState() {
    super.initState();
    _transform.addListener(_onTransformChanged);
  }

  @override
  void dispose() {
    _transform.removeListener(_onTransformChanged);
    _transform.dispose();
    super.dispose();
  }

  void _onTransformChanged() {
    final next = _transform.value.getMaxScaleOnAxis();
    if ((next - _scale).abs() > 0.01 && mounted) {
      setState(() => _scale = next);
    }
  }

  void _zoomBy(double factor) {
    final next = (_scale * factor).clamp(0.1, 16.0);
    _transform.value = Matrix4.diagonal3Values(next, next, 1.0);
  }

  void _resetZoom() {
    _transform.value = Matrix4.identity();
  }

  String? _basicSvgValidationError(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return 'fileEditorPreviewEmpty'.tr();
    if (!trimmed.toLowerCase().contains('<svg')) {
      return 'fileEditorSvgInvalid'.tr();
    }
    return null;
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final validationError = _basicSvgValidationError(widget.source);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _PreviewControlsBar(
          scale: _scale,
          background: _background,
          metaLabel: 'SVG',
          onZoomOut: () => _zoomBy(0.8),
          onZoomIn: () => _zoomBy(1.25),
          onResetZoom: _resetZoom,
          onBackgroundChanged: (bg) => setState(() => _background = bg),
        ),
        Expanded(
          child: _PreviewCanvas(
            background: _background,
            child: validationError != null
                ? _PreviewErrorState(
                    message: validationError,
                    color: scheme.onSurfaceVariant,
                  )
                : InteractiveViewer(
                    transformationController: _transform,
                    minScale: 0.1,
                    maxScale: 16.0,
                    boundaryMargin: const EdgeInsets.all(256),
                    child: Center(
                      child: Padding(
                        padding: const EdgeInsets.all(24),
                        child: SvgPicture.string(
                          widget.source,
                          fit: BoxFit.contain,
                          errorBuilder: (context, error, _) =>
                              _PreviewErrorState(
                                message: 'fileEditorSvgInvalid'.tr(),
                                color: scheme.error,
                              ),
                        ),
                      ),
                    ),
                  ),
          ),
        ),
      ],
    );
  }
}

/// Clean scrollable Markdown preview using MaidKit's Island Markdown renderer.
class MarkdownFilePreview extends StatelessWidget {
  const MarkdownFilePreview({required this.source, super.key});

  final String source;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainerLowest),
      child: source.trim().isEmpty
          ? Center(
              child: Text(
                'fileEditorPreviewEmpty'.tr(),
                style: Theme.of(context).textTheme.bodySmall
                    ?.copyWith(color: scheme.onSurfaceVariant),
              ),
            )
          : SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: Center(
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 840),
                  child: MaidKitMarkdownContent(content: source),
                ),
              ),
            ),
    );
  }
}

/// Scrollable data table preview for CSV and TSV files.
class CsvTablePreview extends StatelessWidget {
  const CsvTablePreview({required this.source, required this.isTsv, super.key});

  final String source;
  final bool isTsv;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final rows = parseDelimitedTable(source, delimiter: isTsv ? '\t' : ',');

    if (rows.isEmpty) {
      return DecoratedBox(
        decoration: BoxDecoration(color: scheme.surfaceContainerLowest),
        child: Center(
          child: Text(
            'fileEditorPreviewEmpty'.tr(),
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ),
      );
    }

    final columnCount = rows.fold<int>(
      0,
      (max, row) => row.length > max ? row.length : max,
    );
    final header = rows.first;
    final bodyRows = rows.skip(1).toList(growable: false);
    final borderColor = scheme.outlineVariant.withValues(alpha: 0.45);

    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainerLowest),
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(12),
        child: SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          child: SelectionArea(
            child: Table(
              defaultColumnWidth: const IntrinsicColumnWidth(),
              border: TableBorder.all(color: borderColor, width: 0.75),
              children: [
                TableRow(
                  decoration: BoxDecoration(color: scheme.surfaceContainer),
                  children: [
                    _tableCell(
                      '#',
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontFamily: MaidKitFonts.mono,
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                    for (var c = 0; c < columnCount; c++)
                      _tableCell(
                        c < header.length ? header[c] : '',
                        style: theme.textTheme.labelMedium?.copyWith(
                          fontWeight: FontWeight.w600,
                          color: scheme.onSurface,
                        ),
                      ),
                  ],
                ),
                for (var r = 0; r < bodyRows.length; r++)
                  TableRow(
                    decoration: BoxDecoration(
                      color: r.isOdd
                          ? scheme.surfaceContainerLow.withValues(alpha: 0.45)
                          : null,
                    ),
                    children: [
                      _tableCell(
                        '${r + 1}',
                        style: theme.textTheme.bodySmall?.copyWith(
                          fontFamily: MaidKitFonts.mono,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                      for (var c = 0; c < columnCount; c++)
                        _tableCell(
                          c < bodyRows[r].length ? bodyRows[r][c] : '',
                          style: theme.textTheme.bodySmall?.copyWith(
                            fontFamily: MaidKitFonts.mono,
                            color: scheme.onSurface,
                          ),
                        ),
                    ],
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _tableCell(String text, {TextStyle? style}) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 320),
        child: Text(
          text,
          maxLines: 3,
          overflow: TextOverflow.ellipsis,
          style: style,
        ),
      ),
    );
  }
}

/// Read-only Hex & ASCII inspector for non-text binary files.
class BinaryHexPreview extends StatefulWidget {
  const BinaryHexPreview({
    required this.bytes,
    required this.fileName,
    this.onOpenExternal,
    super.key,
  });

  final Uint8List bytes;
  final String fileName;
  final VoidCallback? onOpenExternal;

  @override
  State<BinaryHexPreview> createState() => _BinaryHexPreviewState();
}

class _BinaryHexPreviewState extends State<BinaryHexPreview> {
  late List<HexDumpLine> _lines;

  @override
  void initState() {
    super.initState();
    _lines = formatHexDump(widget.bytes);
  }

  @override
  void didUpdateWidget(covariant BinaryHexPreview oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.bytes, widget.bytes)) {
      _lines = formatHexDump(widget.bytes);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final truncated = widget.bytes.length > maximumHexPreviewBytes;

    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainerLowest),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          DecoratedBox(
            decoration: BoxDecoration(color: scheme.surfaceContainerLow),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              child: Row(
                children: [
                  Icon(
                    Symbols.data_array,
                    size: 16,
                    color: scheme.onSurfaceVariant,
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      truncated
                          ? 'fileEditorBinaryTruncated'.tr(
                              args: [
                                formatFileSize(maximumHexPreviewBytes),
                                formatFileSize(widget.bytes.length),
                              ],
                            )
                          : 'fileEditorBinarySummary'.tr(
                              args: [formatFileSize(widget.bytes.length)],
                            ),
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                  if (widget.onOpenExternal != null)
                    IconButton(
                      tooltip: 'fileEditorOpenExternal'.tr(),
                      visualDensity: VisualDensity.compact,
                      onPressed: widget.onOpenExternal,
                      icon: const Icon(Symbols.open_in_new, size: 18),
                    ),
                ],
              ),
            ),
          ),
          Expanded(
            child: SelectionArea(
              child: ListView.builder(
                padding: const EdgeInsets.all(12),
                itemCount: _lines.length,
                itemExtent: 20,
                itemBuilder: (context, index) {
                  final row = _lines[index];
                  return Text.rich(
                    TextSpan(
                      style: const TextStyle(
                        fontFamily: MaidKitFonts.mono,
                        fontSize: 12,
                        height: 1.4,
                      ),
                      children: [
                        TextSpan(
                          text: '${row.offset}  ',
                          style: TextStyle(color: scheme.onSurfaceVariant),
                        ),
                        TextSpan(
                          text: '${row.hex.padRight(49)}  ',
                          style: TextStyle(color: scheme.onSurface),
                        ),
                        TextSpan(
                          text: row.ascii,
                          style: TextStyle(color: scheme.primary),
                        ),
                      ],
                    ),
                    maxLines: 1,
                    softWrap: false,
                  );
                },
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _PreviewControlsBar extends StatelessWidget {
  const _PreviewControlsBar({
    required this.scale,
    required this.background,
    required this.onZoomOut,
    required this.onZoomIn,
    required this.onResetZoom,
    required this.onBackgroundChanged,
    this.metaLabel,
  });

  final double scale;
  final PreviewCanvasBackground background;
  final String? metaLabel;
  final VoidCallback onZoomOut;
  final VoidCallback onZoomIn;
  final VoidCallback onResetZoom;
  final ValueChanged<PreviewCanvasBackground> onBackgroundChanged;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final theme = Theme.of(context);
    final pct = '${(scale * 100).round()}%';

    return DecoratedBox(
      decoration: BoxDecoration(color: scheme.surfaceContainerLow),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
        child: Row(
          children: [
            IconButton(
              tooltip: 'fileEditorZoomOut'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onZoomOut,
              icon: const Icon(Symbols.zoom_out, size: 18),
            ),
            TextButton(
              onPressed: onResetZoom,
              style: TextButton.styleFrom(
                visualDensity: VisualDensity.compact,
                padding: const EdgeInsets.symmetric(horizontal: 8),
                minimumSize: const Size(48, 28),
              ),
              child: Text(
                pct,
                style: theme.textTheme.labelSmall?.copyWith(
                  fontFamily: MaidKitFonts.mono,
                ),
              ),
            ),
            IconButton(
              tooltip: 'fileEditorZoomIn'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onZoomIn,
              icon: const Icon(Symbols.zoom_in, size: 18),
            ),
            IconButton(
              tooltip: 'fileEditorResetZoom'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: onResetZoom,
              icon: const Icon(Symbols.fit_screen, size: 18),
            ),
            const SizedBox(width: 8),
            SegmentedButton<PreviewCanvasBackground>(
              showSelectedIcon: false,
              style: ButtonStyle(
                visualDensity: VisualDensity.compact,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                padding: const WidgetStatePropertyAll(
                  EdgeInsets.symmetric(horizontal: 8),
                ),
              ),
              segments: [
                ButtonSegment(
                  value: PreviewCanvasBackground.checkerboard,
                  tooltip: 'fileEditorCanvasCheckerboard'.tr(),
                  icon: const Icon(Symbols.grid_on, size: 15),
                ),
                ButtonSegment(
                  value: PreviewCanvasBackground.light,
                  tooltip: 'fileEditorCanvasLight'.tr(),
                  icon: const Icon(Symbols.light_mode, size: 15),
                ),
                ButtonSegment(
                  value: PreviewCanvasBackground.dark,
                  tooltip: 'fileEditorCanvasDark'.tr(),
                  icon: const Icon(Symbols.dark_mode, size: 15),
                ),
              ],
              selected: {background},
              onSelectionChanged: (values) {
                if (values.isNotEmpty) onBackgroundChanged(values.first);
              },
            ),
            const Spacer(),
            if (metaLabel != null)
              Text(
                metaLabel!,
                style: theme.textTheme.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                  fontFamily: MaidKitFonts.mono,
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _PreviewCanvas extends StatelessWidget {
  const _PreviewCanvas({required this.background, required this.child});

  final PreviewCanvasBackground background;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final isDark = Theme.of(context).brightness == Brightness.dark;
    if (background == PreviewCanvasBackground.checkerboard) {
      return ClipRect(
        child: CustomPaint(
          painter: _CheckerboardPainter(
            lightColor: isDark
                ? const Color(0xFF262629)
                : const Color(0xFFF3F3F5),
            darkColor: isDark
                ? const Color(0xFF1D1D20)
                : const Color(0xFFE5E5EA),
          ),
          child: child,
        ),
      );
    }
    return ClipRect(
      child: ColoredBox(
        color: background == PreviewCanvasBackground.light
            ? const Color(0xFFFFFFFF)
            : const Color(0xFF141416),
        child: child,
      ),
    );
  }
}

class _CheckerboardPainter extends CustomPainter {
  const _CheckerboardPainter({
    required this.lightColor,
    required this.darkColor,
  });

  final Color lightColor;
  final Color darkColor;

  @override
  void paint(Canvas canvas, Size size) {
    const tile = 14.0;
    final lightPaint = Paint()..color = lightColor;
    final darkPaint = Paint()..color = darkColor;
    canvas.drawRect(Offset.zero & size, lightPaint);

    final cols = (size.width / tile).ceil();
    final rows = (size.height / tile).ceil();
    for (var r = 0; r < rows; r++) {
      for (var c = 0; c < cols; c++) {
        if ((r + c).isOdd) {
          canvas.drawRect(
            Rect.fromLTWH(c * tile, r * tile, tile, tile),
            darkPaint,
          );
        }
      }
    }
  }

  @override
  bool shouldRepaint(covariant _CheckerboardPainter oldDelegate) =>
      oldDelegate.lightColor != lightColor ||
      oldDelegate.darkColor != darkColor;
}

class _PreviewErrorState extends StatelessWidget {
  const _PreviewErrorState({required this.message, required this.color});

  final String message;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Symbols.broken_image, size: 32, color: color),
            const SizedBox(height: 8),
            Text(
              message,
              textAlign: TextAlign.center,
              style: Theme.of(context).textTheme.bodyMedium
                  ?.copyWith(color: color),
            ),
          ],
        ),
      ),
    );
  }
}
