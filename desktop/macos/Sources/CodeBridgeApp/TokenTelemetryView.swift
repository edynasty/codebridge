import CodeBridgeIPC
import Foundation
import SwiftUI

enum TokenFormat {
    static func tokens(_ count: Int) -> String {
        let value = max(0, count)
        if value >= 1_000_000 {
            return String(format: "%.2fM", Double(value) / 1_000_000.0)
        }
        if value >= 10_000 {
            return String(format: "%.1fK", Double(value) / 1_000.0)
        }
        if value >= 1_000 {
            return String(format: "%.2fK", Double(value) / 1_000.0)
        }
        return "\(value)"
    }

    static func compactTokens(_ count: Int) -> String {
        "~\(tokens(count)) tok"
    }

    static func bytes(_ count: Int) -> String {
        let value = max(0, count)
        if value >= 1_048_576 {
            return String(format: "%.2f MB", Double(value) / 1_048_576.0)
        }
        if value >= 1_024 {
            return String(format: "%.1f KB", Double(value) / 1_024.0)
        }
        return "\(value) B"
    }

    static func successRate(_ stats: RuntimeToolCallStats) -> String {
        guard stats.total_count > 0 else { return "—" }
        let pct = Double(stats.ok_count) * 100.0 / Double(stats.total_count)
        return String(format: "%.1f%%", pct)
    }

    static func sharePercent(_ part: Int, of total: Int) -> String {
        guard total > 0, part >= 0 else { return "0%" }
        let pct = Double(part) * 100.0 / Double(total)
        if pct >= 10 {
            return String(format: "%.0f%%", pct)
        }
        return String(format: "%.1f%%", pct)
    }
}

final class MenuBarTokenStatsModel: ObservableObject {
    @Published var stats: RuntimeToolCallStats?
    @Published var loading: Bool = false
    @Published var unavailable: Bool = false
}

// MARK: - Shared Dual-Curve Smooth Trend Chart

struct TelemetryTrendChartView: View {
    let series: [RuntimeToolCallTrendPoint]
    let chartHeight: CGFloat
    let showHeader: Bool
    let showLatestFooter: Bool
    let embedded: Bool
    @State private var hoveredIndex: Int?

    init(
        series: [RuntimeToolCallTrendPoint],
        chartHeight: CGFloat = 72,
        showHeader: Bool = true,
        showLatestFooter: Bool = true,
        embedded: Bool = false
    ) {
        self.series = series
        self.chartHeight = chartHeight
        self.showHeader = showHeader
        self.showLatestFooter = showLatestFooter
        self.embedded = embedded
    }

    private static let tokenColor = CBColor.info
    private static let latencyColor = CBColor.positive
    private static let pillTint = CBColor.purple

    private var recentAverageTokens: Int {
        guard !series.isEmpty else { return 0 }
        let sum = series.reduce(0) { $0 + $1.total_tokens }
        return (sum + series.count / 2) / series.count
    }

    private var maxTokens: Int {
        series.map(\.total_tokens).max() ?? 0
    }

    private var maxDurationMS: Int {
        series.map(\.duration_ms).max() ?? 0
    }

    private var activePoint: RuntimeToolCallTrendPoint? {
        if let idx = hoveredIndex, series.indices.contains(idx) {
            return series[idx]
        }
        return series.last
    }

    private var accessibilityChartSummary: String {
        guard let latest = series.last else {
            return L10n.text("telemetry.chart.empty", fallback: "No recent MCP calls")
        }
        return L10n.format(
            "telemetry.chart.a11y",
            fallback: "Recent MCP load chart: %d calls, average %@ tokens, peak %@ tokens, peak latency %@. Latest tool %@ took %@.",
            series.count,
            TokenFormat.tokens(recentAverageTokens),
            TokenFormat.tokens(maxTokens),
            RecordsViewModel.formatDuration(maxDurationMS),
            latest.tool_name,
            RecordsViewModel.formatDuration(latest.duration_ms)
        )
    }

