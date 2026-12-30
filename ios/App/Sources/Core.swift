import Foundation

struct Reply {
    static let loggedOut = 3
    static let busy = 75
    static let gone = -1

    var code: Int
    var out: String
    var error: String
    var ok: Bool { code == 0 }
}

/// afv itself, running inside the app while it is unlocked. Everything decrypted lives in it, so
/// `close` is what locks the vault.
@MainActor
final class Core {
    private struct Hello: Encodable { var key: String }
    private struct Request: Encodable { var id: Int; var args: [String]; var stdin: String }
    private struct Answer: Decodable { var id: Int; var code: Int; var out: String; var err: String }

    private let input: Int32
    private let writer = DispatchQueue(label: "afv-writer")
    private var waiting: [Int: CheckedContinuation<Reply, Never>] = [:]
    private var next = 0
    private(set) var closed = false

    init?(home: URL, key: Data) {
        var toCore: [Int32] = [0, 0]
        var fromCore: [Int32] = [0, 0]
        guard pipe(&toCore) == 0 else { return nil }
        guard pipe(&fromCore) == 0 else {
            Darwin.close(toCore[0])
            Darwin.close(toCore[1])
            return nil
        }
        input = toCore[1]
        _ = fcntl(input, F_SETNOSIGPIPE, 1)
        let read = toCore[0]
        let write = fromCore[1]
        let output = fromCore[0]
        let path = home.path
        let bridge = Thread {
            var text = Array(path.utf8CString)
            text.withUnsafeMutableBufferPointer { afv_bridge(read, write, $0.baseAddress) }
        }
        bridge.name = "afv"
        bridge.start()
        send(Hello(key: key.map { String(format: "%02x", $0) }.joined()))
        let reader = Thread { [weak self] in
            Self.lines(of: output) { line in
                guard let answer = try? JSONDecoder().decode(Answer.self, from: line) else { return }
                let reply = Reply(code: answer.code, out: answer.out, error: Self.tidy(answer.err))
                Task { @MainActor [weak self] in self?.waiting.removeValue(forKey: answer.id)?.resume(returning: reply) }
            }
            Task { @MainActor [weak self] in self?.end() }
        }
        reader.name = "afv-reader"
        reader.start()
    }

    func run(_ args: [String], stdin: String = "") async -> Reply {
        if closed { return Self.lost }
        let id = next
        next += 1
        return await withCheckedContinuation { then in
            waiting[id] = then
            send(Request(id: id, args: args, stdin: stdin))
        }
    }

    func close() {
        if closed { return }
        let input = self.input
        writer.async { Darwin.close(input) }
        end()
    }

    private static let lost = Reply(code: Reply.gone, out: "", error: "")

    private func end() {
        closed = true
        let left = waiting
        waiting = [:]
        for then in left.values { then.resume(returning: Self.lost) }
    }

    private func send<T: Encodable>(_ value: T) {
        guard !closed, var line = try? JSONEncoder().encode(value) else { return }
        line.append(10)
        let input = self.input
        writer.async { [line] in
            line.withUnsafeBytes { bytes in
                var done = 0
                while done < bytes.count {
                    let n = write(input, bytes.baseAddress! + done, bytes.count - done)
                    if n <= 0 { return }
                    done += n
                }
            }
        }
    }

    private nonisolated static func lines(of file: Int32, _ each: (Data) -> Void) {
        var rest = Data()
        var chunk = [UInt8](repeating: 0, count: 64 * 1024)
        while true {
            let n = read(file, &chunk, chunk.count)
            if n <= 0 { break }
            rest.append(contentsOf: chunk[0..<n])
            while let end = rest.firstIndex(of: 10) {
                each(rest.subdata(in: rest.startIndex..<end))
                rest = rest.subdata(in: rest.index(after: end)..<rest.endIndex)
            }
        }
        Darwin.close(file)
    }

    /// Error messages are written for a terminal; drop the prefix and the advice to run commands.
    private nonisolated static func tidy(_ error: String) -> String {
        if error.contains("dial tcp") || error.contains("i/o timeout") {
            return "1Password cannot be reached. Check the network and try again."
        }
        return error.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "^afv: ", with: "", options: .regularExpression)
            .replacingOccurrences(of: "; (if it is new, )?run: afv .*$", with: "", options: .regularExpression)
    }
}
