import AppKit
import SwiftUI

// MARK: - Spatial & Radius Tokens (4/8pt Grid)

enum CBSpacing {
    static let xxs: CGFloat = 2
    static let xs: CGFloat = 4
    static let sm: CGFloat = 6
    static let md: CGFloat = 8
    static let lg: CGFloat = 12
    static let xl: CGFloat = 16
    static let xxl: CGFloat = 20
    static let xxxl: CGFloat = 24
    static let page: CGFloat = 28
}

enum CBRadius {
    static let xs: CGFloat = 4
    static let sm: CGFloat = 6
    static let md: CGFloat = 8
    static let lg: CGFloat = 12
    static let xl: CGFloat = 16
}

// MARK: - Motion Helpers (Reduce Motion & Asymmetric Hover)

enum CBMotion {
    static let hoverExit: Animation = .easeOut(duration: 0.12)
    static let standard: Animation = .easeOut(duration: 0.16)
    static let emphasis: Animation = .easeOut(duration: 0.20)

    static func perform(reduceMotion: Bool, _ animation: Animation = standard, _ body: () -> Void) {
        if reduceMotion {
            body()
        } else {
            withAnimation(animation, body)
        }
    }

    static func setHover(reduceMotion: Bool, hovering: Bool, assign: (Bool) -> Void) {
        if hovering || reduceMotion {
            // Instant 0ms hover-in on desktop pointers, or immediate when Reduce Motion is active.
            assign(hovering)
        } else {
            withAnimation(hoverExit) {
                assign(false)
            }
        }
    }
}

private struct CBHoverTrackingModifier: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Binding var isHovered: Bool

    func body(content: Content) -> some View {
        content.onHover { hovering in
            CBMotion.setHover(reduceMotion: reduceMotion, hovering: hovering) {
                isHovered = $0
            }
        }
    }
}

extension View {
    func cbHover(_ isHovered: Binding<Bool>) -> some View {
        modifier(CBHoverTrackingModifier(isHovered: isHovered))
    }
}

// MARK: - Semantic Design Tokens (Adaptive Light / Dark macOS Liquid Glass)

enum CBColor {
    private static func dynamicColor(
        dark: (CGFloat, CGFloat, CGFloat),
        light: (CGFloat, CGFloat, CGFloat),
        darkAlpha: CGFloat,
        lightAlpha: CGFloat
    ) -> Color {
        Color(nsColor: NSColor(name: nil) { appearance in
            let isDark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            let rgb = isDark ? dark : light
            let alpha = isDark ? darkAlpha : lightAlpha
            return NSColor(red: rgb.0, green: rgb.1, blue: rgb.2, alpha: alpha)
        })
    }

    static let canvas = Color(nsColor: .windowBackgroundColor)
    static let surface = dynamicColor(dark: (1.0, 1.0, 1.0), light: (1.0, 1.0, 1.0), darkAlpha: 0.075, lightAlpha: 0.72)
    static let surfaceElevated = dynamicColor(dark: (1.0, 1.0, 1.0), light: (1.0, 1.0, 1.0), darkAlpha: 0.12, lightAlpha: 0.86)
    static let surfaceRecessed = dynamicColor(dark: (1.0, 1.0, 1.0), light: (0.0, 0.0, 0.0), darkAlpha: 0.048, lightAlpha: 0.036)
    static let surfaceCode = dynamicColor(dark: (0.0, 0.0, 0.0), light: (0.0, 0.0, 0.0), darkAlpha: 0.28, lightAlpha: 0.035)
    static let sidebarSurface = Color.clear
    static let underlay = dynamicColor(dark: (1.0, 1.0, 1.0), light: (0.0, 0.0, 0.0), darkAlpha: 0.03, lightAlpha: 0.02)

    static let hairline = Color.primary.opacity(0.095)
    static let hairlineStrong = Color.primary.opacity(0.18)
    static let hoverFill = Color.primary.opacity(0.065)
    static let selectedFill = Color.accentColor.opacity(0.18)

    static let positive = Color(nsColor: .systemGreen)
    static let warning = Color(nsColor: .systemOrange)
    static let danger = Color(nsColor: .systemRed)
    static let info = Color(nsColor: .systemBlue)
    static let purple = Color(nsColor: .systemPurple)
    static let teal = Color(nsColor: .systemTeal)
    static let indigo = Color(nsColor: .systemIndigo)
    static let pink = Color(nsColor: .systemPink)
    static let amber = Color(nsColor: .systemYellow)
    static let neutral = Color.secondary

    static func hairline(contrast: ColorSchemeContrast) -> Color {
        contrast == .increased ? Color.primary.opacity(0.34) : Color.primary.opacity(0.10)
    }

    static func strongBorder(contrast: ColorSchemeContrast) -> Color {
        contrast == .increased ? Color.primary.opacity(0.52) : Color.primary.opacity(0.20)
    }

    static func topRimGradient(contrast: ColorSchemeContrast, colorScheme: ColorScheme) -> LinearGradient {
        if contrast == .increased {
            let solid = Color.primary.opacity(0.38)
            return LinearGradient(colors: [solid, solid], startPoint: .top, endPoint: .bottom)
        }
        if colorScheme == .dark {
            return LinearGradient(
                colors: [
                    Color.white.opacity(0.24),
                    Color.white.opacity(0.06),
                    Color.white.opacity(0.11),
                ],
                startPoint: .top,
                endPoint: .bottom
            )
        }
        return LinearGradient(
            colors: [
                Color.white.opacity(0.92),
                Color.black.opacity(0.05),
                Color.black.opacity(0.09),
            ],
            startPoint: .top,
            endPoint: .bottom
        )
    }

    static func paneUnderlay(reduceTransparency: Bool) -> Color {
        reduceTransparency ? canvas : underlay
    }

    static func cardSurface(colorScheme: ColorScheme, reduceTransparency: Bool) -> Color {
        if reduceTransparency {
            return canvas
        }
        return colorScheme == .dark
            ? Color(red: 0.145, green: 0.155, blue: 0.185).opacity(0.76)
            : Color(nsColor: .controlBackgroundColor).opacity(0.84)
    }

    static func headerBarFill(reduceTransparency: Bool) -> Color {
        reduceTransparency ? canvas : surface.opacity(0.6)
    }

    static func cardShadow(contrast: ColorSchemeContrast) -> Color {
        contrast == .increased ? .clear : Color.black.opacity(0.14)
    }

    static func cardShadow(contrast: ColorSchemeContrast, colorScheme: ColorScheme) -> Color {
        contrast == .increased ? .clear : Color.black.opacity(colorScheme == .dark ? 0.26 : 0.075)
    }
}

// MARK: - Native Behind-Window Vibrancy & Liquid Glass Primitives

struct CBVisualEffectBackground: NSViewRepresentable {
    var material: NSVisualEffectView.Material = .underWindowBackground
    var blendingMode: NSVisualEffectView.BlendingMode = .behindWindow
    var state: NSVisualEffectView.State = .followsWindowActiveState

    func makeNSView(context: Context) -> NSVisualEffectView {
        let view = NSVisualEffectView()
        view.material = material
        view.blendingMode = blendingMode
        view.state = state
        return view
    }

    func updateNSView(_ nsView: NSVisualEffectView, context: Context) {
        nsView.material = material
        nsView.blendingMode = blendingMode
        nsView.state = state
    }
}

