import 'dart:convert';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
// ignore: implementation_imports
import 'package:easy_localization/src/localization.dart' as ez;
// ignore: implementation_imports
import 'package:easy_localization/src/translations.dart' as ez_tr;
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:maid_kit/agent/maidagent/maidagent_draft_view.dart';
import 'package:maid_kit/agent/maidagent/maidagent_models.dart';
import 'package:maid_kit/agent/maidagent/maidagent_workspaces.dart';
import 'package:maid_kit/theme.dart';

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
    final enMap = jsonDecode(
      File('assets/translations/en-US.json').readAsStringSync(),
    ) as Map<String, dynamic>;
    ez.Localization.load(
      const Locale('en', 'US'),
      translations: ez_tr.Translations(enMap),
      ignorePluralRules: false,
    );
  });

  testWidgets('draft workspace menu untracks folders', (tester) async {
    const workspace = MaidAgentWorkspace(
      id: 'ws-1',
      hostKey: 'local',
      path: '/tmp/my-app',
      name: 'my-app',
    );
    final removed = <String>[];
    MaidAgentDraft? changed;
    final draft = MaidAgentDraft(
      id: 'draft-1',
      hostKey: 'local',
      hostName: 'This device',
      workspaceId: workspace.id,
      cwd: workspace.path,
      createdAt: DateTime.utc(2026),
    );

    await tester.pumpWidget(
      MaterialApp(
        theme: createMaidKitTheme(Brightness.light),
        home: Scaffold(
          body: MaidAgentDraftView(
            draft: draft,
            hostWorkspaces: const [workspace],
            narrow: false,
            launching: false,
            capabilities: null,
            probingCapabilities: false,
            onRefreshCapabilities: () {},
            onBack: () {},
            onDiscard: () {},
            onChanged: (next) => changed = next,
            onAddWorkspace: () {},
            onRemoveWorkspace: removed.add,
            onSubmit: (_) {},
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('my-app'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Untrack folder'));
    await tester.pumpAndSettle();

    expect(removed, ['ws-1']);
    expect(changed?.workspaceId, isNull);
    expect(changed?.cwd, workspace.path);
  });
}
