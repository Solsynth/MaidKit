import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/scheduler.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:window_manager/window_manager.dart';

import 'window_chrome.dart';

/// File name used for an optional user-provided workspace background image.
///
/// Keeping it in the application-support directory follows Island's approach
/// and avoids making a large image part of the app bundle.
const kMaidKitBackgroundImagePath = 'maidkit_app_background';
const _maidKitBackgroundImageEnabledKey = 'maidkit_background_image_enabled';
const _maidKitTransparentTerminalKey = 'maidkit_transparent_terminal';
const _maidKitWindowOpacityKey = 'maidkit_window_opacity';

final maidKitBackgroundImageProvider = FutureProvider<File?>((ref) async {
  if (kIsWeb) return null;

  final directory = await getApplicationSupportDirectory();
  final file = File('${directory.path}/$kMaidKitBackgroundImagePath');
  return file.existsSync() ? file : null;
});

final maidKitBackgroundImageEnabledProvider = FutureProvider<bool>((ref) async {
  return await SharedPreferencesAsync().getBool(
        _maidKitBackgroundImageEnabledKey,
      ) ??
      true;
});

final transparentTerminalBackgroundEnabledProvider = FutureProvider<bool>((
  ref,
) async {
  return await SharedPreferencesAsync().getBool(
        _maidKitTransparentTerminalKey,
      ) ??
      false;
});

final transparentTerminalBackgroundProvider = Provider<bool>((ref) {
  final hasImage =
      ref.watch(maidKitBackgroundImageProvider).asData?.value != null;
  final imageEnabled =
      ref.watch(maidKitBackgroundImageEnabledProvider).asData?.value ?? true;
  final preference =
      ref.watch(transparentTerminalBackgroundEnabledProvider).asData?.value ??
      false;
  return hasImage && imageEnabled && preference;
});

final maidKitWindowOpacityProvider = FutureProvider<double>((ref) async {
  return await loadMaidKitWindowOpacity();
});

Future<double> loadMaidKitWindowOpacity() async {
  final value = await SharedPreferencesAsync().getDouble(
    _maidKitWindowOpacityKey,
  );
  return (value ?? 1.0).clamp(0.4, 1.0).toDouble();
}

Future<void> setMaidKitBackgroundImageEnabled(
  WidgetRef ref,
  bool enabled,
) async {
  await SharedPreferencesAsync().setBool(
    _maidKitBackgroundImageEnabledKey,
    enabled,
  );
  ref.invalidate(maidKitBackgroundImageEnabledProvider);
}

Future<void> setTransparentTerminalBackgroundEnabled(
  WidgetRef ref,
  bool enabled,
) async {
  await SharedPreferencesAsync().setBool(
    _maidKitTransparentTerminalKey,
    enabled,
  );
  // A terminal tab can be building while this preference finishes writing.
  // Defer the notification in that case so Riverpod does not mark its scope
  // dirty during Flutter's build phase.
  if (SchedulerBinding.instance.schedulerPhase ==
      SchedulerPhase.persistentCallbacks) {
    WidgetsBinding.instance.addPostFrameCallback(
      (_) => ref.invalidate(transparentTerminalBackgroundEnabledProvider),
    );
  } else {
    ref.invalidate(transparentTerminalBackgroundEnabledProvider);
  }
}

Future<void> setMaidKitWindowOpacity(WidgetRef ref, double opacity) async {
  final value = opacity.clamp(0.4, 1.0).toDouble();
  await SharedPreferencesAsync().setDouble(_maidKitWindowOpacityKey, value);
  if (isMaidKitDesktop) {
    await windowManager.setOpacity(value);
  }
  ref.invalidate(maidKitWindowOpacityProvider);
}

Future<void> saveMaidKitBackgroundImage(WidgetRef ref, File source) async {
  // The browser has no application-support directory or File API.
  if (kIsWeb) return;
  final directory = await getApplicationSupportDirectory();
  await source.copy('${directory.path}/$kMaidKitBackgroundImagePath');
  await setMaidKitBackgroundImageEnabled(ref, true);
  ref.invalidate(maidKitBackgroundImageProvider);
}

Future<void> clearMaidKitBackgroundImage(WidgetRef ref) async {
  // The browser has no application-support directory or File API.
  if (kIsWeb) return;
  final directory = await getApplicationSupportDirectory();
  final file = File('${directory.path}/$kMaidKitBackgroundImagePath');
  if (await file.exists()) await file.delete();
  ref.invalidate(maidKitBackgroundImageProvider);
}

