import SwiftUI
import WidgetKit

struct MaidCafeFleetEntry: TimelineEntry {
    let date: Date
    let fleet: MaidCafeFleetSnapshot?
    let error: String?
}

struct MaidCafeFleetProvider: TimelineProvider {
    private let service = MaidCafeWidgetService()

    func placeholder(in context: Context) -> MaidCafeFleetEntry {
        MaidCafeFleetEntry(date: Date(), fleet: .placeholder, error: nil)
    }

    func getSnapshot(in context: Context, completion: @escaping (MaidCafeFleetEntry) -> Void) {
        if context.isPreview {
            completion(MaidCafeFleetEntry(date: Date(), fleet: .placeholder, error: nil))
            return
        }
        Task {
            do {
                let fleet = try await service.fetchFleetSnapshot()
                completion(MaidCafeFleetEntry(date: Date(), fleet: fleet, error: nil))
            } catch {
                completion(
                    MaidCafeFleetEntry(
                        date: Date(),
                        fleet: nil,
                        error: error.localizedDescription
                    )
                )
            }
        }
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<MaidCafeFleetEntry>) -> Void) {
        Task {
            let now = Date()
            do {
                let fleet = try await service.fetchFleetSnapshot()
                let entry = MaidCafeFleetEntry(date: now, fleet: fleet, error: nil)
                let nextUpdate = Calendar.current.date(byAdding: .minute, value: 10, to: now) ?? now.addingTimeInterval(600)
                completion(Timeline(entries: [entry], policy: .after(nextUpdate)))
            } catch {
                let entry = MaidCafeFleetEntry(
                    date: now,
                    fleet: nil,
                    error: error.localizedDescription
                )
                let nextUpdate = Calendar.current.date(byAdding: .minute, value: 5, to: now) ?? now.addingTimeInterval(300)
                completion(Timeline(entries: [entry], policy: .after(nextUpdate)))
            }
        }
    }
}

