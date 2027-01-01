import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:hooks_riverpod/misc.dart' show Override;
import 'package:material_ui/material_ui.dart' hide GlobalMaterialLocalizations;
import 'package:path/path.dart' as p;

import 'package:maid_kit/theme.dart';

/// Logical size of every MaidKit screenshot.
const Size screenshotSize = Size(1440, 900);

/// Key of the [RepaintBoundary] the harness wraps around the app under test.
const ValueKey<String> screenshotBoundaryKey = ValueKey(
  'maidkit-screenshot-boundary',
);

/// Where PNGs go: the main checkout's `artifacts/screens/flutter`, even when
/// tests run from a linked worktree under `.worktrees/`.
Directory screenshotArtifactsDirectory() {
  final override = Platform.environment['MAIDKIT_SCREENSHOT_DIR'];
  if (override != null && override.trim().isNotEmpty) {
    return Directory(override)..createSync(recursive: true);
  }
  var dir = Directory.current.absolute;
  while (true) {
    if (p.basename(dir.path) == '.worktrees') {
      return Directory(p.join(dir.parent.path, 'artifacts', 'screens', 'flutter'))
        ..createSync(recursive: true);
    }
    final parent = dir.parent;
    if (parent.path == dir.path) break;
    dir = parent;
  }
  return Directory(
    p.join(Directory.current.absolute.path, 'artifacts', 'screens', 'flutter'),
  )..createSync(recursive: true);
}

/// Loads the app's bundled fonts so text and icons render as themselves rather
/// than Ahem boxes in widget tests.
Future<void> loadScreenshotFonts() async {
  final sans = FontLoader('IBM Plex Sans')
    ..addFont(
      rootBundle.load(
        'assets/fonts/sans/IBMPlexSans-VariableFont_wdth,wght.ttf',
      ),
    )
    ..addFont(
      rootBundle.load(
        'assets/fonts/sans/IBMPlexSans-Italic-VariableFont_wdth,wght.ttf',
      ),
    );
  await sans.load();

  final mono = FontLoader('IBM Plex Mono');
  for (final style in const [
    'Regular',
    'Italic',
    'Medium',
    'MediumItalic',
    'SemiBold',
    'SemiBoldItalic',
    'Bold',
    'BoldItalic',
  ]) {
    mono.addFont(
      rootBundle.load('assets/fonts/mono/IBMPlexMono-$style.ttf'),
    );
  }
  await mono.load();

  // Material Symbols ships its fonts inside the package; the package prefixes
  // the family with `packages/material_symbols_icons/` for IconData.
  for (final family in const [
    'MaterialSymbolsOutlined',
    'MaterialSymbolsRounded',
    'MaterialSymbolsSharp',
  ]) {
    final symbols = FontLoader('packages/material_symbols_icons/$family')
      ..addFont(
        rootBundle.load(
          'packages/material_symbols_icons/lib/fonts/$family.ttf',
        ),
      );
    await symbols.load();
  }

  // Framework icons (Icons.*) if any surface still uses them.
  try {
    final materialIcons = FontLoader('MaterialIcons')
      ..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'));
    await materialIcons.load();
  } on FlutterError {
    // The framework icon font is optional; Symbols covers the app.
  }
}

