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
/// geometry on the enclosing surface's card tier (`surfaceContainer` on a page,
/// `surfaceContainerHigh` inside a [MaidKitTonalSurface]).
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
        color ?? theme.cardTheme.color ?? theme.colorScheme.surfaceContainer;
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

/// Returns the next tonal surface tier above [current] in [scheme]'s container
/// ramp so nested cards, segmented lists, inputs and chips never paint the same
/// tone as the surface they sit on.
Color nextSurfaceContainer(ColorScheme scheme, Color current) {
  if (current == scheme.surfaceContainerLowest) {
    return scheme.surfaceContainerLow;
  }
  if (current == scheme.surfaceContainerLow) {
    return scheme.surfaceContainer;
  }
  if (current == scheme.surfaceContainer) {
    return scheme.surfaceContainerHigh;
  }
  return scheme.surfaceContainerHighest;
}

/// Borderless tonal surface for grouped non-list content (overview panels,
/// inspector blocks, code previews, summaries).
///
/// Uses a real [Material] rather than a [DecoratedBox] so ink ripples from
/// child buttons and tiles paint cleanly on the fill, matching Island's
/// "tone over outlines" rule. Also steps `cardTheme.color` (and input/chip
/// fills when they would otherwise collide) one tier up in the container ramp
/// so nested cards, segmented lists, and controls inside this surface keep a
/// crisp edge against it.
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
    final scheme = theme.colorScheme;
    final surfaceColor =
        color ?? theme.cardTheme.color ?? scheme.surfaceContainer;
    final nestedColor = nextSurfaceContainer(scheme, surfaceColor);
    final inputFill = theme.inputDecorationTheme.fillColor == surfaceColor
        ? nestedColor
        : theme.inputDecorationTheme.fillColor;
    final chipBg = theme.chipTheme.backgroundColor == surfaceColor
        ? nestedColor
        : theme.chipTheme.backgroundColor;
    final content = padding == null
        ? child
        : Padding(padding: padding!, child: child);
    return Theme(
      data: theme.copyWith(
        cardTheme: theme.cardTheme.copyWith(color: nestedColor),
        inputDecorationTheme: theme.inputDecorationTheme.copyWith(
          fillColor: inputFill,
        ),
        chipTheme: theme.chipTheme.copyWith(backgroundColor: chipBg),
      ),
      child: Material(
        color: surfaceColor,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(borderRadius: borderRadius),
        clipBehavior: Clip.antiAlias,
        child: content,
      ),
    );
  }
}
