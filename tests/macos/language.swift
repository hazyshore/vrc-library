import Foundation

@main
struct LanguageChecks {
    static func main() throws {
        let previous = Data(#"{"mode":"local","server":"","root":"/tmp/example","servers":[]}"#.utf8)
        var settings = try JSONDecoder().decode(LauncherSettings.self, from: previous)
        precondition(settings.language == nil)
        precondition(DesktopLanguage.system("zh-Hant") == "zh-CN")
        precondition(DesktopLanguage.system("ja-JP") == "ja-JP")
        precondition(DesktopLanguage.system("fr-FR") == "en-US")
        for (lang, label) in [("zh-CN", "素材库"), ("en-US", "Library"), ("ja-JP", "ライブラリ")] {
            let preference = DesktopLanguage(value: lang, pending: true)
            settings.language = preference
            let restored = try JSONDecoder().decode(LauncherSettings.self, from: JSONEncoder().encode(settings))
            precondition(restored.language?.pending == true && restored.language?.resolved == lang)
            precondition(preference.text("素材库") == label)
            let source = try preference.launcherScript()
            precondition(source.contains("window.vrcDesktopLocale") && source.contains(lang))
            precondition(preference.text("下载失败。/tmp/素材库").hasSuffix("/tmp/素材库"))
        }
        print("macOS language preferences, previous settings and bundled translations passed")
    }
}
