import Darwin
import Foundation

struct LauncherError: LocalizedError {
    let message: String
    var errorDescription: String? { message }

    init(_ message: String) { self.message = message }
}

@MainActor
final class LibraryProcess {
    private final class Session {
        let root: String
        let process = Process()
        let input = Pipe()
        let output = Pipe()
        let exited = DispatchSemaphore(value: 0)
        var buffer = Data()
        var url: URL?
        var startup: ((Result<URL, Error>) -> Void)?
        var recovery: ((Result<[String: Any], Error>) -> Void)?

        init(root: String, startup: @escaping (Result<URL, Error>) -> Void) {
            self.root = root
            self.startup = startup
        }

        func send(_ values: [String: String]) throws {
            var line = try JSONSerialization.data(withJSONObject: values)
            line.append(10)
            try input.fileHandleForWriting.write(contentsOf: line)
        }
    }

    private let dataDirectory: URL
    private let executable: URL
    private var session: Session?
    var onUnexpectedExit: ((String) -> Void)?
    var url: URL? { session?.url }

    init(directory: URL, executable: URL) {
        dataDirectory = directory
        self.executable = executable
    }

    var hasAccounts: Bool {
        FileManager.default.fileExists(atPath: dataDirectory.appendingPathComponent("local/accounts.json").path)
    }

    func start(root: String, admin: String, password: String, completion: @escaping (Result<URL, Error>) -> Void) {
        if let current = session, current.root == root, let url = current.url, current.process.isRunning {
            completion(.success(url))
            return
        }
        stop()
        guard FileManager.default.isExecutableFile(atPath: executable.path) else {
            completion(.failure(LauncherError("应用包缺少本地素材库程序，请重新安装。")))
            return
        }

        let child = Session(root: root, startup: completion)
        session = child
        let logURL = dataDirectory.appendingPathComponent("local-server.log")
        do {
            if !FileManager.default.fileExists(atPath: logURL.path) {
                try Data().write(to: logURL, options: .withoutOverwriting)
            }
            let log = try FileHandle(forWritingTo: logURL)
            defer { try? log.close() }
            try log.seekToEnd()
            child.process.executableURL = executable
            child.process.currentDirectoryURL = dataDirectory
            child.process.arguments = [
                "-desktop-local", "-desktop-stdio", "-listen", "127.0.0.1:18893",
                "-data", dataDirectory.appendingPathComponent("local").path, "-roots", root,
            ]
            child.process.standardInput = child.input
            child.process.standardOutput = child.output
            child.process.standardError = log
            child.process.terminationHandler = { [exited = child.exited] _ in exited.signal() }
            try child.process.run()
            child.output.fileHandleForReading.readabilityHandler = { [weak self, weak child] handle in
                let bytes = handle.availableData
                if bytes.isEmpty { handle.readabilityHandler = nil }
                DispatchQueue.main.async {
                    guard let self, let child, self.session === child else { return }
                    self.receive(bytes, from: child)
                }
            }
            try child.send(["admin": admin, "password": password])
            DispatchQueue.main.asyncAfter(deadline: .now() + 45) { [weak self, weak child] in
                guard let self, let child, self.session === child, child.startup != nil else { return }
                self.fail("本地素材库 45 秒内未就绪。详情见 local-server.log。")
            }
        } catch {
            fail("无法启动本地素材库。\(error.localizedDescription)")
        }
    }

    func recover(_ request: [String: String], completion: @escaping (Result<[String: Any], Error>) -> Void) {
        guard let child = session, child.url != nil else {
            completion(.failure(LauncherError("请先打开本地素材库。")))
            return
        }
        guard child.recovery == nil else {
            completion(.failure(LauncherError("另一个账号恢复请求正在处理。")))
            return
        }
        child.recovery = completion
        do { try child.send(request) }
        catch { fail("本地素材库连接已关闭，请重新打开。") }
    }

    func stop() {
        guard let child = session else { return }
        session = nil
        child.output.fileHandleForReading.readabilityHandler = nil
        try? child.input.fileHandleForWriting.close()
        if child.process.isRunning && child.exited.wait(timeout: .now() + 6) == .timedOut && child.process.isRunning {
            kill(child.process.processIdentifier, SIGKILL)
            child.process.waitUntilExit()
        }
        try? child.output.fileHandleForReading.close()
        let result = LauncherError("本地素材库已关闭。")
        child.startup?(.failure(result))
        child.recovery?(.failure(result))
    }

    private func receive(_ bytes: Data, from child: Session) {
        guard !bytes.isEmpty else {
            fail("本地素材库进程已退出。详情见 local-server.log。")
            return
        }
        child.buffer.append(bytes)
        while let newline = child.buffer.firstIndex(of: 10) {
            let line = Data(child.buffer[..<newline])
            child.buffer.removeSubrange(...newline)
            guard let reply = (try? JSONSerialization.jsonObject(with: line)) as? [String: Any] else {
                fail("本地素材库返回了无效的进程消息。")
                return
            }
            if let startup = child.startup {
                if let error = reply["error"] as? String {
                    fail(error)
                    return
                }
                guard let rawURL = reply["url"] as? String, let url = URL(string: rawURL),
                      url.scheme == "http", url.host == "127.0.0.1", url.port != nil else {
                    fail("本地素材库没有返回有效的本机地址。")
                    return
                }
                child.startup = nil
                child.url = url
                startup(.success(url))
            } else if let recovery = child.recovery {
                child.recovery = nil
                if let error = reply["error"] as? String { recovery(.failure(LauncherError(error))) }
                else { recovery(.success(reply)) }
            }
        }
    }

    private func fail(_ message: String) {
        let startup = session?.startup
        let recovery = session?.recovery
        session?.startup = nil
        session?.recovery = nil
        stop()
        let error = LauncherError(message)
        if let startup { startup(.failure(error)) }
        else if let recovery { recovery(.failure(error)) }
        else { onUnexpectedExit?(message) }
    }
}
