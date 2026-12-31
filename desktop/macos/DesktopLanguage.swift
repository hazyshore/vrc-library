import Foundation

// Optional in LauncherSettings so existing desktop.json files still decode.
struct DesktopLanguage: Codable {
    let value: String
    let pending: Bool

    init(value: String = "", pending: Bool = false) {
        self.value = value
        self.pending = pending
    }

    static let supported = ["system", "zh-CN", "en-US", "ja-JP"]

    static func system(_ identifier: String) -> String {
        switch identifier.lowercased().prefix(2) {
        case "zh": return "zh-CN"
        case "ja": return "ja-JP"
        default: return "en-US"
        }
    }

    var resolved: String {
        if Self.supported.contains(value), value != "system" { return value }
        return Self.system(Locale.preferredLanguages.first ?? "en")
    }

    static let messages: [String: [String]] = {
        guard let file = Bundle.main.url(forResource: "locales", withExtension: "json"),
              let data = try? Data(contentsOf: file),
              let messages = try? JSONDecoder().decode([String: [String]].self, from: data) else { return [:] }
        return messages
    }()

    func text(_ source: String) -> String {
        guard resolved != "zh-CN" else { return source }
        let index = resolved == "ja-JP" ? 1 : 0
        if let pair = Self.messages[source], pair.count == 2 { return pair[index] }
        // Keep file paths and system error details intact.
        for key in ["打不开素材库。", "打不开起始页。", "无法启动本地素材库。", "这个文件夹不存在或无法读取。",
                    "下载失败。", "无法保存到下载文件夹。", "文件已下载，但未能移到下载目录。可以从下方路径取回文件。"] {
            if source.hasPrefix(key), let pair = Self.messages[key], pair.count == 2 {
                return pair[index] + String(source.dropFirst(key.count))
            }
        }
        return source
    }

    var payload: [String: Any] { ["value": value, "pending": pending, "resolved": resolved] }

    func launcherScript() throws -> String {
        guard let url = Bundle.main.url(forResource: "i18n", withExtension: "js"), !Self.messages.isEmpty else {
            throw CocoaError(.fileReadNoSuchFile)
        }
        let script = try String(contentsOf: url, encoding: .utf8)
        let language = resolved
        let index = language == "ja-JP" ? 1 : 0
        let words: [String: String] = language == "zh-CN" ? [:] :
            Self.messages.compactMapValues { $0.count == 2 ? $0[index] : nil }
        let args = try JSONSerialization.data(withJSONObject: [language, value, words] as [Any])
        return "window.vrcDesktopLocale = (\(script))(...\(String(decoding: args, as: UTF8.self)));"
    }
}
