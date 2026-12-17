#!/usr/bin/env swift
import AppKit
import CoreGraphics
import Foundation

/// Generates the native macOS CodeBridge AppIcon (continuous Apple superellipse squircle)
/// across all .iconset sizes and compiles them into AppIcon.icns via `iconutil`.
func createAppleSquirclePath(in rect: CGRect, exponent n: CGFloat = 4.6, steps: Int = 240) -> CGPath {
    let path = CGMutablePath()
    let rx = rect.width / 2.0
    let ry = rect.height / 2.0
    let cx = rect.midX
    let cy = rect.midY
    let p = 2.0 / n
    for i in 0...steps {
        let theta = (CGFloat(i) / CGFloat(steps)) * 2.0 * .pi
        let ct = cos(theta)
        let st = sin(theta)
        let x = cx + rx * (ct >= 0 ? 1 : -1) * pow(abs(ct), p)
        let y = cy + ry * (st >= 0 ? 1 : -1) * pow(abs(st), p)
        if i == 0 {
            path.move(to: CGPoint(x: x, y: y))
        } else {
            path.addLine(to: CGPoint(x: x, y: y))
        }
    }
    path.closeSubpath()
    return path
}

func loadSourceCGImage(path: String) throws -> CGImage {
    let url = URL(fileURLWithPath: path)
    guard let nsImage = NSImage(contentsOf: url) else {
        throw NSError(domain: "AppIcon", code: 2, userInfo: [NSLocalizedDescriptionKey: "Failed to load source image at \(path)"])
    }
    var rect = CGRect(origin: .zero, size: nsImage.size)
    guard let cgImage = nsImage.cgImage(forProposedRect: &rect, context: nil, hints: nil) else {
        throw NSError(domain: "AppIcon", code: 3, userInfo: [NSLocalizedDescriptionKey: "Failed to decode CGImage from \(path)"])
    }
    return cgImage
}

