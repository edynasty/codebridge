import AppKit
import SwiftUI

// MARK: - Semantic Design Tokens (Adaptive Light / Dark macOS)

enum CBColor {
    static let canvas = Color(nsColor: .windowBackgroundColor)
    static let surface = Color(nsColor: .controlBackgroundColor)
    static let surfaceElevated = Color(nsColor: .textBackgroundColor)
    static let surfaceRecessed = Color.primary.opacity(0.032)
    static let surfaceCode = Color(nsColor: .textBackgroundColor).opacity(0.75)

    static let hairline = Color.primary.opacity(0.085)
    static let hairlineStrong = Color.primary.opacity(0.15)
    static let hoverFill = Color.primary.opacity(0.045)
    static let selectedFill = Color.accentColor.opacity(0.13)

    static let positive = Color(nsColor: .systemGreen)
    static let warning = Color(nsColor: .systemOrange)
    static let danger = Color(nsColor: .systemRed)
    static let info = Color(nsColor: .systemBlue)
    static let purple = Color(nsColor: .systemPurple)
    static let teal = Color(nsColor: .systemTeal)
    static let neutral = Color.secondary
}

// MARK: - Squircle Icon Badge (macOS System Settings / OrbStack style)

struct CBIconBadge: View {
    enum Style {
        case tinted
        case solid
    }

    let systemName: String
    let tint: Color
    var size: CGFloat = 28
    var symbolSize: CGFloat = 13
    var style: Style = .tinted

    var body: some View {
        let radius = size * 0.28
        ZStack {
            RoundedRectangle(cornerRadius: radius, style: .continuous)
                .fill(backgroundFill)
            RoundedRectangle(cornerRadius: radius, style: .continuous)
                .strokeBorder(borderColor, lineWidth: 0.5)
            Image(systemName: systemName)
                .font(.system(size: symbolSize, weight: .semibold))
                .foregroundStyle(foregroundColor)
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    private var backgroundFill: AnyShapeStyle {
        switch style {
        case .tinted:
            return AnyShapeStyle(tint.opacity(0.13))
        case .solid:
            return AnyShapeStyle(
                LinearGradient(
                    colors: [tint.opacity(0.95), tint],
                    startPoint: .top,
                    endPoint: .bottom
                )
            )
        }
    }

    private var borderColor: Color {
        switch style {
        case .tinted: return tint.opacity(0.22)
        case .solid: return Color.white.opacity(0.22)
        }
    }

    private var foregroundColor: Color {
        switch style {
        case .tinted: return tint
        case .solid: return .white
        }
    }
}

// MARK: - Status Pill

struct CBStatusBadge: View {
    let text: String
    let tint: Color
    var showDot: Bool = true
    var compact: Bool = false

    var body: some View {
        HStack(spacing: compact ? 4 : 5) {
            if showDot {
                Circle()
                    .fill(tint)
                    .frame(width: compact ? 5.5 : 6.5, height: compact ? 5.5 : 6.5)
            }
            Text(text)
                .font(.system(size: compact ? 10.5 : 11, weight: .semibold))
                .foregroundStyle(tint)
                .lineLimit(1)
        }
        .padding(.horizontal, compact ? 7 : 9)
        .padding(.vertical, compact ? 2.5 : 3.5)
        .background(
            Capsule()
                .fill(tint.opacity(0.12))
        )
        .overlay(
            Capsule()
                .strokeBorder(tint.opacity(0.22), lineWidth: 0.5)
        )
    }
}

// MARK: - Top-Level Surface Card (Never Nested)

struct CBCard<HeaderTrailing: View, Content: View>: View {
    let title: String?
    let subtitle: String?
    let icon: String?
    let iconTint: Color
    let padding: CGFloat
    let fillHeight: Bool
    let headerTrailing: HeaderTrailing
    let content: Content

    init(
        title: String? = nil,
        subtitle: String? = nil,
        icon: String? = nil,
        iconTint: Color = CBColor.info,
        padding: CGFloat = 16,
        fillHeight: Bool = false,
        @ViewBuilder headerTrailing: () -> HeaderTrailing,
        @ViewBuilder content: () -> Content
    ) {
        self.title = title
        self.subtitle = subtitle
        self.icon = icon
        self.iconTint = iconTint
        self.padding = padding
        self.fillHeight = fillHeight
        self.headerTrailing = headerTrailing()
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if title != nil || icon != nil {
                HStack(alignment: (subtitle?.isEmpty == false) ? .top : .center, spacing: 10) {
                    if let icon {
                        CBIconBadge(systemName: icon, tint: iconTint, size: 28, symbolSize: 13)
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        if let title {
                            Text(title)
                                .font(.system(size: 13.5, weight: .semibold))
                                .foregroundStyle(.primary)
                        }
                        if let subtitle, !subtitle.isEmpty {
                            Text(subtitle)
                                .font(.system(size: 11.5))
                                .foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    Spacer(minLength: 8)
                    headerTrailing
                }
            }
            content
        }
        .padding(padding)
        .frame(maxWidth: .infinity, maxHeight: fillHeight ? .infinity : nil, alignment: .topLeading)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(CBColor.surface)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(CBColor.hairline, lineWidth: 0.75)
        )
        .shadow(color: Color.black.opacity(0.03), radius: 3, x: 0, y: 1)
    }
}

extension CBCard where HeaderTrailing == EmptyView {
    init(
        title: String? = nil,
        subtitle: String? = nil,
        icon: String? = nil,
        iconTint: Color = CBColor.info,
        padding: CGFloat = 16,
        fillHeight: Bool = false,
        @ViewBuilder content: () -> Content
    ) {
        self.init(
            title: title,
            subtitle: subtitle,
            icon: icon,
            iconTint: iconTint,
            padding: padding,
            fillHeight: fillHeight,
            headerTrailing: { EmptyView() },
            content: content
        )
    }
}

// MARK: - Hover-Responsive Interactive Tile

struct CBInteractiveTile<Content: View>: View {
    let accentTint: Color
    let action: () -> Void
    let content: Content
    @State private var isHovered = false

    init(
        accentTint: Color = .accentColor,
        action: @escaping () -> Void,
        @ViewBuilder content: () -> Content
    ) {
        self.accentTint = accentTint
        self.action = action
        self.content = content()
    }

    var body: some View {
        Button(action: action) {
            content
                .padding(14)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .fill(isHovered ? CBColor.surfaceElevated : CBColor.surface)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .strokeBorder(
                            isHovered ? accentTint.opacity(0.42) : CBColor.hairline,
                            lineWidth: isHovered ? 1 : 0.75
                        )
                )
                .shadow(color: Color.black.opacity(isHovered ? 0.06 : 0.025), radius: isHovered ? 5 : 2, x: 0, y: 1)
        }
        .buttonStyle(.plain)
        .onHover { hovering in
            withAnimation(.easeOut(duration: 0.12)) {
                isHovered = hovering
            }
        }
    }
}

// MARK: - Clean Setting Row (Replaces Sluggish Grouped Form)

struct CBFormRow<Control: View>: View {
    let title: String
    let subtitle: String?
    let showDivider: Bool
    let control: Control

