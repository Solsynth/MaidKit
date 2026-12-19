import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:maid_kit/shared/presentation/background_tasks_button.dart';
import 'package:maid_kit/shared/presentation/deploy_terminal.dart';
import 'package:maid_kit/shared/presentation/task_progress.dart';
import 'package:maid_kit/theme.dart';

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
  });

  Future<void> pumpButton(WidgetTester tester, ProviderContainer container) {
    return tester.pumpWidget(
      EasyLocalization(
        supportedLocales: const [Locale('en', 'US')],
        path: 'assets/translations',
        fallbackLocale: const Locale('en', 'US'),
        useFallbackTranslations: true,
        child: UncontrolledProviderScope(
          container: container,
          child: MaterialApp(
            theme: createMaidKitTheme(Brightness.light),
            home: const Scaffold(
              body: Align(
                alignment: Alignment.topRight,
                child: BackgroundTasksButton(),
              ),
            ),
          ),
        ),
      ),
    );
  }

  testWidgets(
    'the control is hidden while idle and the panel opens with animation',
    (tester) async {
      final container = ProviderContainer();
      final gate = Completer<void>();
      addTearDown(() {
        if (!gate.isCompleted) gate.complete();
        container.dispose();
      });

      await pumpButton(tester, container);
      await tester.pump();
      expect(find.byType(IconButton), findsNothing);
      expect(tester.getSize(find.byType(BackgroundTasksButton)).width, 0);

      container
          .read(taskProgressProvider.notifier)
          .run(
            AppTaskRequest(
              title: 'Upload build.tar.gz',
              totalBytes: 1000,
              action: (control, report) async {
                report(400);
                await gate.future;
              },
            ),
          );
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byType(IconButton), findsOneWidget);
      expect(tester.getSize(find.byType(BackgroundTasksButton)).width, 40);

      await tester.tap(find.byType(BackgroundTasksButton));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 60));

      final fades = tester
          .widgetList<FadeTransition>(find.byType(FadeTransition))
          .map((fade) => fade.opacity.value);
      expect(
        fades.any((value) => value > 0 && value < 1),
        isTrue,
        reason: 'the panel unfolds instead of snapping open',
      );

      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('taskProgressButton'.tr()), findsOneWidget);
      expect(find.text('Upload build.tar.gz'), findsOneWidget);
    },
  );

  testWidgets('the panel lists transfers and scripts with their controls', (
    tester,
  ) async {
    final container = ProviderContainer();
    final gate = Completer<void>();
    addTearDown(() {
      if (!gate.isCompleted) gate.complete();
      container.dispose();
    });

    var scriptTerminated = false;
    container
        .read(taskProgressProvider.notifier)
        .run(
          AppTaskRequest(
            title: 'Upload build.tar.gz',
            totalBytes: 1000,
            action: (control, report) async {
              report(400);
              await gate.future;
            },
          ),
        );
    container
        .read(deploySessionsProvider.notifier)
        .start(
          title: 'Install nginx',
          subtitle: 'web-1',
          command: 'apt install nginx',
          onCancel: () => scriptTerminated = true,
        );

    await pumpButton(tester, container);
    await tester.pump();

    expect(
      find.byTooltip('taskProgressActiveTooltip'.tr(args: ['2'])),
      findsOneWidget,
    );

    await tester.tap(find.byType(BackgroundTasksButton));
    await tester.pump(const Duration(milliseconds: 360));

    expect(find.text('Upload build.tar.gz'), findsOneWidget);
    expect(find.text('Install nginx'), findsOneWidget);
    expect(find.text('taskProgressTransfers'.tr()), findsOneWidget);
    expect(find.text('taskProgressScripts'.tr()), findsOneWidget);
    expect(
      find.text('taskProgressActiveCount'.tr(args: ['2'])),
      findsOneWidget,
    );
    expect(find.byTooltip('taskProgressPause'.tr()), findsOneWidget);
    expect(find.byTooltip('taskProgressCancel'.tr()), findsOneWidget);
    expect(find.byTooltip('deployTerminate'.tr()), findsOneWidget);
    expect(find.byTooltip('taskProgressOpenLog'.tr()), findsOneWidget);

    // Tooltips opened from inside the panel must not trip over the panel's
    // overlay positioning.
    final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    addTearDown(mouse.removePointer);
    await mouse.addPointer();
    await mouse.moveTo(tester.getCenter(find.text('Install nginx')));
    await tester.pump(const Duration(milliseconds: 700));
    expect(tester.takeException(), isNull);
    expect(find.text('taskProgressOpenLog'.tr()), findsOneWidget);
    await mouse.moveTo(const Offset(1, 1));
    await tester.pump(const Duration(milliseconds: 200));

    await tester.tap(find.byTooltip('deployTerminate'.tr()));
    await tester.pump(const Duration(milliseconds: 300));
    expect(scriptTerminated, isTrue);
    expect(find.text('Install nginx'), findsNothing);
    expect(find.text('Upload build.tar.gz'), findsOneWidget);

    await tester.tap(find.byTooltip('taskProgressCancel'.tr()));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    // The last active task settled: the control and its open panel hide.
    expect(find.byType(IconButton), findsNothing);
    expect(find.text('Upload build.tar.gz'), findsNothing);
    expect(tester.getSize(find.byType(BackgroundTasksButton)).width, 0);

    // Let the settled transfer's removal timer fire before the test ends.
    await tester.pump(const Duration(seconds: 4));
  });
}