func renderIcon(pixelSize: Int, sourceImage: CGImage? = nil, insetFraction: CGFloat = 0.0976) -> NSImage {
    let s = CGFloat(pixelSize)
    let image = NSImage(size: NSSize(width: s, height: s))
    let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: pixelSize,
        pixelsHigh: pixelSize,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    )!
    rep.size = NSSize(width: s, height: s)

    NSGraphicsContext.saveGraphicsState()
    let nsCtx = NSGraphicsContext(bitmapImageRep: rep)!
    NSGraphicsContext.current = nsCtx
    let ctx = nsCtx.cgContext
    ctx.setAllowsAntialiasing(true)
    ctx.setShouldAntialias(true)
    ctx.interpolationQuality = .high

    // Standard macOS Big Sur / Sequoia icon safe inset (~9.76% each side -> 824px inside 1024px)
    let inset = s * insetFraction
    let iconRect = CGRect(x: inset, y: inset, width: s - inset * 2, height: s - inset * 2)
    let squircle = createAppleSquirclePath(in: iconRect)

    // 1. Soft macOS icon elevation shadow (scaled with inset so tight web/plugin PNGs don't clip shadow)
    if insetFraction >= 0.05 {
        ctx.saveGState()
        ctx.setShadow(
            offset: CGSize(width: 0, height: -s * 0.016),
            blur: s * 0.032,
            color: CGColor(red: 0.0, green: 0.0, blue: 0.0, alpha: 0.34)
        )
        ctx.addPath(squircle)
        ctx.setFillColor(CGColor(red: 0.05, green: 0.07, blue: 0.14, alpha: 1.0))
        ctx.fillPath()
        ctx.restoreGState()
    }

    // 2. Clip to squircle
    ctx.saveGState()
    ctx.addPath(squircle)
    ctx.clip()

    let cs = CGColorSpaceCreateDeviceRGB()

    if let src = sourceImage {
        // Draw high-res source artwork centered and aspect-filled into the squircle
        let srcW = CGFloat(src.width)
        let srcH = CGFloat(src.height)
        let scale = max(iconRect.width / srcW, iconRect.height / srcH)
        let drawW = srcW * scale
        let drawH = srcH * scale
        let drawRect = CGRect(
            x: iconRect.midX - drawW / 2.0,
            y: iconRect.midY - drawH / 2.0,
            width: drawW,
            height: drawH
        )
        ctx.draw(src, in: drawRect)
    } else {
        // Fallback procedural vector icon when --source is omitted
        // Deep Apple Pro midnight-blue vertical surface gradient
        let bgGrad = CGGradient(
            colorsSpace: cs,
            colors: [
                CGColor(red: 0.125, green: 0.185, blue: 0.325, alpha: 1.0),
                CGColor(red: 0.072, green: 0.106, blue: 0.195, alpha: 1.0),
                CGColor(red: 0.044, green: 0.064, blue: 0.125, alpha: 1.0),
            ] as CFArray,
            locations: [0.0, 0.50, 1.0]
        )!
        ctx.drawLinearGradient(
            bgGrad,
            start: CGPoint(x: iconRect.midX, y: iconRect.maxY),
            end: CGPoint(x: iconRect.midX, y: iconRect.minY),
            options: []
        )

        // Top ambient sky-blue luminance bloom
        let topGlow = CGGradient(
            colorsSpace: cs,
            colors: [
                CGColor(red: 0.24, green: 0.64, blue: 1.00, alpha: 0.30),
                CGColor(red: 0.16, green: 0.44, blue: 0.96, alpha: 0.11),
                CGColor(red: 0.08, green: 0.18, blue: 0.45, alpha: 0.0),
            ] as CFArray,
            locations: [0.0, 0.46, 1.0]
        )!
        ctx.drawRadialGradient(
            topGlow,
            startCenter: CGPoint(x: iconRect.midX, y: iconRect.midY + iconRect.height * 0.13),
            startRadius: 0,
            endCenter: CGPoint(x: iconRect.midX, y: iconRect.midY + iconRect.height * 0.03),
            endRadius: iconRect.width * 0.54,
            options: []
        )

        // Subtle hairline architectural grid (>= 64px only)
        if pixelSize >= 64 {
            ctx.saveGState()
            ctx.setStrokeColor(CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.032))
            ctx.setLineWidth(max(1.0, s * 0.0018))
            let step = iconRect.width / 6.0
            for i in 1..<6 {
                let x = iconRect.minX + CGFloat(i) * step
                let y = iconRect.minY + CGFloat(i) * step
                ctx.move(to: CGPoint(x: x, y: iconRect.minY))
                ctx.addLine(to: CGPoint(x: x, y: iconRect.maxY))
                ctx.move(to: CGPoint(x: iconRect.minX, y: y))
                ctx.addLine(to: CGPoint(x: iconRect.maxX, y: y))
            }
            ctx.strokePath()
            ctx.restoreGState()
        }

        // 3. Geometric CodeBridge Mark (optically centered, zero overlapping bleed)
        let cx = iconRect.midX
        let cy = iconRect.midY - iconRect.height * 0.014
        let w = iconRect.width
        let h = iconRect.height
        let strokeW = w * 0.068

        // 3a. Graceful luminous bridge arch tucked cleanly to terminate INSIDE the upper chevron tips
        let arcPath = CGMutablePath()
        let arcSpanX = w * 0.198
        let arcBaseY = cy + h * 0.068
        let arcPeakCtrlY = cy + h * 0.295
        arcPath.move(to: CGPoint(x: cx - arcSpanX, y: arcBaseY))
        arcPath.addCurve(
            to: CGPoint(x: cx + arcSpanX, y: arcBaseY),
            control1: CGPoint(x: cx - w * 0.115, y: arcPeakCtrlY),
            control2: CGPoint(x: cx + w * 0.115, y: arcPeakCtrlY)
        )

        ctx.saveGState()
        ctx.setShadow(
            offset: .zero,
            blur: w * 0.055,
            color: CGColor(red: 0.25, green: 0.76, blue: 1.0, alpha: 0.65)
        )
        ctx.addPath(arcPath)
        ctx.setStrokeColor(CGColor(red: 0.30, green: 0.78, blue: 1.0, alpha: 0.95))
        ctx.setLineWidth(strokeW * 0.90)
        ctx.setLineCap(.round)
        ctx.strokePath()
        ctx.restoreGState()

        ctx.saveGState()
        let strokedArc = arcPath.copy(strokingWithWidth: strokeW * 0.90, lineCap: .round, lineJoin: .round, miterLimit: 4)
        ctx.addPath(strokedArc)
        ctx.clip()
        let arcGrad = CGGradient(
            colorsSpace: cs,
            colors: [
                CGColor(red: 0.22, green: 0.56, blue: 0.99, alpha: 1.0),
                CGColor(red: 0.44, green: 0.89, blue: 1.00, alpha: 1.0),
                CGColor(red: 0.22, green: 0.56, blue: 0.99, alpha: 1.0),
            ] as CFArray,
            locations: [0.0, 0.5, 1.0]
        )!
        ctx.drawLinearGradient(
            arcGrad,
            start: CGPoint(x: cx - arcSpanX - strokeW, y: cy),
            end: CGPoint(x: cx + arcSpanX + strokeW, y: cy),
            options: []
        )
        ctx.restoreGState()

        // 3b. Subtle lower bridge deck chord neatly centered between the chevrons
        let deckPath = CGMutablePath()
        let deckHalfW = w * 0.132
        let deckY = cy - h * 0.145
        deckPath.move(to: CGPoint(x: cx - deckHalfW, y: deckY))
        deckPath.addLine(to: CGPoint(x: cx + deckHalfW, y: deckY))

        ctx.saveGState()
        let deckStroked = deckPath.copy(strokingWithWidth: strokeW * 0.70, lineCap: .round, lineJoin: .round, miterLimit: 4)
        ctx.addPath(deckStroked)
        ctx.clip()
        let deckGrad = CGGradient(
            colorsSpace: cs,
            colors: [
                CGColor(red: 0.30, green: 0.64, blue: 0.98, alpha: 0.86),
                CGColor(red: 0.64, green: 0.92, blue: 1.00, alpha: 1.00),
                CGColor(red: 0.30, green: 0.64, blue: 0.98, alpha: 0.86),
            ] as CFArray,
            locations: [0.0, 0.5, 1.0]
        )!
        ctx.drawLinearGradient(
            deckGrad,
            start: CGPoint(x: cx - deckHalfW - strokeW, y: deckY),
            end: CGPoint(x: cx + deckHalfW + strokeW, y: deckY),
            options: []
        )
        ctx.restoreGState()

        // 3c. Crisp white code chevrons (`<` and `>`) flanking cleanly on left & right
        let chevMidY = cy - h * 0.075
        let chevHalfH = h * 0.138
        let chevOutX = w * 0.332
        let chevInX = w * 0.212

        let chevrons = CGMutablePath()
        chevrons.move(to: CGPoint(x: cx - chevInX, y: chevMidY + chevHalfH))
        chevrons.addLine(to: CGPoint(x: cx - chevOutX, y: chevMidY))
        chevrons.addLine(to: CGPoint(x: cx - chevInX, y: chevMidY - chevHalfH))
        chevrons.move(to: CGPoint(x: cx + chevInX, y: chevMidY + chevHalfH))
        chevrons.addLine(to: CGPoint(x: cx + chevOutX, y: chevMidY))
        chevrons.addLine(to: CGPoint(x: cx + chevInX, y: chevMidY - chevHalfH))

        ctx.saveGState()
        ctx.setShadow(
            offset: CGSize(width: 0, height: -w * 0.012),
            blur: w * 0.026,
            color: CGColor(red: 0.0, green: 0.02, blue: 0.08, alpha: 0.42)
        )
        ctx.addPath(chevrons)
        ctx.setStrokeColor(CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 1.0))
        ctx.setLineWidth(strokeW)
        ctx.setLineCap(.round)
        ctx.setLineJoin(.round)
        ctx.strokePath()
        ctx.restoreGState()

        ctx.saveGState()
        let strokedChevrons = chevrons.copy(strokingWithWidth: strokeW, lineCap: .round, lineJoin: .round, miterLimit: 4)
        ctx.addPath(strokedChevrons)
        ctx.clip()
        let chevGrad = CGGradient(
            colorsSpace: cs,
            colors: [
                CGColor(red: 1.00, green: 1.00, blue: 1.00, alpha: 1.0),
                CGColor(red: 0.87, green: 0.93, blue: 1.00, alpha: 1.0),
            ] as CFArray,
            locations: [0.0, 1.0]
        )!
        ctx.drawLinearGradient(
            chevGrad,
            start: CGPoint(x: cx, y: chevMidY + chevHalfH + strokeW),
            end: CGPoint(x: cx, y: chevMidY - chevHalfH - strokeW),
            options: []
        )
        ctx.restoreGState()

        // 3d. Precision keystone beacon on the bridge apex (with crisp dark separation halo)
        let apexY = cy + h * 0.238
        let haloR = w * 0.072
        let coreR = w * 0.044
        ctx.saveGState()
        ctx.setFillColor(CGColor(red: 0.085, green: 0.132, blue: 0.240, alpha: 1.0))
        ctx.fillEllipse(in: CGRect(x: cx - haloR, y: apexY - haloR, width: haloR * 2, height: haloR * 2))
        ctx.restoreGState()

        ctx.saveGState()
        ctx.setShadow(
            offset: .zero,
            blur: w * 0.038,
            color: CGColor(red: 0.40, green: 0.92, blue: 1.0, alpha: 0.90)
        )
        ctx.setFillColor(CGColor(red: 0.97, green: 0.995, blue: 1.0, alpha: 1.0))
        ctx.fillEllipse(in: CGRect(x: cx - coreR, y: apexY - coreR, width: coreR * 2, height: coreR * 2))
        ctx.restoreGState()
    }

    // 4. Apple glass bevel rim highlight
    ctx.saveGState()
    let rimInset = max(1.0, s * 0.004)
    let innerRect = iconRect.insetBy(dx: rimInset, dy: rimInset)
    let innerPath = createAppleSquirclePath(in: innerRect)
    let strokedRim = innerPath.copy(strokingWithWidth: max(1.0, s * 0.0075), lineCap: .round, lineJoin: .round, miterLimit: 4)
    ctx.addPath(strokedRim)
    ctx.clip()
    let rimGrad = CGGradient(
        colorsSpace: cs,
        colors: [
            CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.30),
            CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.08),
            CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.03),
            CGColor(red: 0.45, green: 0.74, blue: 1.0, alpha: 0.18),
        ] as CFArray,
        locations: [0.0, 0.24, 0.76, 1.0]
    )!
    ctx.drawLinearGradient(
        rimGrad,
        start: CGPoint(x: iconRect.midX, y: iconRect.maxY),
        end: CGPoint(x: iconRect.midX, y: iconRect.minY),
        options: []
    )
    ctx.restoreGState()

    ctx.restoreGState()
    NSGraphicsContext.restoreGraphicsState()

    image.addRepresentation(rep)
    return image
}

