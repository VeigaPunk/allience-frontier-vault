import SwiftUI
import UIKit

@main
struct AfvApp: App {
    @StateObject private var vault = Vault()
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            Root()
                .environmentObject(vault)
                .tint(.ink)
                .modifier(SwitcherCover())
                .onChange(of: phase) { vault.phase($0) }
        }
    }
}

struct Root: View {
    @EnvironmentObject private var vault: Vault

    var body: some View {
        ZStack(alignment: .bottom) {
            Color.paper.ignoresSafeArea()
            switch vault.place {
            case .login: LoginView()
            case .locked: LockedView()
            case .open: ListView()
            }
            if let toast = vault.toast {
                Text(toast)
                    .font(.subheadline)
                    .foregroundColor(.paper)
                    .padding(.horizontal, 18)
                    .padding(.vertical, 12)
                    .background(Color.ink, in: Capsule())
                    .padding(.bottom, 20)
                    .transition(.opacity)
                    .allowsHitTesting(false)
            }
        }
        .animation(.easeOut(duration: 0.18), value: vault.toast)
        .alert(vault.notice?.title ?? "", isPresented: Binding(get: { vault.notice != nil }, set: { if !$0 { vault.notice = nil } }), presenting: vault.notice) { _ in
            Button("OK", role: .cancel) {}
        } message: {
            Text($0.message)
        }
    }
}

struct LoginView: View {
    @EnvironmentObject private var vault: Vault
    @State private var token = ""
    @State private var licenses = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Mark().frame(width: 64).padding(.bottom, 24)
                Text("Connect 1Password").font(.title.weight(.medium)).foregroundColor(.ink).accessibilityAddTraits(.isHeader)
                Text("You do this once. After that, your passwords open from this device, also without a network.")
                    .foregroundColor(.quiet).padding(.top, 8).padding(.bottom, 28)
                step("1", "Put the items you want here in a vault you made. A service account cannot open the Personal vault.")
                step("2", "On 1password.com, open Developer, create a service account and give it that vault.")
                step("3", "Copy its token, which starts with ops_, and paste it here.")
                Button { vault.browse("https://my.1password.com/developer-tools") } label: { Text("Open 1password.com").underline() }
                    .buttonStyle(Plain()).padding(.leading, 28)
                Entry(hint: "Service account token", text: $token, secret: true)
                    .submitLabel(.go).onSubmit(connect).disabled(vault.connecting).padding(.top, 16)
                if let problem = vault.problem {
                    Text(problem).font(.subheadline).foregroundColor(.alarm).padding(.top, 8).padding(.leading, 4)
                }
                Button(vault.connecting ? "Fetching your vaults…" : "Connect", action: connect)
                    .buttonStyle(Primary()).disabled(vault.connecting).padding(.top, 12)
                Button("Licenses") { licenses = true }.buttonStyle(Plain()).font(.subheadline).frame(maxWidth: .infinity).padding(.top, 8)
            }
            .padding(EdgeInsets(top: 40, leading: 24, bottom: 24, trailing: 24))
            .frame(maxWidth: 560)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .sheet(isPresented: $licenses) { LicensesView() }
        .onChange(of: vault.problem) { problem in
            if let problem, !problem.isEmpty { UIAccessibility.post(notification: .announcement, argument: problem) }
        }
    }

    private func step(_ number: String, _ words: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            Text(number).fontWeight(.medium).frame(width: 28, alignment: .leading)
            Text(words)
        }
        .foregroundColor(.ink)
        .padding(.bottom, 12)
        .accessibilityElement(children: .combine)
    }

    private func connect() {
        let typed = token
        Task {
            await vault.login(typed)
            if vault.place == .open { token = "" }
        }
    }
}

struct LicensesView: View {
    @Environment(\.dismiss) private var dismiss

    /// Split up, because one text of this length does not draw.
    private let parts: [String] = {
        ["LICENSE", "THIRD_PARTY_NOTICES"].flatMap { name -> [String] in
            guard let url = Bundle.main.url(forResource: name, withExtension: name == "LICENSE" ? nil : "txt"),
                  let text = try? String(contentsOf: url, encoding: .utf8) else { return [] }
            return text.components(separatedBy: "\n\n")
        }
    }()

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    ForEach(parts.indices, id: \.self) { Text(parts[$0]).font(.caption.monospaced()) }
                }
                .padding(20)
            }
            .navigationTitle("Licenses")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { Button("Done") { dismiss() } }
        }
    }
}

struct LockedView: View {
    @EnvironmentObject private var vault: Vault
    @Environment(\.scenePhase) private var phase
    @State private var leaving = false

    var body: some View {
        ZStack {
            Mark().frame(width: 120, height: 120)
            VStack(spacing: 4) {
                Spacer()
                Button("Unlock") { Task { await vault.unlock() } }.buttonStyle(Primary())
                Button("Log out") { leaving = true }.buttonStyle(Plain())
            }
            .padding(.horizontal, 24)
            .padding(.bottom, 16)
            .frame(maxWidth: 560)
        }
        .task(id: phase == .active) { if phase == .active { await vault.unlock() } }
        .modifier(LogOut(shown: $leaving))
    }
}

struct LogOut: ViewModifier {
    @EnvironmentObject private var vault: Vault
    @Binding var shown: Bool

    func body(content: Content) -> some View {
        content.alert("Log out?", isPresented: $shown) {
            Button("Log out", role: .destructive) { vault.forget(nil) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("This deletes the token and every password afv keeps on this device. 1Password is not changed.\n\nTo end the access of the token itself, revoke the service account on 1password.com.")
        }
    }
}

/// The app switcher shows only the logo. Sheets and alerts sit above Root, so a window of their own
/// covers them too.
private struct SwitcherCover: ViewModifier {
    @Environment(\.scenePhase) private var phase

    func body(content: Content) -> some View {
        content
            .overlay { if phase != .active { LogoCover() } }
            .onAppear { CoverWindow.shared.show(phase != .active) }
            .onChange(of: phase) { CoverWindow.shared.show($0 != .active) }
    }
}

private struct LogoCover: View {
    var body: some View {
        ZStack {
            Color.paper
            Mark().frame(width: 120, height: 120)
        }
        .ignoresSafeArea()
    }
}

private final class CoverWindow {
    static let shared = CoverWindow()
    private var window: UIWindow?

    func show(_ shown: Bool) {
        if !shown {
            window?.isHidden = true
            return
        }
        let scene = window?.windowScene ?? UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
            .first { $0.activationState != .unattached }
        guard let scene else { return }
        if window == nil || window?.windowScene !== scene {
            let cover = UIWindow(windowScene: scene)
            cover.windowLevel = UIWindow.Level(rawValue: UIWindow.Level.alert.rawValue + 10)
            cover.rootViewController = UIHostingController(rootView: LogoCover())
            // Never takes key-window status or touches from the windows underneath.
            cover.isUserInteractionEnabled = false
            window = cover
        }
        window?.frame = scene.coordinateSpace.bounds
        window?.isHidden = false
    }
}
