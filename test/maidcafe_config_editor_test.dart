import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter_code_editor/flutter_code_editor.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:maid_kit/servers/maidcafe_config.dart';
import 'package:maid_kit/servers/maidcafe_config_editor.dart';
import 'package:material_ui/material_ui.dart' hide GlobalMaterialLocalizations;
import 'package:material_ui/material_ui.dart'
    as material_ui
    show GlobalMaterialLocalizations;
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  setUpAll(() async {
    SharedPreferences.setMockInitialValues({});
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
  });

  Widget shell(Widget home, {GlobalKey<NavigatorState>? navigatorKey}) =>
      EasyLocalization(
        supportedLocales: const [Locale('en', 'US')],
        path: 'assets/translations',
        fallbackLocale: const Locale('en', 'US'),
        child: MaterialApp(
          navigatorKey: navigatorKey,
          localizationsDelegates: const [
            ...material_ui.GlobalMaterialLocalizations.delegates,
            GlobalMaterialLocalizations.delegate,
            GlobalWidgetsLocalizations.delegate,
            GlobalCupertinoLocalizations.delegate,
          ],
          supportedLocales: const [Locale('en', 'US')],
          home: Scaffold(body: home),
        ),
      );

  testWidgets(
    'structured editor omits module section, supports raw action, and generates secrets',
    (tester) async {
      var rawTapped = false;
      MaidCafeDaemonConfig? saved;
      final config = MaidCafeDaemonConfig()
        ..id = 'host-1'
        ..metricsSecret = '';
      await tester.pumpWidget(
        shell(
          MaidCafeConfigEditor(
            config: config,
            busy: false,
            onSave: (draft) async => saved = draft,
            onEditRaw: () => rawTapped = true,
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('maidCafeModulesTitle'.tr()), findsNothing);
      expect(find.text('maidCafeEditRawConfig'.tr()), findsWidgets);
      expect(find.text('maidCafeCloudSecretHint'.tr()), findsOneWidget);
      expect(find.text('maidCafeGroupStorage'.tr()), findsOneWidget);
      expect(find.text('maidCafeGroupCloudGrpc'.tr()), findsOneWidget);
      await tester.tap(find.byType(ActionChip));
      expect(rawTapped, isTrue);

      // cloudSecret is cloud-issued and has no generate button; metricsSecret does.
      final generateMetrics = find.byKey(
        const ValueKey('generate-metricsSecret'),
      );
      await tester.scrollUntilVisible(
        generateMetrics,
        200,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('generate-cloudSecret')), findsNothing);
      await tester.tap(generateMetrics);
      await tester.pumpAndSettle();

      final metricsField = tester.widget<TextField>(
        find.byKey(const ValueKey('field-metricsSecret')),
      );
      expect(metricsField.controller?.text, isNotEmpty);
      expect(metricsField.obscureText, isFalse);

      await tester.tap(
        find.widgetWithText(FilledButton, 'maidCafeSaveConfigButton'.tr()),
      );
      await tester.pumpAndSettle();
      expect(saved?.metricsSecret, equals(metricsField.controller?.text));
    },
  );

  testWidgets('wide layout balances sections into two columns', (tester) async {
    tester.view.physicalSize = const Size(1400, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    await tester.pumpWidget(
      shell(
        MaidCafeConfigEditor(
          config: MaidCafeDaemonConfig()..id = 'host-1',
          busy: false,
          onSave: (_) async {},
          onEditRaw: () {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    final identity = tester.getTopLeft(find.text('maidCafeGroupIdentity'.tr()));
    final secrets = tester.getTopLeft(find.text('maidCafeGroupSecrets'.tr()));
    expect(secrets.dy, closeTo(identity.dy, 1));
    expect(secrets.dx, greaterThan(identity.dx));

    // Expanding a collapsed section must mount its text fields without
    // tripping PageStorage state reads inside EditableText.
    await tester.scrollUntilVisible(
      find.text('maidCafeGroupUploads'.tr()),
      200,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('maidCafeGroupUploads'.tr()));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(
      find.byKey(const ValueKey('field-logsUploadInterval')),
      findsOneWidget,
    );
  });

  testWidgets(
    'raw editor validates TOML before writing and applies a valid edit',
    (tester) async {
      String? applied;
      bool? restarted;
      final navigatorKey = GlobalKey<NavigatorState>();
      IslandUIFoundation.configureNavigator(navigatorKey);
      await tester.pumpWidget(
        shell(
          Builder(
            builder: (context) => Center(
              child: FilledButton(
                onPressed: () => unawaited(
                  showMaidCafeRawConfigEditor(
                    context: context,
                    location: '/etc/maidcafe/config.toml',
                    load: () async => '[daemon]\nid = "host-1"\n',
                    apply: (content, restart) async {
                      applied = content;
                      restarted = restart;
                    },
                  ),
                ),
                child: const Text('open'),
              ),
            ),
          ),
          navigatorKey: navigatorKey,
        ),
      );
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
      expect(find.text('maidCafeRawConfigTitle'.tr()), findsOneWidget);
      expect(find.byType(CodeField), findsOneWidget);

      await tester.enterText(
        find.byType(EditableText).last,
        '[daemon\nid = "broken"',
      );
      await tester.pump();
      await tester.tap(
        find.widgetWithText(FilledButton, 'maidCafeRawConfigSaveRestart'.tr()),
      );
      await tester.pumpAndSettle();
      expect(applied, isNull);
      expect(
        find.textContaining('maidCafeRawConfigInvalid'.tr(args: ['1', ''])),
        findsOneWidget,
      );

      await tester.enterText(
        find.byType(EditableText).last,
        '[daemon]\nid = "host-2"\n# keep\n',
      );
      await tester.pump();
      await tester.tap(
        find.widgetWithText(FilledButton, 'maidCafeRawConfigSaveRestart'.tr()),
      );
      await tester.pumpAndSettle();
      expect(applied, contains('host-2'));
      expect(restarted, isTrue);
    },
  );
}
