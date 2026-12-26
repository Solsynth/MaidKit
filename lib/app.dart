import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:material_ui/material_ui.dart' hide GlobalMaterialLocalizations;
import 'package:material_ui/material_ui.dart'
    as material_ui
    show GlobalMaterialLocalizations;
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';

import 'agent/local_mcp_server.dart';
import 'routing/app_router.dart';
import 'shared/presentation/maidkit_window_scaffold.dart';
import 'shared/presentation/window_chrome.dart';

import 'package:solsynth_express/solsynth_express.dart';

import 'servers/server_providers.dart';
import 'shared/services/analytics_service.dart';
import 'shared/services/update_preferences.dart';
import 'shared/services/widget_sync_service.dart';
import 'servers/startup_connection_bootstrap.dart';
import 'servers/tailscale_auto_connect.dart';
import 'servers/vault_gate.dart';
import 'servers/workspace_restore_bootstrap.dart';
import 'theme.dart';

final maidKitOverlayKey = GlobalKey<OverlayState>();

class MaidKitApp extends ConsumerStatefulWidget {
  const MaidKitApp({super.key});

  @override
  ConsumerState<MaidKitApp> createState() => _MaidKitAppState();
}

class _MaidKitAppState extends ConsumerState<MaidKitApp> {
  late final AppLifecycleListener _lifecycleListener;

  @override
  void initState() {
    super.initState();
    // MCP servers run as child processes. Riverpod's onDispose never fires on
    // a non-autoDispose provider, so kill them when the app actually exits;
    // otherwise npx/uvx children outlive MaidKit.
    _lifecycleListener = AppLifecycleListener(
      onDetach: () => ref.read(mcpClientManagerProvider).disposeAll(),
      onResume: _syncWidgetConfig,
    );
    // The router navigator only builds once the vault gate is unlocked, so
    // retry until a context is available (up to ~60s).
    WidgetsBinding.instance.addPostFrameCallback((_) {
      // The updater installs a downloaded desktop build; a browser tab is
      // always served by the host, so only native builds check for updates.
      if (!kIsWeb) unawaited(checkForUpdatesWhenReady());
      MaidKitAnalytics.instance.logAppOpen();
      _syncWidgetConfig();
    });
  }

  void _syncWidgetConfig() {
    unawaited(
      WidgetSyncService.instance.syncFromServices(
        cloudSync: ref.read(cloudSyncServiceProvider),
        maidCafeSettings: ref.read(maidCafeSettingsProvider),
      ),
    );
  }

  /// Runs the update check once the app navigator is ready to host the
  Future<void> checkForUpdatesWhenReady([int retry = 0]) async {
    final ctx = maidKitNavigatorKey.currentContext;
    if (ctx != null && ctx.mounted) {
      final updateChecksEnabled = await ref.read(
        maidKitUpdateChecksEnabledProvider.future,
      );
      final updateChannel = await ref.read(maidKitUpdateChannelProvider.future);
      if (!mounted || !ctx.mounted) return;
      final updateService = UpdateService(
        apiBaseUrl: kMaidKitDistributionApiBaseUrl,
        channel: updateChannel,
        productId: kMaidKitDistributionProductId,
        enabled: updateChecksEnabled,
      );

      final upgrade = await updateService.checkVersionUpgrade();
      if (upgrade.isUpgrade) {
        final release = await updateService.fetchReleaseForVersion(
          upgrade.currentVersion,
        );
        if (release != null && ctx.mounted) {
          await updateService.showWhatsNewSheet(
            ctx,
            release,
            previousVersion: upgrade.previousVersion,
          );
        }
        await updateService.saveCurrentVersion();
        return;
      } else if (upgrade.isFirstRun) {
        await updateService.saveCurrentVersion();
      }

      if (ctx.mounted) {
        await updateService.checkForUpdates(ctx);
      }
      return;
    }
    if (retry >= 120) return;
    await Future.delayed(const Duration(milliseconds: 500));
    await checkForUpdatesWhenReady(retry + 1);
  }

  @override
  void dispose() {
    _lifecycleListener.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final appRouter = ref.watch(appRouterProvider);
    final themeMode = ref.watch(themeModeProvider);
    final appSeedColor = ref.watch(appSeedColorProvider);
    ref.watch(serverMetricsRefreshSchedulerProvider);
    // Reads host statistics straight from MaidCafe daemons (no SSH), which is
    // the only statistics route a browser build has.
    ref.watch(maidCafeStatsSchedulerProvider);
    final appUiFontFamily = ref.watch(appUiFontFamilyProvider);
    // Starts the local MCP server when the user enabled it, so other agents
    // can connect right after the app launches. It serves HTTP on the loopback
    // interface and spawns MCP servers as child processes, neither of which a
    // browser can do.
    if (!kIsWeb) ref.watch(localMcpServerProvider);
    // Keeps the MaidCafe FCM push subscription alive (and subscribing on
    // sign-in) for the whole app session.
    ref.watch(maidCafePushProvider);
    IslandUIFoundation.configureOverlay(maidKitOverlayKey);
    IslandUIFoundation.configureNavigator(maidKitNavigatorKey);
    return MaterialApp.router(
      title: 'title'.tr(),
      theme: createMaidKitTheme(
        Brightness.light,
        seedColor: appSeedColor,
        fontFamily: appUiFontFamily,
      ),
      darkTheme: createMaidKitTheme(
        Brightness.dark,
        seedColor: appSeedColor,
        fontFamily: appUiFontFamily,
      ),
      themeMode: themeMode,
      localizationsDelegates: [
        ...context.localizationDelegates,
        ...material_ui.GlobalMaterialLocalizations.delegates,
        GlobalMaterialLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
      ],
      routerConfig: appRouter.config(),
      // This bridge is required while legacy Flutter widgets remain in the
      // app and in third-party dependencies.
      // ignore: deprecated_member_use
      builder: (context, child) => MaterialUiCompatibilityBridge(
        child: Consumer(
          builder: (context, ref, _) => MaidKitTitleBarHeightReporter(
            uiScale: ref.watch(appUiScaleProvider),
            child: MaidKitUiScale(
              scale: ref.watch(appUiScaleProvider),
              child: Overlay(
                key: maidKitOverlayKey,
                initialEntries: [
                  OverlayEntry(
                    builder: (context) => MaidKitWindowScaffold(
                      title: 'title'.tr(),
                      // The gate needs a Navigator for standard Material controls
                      // such as a dropdown. The app router remains below it and
                      // is only exposed once the vault unlocks.
                      child: Navigator(
                        onGenerateRoute: (settings) => MaterialPageRoute<void>(
                          settings: settings,
                          builder: (context) => VaultGate(
                            child: StartupConnectionBootstrap(
                              child: WorkspaceRestoreBootstrap(
                                child: TailscaleAutoConnect(
                                  child: child ?? const SizedBox.shrink(),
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
            ),
          ),
        ),
      ),
    );
  }
}