    init(
        _ title: String,
        subtitle: String? = nil,
        showDivider: Bool = true,
        @ViewBuilder control: () -> Control
    ) {
        self.title = title
        self.subtitle = subtitle
        self.showDivider = showDivider
        self.control = control()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 16) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(.system(size: 12.5, weight: .medium))
                        .foregroundStyle(.primary)
                    if let subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                Spacer(minLength: 12)
                control
            }
            .padding(.vertical, 8)
            if showDivider {
                Divider().opacity(0.6)
            }
        }
    }
}

// MARK: - Key-Value Compact Info Row

struct CBKeyValueRow<Value: View>: View {
    let label: String
    let value: Value

    init(_ label: String, @ViewBuilder value: () -> Value) {
        self.label = label
        self.value = value()
    }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(label)
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
                .frame(minWidth: 92, alignment: .leading)
            Spacer(minLength: 8)
            value
        }
        .padding(.vertical, 3)
    }
}

// MARK: - Copyable Monospace Chip

struct CBCopyableChip: View {
    let label: String?
    let value: String
    var maxWidth: CGFloat? = nil
    @State private var copied = false
    @State private var isHovered = false

    init(_ label: String? = nil, value: String, maxWidth: CGFloat? = nil) {
        self.label = label
        self.value = value
        self.maxWidth = maxWidth
    }

    var body: some View {
        Button {
            let pb = NSPasteboard.general
            pb.clearContents()
            pb.setString(value, forType: .string)
            copied = true
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) {
                copied = false
            }
        } label: {
            HStack(spacing: 6) {
                if let label, !label.isEmpty {
                    Text(label)
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundStyle(.secondary)
                }
                Text(value)
                    .font(.system(size: 11.5, design: .monospaced))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Image(systemName: copied ? "checkmark" : "doc.on.doc")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(copied ? CBColor.positive : .secondary)
            }
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .frame(maxWidth: maxWidth, alignment: .leading)
            .background(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .fill(isHovered ? CBColor.hoverFill : CBColor.surfaceRecessed)
            )
            .overlay(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .strokeBorder(copied ? CBColor.positive.opacity(0.45) : CBColor.hairline, lineWidth: 0.75)
            )
        }
        .buttonStyle(.plain)
        .help(L10n.text("common.copy", fallback: "Copy"))
        .onHover { hovering in
            withAnimation(.easeOut(duration: 0.1)) {
                isHovered = hovering
            }
        }
    }
}

// MARK: - Recessed Code Snippet Box (Fast, Non-NSTableView)

struct CBCodeSnippetBox: View {
    let title: String
    let code: String
    let copied: Bool
    let copyLabel: String
    let copiedLabel: String
    let onCopy: () -> Void
    var maxHeight: CGFloat = 190

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "curlybraces")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(.secondary)
                Text(title)
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.secondary)
                Spacer()
                Button(action: onCopy) {
                    Label(copied ? copiedLabel : copyLabel, systemImage: copied ? "checkmark" : "doc.on.doc")
                        .font(.system(size: 11, weight: .medium))
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)
            }
            .padding(.horizontal, 11)
            .padding(.vertical, 7)
            .background(CBColor.surfaceRecessed)

            Divider().opacity(0.6)

            ScrollView([.horizontal, .vertical], showsIndicators: true) {
                Text(code)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.primary)
                    .textSelection(.enabled)
                    .padding(11)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: maxHeight)
            .background(CBColor.surfaceCode)
        }
        .clipShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(CBColor.hairline, lineWidth: 0.75)
        )
    }
}

