import Foundation
import SwiftUI

enum MaidCafeWidgetConstants {
    static let appGroupId = "group.solsynth.maidkit"
    static let cloudUrlKey = "maidcafe_cloud_url"
    static let workspaceIdKey = "maidcafe_cloud_workspace_id"
    static let accessTokenKey = "maidcafe_access_token"
    static let apiBaseKey = "maidcafe_api_base"

    static let defaultCloudUrl = "https://mkc.solsynth.dev"
    static let defaultApiBase = "https://api.solian.app"
    static let deepLinkUrl = URL(string: "maidkit://cloud")!
}

enum MaidCafeWidgetError: Error, LocalizedError {
    case missingCredentials
    case missingWorkspace
    case invalidURL
    case invalidResponse
    case unauthorized
    case httpError(Int)
    case decodingError

    var errorDescription: String? {
        switch self {
        case .missingCredentials:
            return "Open MaidKit to sign in to MaidCafe Cloud."
        case .missingWorkspace:
            return "Select a workspace in MaidCafe Cloud."
        case .invalidURL:
            return "Invalid MaidCafe Cloud URL."
        case .invalidResponse:
            return "Server returned an invalid response."
        case .unauthorized:
            return "Session expired. Open MaidKit to refresh."
        case .httpError(let code):
            return "MaidCafe Cloud error (\(code))."
        case .decodingError:
            return "Failed to read MaidCafe Cloud data."
        }
    }
}

// MARK: - Wire DTOs

struct MaidCafeWorkspaceDTO: Codable {
    let id: String
    let slug: String?
    let name: String?
}

struct MaidCafeDaemonDTO: Codable, Identifiable, Hashable {
    let id: String
    let name: String
    let enabled: Bool
    let lastSeenAt: String?
    let disconnectedAt: String?
    let createdAt: String?
    let updatedAt: String?
    let hostId: String?
    let terminalRelayEnabled: Bool?

    enum CodingKeys: String, CodingKey {
        case id, name, enabled
        case lastSeenAt = "last_seen_at"
        case disconnectedAt = "disconnected_at"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
        case hostId = "host_id"
        case terminalRelayEnabled = "terminal_relay_enabled"
    }

    var isOnline: Bool {
        enabled && (disconnectedAt == nil || disconnectedAt?.isEmpty == true)
    }

    var isDisconnected: Bool {
        enabled && disconnectedAt != nil && !(disconnectedAt?.isEmpty ?? true)
    }

    var statusLabel: String {
        if !enabled { return "Disabled" }
        return isDisconnected ? "Offline" : "Online"
    }

    var statusColor: Color {
        guard enabled, !isDisconnected else { return .secondary }
        return .maidCafeAccent
    }

    var parsedLastSeen: Date? {
        MaidCafeDateParser.parse(lastSeenAt)
    }
}

struct MaidCafeMetricDTO: Codable, Identifiable {
    let id: String
    let daemonId: String
    let sentAt: String
    let receivedAt: String
    let uptimeSeconds: Int
    let processMemoryBytes: Int
    let cpuPercent: Double
    let cpuCount: Int?
    let load1: Double?
    let load5: Double?
    let load15: Double?
    let memoryUsedPercent: Double
    let memoryUsedBytes: Int
    let memoryTotalBytes: Int
    let swapTotalKb: Int?
    let swapFreeKb: Int?
    let diskTotalKb: Int?
    let diskAvailableKb: Int?
    let netRxBytes: Int?
    let netTxBytes: Int?
    let webhookExecutions: Int?
    let webhookFailures: Int?

    enum CodingKeys: String, CodingKey {
        case id
        case daemonId = "daemon_id"
        case sentAt = "sent_at"
        case receivedAt = "received_at"
        case uptimeSeconds = "uptime_seconds"
        case processMemoryBytes = "process_memory_bytes"
        case cpuPercent = "cpu_percent"
        case cpuCount = "cpu_count"
        case load1, load5, load15
        case memoryUsedPercent = "memory_used_percent"
        case memoryUsedBytes = "memory_used_bytes"
        case memoryTotalBytes = "memory_total_bytes"
        case swapTotalKb = "swap_total_kb"
        case swapFreeKb = "swap_free_kb"
        case diskTotalKb = "disk_total_kb"
        case diskAvailableKb = "disk_available_kb"
        case netRxBytes = "net_rx_bytes"
        case netTxBytes = "net_tx_bytes"
        case webhookExecutions = "webhook_executions"
        case webhookFailures = "webhook_failures"
    }

