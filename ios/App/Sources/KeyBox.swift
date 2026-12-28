import Foundation
import LocalAuthentication
import Security

/// The key of the afv store. It lies in the Keychain, on this device only, and iOS hands it out once
/// per Face ID, Touch ID or passcode. Turning the passcode off deletes it.
enum KeyBox {
    enum Trouble: Error {
        case noPasscode
        case cancelled
        case gone
        case other(String)
    }

    #if DEBUG
    /// The simulator has no passcode, so its tests leave the lock out.
    private static let unguarded = ProcessInfo.processInfo.arguments.contains("-noLock")
    #else
    private static let unguarded = false
    #endif

    private static let entry: [String: Any] = [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: "afv",
        kSecAttrAccount as String: "store",
    ]

    /// Where afv keeps its files: out of backups, and unreadable while the phone is locked.
    static let home: URL = {
        var url = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        try? FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        let folder = url.appendingPathComponent("afv")
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true,
                                                 attributes: [.protectionKey: FileProtectionType.complete, .posixPermissions: 0o700])
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? url.setResourceValues(values)
        return url
    }()

    private static var store: URL { home.appendingPathComponent("afv/store") }

    static var exists: Bool { FileManager.default.fileExists(atPath: store.path) }

    /// Makes a new key after the person has shown it is them. Replaces any old one.
    static func make() async throws -> Data {
        try await show("Protect your vault")
        forget()
        var key = Data(count: 32)
        let status = key.withUnsafeMutableBytes { SecRandomCopyBytes(kSecRandomDefault, 32, $0.baseAddress!) }
        guard status == errSecSuccess else { throw Trouble.other("iOS gave no random key.") }
        var add = entry
        add[kSecValueData as String] = key
        if unguarded {
            add[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        } else {
            guard let access = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly, .userPresence, nil) else {
                throw Trouble.other("iOS could not guard the key.")
            }
            add[kSecAttrAccessControl as String] = access
        }
        let added = SecItemAdd(add as CFDictionary, nil)
        guard added == errSecSuccess else { throw Trouble.other(words(added)) }
        return key
    }

    /// Asks for the face, finger or passcode and returns the key.
    static func open() async throws -> Data {
        let context = try await show("Unlock your vault")
        return try await Task.detached {
            var query = entry
            query[kSecReturnData as String] = true
            if let context { query[kSecUseAuthenticationContext as String] = context }
            var found: CFTypeRef?
            let status = SecItemCopyMatching(query as CFDictionary, &found)
            if status == errSecItemNotFound { throw Trouble.gone }
            if status == errSecUserCanceled { throw Trouble.cancelled }
            guard status == errSecSuccess, let key = found as? Data, key.count == 32 else { throw Trouble.other(words(status)) }
            return key
        }.value
    }

    /// Makes the store unreadable first, then deletes it.
    static func forget() {
        SecItemDelete(entry as CFDictionary)
        try? FileManager.default.removeItem(at: store)
    }

    @discardableResult
    private static func show(_ reason: String) async throws -> LAContext? {
        if unguarded { return nil }
        let context = LAContext()
        do {
            _ = try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason)
            return context
        } catch let error as LAError {
            switch error.code {
            case .passcodeNotSet: throw exists ? Trouble.gone : Trouble.noPasscode
            case .userCancel, .appCancel, .systemCancel: throw Trouble.cancelled
            default: throw Trouble.other(error.localizedDescription)
            }
        }
    }

    private static func words(_ status: OSStatus) -> String {
        (SecCopyErrorMessageString(status, nil) as String?) ?? "Keychain error \(status)"
    }
}