/// Paints the normal app surface, optionally softened by a user background.
///
/// The layer belongs inside a page scaffold rather than the root window shell,
/// so a route's safe-area and back-swipe transitions remain self-contained.
class MaidKitAppBackground extends ConsumerWidget {
  const MaidKitAppBackground({
    super.key,
    required this.child,
    required this.color,
    this.showBackgroundImage = true,
  });

  final Widget child;
  final Color color;
  final bool showBackgroundImage;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final image = ref.watch(maidKitBackgroundImageProvider).asData?.value;
    final isEnabled =
        ref.watch(maidKitBackgroundImageEnabledProvider).asData?.value ?? true;

    // The base colour is painted by a [Material] and the optional user image
    // decorates it. Painting the colour on the [DecoratedBox] instead would put
    // an opaque widget between the page and any [ListTile] inside it, which
    // hides the tile's own background and ink.
    return Material(
      color: color,
      child: DecoratedBox(
        decoration: BoxDecoration(
          image: !showBackgroundImage || !isEnabled || image == null
              ? null
              : DecorationImage(
                  image: FileImage(image),
                  fit: BoxFit.cover,
                  opacity: 0.18,
                  colorFilter: ColorFilter.mode(
                    color.withValues(alpha: 0.48),
                    BlendMode.srcOver,
                  ),
                ),
        ),
        child: child,
      ),
    );
  }
}

/// Standard page foundation for MaidKit routes.
///
/// Unlike the former window-level safe-area shell, this keeps MediaQuery
/// insets intact until the page that owns the content decides to consume them.
/// The scaffold always paints an opaque Material surface, which keeps iOS
/// gesture-back transitions from revealing a transparent route underneath.
///
/// By default the scaffold consumes the top inset when there is no [appBar].
/// Shells that host other page scaffolds can pass `topSafeArea: false` so the
/// content pages manage the top inset themselves, which keeps their surface
/// painting edge-to-edge behind the status bar.
class MaidKitAppScaffold extends StatelessWidget {
  const MaidKitAppScaffold({
    super.key,
    this.appBar,
    this.body,
    this.floatingActionButton,
    this.floatingActionButtonLocation,
    this.bottomNavigationBar,
    this.bottomSheet,
    this.drawer,
    this.endDrawer,
    this.extendBody = false,
    this.useSafeArea = true,
    this.topSafeArea = true,
    this.backgroundColor,
    this.showBackgroundImage = true,
  });

  final PreferredSizeWidget? appBar;
  final Widget? body;
  final Widget? floatingActionButton;
  final FloatingActionButtonLocation? floatingActionButtonLocation;
  final Widget? bottomNavigationBar;
  final Widget? bottomSheet;
  final Widget? drawer;
  final Widget? endDrawer;
  final bool extendBody;

  /// Master switch for the scaffold-level safe-area handling.
  final bool useSafeArea;

  /// Whether this scaffold consumes the top inset itself. Set to false for
  /// shells whose body hosts other page scaffolds, so those content pages
  /// control the top safe area.
  final bool topSafeArea;

  final Color? backgroundColor;
  final bool showBackgroundImage;

  @override
  Widget build(BuildContext context) {
    // The page paper is the theme's scaffold background: `surfaceContainerLow`
    // at the top level and inside a focused pane, or `surfaceContainerLowest`
    // inside an idle pane where `MaidKitPanel` publishes it. A page therefore
    // never paints a second off-white over the surface it was mounted on, and
    // `colorScheme.surfaceContainerLowest` remains free for recessed code wells.
    final pageColor =
        backgroundColor ?? Theme.of(context).scaffoldBackgroundColor;
    final bodyContent = body == null
        ? const SizedBox.shrink()
        : MaidKitAppBackground(
            color: pageColor,
            showBackgroundImage: showBackgroundImage,
            child: useSafeArea
                ? SafeArea(
                    top: topSafeArea && appBar == null,
                    bottom: bottomNavigationBar == null,
                    child: body!,
                  )
                : body!,
          );

    return Scaffold(
      backgroundColor: pageColor,
      appBar: appBar,
      body: bodyContent,
      floatingActionButton: floatingActionButton,
      floatingActionButtonLocation: floatingActionButtonLocation,
      bottomNavigationBar: bottomNavigationBar,
      bottomSheet: bottomSheet,
      drawer: drawer,
      endDrawer: endDrawer,
      extendBody: extendBody,
    );
  }
}