    var diskUsedPercent: Double? {
        guard let total = diskTotalKb, total > 0, let avail = diskAvailableKb else {
            return nil
        }
        let used = max(0, total - avail)
        return (Double(used) / Double(total)) * 100.0
    }
}

struct MaidCafeHealthDTO: Codable {
    let daemonId: String?
    let score: Int?
    let status: String?
    let evaluatedAt: String?
    let receivedAt: String?
    let stale: Bool?

    enum CodingKeys: String, CodingKey {
        case daemonId = "daemon_id"
        case score, status, stale
        case evaluatedAt = "evaluated_at"
        case receivedAt = "received_at"
    }

    var isLiveScore: Bool {
        score != nil && stale != true
    }
}

// MARK: - View Models

struct MaidCafeDaemonSnapshot: Identifiable {
    let daemon: MaidCafeDaemonDTO
    let latestMetric: MaidCafeMetricDTO?
    let recentMetrics: [MaidCafeMetricDTO]
    let health: MaidCafeHealthDTO?

    var id: String { daemon.id }

    /// Oldest -> newest CPU values for history charts.
    var cpuHistory: [Double] {
        recentMetrics.reversed().map { max(0, min(100, $0.cpuPercent)) }
    }

    /// Oldest -> newest memory values for history charts.
    var memoryHistory: [Double] {
        recentMetrics.reversed().map { max(0, min(100, $0.memoryUsedPercent)) }
    }
}

struct MaidCafeFleetSnapshot {
    let totalCount: Int
    let onlineCount: Int
    let offlineCount: Int
    let disabledCount: Int
    let servers: [MaidCafeDaemonSnapshot]

    var averageCpuPercent: Double? {
        let values = servers.compactMap { $0.daemon.isOnline ? $0.latestMetric?.cpuPercent : nil }
        guard !values.isEmpty else { return nil }
        return values.reduce(0, +) / Double(values.count)
    }

    var averageMemoryPercent: Double? {
        let values = servers.compactMap { $0.daemon.isOnline ? $0.latestMetric?.memoryUsedPercent : nil }
        guard !values.isEmpty else { return nil }
        return values.reduce(0, +) / Double(values.count)
    }