    var body: some View {
        VStack(alignment: .leading, spacing: CBSpacing.md) {
            if showHeader {
                HStack(alignment: .firstTextBaseline, spacing: CBSpacing.sm) {
                    Text(L10n.text("telemetry.chart.title", fallback: "Recent MCP Load"))
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundColor(.secondary)
                    Spacer(minLength: CBSpacing.xs)
                    if !series.isEmpty {
                        Text(
                            L10n.format(
                                "telemetry.chart.avg_recent",
                                fallback: "Last %d avg %@ tok",
                                series.count,
                                TokenFormat.tokens(recentAverageTokens)
                            )
                        )
                        .font(.system(size: 11, weight: .medium))
                        .foregroundColor(.secondary)
                        .monospacedDigit()
                    }
                }
            }

            if series.isEmpty {
                RoundedRectangle(cornerRadius: CBRadius.sm, style: .continuous)
                    .fill(Color.primary.opacity(0.03))
                    .frame(height: chartHeight)
                    .overlay(
                        Text(L10n.text("telemetry.chart.empty", fallback: "No recent MCP calls"))
                            .font(.system(size: 11))
                            .foregroundColor(.secondary.opacity(0.8))
                    )
            } else {
                chartCanvasWithOptionalHover
                    .frame(height: chartHeight)
            }

            // Legend row with honest per-axis max scale labels (two independent normalized scales)
            HStack(spacing: CBSpacing.lg) {
                HStack(spacing: 5) {
                    Capsule()
                        .fill(Self.tokenColor)
                        .frame(width: 10, height: 2.5)
                    Text(
                        series.isEmpty
                            ? L10n.text("telemetry.legend.tokens", fallback: "Tokens (est.)")
                            : "\(L10n.text("telemetry.legend.tokens", fallback: "Tokens (est.)")) · max \(TokenFormat.tokens(maxTokens))"
                    )
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                    .monospacedDigit()
                    .lineLimit(1)
                }
                Spacer(minLength: CBSpacing.md)
                HStack(spacing: 5) {
                    Capsule()
                        .fill(Self.latencyColor)
                        .frame(width: 10, height: 2.5)
                    Text(
                        series.isEmpty
                            ? L10n.text("telemetry.legend.latency", fallback: "Latency (ms)")
                            : "\(L10n.text("telemetry.legend.latency", fallback: "Latency (ms)")) · max \(RecordsViewModel.formatDuration(maxDurationMS))"
                    )
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                    .monospacedDigit()
                    .lineLimit(1)
                }
            }

            if showLatestFooter, let point = activePoint {
                HStack(spacing: CBSpacing.sm) {
                    Text(
                        L10n.format(
                            "telemetry.latest.summary",
                            fallback: "Out %@ · %@",
                            TokenFormat.tokens(point.result_tokens),
                            RecordsViewModel.formatDuration(point.duration_ms)
                        )
                    )
                    .font(.system(size: 11))
                    .foregroundColor(hoveredIndex != nil ? .primary : .secondary)
                    .monospacedDigit()
                    .lineLimit(1)

                    Spacer(minLength: CBSpacing.xs)

                    Text(point.tool_name)
                        .font(.system(size: 10.5, weight: .semibold, design: .monospaced))
                        .foregroundStyle(Self.pillTint)
                        .padding(.horizontal, CBSpacing.sm)
                        .padding(.vertical, 2)
                        .background(
                            RoundedRectangle(cornerRadius: CBRadius.xs, style: .continuous)
                                .fill(Self.pillTint.opacity(0.14))
                        )
                        .lineLimit(1)

                    Text(RecordsViewModel.statusLabel(point.status))
                        .font(.system(size: 10.5, weight: .medium))
                        .foregroundStyle(point.status == "ok" ? .secondary : RecordsViewModel.statusColor(point.status))
                        .padding(.horizontal, 5)
                        .padding(.vertical, 2)
                        .background(
                            RoundedRectangle(cornerRadius: CBRadius.xs, style: .continuous)
                                .fill(Color.primary.opacity(0.06))
                        )
                }
            }
        }
        .padding(.horizontal, embedded ? CBSpacing.lg : 10)
        .padding(.vertical, embedded ? 10 : 9)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(embedded ? Color.clear : CBColor.hairline, lineWidth: 0.75)
        )
        .accessibilityElement(children: .combine)
        .accessibilityLabel(accessibilityChartSummary)
    }

    @ViewBuilder
    private var chartCanvasWithOptionalHover: some View {
        let baseCanvas = Canvas { context, size in
            drawChart(in: &context, size: size)
        }
        if #available(macOS 14.0, *) {
            GeometryReader { geo in
                baseCanvas
                    .contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let location):
                            guard series.count > 1, geo.size.width > 12 else {
                                hoveredIndex = series.isEmpty ? nil : 0
                                return
                            }
                            let insetX: CGFloat = 5
                            let plotW = max(1, geo.size.width - insetX * 2)
                            let fraction = min(1, max(0, (location.x - insetX) / plotW))
                            hoveredIndex = Int((fraction * CGFloat(series.count - 1)).rounded())
                        case .ended:
                            hoveredIndex = nil
                        }
                    }
            }
        } else {
            baseCanvas
        }
    }

    private func drawChart(in context: inout GraphicsContext, size: CGSize) {
        guard size.width > 12, size.height > 12, !series.isEmpty else { return }

        let insetX: CGFloat = 5
        let topPad: CGFloat = 7
        let bottomPad: CGFloat = 7
        let plotW = size.width - insetX * 2
        let plotH = size.height - topPad - bottomPad

        let maxTok = max(1.0, Double(series.map(\.total_tokens).max() ?? 1))
        let maxLogDur = max(1.0, series.map { log1p(Double(max(0, $0.duration_ms))) }.max() ?? 1.0)
        let avgTok = Double(series.reduce(0) { $0 + $1.total_tokens }) / Double(series.count)

        func xPos(index: Int) -> CGFloat {
            if series.count == 1 { return insetX + plotW }
            return insetX + plotW * CGFloat(index) / CGFloat(series.count - 1)
        }

        func yForNormalized(_ norm: Double) -> CGFloat {
            let clamped = min(1.0, max(0.0, norm))
            return topPad + plotH * CGFloat(1.0 - clamped)
        }

        let tokenPoints: [CGPoint]
        let latencyPoints: [CGPoint]
        if series.count == 1 {
            let ty = yForNormalized(Double(series[0].total_tokens) / maxTok)
            let ly = yForNormalized(0.15 + 0.80 * (log1p(Double(max(0, series[0].duration_ms))) / maxLogDur))
            tokenPoints = [CGPoint(x: insetX, y: ty), CGPoint(x: insetX + plotW, y: ty)]
            latencyPoints = [CGPoint(x: insetX, y: ly), CGPoint(x: insetX + plotW, y: ly)]
        } else {
            tokenPoints = series.enumerated().map { idx, pt in
                CGPoint(x: xPos(index: idx), y: yForNormalized(Double(pt.total_tokens) / maxTok))
            }
            latencyPoints = series.enumerated().map { idx, pt in
                let durNorm = log1p(Double(max(0, pt.duration_ms))) / maxLogDur
                return CGPoint(x: xPos(index: idx), y: yForNormalized(0.12 + 0.84 * durNorm))
            }
        }

        // Dashed horizontal average reference line for token load
        let avgY = yForNormalized(avgTok / maxTok)
        var avgPath = Path()
        avgPath.move(to: CGPoint(x: insetX, y: avgY))
        avgPath.addLine(to: CGPoint(x: insetX + plotW, y: avgY))
        context.stroke(
            avgPath,
            with: .color(Color.primary.opacity(0.22)),
            style: StrokeStyle(lineWidth: 0.9, dash: [3.5, 3.5])
        )

        // Blue token curve + area gradient
        let tokenLine = Self.smoothPath(through: tokenPoints, minY: topPad, maxY: topPad + plotH)
        var fillPath = tokenLine
        if let first = tokenPoints.first, let last = tokenPoints.last {
            fillPath.addLine(to: CGPoint(x: last.x, y: topPad + plotH))
            fillPath.addLine(to: CGPoint(x: first.x, y: topPad + plotH))
            fillPath.closeSubpath()
        }
        context.fill(
            fillPath,
            with: .linearGradient(
                Gradient(colors: [
                    Self.tokenColor.opacity(0.30),
                    Self.tokenColor.opacity(0.02),
                ]),
                startPoint: CGPoint(x: 0, y: topPad),
                endPoint: CGPoint(x: 0, y: topPad + plotH)
            )
        )
        context.stroke(
            tokenLine,
            with: .color(Self.tokenColor),
            style: StrokeStyle(lineWidth: 1.9, lineCap: .round, lineJoin: .round)
        )

        // Green latency curve
        let latencyLine = Self.smoothPath(through: latencyPoints, minY: topPad, maxY: topPad + plotH)
        context.stroke(
            latencyLine,
            with: .color(Self.latencyColor),
            style: StrokeStyle(lineWidth: 1.7, lineCap: .round, lineJoin: .round)
        )

        // Hovered crosshair + focus dots, otherwise latest-point end dots
        if let idx = hoveredIndex, series.indices.contains(idx), tokenPoints.indices.contains(idx), latencyPoints.indices.contains(idx) {
            let hx = tokenPoints[idx].x
            var guide = Path()
            guide.move(to: CGPoint(x: hx, y: topPad))
            guide.addLine(to: CGPoint(x: hx, y: topPad + plotH))
            context.stroke(guide, with: .color(Color.primary.opacity(0.28)), style: StrokeStyle(lineWidth: 1))
            drawEndDot(in: &context, at: tokenPoints[idx], color: Self.tokenColor)
            drawEndDot(in: &context, at: latencyPoints[idx], color: Self.latencyColor)
        } else {
            if let lastTok = tokenPoints.last {
                drawEndDot(in: &context, at: lastTok, color: Self.tokenColor)
            }
            if let lastLat = latencyPoints.last {
                drawEndDot(in: &context, at: lastLat, color: Self.latencyColor)
            }
        }
    }

    private func drawEndDot(in context: inout GraphicsContext, at pt: CGPoint, color: Color) {
        let halo = CGRect(x: pt.x - 5.5, y: pt.y - 5.5, width: 11, height: 11)
        context.fill(Path(ellipseIn: halo), with: .color(color.opacity(0.28)))
        let dot = CGRect(x: pt.x - 2.8, y: pt.y - 2.8, width: 5.6, height: 5.6)
        context.fill(Path(ellipseIn: dot), with: .color(color))
    }

    /// Monotone-clamped Catmull-Rom cubic spline so curves stay smooth without
    /// overshooting outside the plot bounds.
    private static func smoothPath(through points: [CGPoint], minY: CGFloat, maxY: CGFloat) -> Path {
        var path = Path()
        guard let first = points.first else { return path }
        path.move(to: first)
        guard points.count > 1 else { return path }
        if points.count == 2 {
            path.addLine(to: points[1])
            return path
        }
        for i in 0..<(points.count - 1) {
            let p0 = points[max(0, i - 1)]
            let p1 = points[i]
            let p2 = points[i + 1]
            let p3 = points[min(points.count - 1, i + 2)]

            let cp1x = p1.x + (p2.x - p0.x) / 6.0
            let cp1y = min(maxY, max(minY, p1.y + (p2.y - p0.y) / 6.0))
            let cp2x = p2.x - (p3.x - p1.x) / 6.0
            let cp2y = min(maxY, max(minY, p2.y - (p3.y - p1.y) / 6.0))
            path.addCurve(
                to: p2,
                control1: CGPoint(x: cp1x, y: cp1y),
                control2: CGPoint(x: cp2x, y: cp2y)
            )
        }
        return path
    }
}