func savePNG(_ image: NSImage, to url: URL) throws {
    guard let rep = image.representations.first as? NSBitmapImageRep,
          let data = rep.representation(using: .png, properties: [:]) else {
        throw NSError(domain: "AppIcon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Failed to encode PNG"])
    }
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    try data.write(to: url)
}

var sourcePath: String?
var outIcns = "AppIcon.icns"
var previewPNG: String?
var extraPNGs: [(size: Int, inset: CGFloat, path: String)] = []
var positional: [String] = []

let args = Array(CommandLine.arguments.dropFirst())
var idx = 0
while idx < args.count {
    switch args[idx] {
    case "--source":
        idx += 1
        if idx < args.count { sourcePath = args[idx] }
    case "--out":
        idx += 1
        if idx < args.count { outIcns = args[idx] }
    case "--preview":
        idx += 1
        if idx < args.count { previewPNG = args[idx] }
    case "--png":
        // Format: <size>:<path> (tight 0.025 squircle inset for web/Windows/plugin assets)
        idx += 1
        if idx < args.count {
            let parts = args[idx].split(separator: ":", maxSplits: 1)
            if parts.count == 2, let px = Int(parts[0]) {
                extraPNGs.append((size: px, inset: 0.025, path: String(parts[1])))
            }
        }
    default:
        positional.append(args[idx])
    }
    idx += 1
}
if positional.count >= 1 { outIcns = positional[0] }
if positional.count >= 2 { previewPNG = positional[1] }