    static let placeholder = MaidCafeFleetSnapshot(
        totalCount: 4,
        onlineCount: 3,
        offlineCount: 1,
        disabledCount: 0,
        servers: [
            MaidCafeDaemonSnapshot(
                daemon: MaidCafeDaemonDTO(
                    id: "sample-1",
                    name: "prod-web-01",
                    enabled: true,
                    lastSeenAt: nil,
                    disconnectedAt: nil,
                    createdAt: nil,
                    updatedAt: nil,
                    hostId: nil,
                    terminalRelayEnabled: true
                ),
                latestMetric: MaidCafeMetricDTO(
                    id: "m1",
                    daemonId: "sample-1",
                    sentAt: "",
                    receivedAt: "",
                    uptimeSeconds: 1_234_560,
                    processMemoryBytes: 32_000_000,
                    cpuPercent: 24.5,
                    cpuCount: 4,
                    load1: 0.62,
                    load5: 0.58,
                    load15: 0.51,
                    memoryUsedPercent: 54.0,
                    memoryUsedBytes: 4_320_000_000,
                    memoryTotalBytes: 8_000_000_000,
                    swapTotalKb: nil,
                    swapFreeKb: nil,
                    diskTotalKb: 100_000_000,
                    diskAvailableKb: 62_000_000,
                    netRxBytes: nil,
                    netTxBytes: nil,
                    webhookExecutions: 0,
                    webhookFailures: 0
                ),
                recentMetrics: [24.5, 29.0, 21.3, 35.8, 42.1, 31.4, 26.2, 18.9, 22.4, 27.8, 19.5, 23.0]
                    .enumerated()
                    .map { idx, cpu in
                        MaidCafeMetricDTO(
                            id: "m1-\(idx)",
                            daemonId: "sample-1",
                            sentAt: "",
                            receivedAt: "",
                            uptimeSeconds: 1_234_560 - (idx * 60),
                            processMemoryBytes: 32_000_000,
                            cpuPercent: cpu,
                            cpuCount: 4,
                            load1: 0.62,
                            load5: 0.58,
                            load15: 0.51,
                            memoryUsedPercent: [54.0, 56.5, 53.2, 55.8, 58.0, 57.1, 54.9, 52.6, 53.8, 55.2, 54.4, 54.0][idx],
                            memoryUsedBytes: 4_320_000_000,
                            memoryTotalBytes: 8_000_000_000,
                            swapTotalKb: nil,
                            swapFreeKb: nil,
                            diskTotalKb: 100_000_000,
                            diskAvailableKb: 62_000_000,
                            netRxBytes: nil,
                            netTxBytes: nil,
                            webhookExecutions: 0,
                            webhookFailures: 0
                        )
                    },
                health: MaidCafeHealthDTO(
                    daemonId: "sample-1",
                    score: 96,
                    status: "healthy",
                    evaluatedAt: nil,
                    receivedAt: nil,
                    stale: false
                )
            ),
            MaidCafeDaemonSnapshot(
                daemon: MaidCafeDaemonDTO(
                    id: "sample-2",
                    name: "db-primary",
                    enabled: true,
                    lastSeenAt: nil,
                    disconnectedAt: nil,
                    createdAt: nil,
                    updatedAt: nil,
                    hostId: nil,
                    terminalRelayEnabled: false
                ),
                latestMetric: MaidCafeMetricDTO(
                    id: "m2",
                    daemonId: "sample-2",
                    sentAt: "",
                    receivedAt: "",
                    uptimeSeconds: 3_456_000,
                    processMemoryBytes: 48_000_000,
                    cpuPercent: 41.2,
                    cpuCount: 8,
                    load1: 1.45,
                    load5: 1.32,
                    load15: 1.20,
                    memoryUsedPercent: 72.5,
                    memoryUsedBytes: 11_600_000_000,
                    memoryTotalBytes: 16_000_000_000,
                    swapTotalKb: nil,
                    swapFreeKb: nil,
                    diskTotalKb: 500_000_000,
                    diskAvailableKb: 210_000_000,
                    netRxBytes: nil,
                    netTxBytes: nil,
                    webhookExecutions: 0,
                    webhookFailures: 0
                ),
                recentMetrics: [41.2, 44.0, 38.5, 46.2, 49.1, 43.7, 40.0, 37.8, 41.5, 45.0, 42.3, 41.2]
                    .enumerated()
                    .map { idx, cpu in
                        MaidCafeMetricDTO(
                            id: "m2-\(idx)",
                            daemonId: "sample-2",
                            sentAt: "",
                            receivedAt: "",
                            uptimeSeconds: 3_456_000 - (idx * 60),
                            processMemoryBytes: 48_000_000,
                            cpuPercent: cpu,
                            cpuCount: 8,
                            load1: 1.45,
                            load5: 1.32,
                            load15: 1.20,
                            memoryUsedPercent: [72.5, 74.0, 70.8, 76.1, 78.4, 75.0, 73.2, 71.6, 72.8, 74.6, 73.1, 72.5][idx],
                            memoryUsedBytes: 11_600_000_000,
                            memoryTotalBytes: 16_000_000_000,
                            swapTotalKb: nil,
                            swapFreeKb: nil,
                            diskTotalKb: 500_000_000,
                            diskAvailableKb: 210_000_000,
                            netRxBytes: nil,
                            netTxBytes: nil,
                            webhookExecutions: 0,
                            webhookFailures: 0
                        )
                    },
                health: MaidCafeHealthDTO(
                    daemonId: "sample-2",
                    score: 88,
                    status: "healthy",
                    evaluatedAt: nil,
                    receivedAt: nil,
                    stale: false
                )
            ),
            MaidCafeDaemonSnapshot(
                daemon: MaidCafeDaemonDTO(
                    id: "sample-3",
                    name: "edge-tokyo",
                    enabled: true,
                    lastSeenAt: nil,
                    disconnectedAt: "2026-01-01T00:00:00Z",
                    createdAt: nil,
                    updatedAt: nil,
                    hostId: nil,
                    terminalRelayEnabled: false
                ),
                latestMetric: nil,
                recentMetrics: [],
                health: nil
            ),
        ]
    )
}

