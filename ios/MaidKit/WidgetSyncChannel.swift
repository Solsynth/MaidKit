import Flutter
import Foundation
import UIKit
import WidgetKit

/// Bridges MaidCafe Cloud configuration and Solarpass access tokens from
/// Flutter to the shared iOS App Group (`group.solsynth.maidkit`) so WidgetKit
/// extensions can query MaidCafe Cloud directly.
///
/// Mirrors Solian's `GroupDefaultSync.swift` + `dev.solsynth.solian/widget`
/// channel pattern.
final class WidgetSyncChannel {
    static let channelName = "dev.solsynth.maidKit/widget"
    static let appGroupId = "group.solsynth.maidkit"

    enum Keys {
        static let cloudUrl = "maidcafe_cloud_url"
        static let workspaceId = "maidcafe_cloud_workspace_id"
        static let accessToken = "maidcafe_access_token"
        static let apiBase = "maidcafe_api_base"
    }

    private static let mirroredStandardKeys: [String] = [
        Keys.cloudUrl,
        Keys.workspaceId,
    ]

    private init() {}

    static func install(binaryMessenger: FlutterBinaryMessenger) {
        let channel = FlutterMethodChannel(
            name: channelName,
            binaryMessenger: binaryMessenger
        )
        channel.setMethodCallHandler { call, result in
            switch call.method {
            case "sendCfgToAppGroup":
                let args = call.arguments as? [String: Any] ?? [:]
                sendCfgToAppGroup(args: args)
                result(nil)
            case "updateAccessToken":
                let args = call.arguments as? [String: Any] ?? [:]
                updateAccessToken(args: args)
                result(nil)
            case "clearCredentials":
                clearCredentials()
                result(nil)
            case "reloadWidgets":
                WidgetCenter.shared.reloadAllTimelines()
                result(nil)
            default:
                result(FlutterMethodNotImplemented)
            }
        }
    }

    /// Mirrors MaidCafe preference keys from `UserDefaults.standard` into the
    /// shared App Group container (checking both unprefixed `SharedPreferencesAsync`
    /// keys and legacy `flutter.`-prefixed keys).
    static func syncDefaultsFromStandard() {
        guard let shared = UserDefaults(suiteName: appGroupId) else {
            return
        }
        let standard = UserDefaults.standard
        for key in mirroredStandardKeys {
            if let value = standard.object(forKey: key)
                ?? standard.object(forKey: "flutter.\(key)")
            {
                shared.set(value, forKey: key)
            }
        }
        shared.synchronize()
    }

    private static func sendCfgToAppGroup(args: [String: Any]) {
        syncDefaultsFromStandard()
        guard let shared = UserDefaults(suiteName: appGroupId) else {
            return
        }

        if let cloudUrl = trimmedNonEmpty(args["cloudUrl"] as? String) {
            shared.set(cloudUrl, forKey: Keys.cloudUrl)
        }
        if let workspaceId = trimmedNonEmpty(args["workspaceId"] as? String) {
            shared.set(workspaceId, forKey: Keys.workspaceId)
        } else if args.keys.contains("workspaceId") {
            shared.removeObject(forKey: Keys.workspaceId)
        }
        if let accessToken = trimmedNonEmpty(args["accessToken"] as? String) {
            shared.set(accessToken, forKey: Keys.accessToken)
        } else if args.keys.contains("accessToken") {
            shared.removeObject(forKey: Keys.accessToken)
        }
        if let apiBase = trimmedNonEmpty(args["apiBase"] as? String) {
            shared.set(apiBase, forKey: Keys.apiBase)
        }

        shared.synchronize()
        WidgetCenter.shared.reloadAllTimelines()
    }

    private static func updateAccessToken(args: [String: Any]) {
        guard let shared = UserDefaults(suiteName: appGroupId) else {
            return
        }
        if let accessToken = trimmedNonEmpty(args["accessToken"] as? String) {
            shared.set(accessToken, forKey: Keys.accessToken)
        }
        if let apiBase = trimmedNonEmpty(args["apiBase"] as? String) {
            shared.set(apiBase, forKey: Keys.apiBase)
        }
        shared.synchronize()
        WidgetCenter.shared.reloadAllTimelines()
    }

    private static func clearCredentials() {
        guard let shared = UserDefaults(suiteName: appGroupId) else {
            return
        }
        shared.removeObject(forKey: Keys.accessToken)
        shared.synchronize()
        WidgetCenter.shared.reloadAllTimelines()
    }

    private static func trimmedNonEmpty(_ value: String?) -> String? {
        guard let trimmed = value?.trimmingCharacters(in: .whitespacesAndNewlines),
              !trimmed.isEmpty
        else {
            return nil
        }
        return trimmed
    }
}