struct CBWindowBackdrop: View {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        if reduceTransparency || contrast == .increased {
            Color(nsColor: .windowBackgroundColor)
                .ignoresSafeArea()
        } else {
            ZStack {
                CBVisualEffectBackground(
                    material: .underWindowBackground,
                    blendingMode: .behindWindow,
                    state: .followsWindowActiveState
                )
                if colorScheme == .dark {
                    Color(red: 0.085, green: 0.095, blue: 0.125).opacity(0.42)
                    RadialGradient(
                        colors: [CBColor.info.opacity(0.11), Color.clear],
                        center: .topLeading,
                        startRadius: 20,
                        endRadius: 520
                    )
                    RadialGradient(
                        colors: [CBColor.teal.opacity(0.08), Color.clear],
                        center: .bottomTrailing,
                        startRadius: 20,
                        endRadius: 480
                    )
                } else {
                    Color(nsColor: .windowBackgroundColor).opacity(0.58)
                    RadialGradient(
                        colors: [CBColor.info.opacity(0.075), Color.clear],
                        center: .topLeading,
                        startRadius: 20,
                        endRadius: 520
                    )
                    RadialGradient(
                        colors: [CBColor.indigo.opacity(0.055), Color.clear],
                        center: .bottomTrailing,
                        startRadius: 20,
                        endRadius: 480
                    )
                }
            }
            .ignoresSafeArea()
        }
    }
}

struct CBPaneUnderlay: View {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency

    var body: some View {
        if reduceTransparency {
            CBColor.canvas
        } else {
            Rectangle()
                .fill(.ultraThinMaterial)
                .overlay(alignment: .trailing) {
                    Rectangle()
                        .fill(CBColor.hairline)
                        .frame(width: 0.5)
                }
        }
    }
}

struct CBHeaderBarBackground: View {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency

    var body: some View {
        if reduceTransparency {
            CBColor.canvas
        } else {
            Rectangle()
                .fill(.bar)
                .overlay(alignment: .bottom) {
                    Rectangle()
                        .fill(CBColor.hairline)
                        .frame(height: 0.5)
                }
        }
    }
}

struct CBGlassContainer<Content: View>: View {
    var spacing: CGFloat? = nil
    let content: Content

    init(spacing: CGFloat? = nil, @ViewBuilder content: () -> Content) {
        self.spacing = spacing
        self.content = content()
    }

    var body: some View {
        if #available(macOS 26.0, *) {
            GlassEffectContainer(spacing: spacing) {
                content
            }
        } else {
            content
        }
    }
}

private struct CBGlassSurfaceModifier<S: InsettableShape>: ViewModifier {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let shape: S
    let tint: Color?
    let interactive: Bool
    let clear: Bool

    @ViewBuilder
    func body(content: Content) -> some View {
        if #available(macOS 26.0, *) {
            if !reduceTransparency && contrast != .increased {
                content.glassEffect(resolvedGlass, in: shape)
            } else {
                fallbackView(content: content)
            }
        } else {
            fallbackView(content: content)
        }
    }

    @available(macOS 26.0, *)
    private var resolvedGlass: Glass {
        let base: Glass = clear ? .clear : .regular
        let tinted: Glass = tint.map { base.tint($0) } ?? base
        return interactive ? tinted.interactive() : tinted
    }

    @ViewBuilder
    private func fallbackView(content: Content) -> some View {
        content
            .background {
                ZStack {
                    if reduceTransparency {
                        shape.fill(CBColor.canvas)
                    } else {
                        shape.fill(.regularMaterial)
                    }
                    if let tint {
                        shape.fill(tint.opacity(0.35))
                    }
                }
                .clipShape(shape)
            }
            .overlay(
                shape.strokeBorder(
                    CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                    lineWidth: contrast == .increased ? 1.2 : 0.9
                )
            )
    }
}

private struct CBGlassEffectIDModifier<ID: Hashable & Sendable>: ViewModifier {
    let id: ID
    let namespace: Namespace.ID

    @ViewBuilder
    func body(content: Content) -> some View {
        if #available(macOS 26.0, *) {
            content.glassEffectID(id, in: namespace)
        } else {
            content
        }
    }
}

extension View {
    @ViewBuilder
    func cbScrollEdgeSoft() -> some View {
        // Native dividers and clean headers frame scrolling content without
        // allocating per-ScrollView macOS 26+ soft-edge blur backing stores.
        self
    }

    func cbGlassSurface<S: InsettableShape>(
        in shape: S,
        tint: Color? = nil,
        interactive: Bool = false,
        clear: Bool = false
    ) -> some View {
        modifier(CBGlassSurfaceModifier(shape: shape, tint: tint, interactive: interactive, clear: clear))
    }

    fileprivate func cbGlassEffectID<ID: Hashable & Sendable>(_ id: ID, in namespace: Namespace.ID) -> some View {
        modifier(CBGlassEffectIDModifier(id: id, namespace: namespace))
    }

    func cbPrimaryButton(tint: Color? = nil) -> some View {
        self.buttonStyle(CBGlassPrimaryButtonStyle(tint: tint))
    }

    func cbSecondaryButton(tint: Color? = nil) -> some View {
        self.buttonStyle(CBGlassSecondaryButtonStyle(tint: tint))
    }

    func cbDestructiveButton(prominent: Bool = false) -> some View {
        self.buttonStyle(CBGlassDestructiveButtonStyle(prominent: prominent))
    }

    func cbIconGlassButton(tint: Color? = nil) -> some View {
        self.buttonStyle(CBGlassIconButtonStyle(tint: tint))
    }
}

// MARK: - High-Contrast Native Liquid Glass Button Styles

private struct CBGlassPrimaryButtonStyle: ButtonStyle {
    var tint: Color? = nil

    func makeBody(configuration: Configuration) -> some View {
        CBGlassPrimaryButtonBody(label: configuration.label, isPressed: configuration.isPressed, tint: tint)
    }
}

private struct CBGlassPrimaryButtonBody<Label: View>: View {
    @Environment(\.controlSize) private var controlSize
    @Environment(\.isEnabled) private var isEnabled
    @State private var isHovered = false
    let label: Label
    let isPressed: Bool
    let tint: Color?

    private var metrics: (h: CGFloat, v: CGFloat, minH: CGFloat, fontSize: CGFloat) {
        switch controlSize {
        case .mini: return (9, 3, 22, 11)
        case .small: return (12, 4.5, 26, 11.5)
        default: return (14, 6.5, 30, 12.5)
        }
    }

    var body: some View {
        let accent = tint ?? CBColor.info
        let m = metrics
        let fillAlpha: CGFloat = isEnabled ? (isPressed ? 0.96 : (isHovered ? 0.92 : 0.85)) : 0.28
        label
            .font(.system(size: m.fontSize, weight: .semibold))
            .foregroundStyle(Color.white.opacity(isEnabled ? 0.98 : 0.45))
            .padding(.horizontal, m.h)
            .padding(.vertical, m.v)
            .frame(minHeight: m.minH)
            .contentShape(Capsule())
            .background(
                Capsule()
                    .fill(
                        LinearGradient(
                            colors: [accent.opacity(min(1.0, fillAlpha + 0.08)), accent.opacity(fillAlpha)],
                            startPoint: .top,
                            endPoint: .bottom
                        )
                    )
            )
            .overlay(
                Capsule()
                    .strokeBorder(Color.white.opacity(isEnabled ? 0.28 : 0.08), lineWidth: 0.75)
            )
            .scaleEffect(isPressed ? 0.975 : 1.0)
            .cbHover($isHovered)
    }
}

