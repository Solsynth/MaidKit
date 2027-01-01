import 'dart:convert';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:easy_localization/easy_localization.dart';
// ignore: implementation_imports
import 'package:easy_localization/src/localization.dart' as ez;
// ignore: implementation_imports
import 'package:easy_localization/src/translations.dart' as ez_tr;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/misc.dart' show Override;
// ignore: depend_on_referenced_packages
import 'package:irondash_message_channel/irondash_message_channel.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:shared_preferences_platform_interface/in_memory_shared_preferences_async.dart';
import 'package:shared_preferences_platform_interface/shared_preferences_async_platform_interface.dart';

import 'package:maid_kit/agent/agent_selection.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/routing/app_router.dart';
import 'package:maid_kit/servers/cloud_sync_service.dart';
import 'package:maid_kit/servers/crontab_tab.dart';
import 'package:maid_kit/servers/file_management_tab.dart';
import 'package:maid_kit/servers/firewall_tab.dart';
import 'package:maid_kit/servers/maidcafe_metoer.dart';
import 'package:maid_kit/servers/maidcafe_service.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/systemd_tab.dart';
import 'package:maid_kit/servers/tabs_screen.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/snippets/snippet_repository.dart';
import 'package:maid_kit/theme.dart';
// ignore: depend_on_referenced_packages, implementation_imports
import 'package:super_native_extensions/src/native/context.dart' as sne;

import 'support/screenshot_fixtures.dart';
import 'support/screenshot_harness.dart';

class _StubAgentSelectionNotifier extends AgentSelectionNotifier {
  @override
  Future<AgentSelectionSettings> build() async => InMemoryAgentSelectionSettings(
    providerId: sampleAgentProvider.id,
    modelId: sampleAgentModels.first.id,
  );
}