// MARK: - Segmented Pill Tab Bar for Channels

struct CBTabItem<ID: Hashable>: Identifiable {
    let id: ID
    let title: String
    let icon: String
    var statusColor: Color? = nil
    var badgeCount: Int = 0
}

struct CBSegmentedTabBar<ID: Hashable>: View {
    let items: [CBTabItem<ID>]
    @Binding var selection: ID

    var body: some View {
        HStack(spacing: 4) {
            ForEach(items) { item in
                CBSegmentedTabButton(
                    item: item,
                    isSelected: selection == item.id,
                    action: {
                        withAnimation(.easeOut(duration: 0.14)) {
                            selection = item.id
                        }
                    }
                )
            }
        }
        .padding(4)
        .background(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(CBColor.hairline, lineWidth: 0.75)
        )
    }
}

private struct CBSegmentedTabButton<ID: Hashable>: View {
    let item: CBTabItem<ID>
    let isSelected: Bool
    let action: () -> Void
    @State private var isHovered = false

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: item.icon)
                    .font(.system(size: 11.5, weight: isSelected ? .semibold : .medium))
                    .foregroundStyle(isSelected ? Color.accentColor : .secondary)
                Text(item.title)
                    .font(.system(size: 12, weight: isSelected ? .semibold : .medium))
                    .foregroundStyle(isSelected ? .primary : .secondary)
                    .lineLimit(1)
                if let dot = item.statusColor {
                    Circle()
                        .fill(dot)
                        .frame(width: 6, height: 6)
                }
                if item.badgeCount > 0 {
                    Text("\(item.badgeCount)")
                        .font(.system(size: 10, weight: .bold).monospacedDigit())
                        .foregroundStyle(isSelected ? .white : .secondary)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(
                            Capsule().fill(isSelected ? Color.accentColor : Color.primary.opacity(0.1))
                        )
                }
            }
            .padding(.horizontal, 11)
            .padding(.vertical, 6.5)
            .frame(maxWidth: .infinity)
            .background(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .fill(isSelected ? CBColor.surfaceElevated : (isHovered ? CBColor.hoverFill : Color.clear))
            )
            .overlay(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .strokeBorder(isSelected ? CBColor.hairline : Color.clear, lineWidth: 0.75)
            )
            .shadow(color: isSelected ? Color.black.opacity(0.05) : .clear, radius: 2, x: 0, y: 1)
        }
        .buttonStyle(.plain)
        .onHover { hovering in
            withAnimation(.easeOut(duration: 0.1)) {
                isHovered = hovering
            }
        }
    }
}

// MARK: - Inline Feedback Banner

struct CBBanner: View {
    let message: String
    let tint: Color
    let icon: String
    var onDismiss: (() -> Void)? = nil

    var body: some View {
        HStack(alignment: .center, spacing: 9) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(tint)
            Text(message)
                .font(.system(size: 12))
                .foregroundStyle(.primary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 4)
            if let onDismiss {
                Button {
                    withAnimation(.easeOut(duration: 0.16)) {
                        onDismiss()
                    }
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 10.5, weight: .medium))
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
                .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(tint.opacity(0.09))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .strokeBorder(tint.opacity(0.24), lineWidth: 0.75)
        )
    }
}

// MARK: - Consistent Pane Header

struct CBPaneHeader<Trailing: View>: View {
    let title: String
    let subtitle: String?
    let trailing: Trailing

    init(
        title: String,
        subtitle: String? = nil,
        @ViewBuilder trailing: () -> Trailing
    ) {
        self.title = title
        self.subtitle = subtitle
        self.trailing = trailing()
    }

    var body: some View {
        HStack(alignment: .center, spacing: 14) {
            VStack(alignment: .leading, spacing: 3) {
                Text(title)
                    .font(.system(size: 20, weight: .semibold))
                    .foregroundStyle(.primary)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
            }
            Spacer(minLength: 12)
            trailing
        }
    }
}

extension CBPaneHeader where Trailing == EmptyView {
    init(title: String, subtitle: String? = nil) {
        self.init(title: title, subtitle: subtitle) { EmptyView() }
    }
}

// MARK: - Compact Metric Cell (Recessed, No Nested Card Border)

struct CBMetricCell: View {
    let label: String
    let value: String
    var detail: String? = nil
    var tint: Color = .primary

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(label)
                .font(.system(size: 10.5, weight: .medium))
                .foregroundStyle(.secondary)
                .lineLimit(1)
            Text(value)
                .font(.system(size: 20, weight: .semibold, design: .rounded).monospacedDigit())
                .foregroundStyle(tint)
                .lineLimit(1)
            if let detail, !detail.isEmpty {
                Text(detail)
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
    }
}
