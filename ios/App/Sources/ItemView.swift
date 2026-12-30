import SwiftUI

/// One item: tap a field to copy it. Secrets are fetched only when shown or copied.
struct ItemView: View {
    struct Field: Decodable {
        var section: String?
        var field: String
        var id: String
        var type: String
        var value: String?
        var period: Int?
    }

    struct Row: Identifiable {
        var id: String { ref }
        var ref: String
        var label: String
        var field: Field
    }

    @EnvironmentObject private var vault: Vault
    @Environment(\.dismiss) private var dismiss
    let item: Item
    @State private var rows: [Row]?
    @State private var open: [String: String] = [:]
    @State private var changing = false
    @State private var target: Row?
    @State private var generating = false
    @State private var typed = ""
    @State private var length = "32"
    @State private var saving = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Glyph(symbol: "chevron.left", label: "Back") { dismiss() }.padding(.leading, 6)
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    Text(item.item).font(.title.weight(.medium)).foregroundColor(.ink).accessibilityAddTraits(.isHeader)
                    Text(item.kind + " · " + item.vault).font(.subheadline).foregroundColor(.quiet).padding(.bottom, 12)
                    VStack(spacing: 8) {
                        ForEach(rows ?? []) { row($0) }
                    }
                    .opacity(saving ? 0.5 : 1)
                    if rows?.isEmpty == true { Text("This item has no fields.").foregroundColor(.quiet) }
                    ForEach(item.websites, id: \.self) { site in
                        card {
                            HStack(spacing: 0) {
                                lines("website", site)
                                Glyph(symbol: "arrow.up.right.square", label: "Open " + site) { vault.browse(site) }
                            }
                        }
                        .onTapGesture { vault.browse(site) }
                    }
                }
                .padding(EdgeInsets(top: 4, leading: 20, bottom: 24, trailing: 20))
            }
        }
        .background(Color.paper.ignoresSafeArea())
        .toolbar(.hidden, for: .navigationBar)
        .task { await load() }
        .alert("Replace " + (target?.label ?? ""), isPresented: $changing, presenting: target) { row in
            if row.field.type == "Concealed" { SecureField("New value", text: $typed) } else { TextField("New value", text: $typed) }
            Button("Replace") {
                let value = typed
                if value.isEmpty { vault.tell("No value entered", "Type a new value, or choose Cancel to keep the current one.") } else { set(["set", row.ref], value) }
            }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("This changes the item in 1Password.")
        }
        .alert("Generate a new " + (target?.label ?? ""), isPresented: $generating, presenting: target) { row in
            TextField("Length", text: $length).keyboardType(.numberPad)
            Button("Generate") { set(["set", row.ref, "--rotate", "--length=" + length], "") }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("This replaces it in 1Password. Change it on the website too. Length, 8 to 128:")
        }
    }

    private func load() async {
        struct Shown: Decodable { var fields: [Field] }
        guard let reply = await vault.run(["show", item.ref, "--json"]) else { return }
        guard reply.ok else { return vault.failed(reply) }
        guard let shown = try? JSONDecoder().decode(Shown.self, from: Data(reply.out.utf8)) else {
            return vault.tell("afv sent something unexpected", "The item could not be read.")
        }
        let counts = Dictionary(shown.fields.map { ($0.id, 1) }, uniquingKeysWith: +)
        open = [:]
        rows = shown.fields.map { field in
            let section = field.section ?? ""
            let inSection = counts[field.id]! > 1 && !section.isEmpty ? "/" + section : ""
            return Row(ref: item.ref + inSection + "/" + field.id, label: field.field.isEmpty ? field.type : field.field, field: field)
        }
    }

    private func set(_ args: [String], _ stdin: String) {
        guard !saving else { return }
        saving = true
        Task {
            let reply = await vault.run(args, stdin: stdin)
            saving = false
            guard let reply else { return }
            if reply.ok { await load() } else { vault.failed(reply) }
        }
    }

    @ViewBuilder
    private func row(_ row: Row) -> some View {
        if row.field.type == "Totp" {
            CodeView(ref: row.ref, label: row.label, period: max(row.field.period ?? 30, 1))
        } else {
            let hidden = row.field.value == nil
            card {
                HStack(spacing: 0) {
                    lines(row.label, open[row.ref] ?? row.field.value ?? "••••••••", secret: hidden)
                    if hidden {
                        let isOpen = open[row.ref] != nil
                        Glyph(symbol: isOpen ? "eye.slash" : "eye", label: (isOpen ? "Hide " : "Show ") + row.label) {
                            if isOpen { open[row.ref] = nil } else { Task { open[row.ref] = await vault.value(row.ref) } }
                        }
                    }
                    if row.field.type != "Notes" { edit(row) }
                }
            }
            .onTapGesture { Task { if let value = await vault.value(row.ref) { vault.copy(row.label, value, secret: hidden) } } }
        }
    }

    private func edit(_ row: Row) -> some View {
        Menu {
            Button("Replace") {
                target = row
                typed = ""
                changing = true
            }
            if row.field.type == "Concealed" {
                Button("Generate a new one") {
                    target = row
                    length = "32"
                    generating = true
                }
            }
        } label: {
            Image(systemName: "ellipsis").font(.system(size: 19)).foregroundColor(.ink).frame(width: 46, height: 46).contentShape(Rectangle())
        }
        .accessibilityLabel("Change " + row.label)
        .disabled(saving)
    }

    private func lines(_ label: String, _ value: String, secret: Bool = false) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label).font(.footnote).foregroundColor(.quiet)
            Text(value).font(secret ? .body.monospaced() : .body).foregroundColor(.ink)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }

    private func card<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        content()
            .padding(EdgeInsets(top: 8, leading: 16, bottom: 8, trailing: 4))
            .frame(minHeight: 68)
            .background(Color.panel, in: RoundedRectangle(cornerRadius: 14))
            .contentShape(RoundedRectangle(cornerRadius: 14))
    }
}