// MARK: - Formatting Helpers

enum MaidCafeDateParser {
    private static let withFraction: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    private static let withoutFraction: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    static func parse(_ raw: String?) -> Date? {
        guard let raw, !raw.isEmpty else { return nil }
        return withFraction.date(from: raw) ?? withoutFraction.date(from: raw)
    }
}

enum MaidCafeFormatters {
    static func percent(_ value: Double) -> String {
        let clamped = max(0, min(100, value))
        return "\(Int(clamped.rounded()))%"
    }

    static func uptime(_ seconds: Int) -> String {
        if seconds < 60 { return "\(seconds)s" }
        let minutes = seconds / 60
        if minutes < 60 { return "\(minutes)m" }
        let hours = minutes / 60
        if hours < 24 { return "\(hours)h \(minutes % 60)m" }
        let days = hours / 24
        return "\(days)d \(hours % 24)h"
    }

    static func gigabytes(_ bytes: Int) -> String {
        let gb = Double(bytes) / 1_073_741_824.0
        if gb >= 10 {
            return String(format: "%.0f GB", gb)
        }
        return String(format: "%.1f GB", gb)
    }
}

// MARK: - Networking

final class MaidCafeWidgetService: Sendable {
    private let session: URLSession

    init() {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 10.0
        config.timeoutIntervalForResource = 15.0
        config.waitsForConnectivity = false
        self.session = URLSession(configuration: config)
    }

    private var userDefaults: UserDefaults? {
        UserDefaults(suiteName: MaidCafeWidgetConstants.appGroupId)
    }