/// Pumps a themed, localized MaidKit surface at [screenshotSize] inside the
/// harness' [RepaintBoundary]. Pass either [home] or [routerConfig].
Future<ProviderContainer> pumpScreenshot(
  WidgetTester tester, {
  Widget? home,
  RouterConfig<Object>? routerConfig,
  List<Override> overrides = const [],
  Brightness brightness = Brightness.light,
}) async {
  assert((home == null) != (routerConfig == null));
  tester.view.physicalSize = screenshotSize;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  EditableText.debugDeterministicCursor = true;
  addTearDown(() => EditableText.debugDeterministicCursor = false);

  final theme = createMaidKitTheme(brightness);
  const supportedLocales = [Locale('en', 'US'), Locale('zh', 'CN')];
  const delegates = <LocalizationsDelegate<dynamic>>[
    // ignore: deprecated_member_use
    GlobalMaterialLocalizations.delegate,
    GlobalWidgetsLocalizations.delegate,
    // ignore: deprecated_member_use
    GlobalCupertinoLocalizations.delegate,
  ];
  final Widget app = routerConfig != null
      ? MaterialApp.router(
          debugShowCheckedModeBanner: false,
          theme: theme,
          locale: const Locale('en', 'US'),
          supportedLocales: supportedLocales,
          localizationsDelegates: delegates,
          routerConfig: routerConfig,
        )
      : MaterialApp(
          debugShowCheckedModeBanner: false,
          theme: theme,
          locale: const Locale('en', 'US'),
          supportedLocales: supportedLocales,
          localizationsDelegates: delegates,
          home: home,
        );

  await tester.pumpWidget(
    EasyLocalization(
      supportedLocales: const [Locale('en', 'US')],
      path: 'assets/translations',
      fallbackLocale: const Locale('en', 'US'),
      useFallbackTranslations: true,
      child: ProviderScope(
        overrides: overrides,
        child: RepaintBoundary(key: screenshotBoundaryKey, child: app),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return ProviderScope.containerOf(tester.element(find.byType(MaterialApp)));
}

/// Facts about one written PNG, verified by [captureScreenshot].
class Screenshot {
  const Screenshot({
    required this.name,
    required this.path,
    required this.width,
    required this.height,
    required this.byteLength,
    required this.uniqueColors,
    required this.luminanceSpread,
  });

  final String name;
  final String path;
  final int width;
  final int height;
  final int byteLength;
  final int uniqueColors;
  final int luminanceSpread;
}

/// Renders the harness' [RepaintBoundary] to a 1440x900 PNG in the artifacts
/// folder and verifies it exists, has the right header dimensions, and carries
/// real pixel variance (not a blank or single-colour frame).
Future<Screenshot> captureScreenshot(
  WidgetTester tester,
  String name,
) async {
  await tester.pump();
  final shot = await tester.runAsync(() async {
    final boundary = tester.renderObject<RenderRepaintBoundary>(
      find.byKey(screenshotBoundaryKey),
    );
    final image = await boundary.toImage(pixelRatio: 1.0);
    try {
      final raw = await image.toByteData(format: ui.ImageByteFormat.rawRgba);
      final png = await image.toByteData(format: ui.ImageByteFormat.png);
      if (raw == null || png == null) {
        throw StateError('Could not read pixels for $name');
      }
      final rgba = raw.buffer.asUint8List(
        raw.offsetInBytes,
        raw.lengthInBytes,
      );
      final colors = <int>{};
      var minLuminance = 255;
      var maxLuminance = 0;
      // Sample every fifth pixel: plenty to tell a drawn screen from a flat
      // one without walking all 1.3M pixels.
      for (var i = 0; i + 2 < rgba.length; i += 4 * 5) {
        final r = rgba[i];
        final g = rgba[i + 1];
        final b = rgba[i + 2];
        colors.add((r << 16) | (g << 8) | b);
        final luminance = (r * 299 + g * 587 + b * 114) ~/ 1000;
        if (luminance < minLuminance) minLuminance = luminance;
        if (luminance > maxLuminance) maxLuminance = luminance;
      }
      final bytes = png.buffer.asUint8List(
        png.offsetInBytes,
        png.lengthInBytes,
      );
      final file = File(
        p.join(screenshotArtifactsDirectory().path, '$name.png'),
      );
      file.writeAsBytesSync(bytes, flush: true);
      return Screenshot(
        name: name,
        path: file.path,
        width: image.width,
        height: image.height,
        byteLength: bytes.length,
        uniqueColors: colors.length,
        luminanceSpread: maxLuminance - minLuminance,
      );
    } finally {
      image.dispose();
    }
  });
  if (shot == null) {
    throw StateError('Screenshot capture for $name did not complete');
  }

  final pngBytes = File(shot.path).readAsBytesSync();
  expect(pngBytes.length, greaterThan(4096), reason: '$name.png is tiny');
  expect(
    pngBytes.sublist(0, 8),
    [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A],
    reason: '$name.png is not a PNG',
  );
  final header = ByteData.sublistView(Uint8List.fromList(pngBytes.sublist(16, 24)));
  expect(header.getUint32(0, Endian.big), screenshotSize.width.toInt());
  expect(header.getUint32(4, Endian.big), screenshotSize.height.toInt());
  expect(shot.width, screenshotSize.width.toInt());
  expect(shot.height, screenshotSize.height.toInt());
  expect(shot.byteLength, pngBytes.length);
  expect(
    shot.uniqueColors,
    greaterThan(48),
    reason: '$name.png looks flat or blank',
  );
  expect(
    shot.luminanceSpread,
    greaterThan(24),
    reason: '$name.png has no visible contrast',
  );
  return shot;
}