private struct CBGlassSecondaryButtonStyle: ButtonStyle {
    var tint: Color? = nil

    func makeBody(configuration: Configuration) -> some View {
        CBGlassSecondaryButtonBody(label: configuration.label, isPressed: configuration.isPressed, tint: tint)
    }
}

private struct CBGlassSecondaryButtonBody<Label: View>: View {
    @Environment(\.controlSize) private var controlSize
    @Environment(\.isEnabled) private var isEnabled
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @State private var isHovered = false
    let label: Label
    let isPressed: Bool
    let tint: Color?

    private var metrics: (h: CGFloat, v: CGFloat, minH: CGFloat, fontSize: CGFloat) {
        switch controlSize {
        case .mini: return (8, 3, 22, 11)
        case .small: return (11, 4.5, 26, 11.5)
        default: return (13, 6, 30, 12.5)
        }
    }

    var body: some View {
        let m = metrics
        let baseFill: Color = {
            if let tint {
                return tint.opacity(isPressed ? 0.30 : (isHovered ? 0.24 : 0.16))
            }
            if colorScheme == .dark {
                return Color.white.opacity(isPressed ? 0.16 : (isHovered ? 0.125 : 0.085))
            }
            return Color.primary.opacity(isPressed ? 0.11 : (isHovered ? 0.075 : 0.045))
        }()
        label
            .font(.system(size: m.fontSize, weight: .medium))
            .foregroundStyle(Color.primary.opacity(isEnabled ? 0.92 : 0.38))
            .padding(.horizontal, m.h)
            .padding(.vertical, m.v)
            .frame(minHeight: m.minH)
            .contentShape(Capsule())
            .background(Capsule().fill(baseFill))
            .overlay(
                Capsule()
                    .strokeBorder(
                        CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                        lineWidth: contrast == .increased ? 1.1 : 0.75
                    )
            )
            .scaleEffect(isPressed ? 0.975 : 1.0)
            .cbHover($isHovered)
    }
}

private struct CBGlassDestructiveButtonStyle: ButtonStyle {
    var prominent: Bool = false

    func makeBody(configuration: Configuration) -> some View {
        CBGlassDestructiveButtonBody(label: configuration.label, isPressed: configuration.isPressed, prominent: prominent)
    }
}

private struct CBGlassDestructiveButtonBody<Label: View>: View {
    @Environment(\.controlSize) private var controlSize
    @Environment(\.isEnabled) private var isEnabled
    @Environment(\.colorScheme) private var colorScheme
    @State private var isHovered = false
    let label: Label
    let isPressed: Bool
    let prominent: Bool

    private var metrics: (h: CGFloat, v: CGFloat, minH: CGFloat, fontSize: CGFloat) {
        switch controlSize {
        case .mini: return (9, 3, 22, 11)
        case .small: return (11, 4.5, 26, 11.5)
        default: return (13, 6, 30, 12.5)
        }
    }

    var body: some View {
        let m = metrics
        if prominent {
            label
                .font(.system(size: m.fontSize, weight: .semibold))
                .foregroundStyle(Color.white.opacity(isEnabled ? 0.98 : 0.45))
                .padding(.horizontal, m.h)
                .padding(.vertical, m.v)
                .frame(minHeight: m.minH)
                .contentShape(Capsule())
                .background(
                    Capsule()
                        .fill(CBColor.danger.opacity(isEnabled ? (isPressed ? 0.95 : (isHovered ? 0.88 : 0.80)) : 0.25))
                )
                .overlay(
                    Capsule()
                        .strokeBorder(Color.white.opacity(0.26), lineWidth: 0.75)
                )
                .scaleEffect(isPressed ? 0.975 : 1.0)
                .cbHover($isHovered)
        } else {
            let fgColor = colorScheme == .dark
                ? Color(red: 1.0, green: 0.46, blue: 0.44)
                : CBColor.danger
            let tintAlpha: CGFloat = colorScheme == .dark
                ? (isHovered ? 0.26 : 0.18)
                : (isHovered ? 0.18 : 0.11)
            label
                .font(.system(size: m.fontSize, weight: .medium))
                .foregroundStyle(fgColor.opacity(isEnabled ? 0.98 : 0.42))
                .padding(.horizontal, m.h)
                .padding(.vertical, m.v)
                .frame(minHeight: m.minH)
                .contentShape(Capsule())
                .background(Capsule().fill(CBColor.danger.opacity(tintAlpha)))
                .overlay(
                    Capsule()
                        .strokeBorder(CBColor.danger.opacity(isEnabled ? 0.46 : 0.18), lineWidth: 0.85)
                )
                .scaleEffect(isPressed ? 0.975 : 1.0)
                .cbHover($isHovered)
        }
    }
}

private struct CBGlassIconButtonStyle: ButtonStyle {
    var tint: Color? = nil

    func makeBody(configuration: Configuration) -> some View {
        CBGlassIconButtonBody(label: configuration.label, isPressed: configuration.isPressed, tint: tint)
    }
}

private struct CBGlassIconButtonBody<Label: View>: View {
    @Environment(\.controlSize) private var controlSize
    @Environment(\.isEnabled) private var isEnabled
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @State private var isHovered = false
    let label: Label
    let isPressed: Bool
    let tint: Color?

    private var dimension: CGFloat {
        switch controlSize {
        case .mini: return 22
        case .small: return 26
        default: return 30
        }
    }

    var body: some View {
        let dim = dimension
        let fill: Color = tint?.opacity(isHovered ? 0.26 : 0.18)
            ?? (colorScheme == .dark
                ? Color.white.opacity(isPressed ? 0.16 : (isHovered ? 0.12 : 0.08))
                : Color.primary.opacity(isPressed ? 0.11 : (isHovered ? 0.075 : 0.045)))
        label
            .foregroundStyle(Color.primary.opacity(isEnabled ? 0.88 : 0.36))
            .frame(width: dim, height: dim)
            .contentShape(Circle())
            .background(Circle().fill(fill))
            .overlay(
                Circle()
                    .strokeBorder(
                        CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                        lineWidth: 0.75
                    )
            )
            .scaleEffect(isPressed ? 0.96 : 1.0)
            .cbHover($isHovered)
    }
}

// MARK: - Unified Liquid Glass Dropdown Controls

struct CBGlassMenu<Label: View, Content: View>: View {
    var active: Bool = false
    var tint: Color = .accentColor
    var showChevron: Bool = true
    var circular: Bool = false
    var compact: Bool = false
    let content: Content
    let label: Label

    init(
        active: Bool = false,
        tint: Color = .accentColor,
        showChevron: Bool = true,
        circular: Bool = false,
        compact: Bool = false,
        @ViewBuilder content: () -> Content,
        @ViewBuilder label: () -> Label
    ) {
        self.active = active
        self.tint = tint
        self.showChevron = showChevron
        self.circular = circular
        self.compact = compact
        self.content = content()
        self.label = label()
    }

    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast

