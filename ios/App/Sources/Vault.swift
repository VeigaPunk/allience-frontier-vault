import SwiftUI
import UIKit

struct Item: Decodable, Hashable, Identifiable {
    var vault: String
    var vault_id: String
    var item: String
    var id: String
    var category: String
    var websites: [String]
    var tags: [String]

    var ref: String { vault_id + "/" + id }
    var kind: String { category.replacingOccurrences(of: "(?<=[a-z])(?=[A-Z])", with: " ", options: .regularExpression) }
    var text: String { ([item, vault, category] + websites + tags).joined(separator: "\n").lowercased() }

    /// The host of the first website, or what kind of item it is.
    var hint: String {
        guard let site = websites.first else { return kind }
        return site.replacingOccurrences(of: "^[a-z]+://(www\\.)?", with: "", options: .regularExpression)
            .replacingOccurrences(of: "[/?#].*$", with: "", options: .regularExpression)
    }
}

struct Notice: Identifiable {
    let id = UUID()
    var title: String
    var message: String
}

/// The lock, and what the unlocked screens show.
@MainActor
final class Vault: ObservableObject {
    enum Place { case login, locked, open }
    struct Group: Hashable, Identifiable { var id: String; var name: String }

    @Published private(set) var place: Place
    @Published private(set) var items: [Item] = []
    @Published private(set) var groups: [Group] = []
    @Published private(set) var status = ""
    @Published private(set) var updating = false
    @Published private(set) var loading = false
    @Published private(set) var connecting = false
    @Published var problem: String?
    @Published var notice: Notice?
    @Published var path: [Item] = []
    @Published var making = false
    @Published private(set) var toast: String?

    private static let stale: TimeInterval = 3600
    /// Time in another app before the vault locks. iOS lets an app run about this long after it is left.
    private static let grace: TimeInterval = 25

    private var core: Core?
    private var leaving: Task<Void, Never>?
    private var background = UIBackgroundTaskIdentifier.invalid
    private var leftAt: UInt64?
    private var asking = false