// MARK: - Compact MenuBar Telemetry Card

struct MenuBarTokenStatsView: View {
    @ObservedObject var model: MenuBarTokenStatsModel
    let onOpenMoreStats: () -> Void

    private static let badgeTint = CBColor.purple

    var body: some View {
        let stats = model.stats
        let issueCount = (stats?.error_count ?? 0) + (stats?.denied_count ?? 0)

        VStack(alignment: .leading, spacing: 7) {
            // Header: MCP Payload Estimate badge + call count
            HStack(spacing: 6) {
                Text(L10n.text("telemetry.menu.header", fallback: "MCP Payload"))
                    .font(.system(size: 12, weight: .medium))
                    .foregroundColor(.secondary)
                Spacer(minLength: 4)
                Text(L10n.text("telemetry.badge.estimated", fallback: "Est."))
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(Color.purple)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1.5)
                    .background(
                        RoundedRectangle(cornerRadius: 4, style: .continuous)
                            .fill(Color.purple.opacity(0.16))
                    )
                if let stats {
                    Text(L10n.format("telemetry.menu.calls_count", fallback: "%d calls", stats.total_count))
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                        .monospacedDigit()
                }
            }

            if model.unavailable && stats == nil {
                Text(L10n.text("telemetry.menu.unavailable", fallback: "Daemon offline — stats unavailable"))
                    .font(.system(size: 11.5))
                    .foregroundColor(.secondary)
                    .padding(.vertical, 10)
            } else {
                metricRow(
                    label: L10n.text("telemetry.metric.total_tokens", fallback: "Cumulative Token"),
                    value: stats.map { TokenFormat.tokens($0.total_tokens) } ?? "—"
                )
                metricRow(
                    label: L10n.text("telemetry.metric.split", fallback: "Result / Args"),
                    value: stats.map {
                        "\(TokenFormat.tokens($0.total_result_tokens)) / \(TokenFormat.tokens($0.total_args_tokens))"
                    } ?? "—",
                    prominent: false
                )
                metricRow(
                    label: L10n.text("telemetry.metric.avg_call", fallback: "Avg per Call"),
                    value: stats.map { "\(TokenFormat.tokens($0.avg_tokens_per_call)) tok" } ?? "—"
                )
                metricRow(
                    label: L10n.text("telemetry.metric.peak_call", fallback: "Peak Call"),
                    value: stats.map { "\(TokenFormat.tokens($0.peak_call_tokens)) tok" } ?? "—"
                )
                metricRow(
                    label: L10n.text("telemetry.metric.last_call", fallback: "Latest Call"),
                    value: stats.map { "\(TokenFormat.tokens($0.last_call_tokens)) tok" } ?? "—"
                )

                TelemetryTrendChartView(
                    series: stats?.recent_series ?? [],
                    chartHeight: 68,
                    showHeader: true,
                    showLatestFooter: true
                )
                .padding(.top, 2)

                metricRow(
                    label: L10n.text("telemetry.metric.success_rate", fallback: "Success Rate"),
                    value: stats.map { TokenFormat.successRate($0) } ?? "—"
                )
                .padding(.top, 1)
            }

            // Footer: More Stats ›  +  Errors N
            HStack(spacing: 8) {
                Button(action: onOpenMoreStats) {
                    HStack(spacing: 4) {
                        Text(L10n.text("telemetry.menu.more", fallback: "More Stats"))
                            .font(.system(size: 12.5, weight: .semibold))
                            .foregroundColor(.primary)
                        Image(systemName: "chevron.right")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundColor(.secondary)
                    }
                    .padding(.vertical, 2)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Spacer()

                if let stats {
                    if issueCount > 0 {
                        Text(L10n.format("telemetry.menu.errors", fallback: "Errors %d", issueCount))
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundColor(CBColor.danger)
                            .monospacedDigit()
                    } else if stats.total_count > 0 {
                        Text(L10n.text("telemetry.menu.healthy", fallback: "All OK"))
                            .font(.system(size: 11))
                            .foregroundColor(CBColor.positive)
                    }
                }
            }
            .padding(.top, 1)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(width: 296)
    }

    private func metricRow(label: String, value: String, prominent: Bool = true) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(label)
                .font(.system(size: 12))
                .foregroundColor(.secondary)
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)
            Spacer(minLength: 6)
            Text(value)
                .font(.system(size: prominent ? 13 : 11.5, weight: prominent ? .semibold : .medium, design: .rounded))
                .foregroundColor(prominent ? .primary : .primary.opacity(0.86))
                .monospacedDigit()
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)
        }
    }
}