    var body: some View {
        let fill = active
            ? tint.opacity(colorScheme == .dark ? 0.22 : 0.14)
            : (colorScheme == .dark ? Color.white.opacity(0.08) : Color.primary.opacity(0.045))
        Menu {
            content
        } label: {
            if circular {
                label
                    .frame(width: compact ? 26 : 30, height: compact ? 26 : 30)
                    .contentShape(Circle())
                    .background(Circle().fill(fill))
                    .overlay(
                        Circle().strokeBorder(
                            active ? tint.opacity(0.40) : CBColor.hairline(contrast: contrast),
                            lineWidth: 0.75
                        )
                    )
            } else {
                HStack(spacing: 5) {
                    label
                    if showChevron {
                        Image(systemName: "chevron.down")
                            .font(.system(size: 9, weight: .semibold))
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.horizontal, compact ? 10 : 12)
                .padding(.vertical, compact ? 4.5 : 6)
                .frame(minHeight: compact ? 26 : 30)
                .contentShape(Capsule())
                .background(Capsule().fill(fill))
                .overlay(
                    Capsule().strokeBorder(
                        active ? tint.opacity(0.40) : CBColor.hairline(contrast: contrast),
                        lineWidth: 0.75
                    )
                )
            }
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
    }
}

struct CBGlassPickerOption<ID: Hashable>: Identifiable {
    let id: ID
    let title: String
}

struct CBGlassPicker<SelectionValue: Hashable>: View {
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast
    @Binding var selection: SelectionValue
    let options: [CBGlassPickerOption<SelectionValue>]
    var icon: String? = nil
    var placeholder: String = "Select"
    var fillWidth: Bool = false

    private var selectedTitle: String {
        options.first(where: { $0.id == selection })?.title ?? placeholder
    }

    var body: some View {
        Menu {
            Picker("", selection: $selection) {
                ForEach(options) { opt in
                    Text(opt.title).tag(opt.id)
                }
            }
            .pickerStyle(.inline)
            .labelsHidden()
        } label: {
            HStack(spacing: 7) {
                if let icon {
                    Image(systemName: icon)
                        .font(.system(size: 11.5, weight: .medium))
                        .foregroundStyle(.secondary)
                }
                Text(selectedTitle)
                    .font(.system(size: 12.5, weight: .medium))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 6)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.system(size: 9.5, weight: .semibold))
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 5)
            .frame(maxWidth: fillWidth ? .infinity : nil, minHeight: 30, alignment: .leading)
            .contentShape(Capsule())
            .background(
                Capsule()
                    .fill(colorScheme == .dark ? Color.white.opacity(0.08) : Color.primary.opacity(0.045))
            )
            .overlay(
                Capsule()
                    .strokeBorder(CBColor.hairline(contrast: contrast), lineWidth: 0.75)
            )
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
    }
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
    @Environment(\.colorSchemeContrast) private var contrast
    let text: String
    let tint: Color
    var showDot: Bool = true
    var compact: Bool = false

    var body: some View {
        HStack(spacing: compact ? CBSpacing.xs : CBSpacing.sm - 1) {
            if showDot {
                Circle()
                    .fill(tint)
                    .frame(width: compact ? 6 : 6.5, height: compact ? 6 : 6.5)
            }
            Text(text)
                .font(.system(size: compact ? 11 : 11.5, weight: .semibold))
                .foregroundStyle(tint)
                .lineLimit(1)
        }
        .padding(.horizontal, compact ? 7 : 9)
        .padding(.vertical, compact ? 2.5 : 3.5)
        .background(
            Capsule()
                .fill(tint.opacity(contrast == .increased ? 0.18 : 0.12))
        )
        .overlay(
            Capsule()
                .strokeBorder(tint.opacity(contrast == .increased ? 0.55 : 0.22), lineWidth: contrast == .increased ? 1 : 0.5)
        )
        .accessibilityElement(children: .combine)
    }
}

// MARK: - Responsive Flow Layout (macOS 13+ Wrapping HStack)

/// Horizontal wrapping layout that keeps items on a single row when space allows
/// and gracefully flows trailing badges, chips, or action buttons onto the next
/// line when the window narrows.
struct CBWrapLayout: Layout {
    var spacing: CGFloat = 8
    var lineSpacing: CGFloat = 8

    struct Row {
        var range: Range<Int>
        var sizes: [CGSize]
        var width: CGFloat
        var height: CGFloat
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard !subviews.isEmpty else { return .zero }
        let maxWidth = proposal.width ?? .infinity
        let rows = computeRows(maxWidth: maxWidth, subviews: subviews)
        let totalHeight = rows.reduce(CGFloat(0)) { $0 + $1.height }
            + CGFloat(max(rows.count - 1, 0)) * lineSpacing
        let measuredWidth = rows.map(\.width).max() ?? 0
        let finalWidth = maxWidth.isFinite ? maxWidth : measuredWidth
        return CGSize(width: finalWidth, height: totalHeight)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard !subviews.isEmpty else { return }
        let rows = computeRows(maxWidth: bounds.width, subviews: subviews)
        var y = bounds.minY
        for row in rows {
            var x = bounds.minX
            for (offset, index) in row.range.enumerated() {
                let size = row.sizes[offset]
                let itemY = y + (row.height - size.height) / 2
                subviews[index].place(
                    at: CGPoint(x: x, y: itemY),
                    proposal: ProposedViewSize(width: size.width, height: size.height)
                )
                x += size.width + spacing
            }
            y += row.height + lineSpacing
        }
    }

    private func computeRows(maxWidth: CGFloat, subviews: Subviews) -> [Row] {
        var rows: [Row] = []
        var rowStart = 0
        var rowSizes: [CGSize] = []
        var rowWidth: CGFloat = 0
        var rowHeight: CGFloat = 0

        for idx in subviews.indices {
            let proposed = ProposedViewSize(width: maxWidth.isFinite ? maxWidth : nil, height: nil)
            let size = subviews[idx].sizeThatFits(proposed)
            let nextWidth = rowSizes.isEmpty ? size.width : rowWidth + spacing + size.width
            if !rowSizes.isEmpty && nextWidth > maxWidth {
                rows.append(Row(range: rowStart..<idx, sizes: rowSizes, width: rowWidth, height: rowHeight))
                rowStart = idx
                rowSizes = [size]
                rowWidth = size.width
                rowHeight = size.height
            } else {
                rowSizes.append(size)
                rowWidth = nextWidth
                rowHeight = max(rowHeight, size.height)
            }
        }
        if !rowSizes.isEmpty {
            rows.append(Row(range: rowStart..<subviews.count, sizes: rowSizes, width: rowWidth, height: rowHeight))
        }
        return rows
    }
}

// MARK: - Responsive Split Row Layout (Side-by-Side when Space Fits, Stacked when Narrow)

/// Places two subviews (leading info + trailing controls) side-by-side whenever
/// `availableWidth - spacing - trailingIdealWidth >= minLeadingWidth`, wrapping
/// multi-line text inside the leading column rather than falsely stacking on long
/// subtitles. Automatically stacks vertically when the container becomes narrow.
struct CBAdaptiveSplitRow: Layout {
    var minLeadingWidth: CGFloat = 220
    var spacing: CGFloat = 12
    var verticalSpacing: CGFloat = 8
    var verticalAlignment: VerticalAlignment = .center

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard subviews.count >= 2 else {
            return subviews.first?.sizeThatFits(proposal) ?? .zero
        }
        let totalWidth = proposal.width ?? .infinity
        let trailingIdeal = subviews[1].sizeThatFits(.unspecified)

        if !totalWidth.isFinite {
            let leadingIdeal = subviews[0].sizeThatFits(.unspecified)
            return CGSize(
                width: leadingIdeal.width + spacing + trailingIdeal.width,
                height: max(leadingIdeal.height, trailingIdeal.height)
            )
        }

