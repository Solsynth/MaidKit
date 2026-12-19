import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

import 'package:maid_kit/theme.dart';

/// Which top-bar control has its panel open, if any.
///
/// The workspace row is one strip, so only one control's panel is ever open:
/// opening another closes the previous one instead of stacking sheets.
enum TopBarMenu { account, backgroundTasks }

final activeTopBarMenuProvider =
    NotifierProvider<TopBarMenuNotifier, TopBarMenu?>(TopBarMenuNotifier.new);

class TopBarMenuNotifier extends Notifier<TopBarMenu?> {
  @override
  TopBarMenu? build() => null;

  void toggle(TopBarMenu menu) {
    state = state == menu ? null : menu;
  }

  void close(TopBarMenu menu) {
    if (state == menu) state = null;
  }

  void closeAll() => state = null;
}

/// A top-bar icon button that unfolds an anchored panel beneath itself.
///
/// The panel is anchored to the button through a [CompositedTransformFollower]
/// so it stays under the control when the window resizes, unfolds from the
/// top-right corner over the workspace, and closes on outside taps or Escape.
/// The [activeTopBarMenuProvider] keeps it mutually exclusive with the strip's
/// other panel.
class TopBarPopover extends ConsumerStatefulWidget {
  const TopBarPopover({
    super.key,
    required this.menu,
    required this.buttonBuilder,
    required this.panelBuilder,
    this.maxWidth = 380,
    this.maxHeightFactor = 0.72,
  });

  final TopBarMenu menu;
  final Widget Function(BuildContext context, bool open, VoidCallback toggle)
  buttonBuilder;
  final Widget Function(BuildContext context, VoidCallback close) panelBuilder;
  final double maxWidth;
  final double maxHeightFactor;

  @override
  ConsumerState<TopBarPopover> createState() => _TopBarPopoverState();
}

class _TopBarPopoverState extends ConsumerState<TopBarPopover>
    with SingleTickerProviderStateMixin {
  final OverlayPortalController _portal = OverlayPortalController();
  final Object _tapGroup = Object();

  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 180),
    reverseDuration: const Duration(milliseconds: 130),
  );
  late final CurvedAnimation _curve = CurvedAnimation(
    parent: _controller,
    curve: Curves.easeOutCubic,
    reverseCurve: Curves.easeInCubic,
  );

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (ref.read(activeTopBarMenuProvider) == widget.menu) _show();
    });
  }

  void _show() {
    if (!mounted) return;
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    _controller.duration = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 180);
    _controller.reverseDuration = reduceMotion
        ? Duration.zero
        : const Duration(milliseconds: 130);
    if (!_portal.isShowing) _portal.show();
    if (reduceMotion) {
      _controller.value = 1;
    } else if (!_controller.isCompleted) {
      _controller.forward();
    }
  }

  void _hide() {
    if (!mounted || !_portal.isShowing) return;
    if (MediaQuery.disableAnimationsOf(context)) {
      _controller.value = 0;
      _portal.hide();
      return;
    }
    _controller.reverse().whenComplete(() {
      if (!mounted) return;
      if (_controller.isDismissed) _portal.hide();
    });
  }

  void _closeFromOutside() {
    ref.read(activeTopBarMenuProvider.notifier).close(widget.menu);
  }

  @override
  void dispose() {
    _controller.dispose();
    _curve.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    ref.listen<TopBarMenu?>(activeTopBarMenuProvider, (previous, next) {
      if (next == widget.menu) {
        _show();
      } else if (previous == widget.menu) {
        _hide();
      }
    });
    final open = ref.watch(activeTopBarMenuProvider) == widget.menu;

    return TapRegion(
      groupId: _tapGroup,
      onTapOutside: (event) {
        if (ref.read(activeTopBarMenuProvider) == widget.menu) {
          _closeFromOutside();
        }
      },
      child: OverlayPortal.overlayChildLayoutBuilder(
        controller: _portal,
        overlayChildBuilder: (overlayContext, layoutInfo) {
          if (layoutInfo.childPaintTransform.determinant() == 0) {
            return const SizedBox.shrink();
          }
          final theme = Theme.of(overlayContext);
          final scheme = theme.colorScheme;
          final overlaySize = layoutInfo.overlaySize;
          final reduceMotion = MediaQuery.disableAnimationsOf(overlayContext);
          final target = MatrixUtils.transformRect(
            layoutInfo.childPaintTransform,
            Offset.zero & layoutInfo.childSize,
          );
          final width = math.min(
            widget.maxWidth,
            math.max(240.0, overlaySize.width - 24),
          );
          final left = (target.right - width)
              .clamp(12.0, math.max(12.0, overlaySize.width - width - 12))
              .toDouble();
          final top = target.bottom + 6;
          final maxHeight = math.min(
            math.max(180.0, overlaySize.height * widget.maxHeightFactor),
            math.max(120.0, overlaySize.height - top - 12),
          );

          return Positioned.fill(
            child: Stack(
              children: [
                Positioned(
                  left: left,
                  top: top,
                  width: width,
                  child: TapRegion(
                    groupId: _tapGroup,
                    onTapOutside: (event) => _closeFromOutside(),
                    child: FadeTransition(
                      opacity: reduceMotion ? kAlwaysCompleteAnimation : _curve,
                      child: SlideTransition(
                        position: reduceMotion
                            ? const AlwaysStoppedAnimation(Offset.zero)
                            : Tween<Offset>(
                                begin: const Offset(0, -0.03),
                                end: Offset.zero,
                              ).animate(_curve),
                        child: ScaleTransition(
                          alignment: Alignment.topRight,
                          scale: reduceMotion
                              ? const AlwaysStoppedAnimation(1)
                              : Tween<double>(
                                  begin: 0.96,
                                  end: 1,
                                ).animate(_curve),
                          child: Material(
                            color: scheme.surfaceContainerHigh,
                            elevation: 10,
                            shadowColor: scheme.shadow.withValues(alpha: 0.22),
                            surfaceTintColor: Colors.transparent,
                            shape: RoundedRectangleBorder(
                              borderRadius: BorderRadius.circular(
                                MaidKitRadius.lg,
                              ),
                              side: BorderSide(
                                color: scheme.outlineVariant.withValues(
                                  alpha: 0.6,
                                ),
                              ),
                            ),
                            clipBehavior: Clip.antiAlias,
                            child: ConstrainedBox(
                              constraints: BoxConstraints(maxHeight: maxHeight),
                              child: Focus(
                                autofocus: true,
                                child: CallbackShortcuts(
                                  bindings: {
                                    const SingleActivator(
                                      LogicalKeyboardKey.escape,
                                    ): _closeFromOutside,
                                  },
                                  child: widget.panelBuilder(
                                    overlayContext,
                                    _closeFromOutside,
                                  ),
                                ),
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          );
        },
        child: widget.buttonBuilder(
          context,
          open,
          () => ref.read(activeTopBarMenuProvider.notifier).toggle(widget.menu),
        ),
      ),
    );
  }
}