    var accessToken: String? {
        let raw = userDefaults?.string(forKey: MaidCafeWidgetConstants.accessTokenKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard let raw, !raw.isEmpty else { return nil }
        return raw
    }

    var cloudBaseUrl: String {
        let stored = userDefaults?.string(forKey: MaidCafeWidgetConstants.cloudUrlKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let base = (stored?.isEmpty == false ? stored! : MaidCafeWidgetConstants.defaultCloudUrl)
        return base.hasSuffix("/") ? String(base.dropLast()) : base
    }

    var apiBaseUrl: String {
        let stored = userDefaults?.string(forKey: MaidCafeWidgetConstants.apiBaseKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let base = (stored?.isEmpty == false ? stored! : MaidCafeWidgetConstants.defaultApiBase)
        return base.hasSuffix("/") ? String(base.dropLast()) : base
    }

    var storedWorkspaceId: String? {
        let stored = userDefaults?.string(forKey: MaidCafeWidgetConstants.workspaceIdKey)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard let stored, !stored.isEmpty else { return nil }
        return stored
    }

    private func get<T: Decodable>(url: URL, token: String) async throws -> T {
        var request = URLRequest(url: url)
        request.httpMethod = "GET"
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.timeoutInterval = 10.0

        let (data, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse else {
            throw MaidCafeWidgetError.invalidResponse
        }

        switch http.statusCode {
        case 200...299:
            do {
                return try JSONDecoder().decode(T.self, from: data)
            } catch {
                throw MaidCafeWidgetError.decodingError
            }
        case 401, 403:
            throw MaidCafeWidgetError.unauthorized
        default:
            throw MaidCafeWidgetError.httpError(http.statusCode)
        }
    }

    private func resolveWorkspaceId(token: String) async throws -> String {
        if let stored = storedWorkspaceId {
            return stored
        }
        guard let url = URL(string: "\(apiBaseUrl)/valve/workspaces") else {
            throw MaidCafeWidgetError.invalidURL
        }
        let workspaces: [MaidCafeWorkspaceDTO] = try await get(url: url, token: token)
        guard let first = workspaces.first(where: { !$0.id.isEmpty }) else {
            throw MaidCafeWidgetError.missingWorkspace
        }
        userDefaults?.set(first.id, forKey: MaidCafeWidgetConstants.workspaceIdKey)
        return first.id
    }

    func fetchDaemons() async throws -> [MaidCafeDaemonDTO] {
        guard let token = accessToken else {
            throw MaidCafeWidgetError.missingCredentials
        }
        let workspaceId = try await resolveWorkspaceId(token: token)
        var components = URLComponents(string: "\(cloudBaseUrl)/api/daemons")
        components?.queryItems = [URLQueryItem(name: "workspace_id", value: workspaceId)]
        guard let url = components?.url else {
            throw MaidCafeWidgetError.invalidURL
        }
        let daemons: [MaidCafeDaemonDTO] = try await get(url: url, token: token)
        return daemons.sorted { lhs, rhs in
            if lhs.isOnline != rhs.isOnline { return lhs.isOnline }
            if lhs.enabled != rhs.enabled { return lhs.enabled }
            return lhs.name.localizedCaseInsensitiveCompare(rhs.name) == .orderedAscending
        }
    }

    func fetchMetrics(daemonId: String, limit: Int = 1) async throws -> [MaidCafeMetricDTO] {
        guard let token = accessToken else {
            throw MaidCafeWidgetError.missingCredentials
        }
        let encodedId = daemonId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? daemonId
        var components = URLComponents(string: "\(cloudBaseUrl)/api/daemons/\(encodedId)/metrics")
        components?.queryItems = [URLQueryItem(name: "limit", value: String(limit))]
        guard let url = components?.url else {
            throw MaidCafeWidgetError.invalidURL
        }
        return try await get(url: url, token: token)
    }

    func fetchHealth(daemonId: String) async throws -> MaidCafeHealthDTO {
        guard let token = accessToken else {
            throw MaidCafeWidgetError.missingCredentials
        }
        let encodedId = daemonId.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? daemonId
        guard let url = URL(string: "\(cloudBaseUrl)/api/daemons/\(encodedId)/health") else {
            throw MaidCafeWidgetError.invalidURL
        }
        return try await get(url: url, token: token)
    }

    func fetchFleetSnapshot(maxDetails: Int = 6) async throws -> MaidCafeFleetSnapshot {
        let daemons = try await fetchDaemons()
        let onlineCount = daemons.filter(\.isOnline).count
        let offlineCount = daemons.filter(\.isDisconnected).count
        let disabledCount = daemons.filter { !$0.enabled }.count

        let targets = Array(daemons.prefix(maxDetails))
        let snapshots = await withTaskGroup(of: (Int, MaidCafeDaemonSnapshot).self) { group in
            for (index, daemon) in targets.enumerated() {
                group.addTask {
                    async let metricsTask: [MaidCafeMetricDTO]? = daemon.enabled
                        ? (try? await self.fetchMetrics(daemonId: daemon.id, limit: 12))
                        : nil
                    async let healthTask: MaidCafeHealthDTO? = daemon.enabled
                        ? (try? await self.fetchHealth(daemonId: daemon.id))
                        : nil
                    let metrics = await metricsTask ?? []
                    let health = await healthTask
                    return (
                        index,
                        MaidCafeDaemonSnapshot(
                            daemon: daemon,
                            latestMetric: metrics.first,
                            recentMetrics: metrics,
                            health: health
                        )
                    )
                }
            }

            var indexed: [(Int, MaidCafeDaemonSnapshot)] = []
            for await item in group {
                indexed.append(item)
            }
            return indexed.sorted { $0.0 < $1.0 }.map(\.1)
        }

        return MaidCafeFleetSnapshot(
            totalCount: daemons.count,
            onlineCount: onlineCount,
            offlineCount: offlineCount,
            disabledCount: disabledCount,
            servers: snapshots
        )
    }

    func fetchServerSnapshot(daemonId: String?) async throws -> MaidCafeDaemonSnapshot? {
        let daemons = try await fetchDaemons()
        let chosen: MaidCafeDaemonDTO?
        if let daemonId, !daemonId.isEmpty {
            chosen = daemons.first(where: { $0.id == daemonId }) ?? daemons.first
        } else {
            chosen = daemons.first(where: \.isOnline) ?? daemons.first
        }
        guard let daemon = chosen else { return nil }

        async let metricsTask = try? fetchMetrics(daemonId: daemon.id, limit: 12)
        async let healthTask = try? fetchHealth(daemonId: daemon.id)

        let metrics = await metricsTask ?? []
        let health = await healthTask

        return MaidCafeDaemonSnapshot(
            daemon: daemon,
            latestMetric: metrics.first,
            recentMetrics: metrics,
            health: health
        )
    }
}