        let remainingLeading = totalWidth - spacing - trailingIdeal.width
        if remainingLeading >= minLeadingWidth {
            let leadingSize = subviews[0].sizeThatFits(ProposedViewSize(width: remainingLeading, height: nil))
            return CGSize(width: totalWidth, height: max(leadingSize.height, trailingIdeal.height))
        }

        let leadingSize = subviews[0].sizeThatFits(ProposedViewSize(width: totalWidth, height: nil))
        let trailingSize = subviews[1].sizeThatFits(ProposedViewSize(width: totalWidth, height: nil))
        return CGSize(width: totalWidth, height: leadingSize.height + verticalSpacing + trailingSize.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard subviews.count >= 2 else {
            subviews.first?.place(at: bounds.origin, proposal: proposal)
            return
        }
        let totalWidth = bounds.width
        let trailingIdeal = subviews[1].sizeThatFits(.unspecified)
        let remainingLeading = totalWidth - spacing - trailingIdeal.width

        if remainingLeading >= minLeadingWidth {
            let leadingSize = subviews[0].sizeThatFits(ProposedViewSize(width: remainingLeading, height: nil))
            let rowHeight = max(leadingSize.height, trailingIdeal.height)

            let leadingY: CGFloat
            let trailingY: CGFloat
            switch verticalAlignment {
            case .top:
                leadingY = bounds.minY
                trailingY = bounds.minY
            case .bottom:
                leadingY = bounds.maxY - leadingSize.height
                trailingY = bounds.maxY - trailingIdeal.height
            default:
                leadingY = bounds.minY + (rowHeight - leadingSize.height) / 2
                trailingY = bounds.minY + (rowHeight - trailingIdeal.height) / 2
            }

            subviews[0].place(
                at: CGPoint(x: bounds.minX, y: leadingY),
                proposal: ProposedViewSize(width: remainingLeading, height: leadingSize.height)
            )
            subviews[1].place(
                at: CGPoint(x: bounds.maxX - trailingIdeal.width, y: trailingY),
                proposal: ProposedViewSize(width: trailingIdeal.width, height: trailingIdeal.height)
            )
        } else {
            let leadingSize = subviews[0].sizeThatFits(ProposedViewSize(width: totalWidth, height: nil))
            let trailingSize = subviews[1].sizeThatFits(ProposedViewSize(width: totalWidth, height: nil))
            subviews[0].place(
                at: CGPoint(x: bounds.minX, y: bounds.minY),
                proposal: ProposedViewSize(width: totalWidth, height: leadingSize.height)
            )
            subviews[1].place(
                at: CGPoint(x: bounds.minX, y: bounds.minY + leadingSize.height + verticalSpacing),
                proposal: ProposedViewSize(width: totalWidth, height: trailingSize.height)
            )
        }
    }
}

// MARK: - Deterministic Adaptive Multi-Column Grid Layout (macOS 13+)

/// Computes column count purely from `proposal.width` so wide monospace chips
/// never trigger `ViewThatFits` false-stacking, and equalizes item heights per row.
struct CBAdaptiveColumns: Layout {
    var minColumnWidth: CGFloat = 310
    var spacing: CGFloat = 14
    var maxColumns: Int = 2

    private func resolvedColumns(totalWidth: CGFloat, count: Int) -> Int {
        guard count > 1, totalWidth.isFinite, totalWidth > 0 else { return 1 }
        let raw = Int(floor((totalWidth + spacing) / (minColumnWidth + spacing)))
        return max(1, min(maxColumns, min(count, raw)))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard !subviews.isEmpty else { return .zero }
        let totalWidth = proposal.width ?? (CGFloat(min(maxColumns, subviews.count)) * minColumnWidth + CGFloat(max(min(maxColumns, subviews.count) - 1, 0)) * spacing)
        let columns = resolvedColumns(totalWidth: totalWidth, count: subviews.count)
        let colWidth = max(1, (totalWidth - CGFloat(columns - 1) * spacing) / CGFloat(columns))

        var totalHeight: CGFloat = 0
        var rowStart = 0
        while rowStart < subviews.count {
            let rowEnd = min(rowStart + columns, subviews.count)
            var rowHeight: CGFloat = 0
            for idx in rowStart..<rowEnd {
                let sz = subviews[idx].sizeThatFits(ProposedViewSize(width: colWidth, height: nil))
                rowHeight = max(rowHeight, sz.height)
            }
            if rowStart > 0 { totalHeight += spacing }
            totalHeight += rowHeight
            rowStart = rowEnd
        }
        return CGSize(width: totalWidth, height: totalHeight)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard !subviews.isEmpty else { return }
        let columns = resolvedColumns(totalWidth: bounds.width, count: subviews.count)
        let colWidth = max(1, (bounds.width - CGFloat(columns - 1) * spacing) / CGFloat(columns))

        var y = bounds.minY
        var rowStart = 0
        while rowStart < subviews.count {
            let rowEnd = min(rowStart + columns, subviews.count)
            var rowHeight: CGFloat = 0
            for idx in rowStart..<rowEnd {
                let sz = subviews[idx].sizeThatFits(ProposedViewSize(width: colWidth, height: nil))
                rowHeight = max(rowHeight, sz.height)
            }
            for offset in 0..<(rowEnd - rowStart) {
                let x = bounds.minX + CGFloat(offset) * (colWidth + spacing)
                subviews[rowStart + offset].place(
                    at: CGPoint(x: x, y: y),
                    proposal: ProposedViewSize(width: colWidth, height: rowHeight)
                )
            }
            y += rowHeight + spacing
            rowStart = rowEnd
        }
    }
}

// MARK: - Responsive Adaptive Container Width

/// Centers readable page content inside wide windows while keeping the ScrollView
/// full-width (so the macOS scrollbar always stays flush with the trailing window edge).
struct CBAdaptiveCanvas<Content: View>: View {
    var maxWidth: CGFloat = 1360
    var horizontalPadding: CGFloat = 28
    var verticalPadding: CGFloat = 20
    let content: Content

    init(
        maxWidth: CGFloat = 1360,
        horizontalPadding: CGFloat = 28,
        verticalPadding: CGFloat = 20,
        @ViewBuilder content: () -> Content
    ) {
        self.maxWidth = maxWidth
        self.horizontalPadding = horizontalPadding
        self.verticalPadding = verticalPadding
        self.content = content()
    }

    var body: some View {
        content
            .frame(maxWidth: maxWidth, alignment: .leading)
            .padding(.horizontal, horizontalPadding)
            .padding(.vertical, verticalPadding)
            .frame(maxWidth: .infinity, alignment: .top)
    }
}

struct CBAdaptiveCanvasModifier: ViewModifier {
    var maxWidth: CGFloat = 1360
    var horizontalPadding: CGFloat = 28
    var verticalPadding: CGFloat = 20

    func body(content: Content) -> some View {
        CBAdaptiveCanvas(
            maxWidth: maxWidth,
            horizontalPadding: horizontalPadding,
            verticalPadding: verticalPadding
        ) {
            content
        }
    }
}

// MARK: - Top-Level Surface Card (Never Nested)

struct CBCard<HeaderTrailing: View, Content: View>: View {
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let title: String?
    let subtitle: String?
    let icon: String?
    let iconTint: Color
    let accentGlow: Color?
    let padding: CGFloat
    let fillHeight: Bool
    let headerTrailing: HeaderTrailing
    let content: Content

