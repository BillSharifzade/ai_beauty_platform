import SwiftUI

/*
 * The small vocabulary every screen is built from. Glass is Apple's own
 * Liquid Glass — `.glassEffect`, `.buttonStyle(.glass)`, `.glassProminent` —
 * never a blur of our own. Content cards stay solid so the glass has
 * something to look through.
 */

/// A solid content card on the wash: the content layer, never glass.
struct Card<Content: View>: View {
    var padding: CGFloat = 16
    @ViewBuilder var content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 10) { content }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(padding)
            .background(Color(.systemBackground).opacity(0.94), in: .rect(cornerRadius: 22))
            .overlay(RoundedRectangle(cornerRadius: 22).strokeBorder(.quaternary, lineWidth: 1))
    }
}

/// A pill: the chip everywhere — filters, flags, suggestions. Plain is glass;
/// selected is ink; accented is glass with the brand on the label.
struct Chip: View {
    let text: String
    var selected = false
    var accent = false
    var action: () -> Void = {}

    var body: some View {
        if selected {
            // Ink, not glass: a chosen chip must read as chosen in both
            // appearances, and a prominent glass tinted with the label colour
            // does not in the dark one.
            Button(action: action) {
                label.foregroundStyle(Color(.systemBackground))
                    .padding(.horizontal, 12).padding(.vertical, 7)
                    .background(Color.primary, in: .capsule)
            }
            .buttonStyle(.plain)
        } else if accent {
            Button(action: action) { label }
                .buttonStyle(.glass)
                .tint(.brand)
        } else {
            Button(action: action) { label }
                .buttonStyle(.glass)
                .tint(.primary)
        }
    }

    private var label: some View {
        Text(text)
            .font(.subheadline.weight(.medium))
            .lineLimit(2)
            .padding(.horizontal, 4)
            .padding(.vertical, 2)
    }
}

/// The one button that spends the brand colour: prominent glass, tinted.
struct PrimaryButton: View {
    let title: String
    var full = false
    var enabled = true
    var busy = false
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                if busy { ProgressView().tint(.white) }
                Text(title).fontWeight(.semibold)
            }
            .frame(maxWidth: full ? .infinity : nil)
            .padding(.vertical, 4)
        }
        .buttonStyle(.glassProminent)
        .tint(.brand)
        .controlSize(.large)
        .disabled(!enabled || busy)
    }
}

/// The secondary button: a glass pill beside the solid brand one.
struct GhostButton: View {
    let title: String
    var full = false
    var enabled = true
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title).fontWeight(.medium)
                .frame(maxWidth: full ? .infinity : nil)
                .padding(.vertical, 4)
        }
        .buttonStyle(.glass)
        .tint(.primary)
        .controlSize(.large)
        .disabled(!enabled)
    }
}

/// A product photo, or a soft placeholder with a bottle silhouette.
struct Thumb: View {
    let url: URL?
    var size: CGFloat = 44
    var radius: CGFloat = 10

    var body: some View {
        ZStack {
            Color(.secondarySystemFill)
            if let url {
                AsyncImage(url: url) { phase in
                    if case .success(let image) = phase {
                        image.resizable().scaledToFill()
                    } else {
                        bottle
                    }
                }
            } else {
                bottle
            }
        }
        .frame(width: size, height: size)
        .clipShape(.rect(cornerRadius: radius))
    }

    private var bottle: some View {
        RoundedRectangle(cornerRadius: 3).fill(.brandSoft).frame(width: size * 0.28, height: size * 0.5)
    }
}

struct Eyebrow: View {
    let text: String
    var body: some View {
        Text(text.uppercased())
            .font(.caption2.weight(.medium))
            .tracking(0.6)
            .foregroundStyle(.secondary)
    }
}

struct Notice: View {
    enum Tone { case info, warn, danger, ok }
    let text: String
    var tone: Tone = .info

    var body: some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(tone == .danger ? .red : .primary)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(12)
            .background(fill, in: .rect(cornerRadius: 16))
    }

    private var fill: Color {
        switch tone {
        case .info: return Color(.secondarySystemFill)
        case .warn: return .orange.opacity(0.16)
        case .danger: return .red.opacity(0.12)
        case .ok: return .green.opacity(0.14)
        }
    }
}

/// Five stars, the first `n` lit; tap to pick when `onPick` is given.
struct Stars: View {
    let n: Int
    var size: CGFloat = 14
    var onPick: ((Int) -> Void)? = nil

    var body: some View {
        HStack(spacing: onPick == nil ? 1 : 8) {
            ForEach(1...5, id: \.self) { i in
                Image(systemName: i <= n ? "star.fill" : "star")
                    .font(.system(size: size))
                    .foregroundStyle(i <= n ? Color.brand : Color.secondary)
                    .onTapGesture { onPick?(i) }
            }
        }
    }
}

/// The tracker's round tick: fills with the brand and draws its mark.
struct Tick: View {
    let checked: Bool
    var enabled = true
    var onChange: (Bool) -> Void

    var body: some View {
        Button { onChange(!checked) } label: {
            ZStack {
                Circle().fill(checked ? Color.brand : Color(.systemBackground))
                Circle().strokeBorder(checked ? Color.brand : Color(.separator), lineWidth: 2)
                if checked { Image(systemName: "checkmark").font(.system(size: 13, weight: .bold)).foregroundStyle(.white) }
            }
            .frame(width: 28, height: 28)
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
    }
}

/// «★ 4.6 · 12» on a card, when the product has reviews.
struct RatingBadge: View {
    let summary: ReviewSummary?
    var body: some View {
        if let s = summary, s.count > 0 {
            HStack(spacing: 3) {
                Image(systemName: "star.fill").font(.system(size: 10)).foregroundStyle(.brand)
                Text("\(s.avg, specifier: "%.1f") · \(s.count)").font(.caption.weight(.medium)).foregroundStyle(.secondary)
            }
        }
    }
}

/// The brand mark: the berry tile with a monoline L and the light in its
/// crook — the same 64-unit drawing as the web's Brand.tsx.
struct Mark: View {
    var size: CGFloat = 52
    var body: some View {
        let k = size / 64
        RoundedRectangle(cornerRadius: 18 * k)
            .fill(.brand)
            .frame(width: size, height: size)
            .overlay {
                Path { p in
                    p.move(to: CGPoint(x: 22 * k, y: 17 * k))
                    p.addLine(to: CGPoint(x: 22 * k, y: 42 * k))
                    p.addArc(tangent1End: CGPoint(x: 22 * k, y: 47 * k), tangent2End: CGPoint(x: 27 * k, y: 47 * k), radius: 5 * k)
                    p.addLine(to: CGPoint(x: 44 * k, y: 47 * k))
                }
                .stroke(.white, style: StrokeStyle(lineWidth: 7 * k, lineCap: .round, lineJoin: .round))
                Circle()
                    .fill(.white)
                    .frame(width: 11 * k, height: 11 * k)
                    .position(x: 40 * k, y: 28 * k)
            }
    }
}

struct Skeleton: View {
    var height: CGFloat = 20
    var width: CGFloat? = nil
    var body: some View {
        RoundedRectangle(cornerRadius: 8).fill(Color(.tertiarySystemFill))
            .frame(width: width, height: height)
            .frame(maxWidth: width == nil ? .infinity : nil)
    }
}

extension View {
    /// A glass card: the material of the sign-in card, the drawer, sheets.
    func glassCard(radius: CGFloat = 28) -> some View {
        glassEffect(.regular, in: .rect(cornerRadius: radius))
    }
}