// MARK: - Records Window Collapsible Telemetry Panel

struct RecordsTelemetryDrawerView: View {
    let stats: RuntimeToolCallStats
    let selectedToolFilter: String
    let onSelectTool: (String) -> Void
    var onClose: (() -> Void)? = nil

    private static let resultBarColor = CBColor.info
    private static let argsBarColor = CBColor.purple

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            // Header disclaimer line
            HStack(alignment: .top, spacing: CBSpacing.sm) {
                CBWrapLayout(spacing: CBSpacing.md, lineSpacing: CBSpacing.xs) {
                    HStack(spacing: 5) {
                        Image(systemName: "chart.xyaxis.line")
                            .font(.system(size: 11.5, weight: .semibold))
                            .foregroundColor(.accentColor)
                        Text(L10n.text("telemetry.panel.title", fallback: "MCP Payload Token Telemetry"))
                            .font(.system(size: 12, weight: .semibold))
                            .lineLimit(1)
                    }

                    Text(L10n.text("telemetry.panel.disclaimer", fallback: "Estimated from untruncated MCP payloads (not OpenAI cloud billing)"))
                        .font(.system(size: 11))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                        .truncationMode(.tail)

                    if stats.truncated_result_count > 0 {
                        Text(
                            L10n.format(
                                "telemetry.panel.truncated_note",
                                fallback: "%d large outputs measured before audit truncation",
                                stats.truncated_result_count
                            )
                        )
                        .font(.system(size: 10.5))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(
                            RoundedRectangle(cornerRadius: CBRadius.xs, style: .continuous)
                                .fill(Color.secondary.opacity(0.10))
                        )
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                if let onClose {
                    Button(action: onClose) {
                        Image(systemName: "xmark")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundColor(.secondary)
                            .frame(width: 22, height: 22)
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain)
                    .help(L10n.text("common.close", fallback: "Close"))
                    .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
                }
            }

            // Responsive KPI strip (4-col → 2×2 on narrow panes)
            ViewThatFits(in: .horizontal) {
                HStack(spacing: CBSpacing.md) {
                    drawerKPIs
                }
                VStack(spacing: CBSpacing.md) {
                    HStack(spacing: CBSpacing.md) {
                        compactKPI(
                            title: L10n.text("telemetry.metric.total_tokens", fallback: "Cumulative Token"),
                            value: TokenFormat.tokens(stats.total_tokens),
                            sub: L10n.format(
                                "telemetry.kpi.args_result_sub",
                                fallback: "In %@ · Out %@",
                                TokenFormat.tokens(stats.total_args_tokens),
                                TokenFormat.tokens(stats.total_result_tokens)
                            )
                        )
                        compactKPI(
                            title: L10n.text("telemetry.kpi.avg_peak", fallback: "Avg / Peak"),
                            value: TokenFormat.tokens(stats.avg_tokens_per_call),
                            sub: L10n.format(
                                "telemetry.kpi.peak_sub",
                                fallback: "Peak %@",
                                TokenFormat.tokens(stats.peak_call_tokens)
                            )
                        )
                    }
                    HStack(spacing: CBSpacing.md) {
                        compactKPI(
                            title: L10n.text("telemetry.kpi.payload_bytes", fallback: "Payload Volume"),
                            value: TokenFormat.bytes(stats.total_args_bytes + stats.total_result_bytes),
                            sub: L10n.format(
                                "telemetry.kpi.result_share",
                                fallback: "Out %@",
                                TokenFormat.sharePercent(stats.total_result_bytes, of: stats.total_args_bytes + stats.total_result_bytes)
                            )
                        )
                        compactKPI(
                            title: L10n.text("telemetry.kpi.health", fallback: "Latency / OK"),
                            value: RecordsViewModel.formatDuration(stats.avg_duration_ms),
                            sub: TokenFormat.successRate(stats)
                        )
                    }
                }
            }

            ViewThatFits(in: .horizontal) {
                HStack(alignment: .top, spacing: CBSpacing.lg) {
                    TelemetryTrendChartView(
                        series: stats.recent_series,
                        chartHeight: 84,
                        showHeader: true,
                        showLatestFooter: true,
                        embedded: true
                    )
                    .frame(minWidth: 260, maxWidth: .infinity)

                    topToolsBreakdownBox
                        .frame(width: 248, alignment: .topLeading)
                }

                VStack(alignment: .leading, spacing: CBSpacing.md) {
                    TelemetryTrendChartView(
                        series: stats.recent_series,
                        chartHeight: 80,
                        showHeader: true,
                        showLatestFooter: true,
                        embedded: true
                    )
                    topToolsBreakdownBox
                }
            }
        }
        .padding(.horizontal, CBSpacing.xl)
        .padding(.vertical, CBSpacing.md)
        .background(CBColor.surface.opacity(0.65))
    }