    init(
        title: String? = nil,
        subtitle: String? = nil,
        icon: String? = nil,
        iconTint: Color = CBColor.info,
        accentGlow: Color? = nil,
        padding: CGFloat = CBSpacing.xl,
        fillHeight: Bool = false,
        @ViewBuilder headerTrailing: () -> HeaderTrailing,
        @ViewBuilder content: () -> Content
    ) {
        self.title = title
        self.subtitle = subtitle
        self.icon = icon
        self.iconTint = iconTint
        self.accentGlow = accentGlow
        self.padding = padding
        self.fillHeight = fillHeight
        self.headerTrailing = headerTrailing()
        self.content = content()
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        VStack(alignment: .leading, spacing: CBSpacing.lg + 2) {
            if title != nil || icon != nil {
                CBAdaptiveSplitRow(
                    minLeadingWidth: 200,
                    spacing: CBSpacing.lg,
                    verticalSpacing: CBSpacing.md,
                    verticalAlignment: (subtitle?.isEmpty == false) ? .top : .center
                ) {
                    cardHeaderLeading
                        .frame(maxWidth: .infinity, alignment: .leading)
                    headerTrailing
                }
            }
            content
        }
        .padding(padding)
        .frame(maxWidth: .infinity, maxHeight: fillHeight ? .infinity : nil, alignment: .topLeading)
        .background {
            ZStack {
                shape.fill(CBColor.cardSurface(colorScheme: colorScheme, reduceTransparency: reduceTransparency))
                if let glow = accentGlow {
                    shape.fill(
                        LinearGradient(
                            colors: [
                                glow.opacity(colorScheme == .dark ? 0.14 : 0.08),
                                Color.clear,
                            ],
                            startPoint: .topLeading,
                            endPoint: .bottomTrailing
                        )
                    )
                }
            }
            .clipShape(shape)
        }
        .overlay(
            shape.strokeBorder(
                CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                lineWidth: contrast == .increased ? 1.25 : 1.0
            )
        )
    }

