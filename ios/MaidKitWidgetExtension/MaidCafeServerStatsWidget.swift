import AppIntents
import SwiftUI
import WidgetKit

// MARK: - Configurable Server Selection (AppIntents)

struct MaidCafeServerEntity: AppEntity {
    static var typeDisplayRepresentation: TypeDisplayRepresentation = "Server"
    static var defaultQuery = MaidCafeServerQuery()

    let id: String
    let name: String

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(name)")
    }
}

struct MaidCafeServerQuery: EntityQuery {
    private let service = MaidCafeWidgetService()

    func entities(for identifiers: [MaidCafeServerEntity.ID]) async throws -> [MaidCafeServerEntity] {
        let daemons = (try? await service.fetchDaemons()) ?? []
        let lookup = Dictionary(uniqueKeysWithValues: daemons.map { ($0.id, $0) })
        return identifiers.compactMap { id in
            guard let daemon = lookup[id] else { return nil }
            return MaidCafeServerEntity(id: daemon.id, name: daemon.name)
        }
    }

    func suggestedEntities() async throws -> [MaidCafeServerEntity] {
        let daemons = (try? await service.fetchDaemons()) ?? []
        return daemons.map { MaidCafeServerEntity(id: $0.id, name: $0.name) }
    }

    func defaultResult() async -> MaidCafeServerEntity? {
        nil
    }
}

struct SelectMaidCafeServerIntent: WidgetConfigurationIntent {
    static var title: LocalizedStringResource = "Select Server"
    static var description = IntentDescription("Choose a MaidCafe Cloud server to monitor, or leave empty to follow the first online server.")

    @Parameter(title: "Server")
    var server: MaidCafeServerEntity?
}

// MARK: - Timeline

struct MaidCafeServerStatsEntry: TimelineEntry {
    let date: Date
    let snapshot: MaidCafeDaemonSnapshot?
    let error: String?
}

struct MaidCafeServerStatsProvider: AppIntentTimelineProvider {
    private let service = MaidCafeWidgetService()

    func placeholder(in context: Context) -> MaidCafeServerStatsEntry {
        MaidCafeServerStatsEntry(
            date: Date(),
            snapshot: MaidCafeFleetSnapshot.placeholder.servers.first,
            error: nil
        )
    }

    func snapshot(
        for configuration: SelectMaidCafeServerIntent,
        in context: Context
    ) async -> MaidCafeServerStatsEntry {
        if context.isPreview {
            return placeholder(in: context)
        }
        do {
            let snapshot = try await service.fetchServerSnapshot(daemonId: configuration.server?.id)
            return MaidCafeServerStatsEntry(date: Date(), snapshot: snapshot, error: nil)
        } catch {
            return MaidCafeServerStatsEntry(
                date: Date(),
                snapshot: nil,
                error: error.localizedDescription
            )
        }
    }

    func timeline(
        for configuration: SelectMaidCafeServerIntent,
        in context: Context
    ) async -> Timeline<MaidCafeServerStatsEntry> {
        let now = Date()
        do {
            let snapshot = try await service.fetchServerSnapshot(daemonId: configuration.server?.id)
            let entry = MaidCafeServerStatsEntry(date: now, snapshot: snapshot, error: nil)
            let nextUpdate = Calendar.current.date(byAdding: .minute, value: 10, to: now) ?? now.addingTimeInterval(600)
            return Timeline(entries: [entry], policy: .after(nextUpdate))
        } catch {
            let entry = MaidCafeServerStatsEntry(
                date: now,
                snapshot: nil,
                error: error.localizedDescription
            )
            let nextUpdate = Calendar.current.date(byAdding: .minute, value: 5, to: now) ?? now.addingTimeInterval(300)
            return Timeline(entries: [entry], policy: .after(nextUpdate))
        }
    }
}

// MARK: - Views

