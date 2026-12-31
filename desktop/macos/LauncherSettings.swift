import Foundation

struct LauncherError: LocalizedError {
    let message: String
    var errorDescription: String? { message }

    init(_ message: String) { self.message = message }
}

struct LauncherSettings: Codable {
    struct Server: Codable {
        let url: String
        var name = ""
        var used = Int64(0)
    }

    var mode = ""
    var language: DesktopLanguage?
    var server = ""
    var root = ""
    var servers: [Server] = []

    static func serverURL(_ address: String) throws -> URL {
        let address = address.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !address.isEmpty else { throw LauncherError("请填写素材库的地址。") }
        let rawURL = address.contains("://") ? address : "http://" + address
        guard var parts = URLComponents(string: rawURL), let scheme = parts.scheme?.lowercased(),
              ["http", "https"].contains(scheme), let host = parts.host, !host.isEmpty else {
            throw LauncherError("地址格式不对，例如 http://192.168.1.10:18891 或 https://你的域名/")
        }
        parts.scheme = scheme
        parts.user = nil
        parts.password = nil
        parts.fragment = nil
        parts.query = nil
        if !parts.percentEncodedPath.hasSuffix("/") { parts.percentEncodedPath += "/" }
        guard let url = parts.url else { throw LauncherError("无法读取这个素材库地址。") }
        return url
    }

    mutating func useServer(_ url: URL) {
        let address = url.absoluteString
        var entry = removeServer(address) ?? Server(url: address)
        entry.used = Int64(Date().timeIntervalSince1970 * 1000)
        servers.insert(entry, at: 0)
        servers = Array(servers.prefix(30))
        server = address
        mode = "server"
    }

    mutating func forgetServer(_ address: String) throws {
        guard removeServer(address) != nil else { throw LauncherError("这个地址不在保存的列表里。") }
        if server.caseInsensitiveCompare(address) == .orderedSame {
            server = ""
            if mode == "server" { mode = "" }
        }
    }

    mutating func renameServer(_ address: String, to name: String) throws {
        guard let index = serverIndex(address) else { throw LauncherError("这个地址不在保存的列表里。") }
        let name = name.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        guard name.count <= 40 else { throw LauncherError("名字最多 40 个字。") }
        servers[index].name = name
    }

    private func serverIndex(_ address: String) -> Int? {
        servers.firstIndex { $0.url.caseInsensitiveCompare(address) == .orderedSame }
    }

    private mutating func removeServer(_ address: String) -> Server? {
        guard let index = serverIndex(address) else { return nil }
        return servers.remove(at: index)
    }
}
