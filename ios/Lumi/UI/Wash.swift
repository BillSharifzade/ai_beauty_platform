import SwiftUI

/// The wash: the page colour and soft orbs of the brand behind every screen.
/// Liquid Glass bends and tints what is behind it, so a pane over an empty
/// stretch of page still has colour to work with — as on Android and the web.
struct Wash: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Canvas { ctx, size in
            let k = scheme == .dark ? 1.25 : 1.0
            let w = size.width, h = size.height
            func orb(_ color: Color, _ alpha: Double, _ cx: Double, _ cy: Double, _ r: Double) {
                let rect = CGRect(x: cx - r, y: cy - r, width: 2 * r, height: 2 * r)
                let shading = GraphicsContext.Shading.radialGradient(
                    Gradient(colors: [color.opacity(alpha * k), .clear]),
                    center: CGPoint(x: cx, y: cy), startRadius: 0, endRadius: r
                )
                ctx.fill(Path(ellipseIn: rect), with: shading)
            }
            orb(.brand, 0.42, w * 0.12, h * 0.16, w * 0.72)
            orb(Color(red: 0.49, green: 0.55, blue: 1.0), 0.30, w * 0.95, h * 0.36, w * 0.62)
            orb(Color(red: 0.91, green: 0.55, blue: 0.75), 0.34, w * 0.5, h * 0.9, w * 0.75)
            let line = Color.white.opacity(scheme == .dark ? 0.12 : 0.55)
            ctx.stroke(Path(ellipseIn: CGRect(x: w * 0.88 - w * 0.42, y: h * 0.14 - w * 0.42, width: w * 0.84, height: w * 0.84)), with: .color(line), lineWidth: 1.5)
            ctx.stroke(Path(ellipseIn: CGRect(x: w * 0.08 - w * 0.3, y: h * 0.78 - w * 0.3, width: w * 0.6, height: w * 0.6)), with: .color(line.opacity(0.7)), lineWidth: 1.5)
        }
        .background(Color(.systemBackground))
        .ignoresSafeArea()
    }
}
