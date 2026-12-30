import SwiftUI
import UIKit

/// Creates a login. An empty password field means: generate one.
struct NewView: View {
    @EnvironmentObject private var vault: Vault
    @Environment(\.dismiss) private var dismiss
    @State private var group = ""
    @State private var title = ""
    @State private var username = ""
    @State private var password = ""
    @State private var problem: String?
    @State private var saving = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                HStack {
                    Text("New login").font(.title.weight(.medium)).foregroundColor(.ink).accessibilityAddTraits(.isHeader)
                    Spacer()
                    Glyph(symbol: "xmark", label: "Close") { dismiss() }
                }
                if vault.groups.count > 1 {
                    Picker("Vault", selection: $group) {
                        ForEach(vault.groups) { Text($0.name).tag($0.id) }
                    }
                    .pickerStyle(.menu)
                }
                Entry(hint: "Title", text: $title)
                Entry(hint: "Username or email", text: $username).keyboardType(.emailAddress)
                Entry(hint: "Password (empty: generate one)", text: $password, secret: true)
                if let problem { Text(problem).font(.subheadline).foregroundColor(.alarm) }
                Button(saving ? "Saving…" : "Save to 1Password") { save() }.buttonStyle(Primary()).disabled(saving)
            }
            .padding(20)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Color.paper.ignoresSafeArea())
        .interactiveDismissDisabled(saving)
        .onAppear { if group.isEmpty { group = vault.groups.first?.id ?? "" } }
        .onChange(of: problem) { problem in
            if let problem, !problem.isEmpty { UIAccessibility.post(notification: .announcement, argument: problem) }
        }
    }

    private func save() {
        guard !saving else { return }
        let name = title.trimmingCharacters(in: .whitespaces)
        let user = username.trimmingCharacters(in: .whitespaces)
        if name.isEmpty || name.contains("/") {
            problem = name.isEmpty ? "Give it a title." : "A title cannot contain a slash here."
            return
        }
        // new-login also checks 1Password under the store lock, so a stale list cannot overwrite anything.
        if vault.has(name, in: group) {
            problem = "This vault already has “\(name)”. Pick another title, or open that item to change it."
            return
        }
        guard let data = try? JSONSerialization.data(withJSONObject: [
            "vault": group, "title": name, "username": user, "password": password,
        ]), let payload = String(data: data, encoding: .utf8) else { return }
        problem = nil
        saving = true
        Task {
            let reply = await vault.run(["new-login"], stdin: payload)
            saving = false
            guard let reply else { return }
            await vault.load(refresh: false)
            if reply.ok { dismiss() } else { problem = reply.error }
        }
    }
}