    @ViewBuilder
    private var cardHeaderLeading: some View {
        HStack(alignment: (subtitle?.isEmpty == false) ? .top : .center, spacing: CBSpacing.md + 2) {
            if let icon {
                CBIconBadge(systemName: icon, tint: iconTint, size: 28, symbolSize: 13)
            }
            VStack(alignment: .leading, spacing: CBSpacing.xxs) {
                if let title {
                    Text(title)
                        .font(.system(size: 13.5, weight: .semibold))
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}

extension CBCard where HeaderTrailing == EmptyView {
    init(
        title: String? = nil,
        subtitle: String? = nil,
        icon: String? = nil,
        iconTint: Color = CBColor.info,
        accentGlow: Color? = nil,
        padding: CGFloat = 16,
        fillHeight: Bool = false,
        @ViewBuilder content: () -> Content
    ) {
        self.init(
            title: title,
            subtitle: subtitle,
            icon: icon,
            iconTint: iconTint,
            accentGlow: accentGlow,
            padding: padding,
            fillHeight: fillHeight,
            headerTrailing: { EmptyView() },
            content: content
        )
    }
}

// MARK: - Hover-Responsive Interactive Tile

struct CBInteractiveTile<Content: View>: View {
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let accentTint: Color
    var isActive: Bool = false
    let action: () -> Void
    let content: Content
    @State private var isHovered = false

    init(
        accentTint: Color = .accentColor,
        isActive: Bool = false,
        action: @escaping () -> Void,
        @ViewBuilder content: () -> Content
    ) {
        self.accentTint = accentTint
        self.isActive = isActive
        self.action = action
        self.content = content()
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        let baseFill = CBColor.cardSurface(colorScheme: colorScheme, reduceTransparency: false)
        let tintOverlay: Color = isActive
            ? accentTint.opacity(colorScheme == .dark ? 0.12 : 0.07)
            : (isHovered ? accentTint.opacity(0.06) : Color.clear)
        Button(action: action) {
            content
                .padding(CBSpacing.lg + 2)
                .frame(minWidth: 0, maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .contentShape(shape)
                .background {
                    ZStack {
                        shape.fill(baseFill)
                        shape.fill(tintOverlay)
                    }
                    .clipShape(shape)
                }
                .overlay(
                    shape.strokeBorder(
                        isActive || isHovered
                            ? accentTint.opacity(isHovered ? 0.62 : 0.36)
                            : CBColor.hairline(contrast: contrast),
                        lineWidth: isActive || isHovered ? 1.0 : 0.75
                    )
                )
        }
        .buttonStyle(.plain)
        .cbHover($isHovered)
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
            CBAdaptiveSplitRow(
                minLeadingWidth: 180,
                spacing: CBSpacing.xl,
                verticalSpacing: CBSpacing.md,
                verticalAlignment: .center
            ) {
                rowLabel
                    .frame(maxWidth: .infinity, alignment: .leading)
                control
            }
            .padding(.vertical, CBSpacing.md)
            if showDivider {
                Divider().opacity(0.6)
            }
        }
    }

    private var rowLabel: some View {
        VStack(alignment: .leading, spacing: CBSpacing.xxs) {
            Text(title)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
            if let subtitle, !subtitle.isEmpty {
                Text(subtitle)
                    .font(.system(size: 11.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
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
    @Environment(\.colorSchemeContrast) private var contrast
    let label: String?
    let value: String
    let copyValue: String?
    var maxWidth: CGFloat? = nil
    @State private var copied = false
    @State private var isHovered = false

    init(_ label: String? = nil, value: String, copyValue: String? = nil, maxWidth: CGFloat? = nil) {
        self.label = label
        self.value = value
        self.copyValue = copyValue
        self.maxWidth = maxWidth
    }

    var body: some View {
        Button {
            let pb = NSPasteboard.general
            pb.clearContents()
            pb.setString(copyValue ?? value, forType: .string)
            copied = true
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) {
                copied = false
            }
        } label: {
            HStack(spacing: CBSpacing.sm) {
                if let label, !label.isEmpty {
                    Text(label)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(.secondary)
                }
                Text(value)
                    .font(.system(size: 11.5, design: .monospaced))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .layoutPriority(-1)
                Image(systemName: copied ? "checkmark" : "doc.on.doc")
                    .font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(copied ? CBColor.positive : .secondary)
            }
            .padding(.horizontal, 11)
            .padding(.vertical, 5)
            .frame(maxWidth: maxWidth, minHeight: 26, alignment: .leading)
            .background(
                Capsule()
                    .fill(isHovered ? CBColor.hoverFill : CBColor.surfaceRecessed)
            )
            .overlay(
                Capsule()
                    .strokeBorder(
                        copied ? CBColor.positive.opacity(0.55) : CBColor.hairline(contrast: contrast),
                        lineWidth: contrast == .increased ? 1 : 0.75
                    )
            )
        }
        .buttonStyle(.plain)
        .help(L10n.text("common.copy", fallback: "Copy"))
        .accessibilityLabel(accessibilityCopyDescription)
        .cbHover($isHovered)
    }

    private var accessibilityCopyDescription: String {
        let action = copied
            ? L10n.text("desktop.copied", fallback: "Copied")
            : L10n.text("common.copy", fallback: "Copy")
        if let label, !label.isEmpty {
            return "\(action) \(label): \(value)"
        }
        return "\(action) \(value)"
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
                .cbSecondaryButton()
                .controlSize(.small)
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
        .clipShape(RoundedRectangle(cornerRadius: 13, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 13, style: .continuous)
                .strokeBorder(CBColor.hairline, lineWidth: 0.75)
        )
    }
}

// MARK: - Segmented Liquid Glass Pill Tab Bar for Channels

struct CBTabItem<ID: Hashable>: Identifiable {
    let id: ID
    let title: String
    let icon: String
    var statusColor: Color? = nil
    var badgeCount: Int = 0
}

struct CBSegmentedTabBar<ID: Hashable>: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let items: [CBTabItem<ID>]
    @Binding var selection: ID

    var body: some View {
        tabStrip(fillWidth: true)
    }

    private func tabStrip(fillWidth: Bool) -> some View {
        CBGlassContainer(spacing: 4) {
            HStack(spacing: CBSpacing.xs) {
                ForEach(items) { item in
                    CBSegmentedTabButton(
                        item: item,
                        isSelected: selection == item.id,
                        fillWidth: fillWidth,
                        action: {
                            CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                                selection = item.id
                            }
                        }
                    )
                }
            }
        }
        .padding(4)
        .background {
            Capsule()
                .fill(CBColor.cardSurface(colorScheme: colorScheme, reduceTransparency: false))
        }
        .overlay(
            Capsule()
                .strokeBorder(
                    CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                    lineWidth: contrast == .increased ? 1.1 : 0.85
                )
        )
    }
}

private struct CBSegmentedTabButton<ID: Hashable>: View {
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let item: CBTabItem<ID>
    let isSelected: Bool
    var fillWidth: Bool = true
    let action: () -> Void
    @State private var isHovered = false

    @ViewBuilder
    var body: some View {
        let labelContent = HStack(spacing: CBSpacing.sm) {
            Image(systemName: item.icon)
                .font(.system(size: 11.5, weight: isSelected ? .semibold : .medium))
                .foregroundStyle(isSelected ? (colorScheme == .dark ? .white : CBColor.info) : .secondary)
            Text(item.title)
                .font(.system(size: 12, weight: isSelected ? .bold : .medium))
                .foregroundStyle(isSelected ? (colorScheme == .dark ? .white : .primary) : .secondary)
                .lineLimit(1)
            if let dot = item.statusColor {
                Circle()
                    .fill(dot)
                    .frame(width: 6, height: 6)
            }
            if item.badgeCount > 0 {
                Text("\(item.badgeCount)")
                    .font(.system(size: 10.5, weight: .bold).monospacedDigit())
                    .foregroundStyle(isSelected ? .white : .secondary)
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1)
                    .background(
                        Capsule().fill(isSelected ? Color.white.opacity(colorScheme == .dark ? 0.25 : 0.85) : Color.primary.opacity(0.1))
                    )
            }
        }
        .fixedSize(horizontal: true, vertical: false)
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(maxWidth: fillWidth ? .infinity : nil, minHeight: 28)
        .contentShape(Capsule())

        Button(action: action) {
            if isSelected {
                labelContent
                    .background(Capsule().fill(CBColor.info.opacity(colorScheme == .dark ? 0.26 : 0.14)))
                    .cbGlassSurface(
                        in: Capsule(),
                        tint: CBColor.info.opacity(colorScheme == .dark ? 0.56 : 0.24),
                        interactive: true
                    )
                    .overlay(
                        Capsule()
                            .strokeBorder(
                                CBColor.info.opacity(contrast == .increased ? 0.90 : (colorScheme == .dark ? 0.65 : 0.45)),
                                lineWidth: contrast == .increased ? 1.2 : 0.85
                            )
                    )
            } else {
                labelContent
                    .background {
                        if isHovered {
                            Capsule()
                                .fill(Color.primary.opacity(0.06))
                        }
                    }
            }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
        .cbHover($isHovered)
    }
}

// MARK: - Inline Feedback Banner

struct CBBanner: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Environment(\.colorScheme) private var colorScheme
    let message: String
    let tint: Color
    let icon: String
    var onDismiss: (() -> Void)? = nil

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        HStack(alignment: .center, spacing: 9) {
            Image(systemName: icon)
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(tint)
            Text(message)
                .font(.system(size: 12))
                .foregroundStyle(.primary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: CBSpacing.xs)
            if let onDismiss {
                Button {
                    CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                        onDismiss()
                    }
                } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 10.5, weight: .medium))
                        .foregroundStyle(.secondary)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.text("common.close", fallback: "Close"))
                .help(L10n.text("desktop.onboarding.dismiss", fallback: "Hide"))
            }
        }
        .padding(.horizontal, CBSpacing.lg)
        .padding(.vertical, 9)
        .background {
            ZStack {
                shape.fill(CBColor.cardSurface(colorScheme: colorScheme, reduceTransparency: reduceTransparency))
                shape.fill(tint.opacity(contrast == .increased ? 0.16 : 0.10))
            }
            .clipShape(shape)
        }
        .overlay(
            shape.strokeBorder(
                contrast == .increased ? tint.opacity(0.55) : Color.clear,
                lineWidth: contrast == .increased ? 1 : 0
            )
        )
        .overlay(
            shape.strokeBorder(
                CBColor.topRimGradient(contrast: contrast, colorScheme: colorScheme),
                lineWidth: 0.75
            )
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
    @Environment(\.colorSchemeContrast) private var contrast
    let label: String
    let value: String
    var detail: String? = nil
    var tint: Color = .primary
    var icon: String? = nil
    var accentTint: Color? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 5) {
                if let icon {
                    Image(systemName: icon)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(accentTint ?? .secondary)
                        .accessibilityHidden(true)
                }
                Text(label)
                    .font(.system(size: 11.5, weight: .medium))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Text(value)
                .font(.system(size: 22, weight: .semibold, design: .rounded).monospacedDigit())
                .foregroundStyle(tint)
                .lineLimit(1)
            if let detail, !detail.isEmpty {
                Text(detail)
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .padding(.horizontal, CBSpacing.lg)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .strokeBorder(CBColor.hairline(contrast: contrast), lineWidth: contrast == .increased ? 1 : 0.7)
        )
        .accessibilityElement(children: .combine)
    }
}

// MARK: - Unsaved Draft Indicator Badge

struct CBUnsavedDotBadge: View {
    var body: some View {
        CBStatusBadge(
            text: L10n.text("desktop.badge.unsaved", fallback: "Unsaved"),
            tint: CBColor.warning,
            showDot: true,
            compact: true
        )
    }
}

// MARK: - Progressive Disclosure Section (macOS HIG)

struct CBDisclosureSection<Content: View>: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorSchemeContrast) private var contrast
    let title: String
    var summaryBadge: String? = nil
    @Binding var isExpanded: Bool
    let content: Content
    @State private var isHovered = false