let sourceImage: CGImage? = try sourcePath.map { try loadSourceCGImage(path: $0) }

let tempDir = FileManager.default.temporaryDirectory
    .appendingPathComponent("codebridge-icon-\(UUID().uuidString).iconset", isDirectory: true)
try FileManager.default.createDirectory(at: tempDir, withIntermediateDirectories: true)
defer { try? FileManager.default.removeItem(at: tempDir) }

let sizes: [(String, Int)] = [
    ("icon_16x16.png", 16),
    ("icon_16x16@2x.png", 32),
    ("icon_32x32.png", 32),
    ("icon_32x32@2x.png", 64),
    ("icon_128x128.png", 128),
    ("icon_128x128@2x.png", 256),
    ("icon_256x256.png", 256),
    ("icon_256x256@2x.png", 512),
    ("icon_512x512.png", 512),
    ("icon_512x512@2x.png", 1024),
]

for (name, px) in sizes {
    let img = renderIcon(pixelSize: px, sourceImage: sourceImage, insetFraction: 0.0976)
    try savePNG(img, to: tempDir.appendingPathComponent(name))
    if px == 1024, let previewPNG {
        try savePNG(img, to: URL(fileURLWithPath: previewPNG))
    }
}

for extra in extraPNGs {
    let img = renderIcon(pixelSize: extra.size, sourceImage: sourceImage, insetFraction: extra.inset)
    try savePNG(img, to: URL(fileURLWithPath: extra.path))
    print("Generated \(extra.path) (\(extra.size)x\(extra.size))")
}

let proc = Process()
proc.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
proc.arguments = ["-c", "icns", tempDir.path, "-o", outIcns]
try proc.run()
proc.waitUntilExit()
if proc.terminationStatus != 0 {
    fputs("iconutil failed with status \(proc.terminationStatus)\n", stderr)
    exit(1)
}
print("Generated \(outIcns)")