struct MaidCafeServerStatsWidgetView: View {
    let entry: MaidCafeServerStatsEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        Group {
            switch family {
            case .accessoryCircular:
                accessoryCircularView
            case .accessoryRectangular:
                accessoryRectangularView
            case .accessoryInline:
                accessoryInlineView
            case .systemMedium:
                mediumView
            default:
                smallView
            }
        }
        .widgetURL(MaidCafeWidgetConstants.deepLinkUrl)
    }

    @ViewBuilder
    private var smallView: some View {
        if let error = entry.error {
            errorState(error)
        } else if let snapshot = entry.snapshot {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    BrandIcon(size: 18)
                    Circle()
                        .fill(snapshot.daemon.statusColor)
                        .frame(width: 7, height: 7)
                    Text(snapshot.daemon.name)
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                    Spacer(minLength: 0)
                }

                if snapshot.daemon.isOnline, snapshot.cpuHistory.count >= 2 {
                    MetricHistoryChart(
                        values: snapshot.cpuHistory,
                        secondaryValues: snapshot.memoryHistory,
                        showsEndDot: false
                    )
                    .frame(height: 16)
                }

                if let metric = snapshot.latestMetric, snapshot.daemon.isOnline {
                    VStack(spacing: 4) {
                        MetricBarRow(label: "CPU", value: metric.cpuPercent)
                        MetricBarRow(label: "RAM", value: metric.memoryUsedPercent)
                        if let disk = metric.diskUsedPercent {
                            MetricBarRow(label: "Disk", value: disk)
                        }
                    }

                    Spacer(minLength: 0)

                    HStack {
                        Text("Up \(MaidCafeFormatters.uptime(metric.uptimeSeconds))")
                            .font(.caption2.monospacedDigit())
                            .foregroundStyle(.secondary)
                        Spacer()
                        if let health = snapshot.health, health.isLiveScore, let score = health.score {
                            Text("\(score)")
                                .font(.caption2.weight(.semibold).monospacedDigit())
                                .foregroundStyle(Color.maidCafeAccent)
                        }
                    }
                } else {
                    Spacer()
                    Text(snapshot.daemon.statusLabel)
                        .font(.headline)
                        .foregroundStyle(snapshot.daemon.statusColor)
                    if let lastSeen = snapshot.daemon.parsedLastSeen {
                        Text("Seen \(lastSeen, style: .relative)")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                    Spacer()
                }
            }
        } else {
            emptyState
        }
    }

    @ViewBuilder
    private var mediumView: some View {
        if let error = entry.error {
            errorState(error)
        } else if let snapshot = entry.snapshot {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 6) {
                    BrandIcon(size: 18)
                    Circle()
                        .fill(snapshot.daemon.statusColor)
                        .frame(width: 7, height: 7)
                    Text(snapshot.daemon.name)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    if let health = snapshot.health, health.isLiveScore, let score = health.score {
                        Text("Health \(score)")
                            .font(.caption2.weight(.semibold).monospacedDigit())
                            .foregroundStyle(Color.maidCafeAccent)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(Color.maidCafeAccent.opacity(0.14), in: Capsule())
                    } else {
                        Text(snapshot.daemon.statusLabel)
                            .font(.caption2.weight(.medium))
                            .foregroundStyle(snapshot.daemon.statusColor)
                    }
                }

                HStack(alignment: .top, spacing: 14) {
                    // Left column: history, legend, uptime/load
                    VStack(alignment: .leading, spacing: 4) {
                        if snapshot.cpuHistory.count >= 2 {
                            MetricHistoryChart(
                                values: snapshot.cpuHistory,
                                secondaryValues: snapshot.memoryHistory,
                                showsGrid: true
                            )
                            .frame(height: 40)
                            MetricHistoryLegend()
                        } else {
                            Text("No history yet")
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                        }

                        Spacer(minLength: 0)

                        if let metric = snapshot.latestMetric {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("Up \(MaidCafeFormatters.uptime(metric.uptimeSeconds))")
                                    .font(.caption2.monospacedDigit())
                                    .foregroundStyle(.secondary)
                                if let l1 = metric.load1, let l5 = metric.load5 {
                                    Text(String(format: "Load %.2f / %.2f", l1, l5))
                                        .font(.caption2.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    // Right column: CPU, RAM, Disk readouts
                    VStack(alignment: .leading, spacing: 8) {
                        if let metric = snapshot.latestMetric, snapshot.daemon.isOnline {
                            MetricBarRow(label: "CPU", value: metric.cpuPercent)
                            VStack(alignment: .leading, spacing: 2) {
                                MetricBarRow(label: "RAM", value: metric.memoryUsedPercent)
                                if metric.memoryTotalBytes > 0 {
                                    Text("\(MaidCafeFormatters.gigabytes(metric.memoryUsedBytes)) / \(MaidCafeFormatters.gigabytes(metric.memoryTotalBytes))")
                                        .font(.system(size: 10).monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                            }
                            if let disk = metric.diskUsedPercent {
                                MetricBarRow(label: "Disk", value: disk)
                            }
                        } else {
                            Spacer()
                            Text("No live metrics")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            Spacer()
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        } else {
            emptyState
        }
    }

    @ViewBuilder
    private var accessoryCircularView: some View {
        if let snapshot = entry.snapshot,
           let metric = snapshot.latestMetric,
           snapshot.daemon.isOnline
        {
            Gauge(value: min(max(metric.cpuPercent, 0), 100), in: 0...100) {
                Text("CPU")
            } currentValueLabel: {
                Text("\(Int(metric.cpuPercent.rounded()))")
                    .monospacedDigit()
            }
            .gaugeStyle(.accessoryCircular)
        } else {
            ZStack {
                AccessoryWidgetBackground()
                Image(systemName: "server.rack")
                    .font(.title3)
            }
        }
    }

    @ViewBuilder
    private var accessoryRectangularView: some View {
        if let snapshot = entry.snapshot {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 4) {
                    Image(systemName: snapshot.daemon.isOnline ? "checkmark.circle.fill" : "exclamationmark.circle.fill")
                        .font(.caption2)
                    Text(snapshot.daemon.name)
                        .font(.headline)
                        .lineLimit(1)
                }
                if let metric = snapshot.latestMetric, snapshot.daemon.isOnline {
                    Text("CPU \(MaidCafeFormatters.percent(metric.cpuPercent)) · RAM \(MaidCafeFormatters.percent(metric.memoryUsedPercent))")
                        .font(.caption.monospacedDigit())
                    Text("Up \(MaidCafeFormatters.uptime(metric.uptimeSeconds))")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                } else {
                    Text(snapshot.daemon.statusLabel)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            Text(entry.error ?? "MaidCafe Cloud")
                .font(.caption)
                .lineLimit(2)
        }
    }

    @ViewBuilder
    private var accessoryInlineView: some View {
        if let snapshot = entry.snapshot,
           let metric = snapshot.latestMetric,
           snapshot.daemon.isOnline
        {
            Text("\(snapshot.daemon.name) · CPU \(MaidCafeFormatters.percent(metric.cpuPercent))")
        } else if let snapshot = entry.snapshot {
            Text("\(snapshot.daemon.name) · \(snapshot.daemon.statusLabel)")
        } else {
            Text("MaidCafe Cloud")
        }
    }

    private var emptyState: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 5) {
                BrandIcon(size: 18)
                Text("Server Stats")
                    .font(.subheadline.weight(.semibold))
            }
            Spacer()
            Text("No MaidCafe servers found.")
                .font(.caption)
                .foregroundStyle(.secondary)
            Spacer()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func errorState(_ message: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 5) {
                BrandIcon(size: 18)
                Text("Server Stats")
                    .font(.subheadline.weight(.semibold))
            }
            Spacer()
            Text(message)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(3)
            Spacer()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct MaidCafeServerStatsWidget: Widget {
    let kind = "MaidCafeServerStatsWidget"

    var body: some WidgetConfiguration {
        AppIntentConfiguration(
            kind: kind,
            intent: SelectMaidCafeServerIntent.self,
            provider: MaidCafeServerStatsProvider()
        ) { entry in
            MaidCafeServerStatsWidgetView(entry: entry)
                .containerBackground(.fill.tertiary, for: .widget)
        }
        .configurationDisplayName("Server Stats")
        .description("View live CPU, memory, disk, uptime, and health for a MaidCafe Cloud server.")
        .supportedFamilies([
            .systemSmall,
            .systemMedium,
            .accessoryCircular,
            .accessoryRectangular,
            .accessoryInline,
        ])
    }
}

#Preview("Server Small", as: .systemSmall) {
    MaidCafeServerStatsWidget()
} timeline: {
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.first,
        error: nil
    )
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.last,
        error: nil
    )
}

#Preview("Server Medium", as: .systemMedium) {
    MaidCafeServerStatsWidget()
} timeline: {
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.first,
        error: nil
    )
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.last,
        error: nil
    )
}

#Preview("Lock Screen Circular", as: .accessoryCircular) {
    MaidCafeServerStatsWidget()
} timeline: {
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.first,
        error: nil
    )
}

#Preview("Lock Screen Rectangular", as: .accessoryRectangular) {
    MaidCafeServerStatsWidget()
} timeline: {
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.first,
        error: nil
    )
}

#Preview("Lock Screen Inline", as: .accessoryInline) {
    MaidCafeServerStatsWidget()
} timeline: {
    MaidCafeServerStatsEntry(
        date: .now,
        snapshot: MaidCafeFleetSnapshot.placeholder.servers.first,
        error: nil
    )
}
