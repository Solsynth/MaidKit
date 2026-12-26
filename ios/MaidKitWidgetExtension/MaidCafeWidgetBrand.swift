import SwiftUI

extension Color {
    /// Widget branding color, matching the app's default seed color (#0F766E light / #2DD4BF dark).
    static let maidCafeAccent = Color("AccentColor")
}

/// Rounded app icon used as the brand mark in widget headers.
struct BrandIcon: View {
    var size: CGFloat = 18

    var body: some View {
        Image("BrandIcon")
            .resizable()
            .interpolation(.high)
            .scaledToFill()
            .frame(width: size, height: size)
            .clipShape(RoundedRectangle(cornerRadius: size * 0.23, style: .continuous))
            .accessibilityHidden(true)
    }
}
