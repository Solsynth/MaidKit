import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

/// Island-style uppercase section eyebrow (`labelSmall`, w700, wide tracking).
///
/// Matches Solian's `_SectionLabel` pattern: quiet, scannable, and separated
/// by spacing rather than horizontal rules.
class MaidKitSectionLabel extends StatelessWidget {
  const MaidKitSectionLabel(
    this.text, {
    super.key,
    this.trailing,
    this.padding = const EdgeInsets.fromLTRB(
      MaidKitSpace.xs,
      MaidKitSpace.lg,
      MaidKitSpace.xs,
      MaidKitSpace.sm,
    ),
  });

  final String text;
  final Widget? trailing;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final label = Text(
      text.toUpperCase(),
      style: theme.textTheme.labelSmall?.copyWith(
        fontWeight: FontWeight.w700,
        letterSpacing: 1.2,
        color: theme.colorScheme.onSurfaceVariant,
      ),
    );
    return Padding(
      padding: padding,
      child: trailing == null
          ? label
          : Row(
              children: [
                Expanded(child: label),
                trailing!,
              ],
            ),
    );
  }
}

/// MaidKit wrapper around [SegmentedListSection] from `island_ui_foundation`.
///
/// Inside a focused [MaidKitPanel] or a [SheetScaffold], the paper is
/// `surfaceContainerLow` and `theme.cardTheme.color` steps one tone higher
/// (`surfaceContainer`). Forwarding that tone keeps segmented rows distinct
/// from the surrounding paper without drawing outlines.
class MaidKitSegmentedList extends StatelessWidget {
  const MaidKitSegmentedList({super.key, required this.children, this.color});

  final List<Widget> children;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    if (children.isEmpty) return const SizedBox.shrink();
    final theme = Theme.of(context);
    return SegmentedListSection(
      color:
          color ?? theme.cardTheme.color ?? theme.colorScheme.surfaceContainer,
      children: children,
    );
  }
}

/// Lazy-list counterpart to [MaidKitSegmentedList] for `ListView.separated` /
/// `ListView.builder`: gives each row Island's 16 dp outer / 4 dp inner corner
/// geometry on the pane's card surface (`surfaceContainerHigh` when focused).
class MaidKitSegmentedListItem extends StatelessWidget {
  const MaidKitSegmentedListItem({
    super.key,
    required this.index,
    required this.count,
    required this.child,
    this.color,
  });

  final int index;
  final int count;
  final Widget child;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final tileColor =
        color ??
        theme.cardTheme.color ??
        theme.colorScheme.surfaceContainerHigh;
    const outer = Radius.circular(MaidKitRadius.lg);
    const inner = Radius.circular(MaidKitRadius.xs);
    final shape = RoundedRectangleBorder(
      borderRadius: BorderRadius.vertical(
        top: index == 0 ? outer : inner,
        bottom: index == count - 1 ? outer : inner,
      ),
    );
    return Material(
      color: tileColor,
      surfaceTintColor: Colors.transparent,
      shape: shape,
      clipBehavior: Clip.antiAlias,
      child: child,
    );
  }
}

/// Borderless tonal surface for grouped non-list content (overview panels,
/// inspector blocks, code previews, summaries).
///
/// Uses a real [Material] rather than a [DecoratedBox] so ink ripples from
/// child buttons and tiles paint cleanly on the fill, matching Island's
/// "tone over outlines" rule.
class MaidKitTonalSurface extends StatelessWidget {
  const MaidKitTonalSurface({
    super.key,
    required this.child,
    this.color,
    this.padding,
    this.borderRadius = MaidKitRadius.cardRadius,
  });

  final Widget child;
  final Color? color;
  final EdgeInsetsGeometry? padding;
  final BorderRadius borderRadius;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final surfaceColor =
        color ?? theme.cardTheme.color ?? theme.colorScheme.surfaceContainer;
    return Material(
      color: surfaceColor,
      surfaceTintColor: Colors.transparent,
      shape: RoundedRectangleBorder(borderRadius: borderRadius),
      clipBehavior: Clip.antiAlias,
      child: padding == null ? child : Padding(padding: padding!, child: child),
    );
  }
}
