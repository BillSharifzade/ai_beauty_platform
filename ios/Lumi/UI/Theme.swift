import SwiftUI

/* The brand's colours: one flat berry and the system's own neutrals, which
 * already follow light and dark. Glass is Apple's — see Components.swift. */
extension Color {
    static let brand = Color(red: 200 / 255, green: 25 / 255, blue: 124 / 255)
    static let brandDark = Color(red: 168 / 255, green: 18 / 255, blue: 106 / 255)
    static let brandSoft = Color.brand.opacity(0.10)
}

extension ShapeStyle where Self == Color {
    static var brand: Color { .brand }
    static var brandSoft: Color { .brandSoft }
}