    @ViewBuilder
    private var drawerKPIs: some View {
        compactKPI(
            title: L10n.text("telemetry.metric.total_tokens", fallback: "Cumulative Token"),
            value: TokenFormat.tokens(stats.total_tokens),
            sub: L10n.format(
                "telemetry.kpi.args_result_sub",
                fallback: "In %@ · Out %@",
                TokenFormat.tokens(stats.total_args_tokens),
                TokenFormat.tokens(stats.total_result_tokens)
            )
        )
        compactKPI(
            title: L10n.text("telemetry.kpi.avg_peak", fallback: "Avg / Peak"),
            value: TokenFormat.tokens(stats.avg_tokens_per_call),
            sub: L10n.format(
                "telemetry.kpi.peak_sub",
                fallback: "Peak %@",
                TokenFormat.tokens(stats.peak_call_tokens)
            )
        )
        compactKPI(
            title: L10n.text("telemetry.kpi.payload_bytes", fallback: "Payload Volume"),
            value: TokenFormat.bytes(stats.total_args_bytes + stats.total_result_bytes),
            sub: L10n.format(
                "telemetry.kpi.result_share",
                fallback: "Out %@",
                TokenFormat.sharePercent(stats.total_result_bytes, of: stats.total_args_bytes + stats.total_result_bytes)
            )
        )
        compactKPI(
            title: L10n.text("telemetry.kpi.health", fallback: "Latency / OK"),
            value: RecordsViewModel.formatDuration(stats.avg_duration_ms),
            sub: TokenFormat.successRate(stats)
        )
    }

