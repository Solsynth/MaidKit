import 'dart:async';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/vault_file_storage.dart';
import 'package:maid_kit/servers/vault_gate.dart';
import 'package:maid_kit/servers/vault_service.dart';

class _HangingVaultService extends VaultService {
  _HangingVaultService(super.database);

  @override
  Future<bool> hasVault() => Completer<bool>().future;
}

class _CountingVaultService extends VaultService {
  _CountingVaultService(super.database, {required this.emptyPasswordFlag});

  final bool? emptyPasswordFlag;
  int blankUnlockCalls = 0;

  @override
  Future<bool> hasVault() async => true;

  @override
  Future<bool?> hasEmptyPassword() async => emptyPasswordFlag;

  @override
  Future<bool> isBiometricUnlockEnabled() async => false;

  @override
  Future<bool> unlockWithPassword(String password) async {
    if (password.isEmpty) blankUnlockCalls++;
    return emptyPasswordFlag == true && password.isEmpty;
  }
}

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
    const channel = MethodChannel('plugins.flutter.io/path_provider');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async {
          return Directory.systemTemp.path;
        });
  });

  test('vault existence resolves for a fresh database', () async {
    final directory = await Directory.systemTemp.createTemp('vault_gate_test');
    final database = AppDatabase(filePath: '${directory.path}/vault.sqlite');
    addTearDown(() async {
      await database.close();
      await directory.delete(recursive: true);
    });

    final container = ProviderContainer(
      overrides: [databaseProvider.overrideWithValue(database)],
    );
    addTearDown(container.dispose);

    expect(await container.read(vaultExistsProvider.future), isFalse);
  });
  test(
    'vault existence reports a timeout instead of loading forever',
    () async {
      final directory = await Directory.systemTemp.createTemp(
        'vault_gate_test',
      );
      final database = AppDatabase(filePath: '${directory.path}/vault.sqlite');
      addTearDown(() async {
        await database.close();
        await directory.delete(recursive: true);
      });

      final container = ProviderContainer(
        overrides: [
          vaultServiceProvider.overrideWithValue(
            _HangingVaultService(database),
          ),
          vaultOpenTimeoutProvider.overrideWithValue(
            const Duration(milliseconds: 1),
          ),
        ],
      );
      addTearDown(container.dispose);

      final subscription = container.listen(vaultExistsProvider, (_, _) {});
      addTearDown(subscription.close);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(container.read(vaultExistsProvider), isA<AsyncError<bool>>());
    },
  );
  test(
    'external vault selection is disabled on restricted platforms',
    () async {
      if (externalVaultsSupported) return;

      final directory = await Directory.systemTemp.createTemp(
        'vault_gate_test',
      );
      final path = '${directory.path}/external.maidkit';
      await File(path).writeAsBytes(const <int>[]);
      addTearDown(() => directory.delete(recursive: true));

      final container = ProviderContainer();
      addTearDown(container.dispose);

      await expectLater(
        container.read(activeVaultFileProvider.notifier).select(path),
        throwsA(isA<FileSystemException>()),
      );
      final preferences = await SharedPreferences.getInstance();
      expect(container.read(activeVaultFileProvider), isNull);
      expect(preferences.getString('active_vault_file'), isNull);
      expect(preferences.getStringList('vault_files'), isNull);
    },
  );

  testWidgets(
    'skips blank-password unlock on startup when vault is known password-protected',
    (tester) async {
      final directory = Directory.systemTemp.createTempSync(
        'vault_gate_startup_protected',
      );
      final database = AppDatabase(filePath: '${directory.path}/vault.sqlite');
      addTearDown(() => directory.deleteSync(recursive: true));
      final vault = _CountingVaultService(database, emptyPasswordFlag: false);

      await tester.pumpWidget(
        EasyLocalization(
          supportedLocales: const [Locale('en', 'US'), Locale('zh', 'CN')],
          path: 'assets/translations',
          fallbackLocale: const Locale('en', 'US'),
          child: ProviderScope(
            overrides: [
              vaultServiceProvider.overrideWithValue(vault),
              biometricUnlockEnabledProvider.overrideWith((ref) async => false),
              cloudSyncConfigurationProvider.overrideWith((ref) async => null),
            ],
            child: const MaterialApp(
              home: VaultGate(child: Text('unlocked-workspace')),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(vault.blankUnlockCalls, 0);
      expect(find.text('unlocked-workspace'), findsNothing);
    },
  );

  testWidgets(
    'auto-unlocks on startup when vault is known unencrypted (empty password)',
    (tester) async {
      final directory = Directory.systemTemp.createTempSync(
        'vault_gate_startup_empty',
      );
      final database = AppDatabase(filePath: '${directory.path}/vault.sqlite');
      addTearDown(() => directory.deleteSync(recursive: true));
      final vault = _CountingVaultService(database, emptyPasswordFlag: true);

      await tester.pumpWidget(
        EasyLocalization(
          supportedLocales: const [Locale('en', 'US'), Locale('zh', 'CN')],
          path: 'assets/translations',
          fallbackLocale: const Locale('en', 'US'),
          child: ProviderScope(
            overrides: [
              vaultServiceProvider.overrideWithValue(vault),
              biometricUnlockEnabledProvider.overrideWith((ref) async => false),
              cloudSyncConfigurationProvider.overrideWith((ref) async => null),
            ],
            child: const MaterialApp(
              home: VaultGate(child: Text('unlocked-workspace')),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(vault.blankUnlockCalls, 1);
      expect(find.text('unlocked-workspace'), findsOneWidget);
    },
  );
}