    init() {
        #if DEBUG
        if ProcessInfo.processInfo.arguments.contains("-reset") { KeyBox.forget() }
        #endif
        place = KeyBox.exists ? .locked : .login
        NotificationCenter.default.addObserver(forName: UIApplication.protectedDataWillBecomeUnavailableNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.lock() }
        }
    }

    // Lock

    func lock() {
        guard let core else { return }
        core.close()
        self.core = nil
        items = []
        groups = []
        status = ""
        updating = false
        loading = false
        path = []
        making = false
        notice = nil
        place = KeyBox.exists ? .locked : .login
    }

    func unlock() async {
        guard place == .locked, core == nil, !asking else { return }
        asking = true
        defer { asking = false }
        do {
            let key = try await KeyBox.open()
            guard open(key) else { return }
            loading = true
            place = .open
            await load(refresh: true)
        } catch KeyBox.Trouble.cancelled {
        } catch KeyBox.Trouble.gone {
            forget("The passcode of this device was removed, and the key went with it. Connect again to go on.")
        } catch KeyBox.Trouble.other(let why) {
            tell("Not unlocked", why)
        } catch {
            tell("Not unlocked", error.localizedDescription)
        }
    }

    private func open(_ key: Data) -> Bool {
        core = Core(home: KeyBox.home, key: key)
        if core == nil { tell("afv did not start", "Close the app and open it again.") }
        return core != nil
    }

    /// First login: make a key, put it behind the device's lock, then let afv fetch the vaults.
    func login(_ typed: String) async {
        let token = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard token.hasPrefix("ops_") else {
            problem = token.isEmpty ? "Paste the token first." : "A service account token starts with ops_."
            return
        }
        guard !connecting else { return }
        problem = nil
        connecting = true
        defer { connecting = false }
        do {
            let key = try await KeyBox.make()
            guard open(key), let core else { return }
            let reply = await core.run(["login"], stdin: token)
            guard core === self.core else { return }
            if reply.ok {
                loading = true
                place = .open
                await load(refresh: false)
                return
            }
            core.close()
            self.core = nil
            KeyBox.forget()
            problem = reply.error.isEmpty ? "afv stopped unexpectedly. Try again." : reply.error
        } catch KeyBox.Trouble.cancelled {
        } catch KeyBox.Trouble.noPasscode {
            tell("Set a passcode first", "afv protects your passwords with this device's Face ID, Touch ID or passcode. Set one in Settings.")
        } catch KeyBox.Trouble.other(let why) {
            tell("This device could not make a key", why)
        } catch {
            tell("This device could not make a key", error.localizedDescription)
        }
    }

    func forget(_ why: String?) {
        KeyBox.forget()
        lock()
        place = .login
        if let why { tell("Connect again", why) }
    }

    func phase(_ phase: ScenePhase) {
        switch phase {
        case .background:
            guard core != nil, leaving == nil else { return }
            leftAt = clock_gettime_nsec_np(CLOCK_MONOTONIC)
            background = UIApplication.shared.beginBackgroundTask { [weak self] in
                MainActor.assumeIsolated {
                    self?.lock()
                    self?.returned()
                }
            }
            leaving = Task { [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(Self.grace * 1e9))
                if Task.isCancelled { return }
                self?.lock()
                self?.returned()
            }
        case .active:
            if let leftAt, Double(clock_gettime_nsec_np(CLOCK_MONOTONIC) - leftAt) >= Self.grace * 1e9 { lock() }
            returned()
        default:
            break
        }
    }

    private func returned() {
        leaving?.cancel()
        leaving = nil
        leftAt = nil
        if background != .invalid { UIApplication.shared.endBackgroundTask(background) }
        background = .invalid
    }

    // Commands

    /// Runs one afv command. Nil: the vault was locked meanwhile.
    func run(_ args: [String], stdin: String = "") async -> Reply? {
        guard let core else { return nil }
        let reply = await core.run(args, stdin: stdin)
        guard core === self.core else { return nil }
        if reply.code == Reply.gone {
            lock()
            return nil
        }
        return reply
    }

    /// One value, without the newline that `get` prints. Nil after telling why.
    func value(_ ref: String) async -> String? {
        guard let reply = await run(["get", ref]) else { return nil }
        if reply.ok { return String(reply.out.dropLast()) }
        failed(reply)
        return nil
    }

    func failed(_ reply: Reply) {
        if reply.code == Reply.loggedOut { forget("afv holds no login on this device any more.") }
        else if reply.code == Reply.busy { tell("afv is busy", "Another change is being saved. Try again in a moment.") }
        else { tell("That did not work", reply.error) }
    }

    func tell(_ title: String, _ message: String) { notice = Notice(title: title, message: message) }

    /// Reads the local store. With refresh, also asks 1Password when the copy is getting old.
    func load(refresh: Bool) async {
        defer { loading = false }
        guard let list = await run(["ls", "--json"]) else { return }
        guard list.ok else { return failed(list) }
        guard let found = try? JSONDecoder().decode([Item].self, from: Data(list.out.utf8)) else {
            return tell("afv sent something unexpected", "The list of items could not be read.")
        }
        items = found
        struct State: Decodable {
            struct Row: Decodable { var vault: String; var id: String }
            var pulled: String
            var vaults: [Row]
        }
        guard let reply = await run(["status", "--json"]), reply.ok,
              let state = try? JSONDecoder().decode(State.self, from: Data(reply.out.utf8)) else { return }
        groups = state.vaults.map { Group(id: $0.id, name: $0.vault) }
        guard let pulled = ISO8601DateFormatter().date(from: state.pulled) else { return }
        let age = Date().timeIntervalSince(pulled)
        if !updating {
            status = age < 60 ? "Up to date" : "Updated " + RelativeDateTimeFormatter().localizedString(for: pulled, relativeTo: Date())
        }
        if refresh, age > Self.stale { await update(quiet: true) }
    }

    /// Quiet: started by the app itself, so a failure only shows in the status line.
    func update(quiet: Bool = false, full: Bool = false, token: String? = nil) async {
        guard !updating, core != nil else {
            if updating, token != nil { tell("Update in progress", "Wait for the update to finish, then try again.") }
            return
        }
        updating = true
        status = "Updating…"
        let args = token != nil ? ["login"] : full ? ["pull", "--full"] : ["pull"]
        guard let reply = await run(args, stdin: token ?? "") else { return }
        updating = false
        await load(refresh: false)
        if reply.ok, reply.out.contains("could not be read") { tell("Not everything came through", reply.out.trimmingCharacters(in: .whitespacesAndNewlines)) }
        if !reply.ok, !quiet { failed(reply) }
    }

    func has(_ title: String, in vault: String) -> Bool {
        items.contains { $0.vault_id == vault && $0.item.caseInsensitiveCompare(title) == .orderedSame }
    }

    // Clipboard

    /// Copies a value. iOS takes a secret back after a minute and keeps it off your other devices.
    func copy(_ what: String, _ value: String, secret: Bool) {
        let item: [[String: Any]] = [["public.utf8-plain-text": value]]
        UIPasteboard.general.setItems(item, options: secret ? [.localOnly: true, .expirationDate: Date().addingTimeInterval(60)] : [:])
        let words = secret ? "\(what) copied for one minute" : "\(what) copied"
        toast = words
        UIAccessibility.post(notification: .announcement, argument: words)
        Task {
            try? await Task.sleep(nanoseconds: 2_200_000_000)
            if toast == words { toast = nil }
        }
    }

    func browse(_ site: String) {
        guard let url = URL(string: site.contains("://") ? site : "https://" + site) else { return tell("Nothing can open this", site) }
        UIApplication.shared.open(url) { opened in
            if !opened { self.tell("Nothing can open this", site) }
        }
    }
}