    private var topToolsBreakdownBox: some View {
        VStack(alignment: .leading, spacing: CBSpacing.sm) {
            HStack {
                Text(L10n.text("telemetry.breakdown.title", fallback: "Top Tools by Est. Tokens"))
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                Spacer()
                HStack(spacing: CBSpacing.md) {
                    legendDot(color: Self.argsBarColor, label: L10n.text("telemetry.legend.args", fallback: "Args"))
                    legendDot(color: Self.resultBarColor, label: L10n.text("telemetry.legend.result", fallback: "Result"))
                }
                .fixedSize(horizontal: true, vertical: false)
            }

            if stats.tool_breakdown.isEmpty {
                Text(L10n.text("telemetry.breakdown.empty", fallback: "No tool data yet"))
                    .font(.system(size: 11))
                    .foregroundColor(.secondary)
                    .padding(.vertical, CBSpacing.lg)
            } else {
                let topItems = Array(stats.tool_breakdown.prefix(6))
                let maxToolTokens = max(1, topItems.map(\.total_tokens).max() ?? 1)
                VStack(spacing: 5) {
                    ForEach(topItems) { item in
                        TelemetryToolBreakdownRow(
                            item: item,
                            maxToolTokens: maxToolTokens,
                            grandTotal: max(1, stats.total_tokens),
                            isActive: selectedToolFilter == item.tool_name,
                            argsColor: Self.argsBarColor,
                            resultColor: Self.resultBarColor,
                            onSelect: {
                                onSelectTool(selectedToolFilter == item.tool_name ? "" : item.tool_name)
                            }
                        )
                    }
                }
            }
        }
        .padding(.horizontal, CBSpacing.lg)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .background(
            RoundedRectangle(cornerRadius: CBRadius.md, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
    }

    private func compactKPI(title: String, value: String, sub: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.system(size: 10.5, weight: .medium))
                .foregroundColor(.secondary)
                .lineLimit(1)
            Text(value)
                .font(.system(size: 15, weight: .semibold, design: .rounded))
                .foregroundColor(.primary)
                .monospacedDigit()
                .lineLimit(1)
            Text(sub)
                .font(.system(size: 10))
                .foregroundColor(.secondary)
                .monospacedDigit()
                .lineLimit(1)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
    }

    private func legendDot(color: Color, label: String) -> some View {
        HStack(spacing: 3) {
            Circle().fill(color).frame(width: 5.5, height: 5.5)
            Text(label)
                .font(.system(size: 9.5))
                .foregroundColor(.secondary)
        }
    }

}

private struct TelemetryToolBreakdownRow: View {
    let item: RuntimeToolTokenBreakdown
    let maxToolTokens: Int
    let grandTotal: Int
    let isActive: Bool
    let argsColor: Color
    let resultColor: Color
    let onSelect: () -> Void
    @State private var isHovered = false

