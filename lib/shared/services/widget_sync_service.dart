import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../servers/cloud_sync_service.dart';
import '../../servers/maidcafe_preferences.dart';

/// Bridges MaidCafe Cloud configuration and credentials to the native iOS
/// App Group (`group.solsynth.maidkit`) so WidgetKit extensions can fetch
/// live server stats.
///
/// Mirrors Solian's `WidgetSyncService` (`dev.solsynth.solian/widget`),
/// extended to pass the Solarpass access token directly since MaidKit stores
/// OAuth sessions in secure storage rather than `UserDefaults`.
class WidgetSyncService {
  WidgetSyncService._();

  static final instance = WidgetSyncService._();
  static const _channel = MethodChannel('dev.solsynth.maidKit/widget');

  bool get _isSupported =>
      !kIsWeb && defaultTargetPlatform == TargetPlatform.iOS;

  /// Pushes the current MaidCafe Cloud endpoint, workspace ID, and optional
  /// Solarpass access token to the shared iOS App Group and reloads WidgetKit
  /// timelines.
  Future<void> sendCfgToAppGroup({
    String? cloudUrl,
    String? workspaceId,
    String? accessToken,
    String apiBase = CloudSyncService.apiBase,
  }) async {
    if (!_isSupported) return;
    try {
      await _channel.invokeMethod<void>('sendCfgToAppGroup', {
        'cloudUrl': cloudUrl,
        'workspaceId': workspaceId,
        'accessToken': accessToken,
        'apiBase': apiBase,
      });
    } catch (error) {
      debugPrint('[WidgetSync] Failed to sync config to App Group: $error');
    }
  }

  /// Updates only the access token in the shared App Group without overwriting
  /// the stored cloud URL or workspace ID.
  Future<void> updateAccessToken(String accessToken) async {
    if (!_isSupported) return;
    try {
      await _channel.invokeMethod<void>('updateAccessToken', {
        'accessToken': accessToken,
        'apiBase': CloudSyncService.apiBase,
      });
    } catch (error) {
      debugPrint('[WidgetSync] Failed to sync access token: $error');
    }
  }

  /// Removes the cached access token from the shared App Group on sign-out and
  /// reloads WidgetKit timelines so widgets reflect the signed-out state.
  Future<void> clearCredentials() async {
    if (!_isSupported) return;
    try {
      await _channel.invokeMethod<void>('clearCredentials');
    } catch (error) {
      debugPrint('[WidgetSync] Failed to clear App Group credentials: $error');
    }
  }

  /// Triggers an immediate WidgetKit timeline reload on iOS.
  Future<void> reloadWidgets() async {
    if (!_isSupported) return;
    try {
      await _channel.invokeMethod<void>('reloadWidgets');
    } catch (error) {
      debugPrint('[WidgetSync] Failed to reload widgets: $error');
    }
  }

  /// Reads the current MaidCafe settings and Solarpass token and pushes them
  /// to the iOS App Group. If no workspace has been explicitly selected yet,
  /// falls back to the account's first workspace (matching `MaidCafeCloudPage`).
  Future<void> syncFromServices({
    required CloudSyncService cloudSync,
    required MaidCafeSettings maidCafeSettings,
  }) async {
    if (!_isSupported) return;
    try {
      final token = await cloudSync.accessToken();
      var workspaceId = maidCafeSettings.workspaceId;
      if ((workspaceId == null || workspaceId.isEmpty) &&
          token != null &&
          token.isNotEmpty) {
        try {
          final workspaces = await cloudSync.listWorkspaces();
          workspaceId = workspaces.firstOrNull?.id;
        } catch (_) {
          // Best-effort; the widget extension can also resolve workspaces on
          // demand if needed.
        }
      }
      await sendCfgToAppGroup(
        cloudUrl: maidCafeSettings.cloudUrl,
        workspaceId: workspaceId,
        accessToken: token,
      );
    } catch (error) {
      debugPrint('[WidgetSync] Failed to collect MaidCafe config: $error');
    }
  }
}