/// A one-time password: the current code, and a bar that empties until the next one.
struct CodeView: View {
    @EnvironmentObject private var vault: Vault
    let ref: String
    let label: String
    let period: Int
    @State private var code = ""
    @State private var missing = false

    var body: some View {
        TimelineView(.periodic(from: Date(timeIntervalSince1970: Date().timeIntervalSince1970.rounded(.down)), by: 1)) { timeline in
            let now = Int(timeline.date.timeIntervalSince1970)
            VStack(alignment: .leading, spacing: 4) {
                Text(label).font(.footnote).foregroundColor(.quiet)
                Text(missing ? "no code" : spaced).font(.system(size: 30, design: .monospaced)).foregroundColor(.ink)
                GeometryReader { space in
                    ZStack(alignment: .leading) {
                        Capsule().fill(Color.line)
                        Capsule().fill(Color.key).frame(width: space.size.width * (1 - CGFloat(now % period) / CGFloat(period)))
                    }
                }
                .frame(height: 4)
                .padding(.top, 2)
            }
            .task(id: now / period) {
                guard let reply = await vault.run(["get", ref]) else { return }
                code = reply.ok ? reply.out.trimmingCharacters(in: .whitespacesAndNewlines) : ""
                missing = !reply.ok
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(EdgeInsets(top: 12, leading: 16, bottom: 14, trailing: 16))
        .background(Color.panel, in: RoundedRectangle(cornerRadius: 14))
        .contentShape(RoundedRectangle(cornerRadius: 14))
        .onTapGesture { if !code.isEmpty { vault.copy(label, code, secret: true) } }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(label)
        .accessibilityValue(missing ? "No code available" : code.map(String.init).joined(separator: " "))
        .accessibilityAddTraits(traits)
        .accessibilityAction { if !code.isEmpty { vault.copy(label, code, secret: true) } }
    }

    private var traits: AccessibilityTraits { code.isEmpty ? [] : .isButton }

    private var spaced: String { String(code.prefix(code.count / 2)) + " " + String(code.dropFirst(code.count / 2)) }
}