/// Overrides shared by the full-app (router) screenshots.
List<Override> _appOverrides() => [
  serversProvider.overrideWith((ref) => Stream.value(sampleServers)),
  savedCredentialsProvider.overrideWith(
    (ref) => Stream.value(sampleCredentials),
  ),
  scriptSnippetsProvider.overrideWith((ref) => Stream.value(sampleSnippets)),
  cloudUserProvider.overrideWith((ref) async => null),
  cloudWorkspacesProvider.overrideWith(
    (ref) async => const <CloudWorkspace>[],
  ),
  maidCafeDaemonsProvider.overrideWith(
    (ref, workspaceId) async => const <MaidCafeDaemon>[],
  ),
  maidCafeNotificationTopicsProvider.overrideWith(
    (ref, workspaceId) async => const <MaidCafeNotificationTopic>[],
  ),
  maidCafeNotificationPreferencesProvider.overrideWith(
    (ref, workspaceId) async => const <MaidCafeNotificationPreference>[],
  ),
  maidCafeMetoerNotificationsProvider.overrideWith(
    (ref) async => const <MaidCafeMetoerNotification>[],
  ),
  maidCafeMetoerUnreadCountProvider.overrideWith((ref) async => 0),
  maidCafeMetoerSubscriptionsProvider.overrideWith(
    (ref) async => const <MaidCafeMetoerPushSubscription>[],
  ),
  maidCafeCredentialsProvider.overrideWith(
    (ref) async => const <MaidCafeCredential>[],
  ),
  biometricUnlockEnabledProvider.overrideWith((ref) async => false),
];

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    SharedPreferencesAsyncPlatform.instance =
        InMemorySharedPreferencesAsync.empty();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          const MethodChannel('plugins.flutter.io/path_provider'),
          (call) async => Directory.systemTemp.path,
        );
    // super_context_menu (mounted by the dashboard's server cards) asks for
    // device info and a native engine handle when its menu context boots.
    // Neither plugin exists in the headless tester, so answer them here.
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          const MethodChannel('dev.fluttercommunity.plus/device_info'),
          (call) async => const <String, Object?>{
            'computerName': 'MaidKit',
            'hostName': 'localhost',
            'arch': 'arm64',
            'model': 'Mac',
            'modelName': 'Mac',
            'kernelVersion': 'Darwin',
            'osRelease': '24.0.0',
            'majorVersion': 15,
            'minorVersion': 0,
            'patchVersion': 0,
            'activeCPUs': 8,
            'memorySize': 17179869184,
            'cpuFrequency': 0,
            'systemGUID': '00000000-0000-0000-0000-000000000000',
          },
        );
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          const MethodChannel('dev.irondash.engine_context'),
          (call) async => call.method == 'getEngineHandle' ? 0 : null,
        );
    // super_native_extensions talks to its Rust side over irondash channels
    // that do not exist in flutter_test; route them to an in-memory mock.
    final nativeContext = MockMessageChannelContext();
    for (final channel in const [
      'DragManager',
      'DropManager',
      'MenuManager',
      'HotKeyManager',
      'DataProviderManager',
    ]) {
      nativeContext.registerMockMethodCallHandler(channel, (call) async => null);
    }
    sne.setContextOverride(nativeContext);
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
    EasyLocalization.logger.enableLevels = [];
    // Prime the singleton so `.plural()` works outside a Localizations scope,
    // matching the app's startup and the other workspace tests.
    final enMap =
        jsonDecode(File('assets/translations/en-US.json').readAsStringSync())
            as Map<String, dynamic>;
    ez.Localization.load(
      const Locale('en', 'US'),
      translations: ez_tr.Translations(enMap),
      ignorePluralRules: false,
    );
    await loadScreenshotFonts();
  });

  test('bundled fonts are loaded with real metrics', () {
    double widthOf(String text, String family) {
      final painter = TextPainter(
        text: TextSpan(
          text: text,
          style: TextStyle(fontFamily: family, fontSize: 16),
        ),
        textDirection: ui.TextDirection.ltr,
      )..layout();
      final width = painter.width;
      painter.dispose();
      return width;
    }

    final narrow = widthOf('iiiiiii', MaidKitFonts.sans);
    final wide = widthOf('WWWWWWW', MaidKitFonts.sans);
    // Ahem paints every glyph as a square em box, making these equal.
    expect(narrow, isNot(closeTo(wide, 0.5)));
    expect(wide, greaterThan(narrow));
    expect(widthOf('MaidKit', MaidKitFonts.mono), greaterThan(0));
  });

  testWidgets('renders the agent workspace with a conversation', (tester) async {
    final container = await pumpScreenshot(
      tester,
      home: const SessionsWorkspace(),
      overrides: [
        cloudUserProvider.overrideWith((ref) async => null),
        serversProvider.overrideWith((ref) => Stream.value(sampleServers)),
        mcpServersProvider.overrideWith(
          (ref) => Stream.value(const <McpServer>[]),
        ),
        agentProvidersProvider.overrideWith(
          (ref) => Stream.value([sampleAgentProvider]),
        ),
        agentProviderModelsProvider.overrideWith(
          (ref, providerId) => Stream.value(
            providerId == sampleAgentProvider.id
                ? sampleAgentModels
                : const <AgentProviderModel>[],
          ),
        ),
        agentConversationsProvider.overrideWith(
          (ref) => Stream.value([sampleConversation]),
        ),
        conversationStoreProvider.overrideWithValue(
          ScreenshotConversationStore([sampleConversation]),
        ),
        scriptSnippetsProvider.overrideWith(
          (ref) => Stream.value(const <ScriptSnippet>[]),
        ),
        agentSkillsProvider.overrideWith(
          (ref) => Stream.value(const <AgentSkill>[]),
        ),
        agentSelectionProvider.overrideWith(
          () => _StubAgentSelectionNotifier(),
        ),
      ],
    );

    final notifier = container.read(terminalTabsProvider.notifier);
    notifier.openAgentChat();
    await tester.pumpAndSettle();

    // Open conversation history and load the saved thread, so the chat shows
    // real messages plus the composer.
    await tester.tap(find.byIcon(Symbols.history).first);
    await tester.pumpAndSettle();
    await tester.tap(find.text(sampleConversation.title));
    await tester.pumpAndSettle();

    expect(find.text('agentEmptyTitle'.tr()), findsNothing);
    final prompt = find.byType(TextField);
    expect(prompt, findsOneWidget);
    await tester.enterText(
      prompt,
      'Go ahead and restart it, then verify the health check.',
    );
    await tester.pump();
    FocusManager.instance.primaryFocus?.unfocus();
    await tester.pumpAndSettle();

    await captureScreenshot(tester, 'agent_workspace');
  });

  testWidgets('renders the file management tab', (tester) async {
    await pumpScreenshot(
      tester,
      home: Scaffold(
        body: FileManagementTabView(
          tab: const FileManagementTab(
            id: 'fm-screenshot',
            serverId: 1,
            serverName: 'prod-01',
            initialPath: '/home/deploy',
          ),
          fileClientFactory: (_) async =>
              ScreenshotRemoteFileClient(sampleSftpTree()),
        ),
      ),
      overrides: [
        serversProvider.overrideWith((ref) => Stream.value(sampleServers)),
      ],
    );

    expect(find.text('deploy.sh'), findsOneWidget);
    expect(find.text('nginx.conf'), findsOneWidget);
    await captureScreenshot(tester, 'file_management');
  });

  testWidgets('renders the systemd services tab', (tester) async {
    final session = ScreenshotMaidCafeSession();
    await pumpScreenshot(
      tester,
      home: Scaffold(
        body: SystemdTab(
          server: sampleServer,
          connected: true,
          connectionError: null,
          onConnect: () async {},
        ),
      ),
      overrides: [
        maidCafeSessionRegistryProvider.overrideWithValue(
          ScreenshotMaidCafeRegistry(session),
        ),
        connectionManagerProvider.overrideWithValue(
          ScreenshotConnectionManager(),
        ),
        serversProvider.overrideWith((ref) => Stream.value(sampleServers)),
      ],
    );

    expect(find.text('nginx.service'), findsOneWidget);
    await captureScreenshot(tester, 'systemd_tab');
  });

  testWidgets('renders the firewall tab', (tester) async {
    await pumpScreenshot(
      tester,
      home: Scaffold(
        body: FirewallTab(
          server: sampleServer,
          connected: true,
          connectionError: null,
          onConnect: () async {},
        ),
      ),
      overrides: [
        connectionManagerProvider.overrideWithValue(
          ScreenshotConnectionManager(firewallStatus: sampleFirewallStatus),
        ),
        maidCafeSessionRegistryProvider.overrideWithValue(
          ScreenshotMaidCafeRegistry(null),
        ),
        serversProvider.overrideWith((ref) => Stream.value(sampleServers)),
        cloudUserProvider.overrideWith((ref) async => null),
      ],
    );

    expect(find.text('UFW'), findsOneWidget);
    expect(find.text('443/tcp ALLOW IN Anywhere'), findsOneWidget);
    await captureScreenshot(tester, 'firewall_tab');
  });

  testWidgets('renders the crontab tab', (tester) async {
    await pumpScreenshot(
      tester,
      home: Scaffold(
        body: CrontabTab(
          server: sampleServer,
          connected: true,
          connectionError: null,
          onConnect: () async {},
        ),
      ),
      overrides: [
        connectionManagerProvider.overrideWithValue(
          ScreenshotConnectionManager(crontabDocument: sampleCrontab),
        ),
      ],
    );

    expect(find.textContaining('backup-db.sh'), findsOneWidget);
    await captureScreenshot(tester, 'crontab_tab');
  });

  testWidgets('renders the agent settings category', (tester) async {
    final router = AppRouter();
    addTearDown(router.dispose);
    final container = await pumpScreenshot(
      tester,
      routerConfig: router.config(),
      overrides: _appOverrides(),
    );

    container.read(terminalTabsProvider.notifier).openSettings();
    await tester.pumpAndSettle();
    await tester.tap(find.text('settingsAgent'.tr()).first);
    await tester.pumpAndSettle();

    expect(find.text('settingsAgentRunPolicy'.tr()), findsOneWidget);
    await captureScreenshot(tester, 'settings_agent');
  });

  testWidgets('renders the assets snippets page', (tester) async {
    final router = AppRouter();
    addTearDown(router.dispose);
    final container = await pumpScreenshot(
      tester,
      routerConfig: router.config(),
      overrides: _appOverrides(),
    );

    container
        .read(terminalTabsProvider.notifier)
        .openAssets(section: AssetsSection.snippets);
    await tester.pumpAndSettle();

    expect(find.text('Restart nginx safely'), findsOneWidget);
    await captureScreenshot(tester, 'assets_snippets');
  });

  testWidgets('renders the assets credentials page', (tester) async {
    final router = AppRouter();
    addTearDown(router.dispose);
    final container = await pumpScreenshot(
      tester,
      routerConfig: router.config(),
      overrides: _appOverrides(),
    );

    container
        .read(terminalTabsProvider.notifier)
        .openAssets(section: AssetsSection.credentials);
    await tester.pumpAndSettle();

    expect(find.text('prod-deploy key'), findsOneWidget);
    await captureScreenshot(tester, 'assets_credentials');
  });
}