struct MaidCafeFleetWidgetView: View {
    let entry: MaidCafeFleetEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        Group {
            if let error = entry.error {
                errorView(error)
            } else if let fleet = entry.fleet {
                if fleet.totalCount == 0 {
                    emptyView
                } else {
                    switch family {
                    case .systemSmall:
                        smallView(fleet)
                    case .systemLarge:
                        listView(fleet, maxRows: 6, showBars: true)
                    default:
                        listView(fleet, maxRows: 3, showBars: false)
                    }
                }
            } else {
                emptyView
            }
        }
        .widgetURL(MaidCafeWidgetConstants.deepLinkUrl)
    }

    private func smallView(_ fleet: MaidCafeFleetSnapshot) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                BrandIcon(size: 18)
                Text("MaidCafe")
                    .font(.caption.weight(.semibold))
                    .lineLimit(1)
                Spacer(minLength: 0)
            }

            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline, spacing: 3) {
                    Text("\(fleet.onlineCount)")
                        .font(.title.weight(.bold))
                        .monospacedDigit()
                    Text("/ \(fleet.totalCount)")
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
                HStack(spacing: 4) {
                    Circle()
                        .fill(fleet.offlineCount > 0 ? Color.secondary : Color.maidCafeAccent)
                        .frame(width: 6, height: 6)
                    Text(fleet.offlineCount > 0 ? "\(fleet.offlineCount) offline" : "All online")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }

            Spacer(minLength: 0)

            VStack(spacing: 5) {
                MetricBarRow(label: "CPU", value: fleet.averageCpuPercent)
                MetricBarRow(label: "RAM", value: fleet.averageMemoryPercent)
            }
        }
    }

    private func header(_ fleet: MaidCafeFleetSnapshot) -> some View {
        HStack(spacing: 6) {
            BrandIcon(size: 18)
            Text("MaidCafe Fleet")
                .font(.subheadline.weight(.semibold))
            Spacer()
            HStack(spacing: 4) {
                Circle()
                    .fill(fleet.offlineCount > 0 ? Color.secondary : Color.maidCafeAccent)
                    .frame(width: 6, height: 6)
                Text("\(fleet.onlineCount)/\(fleet.totalCount) online")
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
            }
        }
    }

    private func listView(
        _ fleet: MaidCafeFleetSnapshot,
        maxRows: Int,
        showBars: Bool
    ) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            header(fleet)

            VStack(spacing: showBars ? 10 : 7) {
                ForEach(fleet.servers.prefix(maxRows)) { server in
                    serverRow(server, showBars: showBars)
                }
            }

            Spacer(minLength: 0)

            if family == .systemLarge, fleet.totalCount > maxRows {
                Text("+\(fleet.totalCount - maxRows) more servers in MaidKit")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func serverRow(_ snapshot: MaidCafeDaemonSnapshot, showBars: Bool) -> some View {
        HStack(alignment: .center, spacing: 10) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Circle()
                        .fill(snapshot.daemon.statusColor)
                        .frame(width: 7, height: 7)
                    Text(snapshot.daemon.name)
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                    Spacer(minLength: 4)

                    if let metric = snapshot.latestMetric, snapshot.daemon.isOnline {
                        HStack(spacing: 8) {
                            Text("CPU \(MaidCafeFormatters.percent(metric.cpuPercent))")
                                .font(.caption2.monospacedDigit())
                                .foregroundStyle(.secondary)
                            Text("RAM \(MaidCafeFormatters.percent(metric.memoryUsedPercent))")
                                .font(.caption2.monospacedDigit())
                                .foregroundStyle(.secondary)
                        }
                    } else {
                        Text(snapshot.daemon.statusLabel)
                            .font(.caption2)
                            .foregroundStyle(snapshot.daemon.statusColor)
                    }

                    if let health = snapshot.health, health.isLiveScore, let score = health.score {
                        Text("\(score)")
                            .font(.caption2.weight(.semibold).monospacedDigit())
                            .foregroundStyle(Color.maidCafeAccent)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(Color.maidCafeAccent.opacity(0.14), in: Capsule())
                    }
                }

                if showBars, let metric = snapshot.latestMetric, snapshot.daemon.isOnline {
                    HStack(spacing: 8) {
                        CompactProgressBar(percent: metric.cpuPercent)
                        CompactProgressBar(percent: metric.memoryUsedPercent)
                    }
                }
            }

            if showBars, snapshot.daemon.isOnline, snapshot.cpuHistory.count >= 2 {
                VStack(alignment: .leading, spacing: 2) {
                    Text("CPU history")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    MetricHistoryChart(values: snapshot.cpuHistory, showsEndDot: false)
                        .frame(width: 64, height: 22)
                }
            }
        }
    }

    private var emptyView: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 5) {
                BrandIcon(size: 18)
                Text("MaidCafe")
                    .font(.subheadline.weight(.semibold))
            }
            Spacer()
            Text("No servers connected yet.")
                .font(.caption)
                .foregroundStyle(.secondary)
            Spacer()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func errorView(_ message: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 5) {
                BrandIcon(size: 18)
                Text("MaidCafe")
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

struct MetricBarRow: View {
    let label: String
    let value: Double?

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text(label)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                Spacer()
                Text(value.map(MaidCafeFormatters.percent) ?? "--")
                    .font(.caption2.weight(.medium).monospacedDigit())
            }
            CompactProgressBar(percent: value ?? 0)
        }
    }
}

struct CompactProgressBar: View {
    let percent: Double

    var body: some View {
        let clamped = max(0, min(100, percent)) / 100.0
        GeometryReader { geo in
            ZStack(alignment: .leading) {
                Capsule()
                    .fill(.quaternary)
                Capsule()
                    .fill(Color.maidCafeAccent)
                    .frame(width: max(2, geo.size.width * clamped))
            }
        }
        .frame(height: 4)
    }
}

struct MaidCafeFleetWidget: Widget {
    let kind = "MaidCafeFleetWidget"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: kind, provider: MaidCafeFleetProvider()) { entry in
            MaidCafeFleetWidgetView(entry: entry)
                .containerBackground(.fill.tertiary, for: .widget)
        }
        .configurationDisplayName("MaidCafe Fleet")
        .description("Monitor online status, CPU, memory, and health across your MaidCafe Cloud servers.")
        .supportedFamilies([.systemSmall, .systemMedium, .systemLarge])
    }
}

#Preview("Fleet Small", as: .systemSmall) {
    MaidCafeFleetWidget()
} timeline: {
    MaidCafeFleetEntry(date: .now, fleet: .placeholder, error: nil)
    MaidCafeFleetEntry(
        date: .now,
        fleet: nil,
        error: MaidCafeWidgetError.missingCredentials.localizedDescription
    )
}

#Preview("Fleet Medium", as: .systemMedium) {
    MaidCafeFleetWidget()
} timeline: {
    MaidCafeFleetEntry(date: .now, fleet: .placeholder, error: nil)
}

#Preview("Fleet Large", as: .systemLarge) {
    MaidCafeFleetWidget()
} timeline: {
    MaidCafeFleetEntry(date: .now, fleet: .placeholder, error: nil)
}
