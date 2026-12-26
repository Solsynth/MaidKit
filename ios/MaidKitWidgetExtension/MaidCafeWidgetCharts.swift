import SwiftUI

/// Percent history chart for widget metrics.
/// The primary series draws a brand-colored area line; the optional secondary series draws a muted dashed line.
struct MetricHistoryChart: View {
    let values: [Double]
    var secondaryValues: [Double]? = nil
    var showsGrid: Bool = false
    var showsEndDot: Bool = true

    var body: some View {
        GeometryReader { geo in
            let size = geo.size
            ZStack {
                if showsGrid {
                    gridPath(size: size)
                        .stroke(Color.secondary.opacity(0.15), lineWidth: 0.5)
                }
                if let secondaryValues, secondaryValues.count >= 2 {
                    linePath(for: secondaryValues, size: size)
                        .stroke(
                            Color.secondary.opacity(0.55),
                            style: StrokeStyle(lineWidth: 1.2, lineCap: .round, lineJoin: .round, dash: [3, 3])
                        )
                }
                if values.count >= 2 {
                    areaPath(for: values, size: size)
                        .fill(Color.maidCafeAccent.opacity(0.16))
                    linePath(for: values, size: size)
                        .stroke(
                            Color.maidCafeAccent,
                            style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round)
                        )
                }
                if showsEndDot, let last = points(for: values, size: size).last {
                    Circle()
                        .fill(Color.maidCafeAccent)
                        .frame(width: 4, height: 4)
                        .position(
                            x: min(last.x, max(2, size.width - 2)),
                            y: min(max(last.y, 2), max(2, size.height - 2))
                        )
                }
            }
        }
    }

    private func normalizedY(_ value: Double, height: CGFloat) -> CGFloat {
        let clamped = max(0, min(100, value)) / 100.0
        return height * (1 - CGFloat(clamped))
    }

    private func points(for values: [Double], size: CGSize) -> [CGPoint] {
        guard !values.isEmpty else { return [] }
        if values.count == 1 {
            let y = normalizedY(values[0], height: size.height)
            return [CGPoint(x: 0, y: y), CGPoint(x: size.width, y: y)]
        }
        let stepX = size.width / CGFloat(values.count - 1)
        return values.enumerated().map { index, value in
            CGPoint(x: CGFloat(index) * stepX, y: normalizedY(value, height: size.height))
        }
    }

    private func linePath(for values: [Double], size: CGSize) -> Path {
        Path { path in
            let points = points(for: values, size: size)
            guard let first = points.first else { return }
            path.move(to: first)
            for point in points.dropFirst() {
                path.addLine(to: point)
            }
        }
    }

    private func areaPath(for values: [Double], size: CGSize) -> Path {
        Path { path in
            let points = points(for: values, size: size)
            guard let first = points.first, let last = points.last else { return }
            path.move(to: CGPoint(x: first.x, y: size.height))
            for point in points {
                path.addLine(to: point)
            }
            path.addLine(to: CGPoint(x: last.x, y: size.height))
            path.closeSubpath()
        }
    }

    private func gridPath(size: CGSize) -> Path {
        Path { path in
            for fraction in [0.25, 0.5, 0.75] {
                let y = size.height * fraction
                path.move(to: CGPoint(x: 0, y: y))
                path.addLine(to: CGPoint(x: size.width, y: y))
            }
        }
    }
}

struct MetricHistoryLegend: View {
    var body: some View {
        HStack(spacing: 10) {
            HStack(spacing: 4) {
                Capsule()
                    .fill(Color.maidCafeAccent)
                    .frame(width: 8, height: 2)
                Text("CPU")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            HStack(spacing: 4) {
                Capsule()
                    .fill(Color.secondary.opacity(0.55))
                    .frame(width: 8, height: 1.5)
                Text("RAM")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
        }
    }
}
