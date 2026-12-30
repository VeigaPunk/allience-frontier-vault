import SwiftUI

extension Color {
    private static func pair(_ light: UInt32, _ dark: UInt32) -> Color {
        Color(UIColor { traits in
            let v = traits.userInterfaceStyle == .dark ? dark : light
            return UIColor(red: CGFloat(v >> 16 & 255) / 255, green: CGFloat(v >> 8 & 255) / 255, blue: CGFloat(v & 255) / 255, alpha: 1)
        })
    }

    static let paper = pair(0xF3F0E9, 0x10141C)
    static let panel = pair(0xFFFFFF, 0x1A202B)
    static let ink = pair(0x10141C, 0xF3F0E9)
    static let quiet = pair(0x5B6170, 0x9CA3B2)
    static let line = pair(0xDAD5C9, 0x2B3340)
    static let key = pair(0xE9A800, 0xFFC53D)
    static let onKey = pair(0x10141C, 0x10141C)
    static let alarm = pair(0xA3261B, 0xFF9C8F)
}

/// The keyhole in its frame, drawn on the same grid as the Android icon.
struct Mark: View {
    var body: some View {
        Canvas { context, size in
            let scale = size.width / 604
            context.scaleBy(x: scale, y: scale)
            context.translateBy(x: -210, y: -210)
            let frame = Path(roundedRect: CGRect(x: 237.5, y: 237.5, width: 549, height: 549), cornerRadius: 67.5)
            context.stroke(frame, with: .color(.ink), lineWidth: 55)
            var hole = Path(ellipseIn: CGRect(x: 417, y: 359.8, width: 190, height: 190))
            hole.addLines([CGPoint(x: 552, y: 535), CGPoint(x: 580, y: 680), CGPoint(x: 444, y: 680), CGPoint(x: 472, y: 535)])
            context.fill(hole, with: .color(.key))
        }
        .aspectRatio(1, contentMode: .fit)
        .accessibilityHidden(true)
    }
}

/// The one main action of a screen.
struct Primary: ButtonStyle {
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.medium))
            .foregroundColor(.onKey)
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(Color.key, in: RoundedRectangle(cornerRadius: 14))
            .opacity(enabled ? configuration.isPressed ? 0.8 : 1 : 0.6)
    }
}

struct Plain: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.medium))
            .foregroundColor(.ink)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.5 : 1)
    }
}

/// An icon with room for a finger.
struct Glyph: View {
    var symbol: String
    var label: String
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol).font(.system(size: 19)).foregroundColor(.ink).frame(width: 46, height: 46).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

struct Entry: View {
    var hint: String
    @Binding var text: String
    var secret = false

    var body: some View {
        Group {
            if secret {
                // Without this iOS offers to make up a password here, or to save it elsewhere.
                SecureField(hint, text: $text, prompt: prompt).textContentType(.oneTimeCode)
            } else {
                TextField(hint, text: $text, prompt: prompt)
            }
        }
        .textInputAutocapitalization(.never)
        .autocorrectionDisabled()
        .foregroundColor(.ink)
        .padding(.horizontal, 16)
        .frame(minHeight: 52)
        .background(Color.panel, in: RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).stroke(Color.line))
    }

    private var prompt: Text { Text(hint).foregroundColor(.quiet) }
}
