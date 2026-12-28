import SwiftUI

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
                    .pickerStyle(.segmented)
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
    }

    private func save() {
        let name = title.trimmingCharacters(in: .whitespaces)
        let user = username.trimmingCharacters(in: .whitespaces)
        if name.isEmpty || name.contains("/") {
            problem = name.isEmpty ? "Give it a title." : "A title cannot contain a slash here."
            return
        }
        // `set` would change an existing item of that name, so look first.
        if vault.has(name, in: group) {
            problem = "This vault already has “\(name)”. Pick another title, or open that item to change it."
            return
        }
        problem = nil
        saving = true
        let item = group + "/" + name
        let secret = password
        Task {
            var reply: Reply? = Reply(code: 0, out: "", error: "")
            if !user.isEmpty { reply = await vault.run(["set", item + "/username"], stdin: user) }
            if reply?.ok == true {
                reply = secret.isEmpty ? await vault.run(["set", item + "/password", "--generate"]) : await vault.run(["set", item + "/password"], stdin: secret)
            }
            saving = false
            guard let reply else { return }
            await vault.load(refresh: false)
            if reply.ok { dismiss() } else { problem = reply.error }
        }
    }
}