    init(
        _ title: String,
        summaryBadge: String? = nil,
        isExpanded: Binding<Bool>,
        @ViewBuilder content: () -> Content
    ) {
        self.title = title
        self.summaryBadge = summaryBadge
        self._isExpanded = isExpanded
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
                    isExpanded.toggle()
                }
            } label: {
                HStack(spacing: CBSpacing.md) {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.secondary)
                        .rotationEffect(.degrees(isExpanded ? 90 : 0))
                        .frame(width: 12)
                    Text(title)
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    Spacer(minLength: CBSpacing.md)
                    if let summaryBadge, !summaryBadge.isEmpty {
                        Text(summaryBadge)
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 2)
                            .background(Capsule().fill(Color.primary.opacity(0.08)))
                            .overlay(Capsule().strokeBorder(CBColor.hairline, lineWidth: 0.5))
                            .lineLimit(1)
                    }
                }
                .padding(.horizontal, CBSpacing.lg)
                .padding(.vertical, CBSpacing.sm + 2)
                .frame(maxWidth: .infinity, minHeight: 36, alignment: .leading)
                .background(isHovered ? CBColor.hoverFill : Color.clear)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .cbHover($isHovered)
            .accessibilityAddTraits(.isHeader)

            if isExpanded {
                Divider().opacity(0.55)
                content
                    .padding(.horizontal, CBSpacing.lg)
                    .padding(.vertical, CBSpacing.sm)
            }
        }
        .background(
            RoundedRectangle(cornerRadius: 13, style: .continuous)
                .fill(CBColor.surfaceRecessed)
        )
        .overlay(
            RoundedRectangle(cornerRadius: 13, style: .continuous)
                .strokeBorder(CBColor.hairline(contrast: contrast), lineWidth: contrast == .increased ? 1 : 0.75)
        )
        .clipShape(RoundedRectangle(cornerRadius: 13, style: .continuous))
    }
}

// MARK: - Quick Jump Command Palette (⌘K)

struct CBCommandItem: Identifiable {
    let id: String
    let title: String
    let subtitle: String?
    let category: String
    let symbolName: String
    let tint: Color
    var shortcutHint: String? = nil
    let action: () -> Void
}

struct CBCommandPaletteOverlay: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @Binding var isPresented: Bool
    let items: [CBCommandItem]

    @State private var query: String = ""
    @State private var selectedIndex: Int = 0
    @FocusState private var searchFocused: Bool

    private var filteredItems: [CBCommandItem] {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !trimmed.isEmpty else { return items }
        return items.filter { item in
            if item.title.lowercased().contains(trimmed) { return true }
            if item.category.lowercased().contains(trimmed) { return true }
            if let sub = item.subtitle?.lowercased(), sub.contains(trimmed) { return true }
            return false
        }
    }

    var body: some View {
        ZStack(alignment: .top) {
            Color.black.opacity(reduceTransparency ? 0.45 : 0.28)
                .ignoresSafeArea()
                .contentShape(Rectangle())
                .onTapGesture {
                    dismiss()
                }

            VStack(spacing: 0) {
                HStack(spacing: CBSpacing.md + 2) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(.secondary)
                    TextField(
                        L10n.text("desktop.palette.placeholder", fallback: "Search sections, apps, projects, or actions…"),
                        text: $query
                    )
                    .textFieldStyle(.plain)
                    .font(.system(size: 14))
                    .focused($searchFocused)
                    .onSubmit {
                        runSelected()
                    }
                    .onChange(of: query) { _ in
                        selectedIndex = 0
                    }

                    if !query.isEmpty {
                        Button {
                            query = ""
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.system(size: 12))
                                .foregroundStyle(.secondary)
                                .frame(width: 24, height: 24)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.text("common.clear", fallback: "Clear"))
                    }

                    Text("Esc")
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(RoundedRectangle(cornerRadius: CBRadius.xs).fill(Color.primary.opacity(0.08)))
                }
                .padding(.horizontal, CBSpacing.xl)
                .padding(.vertical, CBSpacing.lg)

                Divider().opacity(0.6)

                let matches = filteredItems
                if matches.isEmpty {
                    VStack(spacing: CBSpacing.md) {
                        Image(systemName: "magnifyingglass")
                            .font(.system(size: 20, weight: .light))
                            .foregroundStyle(.tertiary)
                        Text(L10n.text("desktop.palette.empty", fallback: "No matching commands"))
                            .font(.system(size: 13))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 36)
                } else {
                    ScrollViewReader { proxy in
                        ScrollView {
                            LazyVStack(alignment: .leading, spacing: CBSpacing.xxs) {
                                ForEach(Array(matches.enumerated()), id: \.element.id) { index, item in
                                    CBCommandPaletteRow(
                                        item: item,
                                        isSelected: index == clampedIndex(in: matches),
                                        onSelect: {
                                            execute(item)
                                        }
                                    )
                                    .id(item.id)
                                }
                            }
                            .padding(CBSpacing.md)
                        }
                        .frame(maxHeight: 340)
                        .onChange(of: selectedIndex) { _ in
                            let idx = clampedIndex(in: matches)
                            guard matches.indices.contains(idx) else { return }
                            proxy.scrollTo(matches[idx].id, anchor: .center)
                        }
                    }
                }
            }
            .frame(maxWidth: 560)
            .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
            .cbGlassSurface(in: RoundedRectangle(cornerRadius: 22, style: .continuous))
            .shadow(color: Color.black.opacity(0.28), radius: 32, x: 0, y: 16)
            .padding(.top, 78)
            .padding(.horizontal, CBSpacing.xxl)
        }
        // Hidden macOS 13-compatible keyboard navigation buttons.
        .background {
            HStack(spacing: 0) {
                Button("") { moveSelection(-1) }
                    .keyboardShortcut(.upArrow, modifiers: [])
                Button("") { moveSelection(1) }
                    .keyboardShortcut(.downArrow, modifiers: [])
                Button("") { runSelected() }
                    .keyboardShortcut(.return, modifiers: [])
                Button("") { dismiss() }
                    .keyboardShortcut(.escape, modifiers: [])
            }
            .opacity(0)
            .frame(width: 0, height: 0)
            .accessibilityHidden(true)
        }
        .onAppear {
            query = ""
            selectedIndex = 0
            DispatchQueue.main.async {
                searchFocused = true
            }
        }
    }

    private func clampedIndex(in matches: [CBCommandItem]) -> Int {
        guard !matches.isEmpty else { return 0 }
        return min(max(selectedIndex, 0), matches.count - 1)
    }

    private func moveSelection(_ delta: Int) {
        let matches = filteredItems
        guard !matches.isEmpty else { return }
        let next = (clampedIndex(in: matches) + delta + matches.count) % matches.count
        selectedIndex = next
    }

    private func runSelected() {
        let matches = filteredItems
        guard !matches.isEmpty else { return }
        execute(matches[clampedIndex(in: matches)])
    }

    private func execute(_ item: CBCommandItem) {
        dismiss()
        item.action()
    }

    private func dismiss() {
        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.standard) {
            isPresented = false
        }
    }
}

private struct CBCommandPaletteRow: View {
    let item: CBCommandItem
    let isSelected: Bool
    let onSelect: () -> Void
    @State private var isHovered = false

    var body: some View {
        Button(action: onSelect) {
            HStack(spacing: CBSpacing.md + 2) {
                CBIconBadge(systemName: item.symbolName, tint: item.tint, size: 26, symbolSize: 12, style: isSelected ? .solid : .tinted)
                VStack(alignment: .leading, spacing: 1) {
                    Text(item.title)
                        .font(.system(size: 13, weight: isSelected ? .semibold : .medium))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                    if let subtitle = item.subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .font(.system(size: 11.5))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: CBSpacing.md)
                Text(item.category)
                    .font(.system(size: 11))
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
                if let hint = item.shortcutHint, !hint.isEmpty {
                    Text(hint)
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(RoundedRectangle(cornerRadius: CBRadius.xs).fill(Color.primary.opacity(0.07)))
                }
            }
            .padding(.horizontal, CBSpacing.md + 2)
            .padding(.vertical, CBSpacing.sm + 1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .fill(isSelected ? CBColor.selectedFill : (isHovered ? CBColor.hoverFill : Color.clear))
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .cbHover($isHovered)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}
