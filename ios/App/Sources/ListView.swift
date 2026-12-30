import SwiftUI
import UIKit

/// Every item, narrowed by the search field.
struct ListView: View {
    @EnvironmentObject private var vault: Vault
    @State private var search = ""
    @State private var token = ""
    @State private var replacing = false
    @State private var leaving = false
    @State private var lastStatus = ""

    private var shown: [Item] {
        let words = search.lowercased().split(whereSeparator: \.isWhitespace)
        return vault.items.filter { item in
            let text = item.text
            return words.allSatisfy { text.contains($0) }
        }
    }

    var body: some View {
        NavigationStack(path: $vault.path) {
            VStack(spacing: 0) {
                HStack(spacing: 0) {
                    Entry(hint: "Search", text: $search)
                    menu
                }
                .padding(EdgeInsets(top: 12, leading: 16, bottom: 0, trailing: 4))
                HStack(spacing: 0) {
                    Text(vault.status).font(.subheadline).foregroundColor(.quiet).frame(maxWidth: .infinity, alignment: .leading)
                    Glyph(symbol: "plus", label: "New login") {
                        if vault.loading { return }
                        if vault.groups.isEmpty {
                            vault.tell("No vault yet", "Give the service account a vault in 1Password first, then update.")
                        } else {
                            vault.making = true
                        }
                    }
                    Glyph(symbol: "arrow.triangle.2.circlepath", label: "Update from 1Password") { Task { await vault.update() } }
                        .disabled(vault.updating).opacity(vault.updating ? 0.4 : 1)
                }
                .padding(.leading, 20)
                .padding(.trailing, 4)
                let rows = shown
                if vault.loading {
                    ProgressView()
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if rows.isEmpty {
                    Text(vault.items.isEmpty
                        ? "The service account sees no items. Add some to its vault in 1Password, then update."
                        : "Nothing matches “\(search.trimmingCharacters(in: .whitespaces))”.")
                        .foregroundColor(.quiet).multilineTextAlignment(.center).padding(32)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(spacing: 0) {
                            ForEach(rows, id: \.ref) { item in
                                NavigationLink(value: item) { row(item) }.buttonStyle(.plain)
                            }
                        }
                        .padding(.bottom, 16)
                    }
                    .scrollDismissesKeyboard(.immediately)
                }
            }
            .background(Color.paper.ignoresSafeArea())
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(for: Item.self) { ItemView(item: $0) }
        }
        .sheet(isPresented: $vault.making) { NewView() }
        .alert("Replace the token", isPresented: $replacing) {
            SecureField("ops_…", text: $token)
            Button("Replace") {
                let typed = token
                token = ""
                Task { await vault.update(token: typed) }
            }
            Button("Cancel", role: .cancel) { token = "" }
        } message: {
            Text("The vaults of the new service account replace the ones here.")
        }
        .modifier(LogOut(shown: $leaving))
        .onChange(of: vault.status) { status in
            guard !status.isEmpty, status != lastStatus else { return }
            lastStatus = status
            UIAccessibility.post(notification: .announcement, argument: status)
        }
    }

    private var menu: some View {
        Menu {
            Button("Lock now") { vault.lock() }
            Button("Fetch everything again") { Task { await vault.update(full: true) } }
                .disabled(vault.updating)
            Button("Replace the token") { replacing = true }
                .disabled(vault.updating)
            Button("Log out", role: .destructive) { leaving = true }
        } label: {
            Image(systemName: "ellipsis").font(.system(size: 19)).foregroundColor(.ink).frame(width: 46, height: 46).contentShape(Rectangle())
        }
        .accessibilityLabel("More")
    }

    private func row(_ item: Item) -> some View {
        HStack(spacing: 16) {
            Text(item.item.trimmingCharacters(in: .whitespaces).first.map { String($0).uppercased() } ?? "·")
                .font(.title3.weight(.medium))
                .frame(width: 44, height: 44)
                .background(Color.panel, in: RoundedRectangle(cornerRadius: 12))
                .overlay(RoundedRectangle(cornerRadius: 12).stroke(Color.line))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(item.item).foregroundColor(.ink)
                Text(vault.groups.count > 1 ? item.hint + " · " + item.vault : item.hint).font(.subheadline).foregroundColor(.quiet)
            }
            .lineLimit(1)
            Spacer(minLength: 0)
        }
        .foregroundColor(.ink)
        .padding(.horizontal, 20)
        .padding(.vertical, 10)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}