    var body: some View {
        let totalFrac = min(1.0, max(0.02, Double(item.total_tokens) / Double(maxToolTokens)))
        let argsRatio = item.total_tokens > 0 ? Double(item.args_tokens) / Double(item.total_tokens) : 0.0

        Button(action: onSelect) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: CBSpacing.sm) {
                    Text(item.tool_name)
                        .font(.system(size: 11, weight: isActive ? .semibold : .medium, design: .monospaced))
                        .foregroundColor(isActive ? .accentColor : .primary)
                        .lineLimit(1)
                    Text("\(item.call_count)×")
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                    Spacer(minLength: CBSpacing.xs)
                    Text(TokenFormat.tokens(item.total_tokens))
                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                        .foregroundColor(.primary)
                        .monospacedDigit()
                    Text(TokenFormat.sharePercent(item.total_tokens, of: grandTotal))
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                        .frame(width: 32, alignment: .trailing)
                }

                GeometryReader { geo in
                    let fullW = geo.size.width * CGFloat(totalFrac)
                    let argsW = fullW * CGFloat(argsRatio)
                    let resW = max(0, fullW - argsW)

                    ZStack(alignment: .leading) {
                        Capsule()
                            .fill(Color.primary.opacity(0.07))
                        HStack(spacing: 0) {
                            if argsW > 0.5 {
                                Rectangle()
                                    .fill(argsColor.opacity(0.85))
                                    .frame(width: argsW)
                            }
                            if resW > 0.5 {
                                Rectangle()
                                    .fill(resultColor.opacity(0.88))
                                    .frame(width: resW)
                            }
                        }
                        .clipShape(Capsule())
                    }
                }
                .frame(height: 5)
            }
            .padding(.horizontal, CBSpacing.sm)
            .padding(.vertical, 3.5)
            .background(
                RoundedRectangle(cornerRadius: CBRadius.sm, style: .continuous)
                    .fill(isActive ? CBColor.selectedFill : (isHovered ? CBColor.hoverFill : Color.clear))
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .cbHover($isHovered)
        .accessibilityLabel("\(item.tool_name), \(item.call_count) calls, \(TokenFormat.tokens(item.total_tokens)) tokens, \(TokenFormat.sharePercent(item.total_tokens, of: grandTotal))")
    }
}
