import AppKit
import Darwin
import WebKit

@main
struct VrcLibraryApp {
    @MainActor static func main() {
        signal(SIGPIPE, SIG_IGN)
        let application = NSApplication.shared
        application.setActivationPolicy(.regular)
        let delegate = DesktopApp()
        application.delegate = delegate
        withExtendedLifetime(delegate) { application.run() }
    }
}

extension DesktopApp {
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping @MainActor @Sendable (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { decisionHandler(.cancel); return }
        if webView === homeView {
            decisionHandler(url.isFileURL && url.standardizedFileURL == homeURL ? .allow : .cancel)
            return
        }
        let web = url.scheme == "http" || url.scheme == "https"
        if action.shouldPerformDownload && (web || url.scheme == "blob" || url.scheme == "data") {
            decisionHandler(.download)
        } else if action.targetFrame?.isMainFrame == false {
            decisionHandler(web || ["about", "data", "blob"].contains(url.scheme ?? "") ? .allow : .cancel)
        } else if action.targetFrame == nil {
            decisionHandler(.cancel)
            if web && sameOrigin(url, webView.url) { webView.load(action.request) }
            else if web { NSWorkspace.shared.open(url) }
        } else if web && action.navigationType == .linkActivated && !sameOrigin(url, webView.url) {
            decisionHandler(.cancel)
            NSWorkspace.shared.open(url)
        } else {
            decisionHandler(web ? .allow : .cancel)
        }
    }

    private func sameOrigin(_ url: URL, _ other: URL?) -> Bool {
        guard let other else { return false }
        return url.scheme == other.scheme && url.host?.lowercased() == other.host?.lowercased() &&
            (url.port ?? (url.scheme == "https" ? 443 : 80)) == (other.port ?? (other.scheme == "https" ? 443 : 80))
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping @MainActor @Sendable (WKNavigationResponsePolicy) -> Void) {
        guard webView === libraryView else { decisionHandler(.allow); return }
        let disposition = (response.response as? HTTPURLResponse)?.value(forHTTPHeaderField: "Content-Disposition")
        let kind = disposition?.split(separator: ";", maxSplits: 1).first
        let attachment = kind?.trimmingCharacters(in: .whitespaces).lowercased() == "attachment"
        decisionHandler(attachment || !response.canShowMIMEType ? .download : .allow)
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = downloads
    }

    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) {
        download.delegate = downloads
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        navigationFailed(webView, error: error)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        navigationFailed(webView, error: error)
    }

    private func navigationFailed(_ webView: WKWebView, error: Error) {
        let error = error as NSError
        guard !(error.domain == NSURLErrorDomain && error.code == NSURLErrorCancelled),
              !(error.domain == "WebKitErrorDomain" && error.code == 102) else { return }
        if webView === libraryView && window.contentView === libraryContentView {
            showHome(switching: true, failure: "打不开素材库。\(error.localizedDescription)")
        } else if webView === homeView && window.contentView === homeView {
            showAlert("打不开起始页。\(error.localizedDescription)")
        }
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        if webView.window === window { webView.reload() }
    }

    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor @Sendable ([URL]?) -> Void) {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = parameters.allowsDirectories
        panel.canChooseFiles = !parameters.allowsDirectories
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        panel.beginSheetModal(for: window) { response in
            completionHandler(response == .OK ? panel.urls : nil)
        }
    }

    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo,
                 completionHandler: @escaping @MainActor @Sendable () -> Void) {
        dialog(message).beginSheetModal(for: window) { _ in completionHandler() }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo,
                 completionHandler: @escaping @MainActor @Sendable (Bool) -> Void) {
        let alert = dialog(message)
        alert.addButton(withTitle: language.text("取消"))
        alert.beginSheetModal(for: window) { response in completionHandler(response == .alertFirstButtonReturn) }
    }

    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor @Sendable (String?) -> Void) {
        let alert = dialog(prompt)
        alert.addButton(withTitle: language.text("取消"))
        let input = NSTextField(frame: NSRect(x: 0, y: 0, width: 320, height: 24))
        input.stringValue = defaultText ?? ""
        alert.accessoryView = input
        alert.window.initialFirstResponder = input
        alert.beginSheetModal(for: window) { response in
            completionHandler(response == .alertFirstButtonReturn ? input.stringValue : nil)
        }
    }

    private func dialog(_ message: String) -> NSAlert {
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: language.text("确定"))
        return alert
    }
}

@MainActor
final class DesktopApp: NSObject, NSApplicationDelegate, WKScriptMessageHandler, WKScriptMessageHandlerWithReply, WKNavigationDelegate,
                        WKUIDelegate, NSToolbarDelegate, NSMenuItemValidation {
    private let manager = FileManager.default
    private let downloads = WebDownloads()
    private var settings = LauncherSettings()
    private var language: DesktopLanguage { settings.language ?? DesktopLanguage() }
    private var settingsURL: URL!
    private var homeURL: URL!
    private var library: LibraryProcess!
    private var lock: Int32 = -1
    private var window: NSWindow!
    private var switching = false
    private var recovering = false
    private var connectionFailure = ""

    private static let switchItem = NSToolbarItem.Identifier("switch-library")
    private static let downloadsItem = NSToolbarItem.Identifier("open-downloads")

    private lazy var homeView: WKWebView = {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "vrcLauncher")
        let view = WKWebView(frame: .zero, configuration: configuration)
        view.navigationDelegate = self
        return view
    }()

    private lazy var libraryView: WKWebView = {
        let configuration = WKWebViewConfiguration()
        let controller = configuration.userContentController
        controller.addScriptMessageHandler(self, contentWorld: .page, name: "vrcLanguage")
        // Keep the library's appearance observer in an isolated world.
        controller.add(self, contentWorld: .defaultClient, name: "vrcWindowAppearance")
        controller.addUserScript(WKUserScript(source: LibraryWebView.appearanceScript, injectionTime: .atDocumentEnd,
                                              forMainFrameOnly: true, in: .defaultClient))
        let view = LibraryWebView.make(configuration: configuration)
        view.navigationDelegate = self
        view.uiDelegate = self
        view.allowsBackForwardNavigationGestures = true
        return view
    }()

    private lazy var libraryContentView = LibraryWebView.makeContentView(for: libraryView)

    func applicationDidFinishLaunching(_ notification: Notification) {
        do {
            let bundle = Bundle.main
            guard let home = bundle.url(forResource: "home", withExtension: "html"),
                  let executable = bundle.url(forAuxiliaryExecutable: "vrc-library-server") else {
                throw LauncherError("应用包不完整，请重新安装 VRC 素材库。")
            }
            homeURL = home.standardizedFileURL
            let directory = try dataDirectory()
            try manager.createDirectory(at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            try acquireLock(in: directory)
            settingsURL = directory.appendingPathComponent("desktop.json")
            if manager.fileExists(atPath: settingsURL.path) {
                settings = try JSONDecoder().decode(LauncherSettings.self, from: Data(contentsOf: settingsURL))
            }
            library = LibraryProcess(directory: directory, executable: executable)
        } catch {
            showAlert(error.localizedDescription)
            NSApp.terminate(nil)
            return
        }
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1280, height: 840),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = language.text("VRC 素材库")
        window.minSize = NSSize(width: 760, height: 520)
        window.isReleasedWhenClosed = false
        window.center()
        window.setFrameAutosaveName("VrcLibraryWindow")

        let toolbar = NSToolbar(identifier: "library-toolbar")
        toolbar.delegate = self
        toolbar.displayMode = .iconOnly
        window.toolbar = toolbar
        window.toolbarStyle = .unifiedCompact
        NSApp.mainMenu = makeMenu()
        library.onUnexpectedExit = { [weak self] message in
            guard let self else { return }
            self.showHome(switching: true, failure: message)
        }
        downloads.report = { [weak self] message in self?.showAlert(message) }
        showHome(switching: false)
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    func applicationWillTerminate(_ notification: Notification) {
        library?.stop()
        downloads.cleanUp()
        if lock >= 0 { close(lock) }
    }

    private func dataDirectory() throws -> URL {
        if let override = ProcessInfo.processInfo.environment["VRC_DESKTOP_DATA"], !override.isEmpty {
            return URL(fileURLWithPath: override, isDirectory: true).standardizedFileURL
        }
        return try manager.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
            .appendingPathComponent("VRC素材库", isDirectory: true)
    }

    private func acquireLock(in directory: URL) throws {
        let path = directory.appendingPathComponent("desktop.lock").path
        lock = open(path, O_RDWR | O_CREAT | O_CLOEXEC, 0o600)
        guard lock >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
        guard flock(lock, LOCK_EX | LOCK_NB) == 0 else {
            close(lock)
            lock = -1
            throw LauncherError("该数据目录正在由另一个 VRC 素材库窗口使用。")
        }
    }

    private func updateSettings(_ update: (inout LauncherSettings) throws -> Void) throws {
        var next = settings
        try update(&next)
        try JSONEncoder().encode(next).write(to: settingsURL, options: .atomic)
        settings = next
    }

    private func showHome(switching: Bool, recovering: Bool = false, failure: String = "") {
        self.switching = switching
        self.recovering = recovering
        connectionFailure = language.text(failure)
        do {
            let scripts = homeView.configuration.userContentController
            scripts.removeAllUserScripts()
            scripts.addUserScript(WKUserScript(source: try language.launcherScript(), injectionTime: .atDocumentStart, forMainFrameOnly: true))
        } catch {
            showAlert("应用包不完整，请重新安装 VRC 素材库。")
            return
        }
        setLibraryGlass(false)
        window.appearance = nil
        window.contentView = homeView
        homeView.loadFileURL(homeURL, allowingReadAccessTo: homeURL)
    }

    @objc private func switchLibrary() { showHome(switching: true) }
    @objc private func recoverAdmin() { showHome(switching: true, recovering: true) }
    @objc private func revealDownloads() { downloads.reveal() }
    @objc private func reloadPage() {
        if window.contentView === homeView { homeView.reload() }
        else { libraryView.reload() }
    }

    private func showAlert(_ message: String) {
        let alert = NSAlert()
        alert.messageText = language.text("VRC 素材库")
        alert.informativeText = language.text(message)
        if let window, window.isVisible, window.attachedSheet == nil { alert.beginSheetModal(for: window, completionHandler: nil) }
        else { alert.runModal() }
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.name == "vrcWindowAppearance", message.frameInfo.isMainFrame,
              message.webView === libraryView, window.contentView === libraryContentView,
              let appearance = message.body as? [String: Any],
              let theme = appearance["theme"] as? String, let glass = appearance["glass"] as? Bool else { return }
        let name: NSAppearance.Name?
        switch theme {
        case "light": name = .aqua
        case "dark": name = .darkAqua
        case "system": name = nil
        default: return
        }
        if window.appearance?.name != name {
            window.appearance = name.flatMap { NSAppearance(named: $0) }
        }
        setLibraryGlass(glass)
    }

    private func setLibraryGlass(_ enabled: Bool) {
        let isGlassVisible = !window.isOpaque
        guard LibraryWebView.supportsTransparency, enabled != isGlassVisible else { return }
        LibraryWebView.setGlass(enabled, window: window, content: libraryContentView)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping @MainActor @Sendable (Any?, String?) -> Void) {
        if message.name == "vrcLanguage" {
            // The library gets a language-only bridge, never the launcher or its credentials.
            let base = settings.mode == "local" ? library.url : URL(string: settings.server)
            guard message.webView === libraryView, window.contentView === libraryContentView,
                  message.frameInfo.isMainFrame, let url = message.frameInfo.request.url, sameOrigin(url, base),
                  let request = message.body as? [String: Any] else {
                replyHandler(nil, "Invalid language request")
                return
            }
            do {
                if !request.isEmpty { try changeLanguage(request) }
                replyHandler(language.payload, nil)
            } catch { replyHandler(nil, language.text(error.localizedDescription)) }
            return
        }
        // Only the bundled launch page can use the launcher bridge.
        guard message.webView === homeView, window.contentView === homeView, message.frameInfo.isMainFrame,
              message.frameInfo.request.url?.standardizedFileURL == homeURL,
              let request = message.body as? [String: Any], let path = request["path"] as? String else {
            replyHandler(nil, language.text("无法识别此启动请求。"))
            return
        }
        let body = request["body"] as? [String: String] ?? [:]
        do {
            switch path {
            case "/api/language":
                try changeLanguage(request["body"] as? [String: Any] ?? [:])
                replyHandler(language.payload, nil)
            case "/reload-language":
                replyHandler([:], nil)
                showHome(switching: true, recovering: recovering)
            case "/config":
                var result = try JSONSerialization.jsonObject(with: JSONEncoder().encode(settings)) as? [String: Any] ?? [:]
                result["created"] = library.hasAccounts
                result["version"] = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "dev"
                result["switching"] = switching
                result["recovering"] = recovering
                result["failure"] = connectionFailure
                replyHandler(result, nil)
            case "/server":
                let url = try LauncherSettings.serverURL(body["server"] ?? "")
                try updateSettings { $0.useServer(url) }
                replyHandler(["url": url.absoluteString], nil)
            case "/server/forget", "/server/name":
                let address = body["server"] ?? ""
                try updateSettings {
                    if path == "/server/forget" { try $0.forgetServer(address) }
                    else { try $0.renameServer(address, to: body["name"] ?? "") }
                }
                let servers = try JSONSerialization.jsonObject(with: JSONEncoder().encode(settings.servers))
                replyHandler(["servers": servers], nil)
            case "/local/pick":
                pickRoot(reply: replyHandler)
            case "/local":
                try startLocal(body, reply: replyHandler)
            case "/local/recovery":
                guard recovering, let action = body["action"], ["list", "reset"].contains(action) else {
                    throw LauncherError("请从素材库菜单打开本地管理员恢复。")
                }
                library.recover(body) { result in
                    switch result {
                    case .success(let value): replyHandler(value, nil)
                    case .failure(let error): replyHandler(nil, error.localizedDescription)
                    }
                }
            case "/open":
                guard let url = URL(string: body["url"] ?? ""),
                      url == library.url || (settings.mode == "server" && url.absoluteString == settings.server) else {
                    throw LauncherError("请从起始页选择素材库。")
                }
                if url != library.url { library.stop() }
                replyHandler([:], nil)
                window.contentView = libraryContentView
                libraryView.load(URLRequest(url: url, timeoutInterval: 20))
            default:
                throw LauncherError("此操作在 Mac 版中不可用。")
            }
        } catch { replyHandler(nil, language.text(error.localizedDescription)) }
    }

    private func changeLanguage(_ request: [String: Any]) throws {
        guard let value = request["value"] as? String, DesktopLanguage.supported.contains(value) else {
            throw LauncherError("无法保存语言设置")
        }
        let next = DesktopLanguage(value: value, pending: request["pending"] as? Bool ?? false)
        try updateSettings { $0.language = next }
        window.title = next.text("VRC 素材库")
        NSApp.mainMenu = makeMenu()
        for item in window.toolbar?.items ?? [] {
            configureToolbarItem(item)
        }
    }

    private func pickRoot(reply: @escaping @MainActor @Sendable (Any?, String?) -> Void) {
        let panel = NSOpenPanel()
        panel.title = language.text("选择素材所在的文件夹")
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        if !settings.root.isEmpty { panel.directoryURL = URL(fileURLWithPath: settings.root, isDirectory: true) }
        panel.beginSheetModal(for: window) { response in
            reply(["root": response == .OK ? panel.url?.path ?? "" : ""], nil)
        }
    }

    private func startLocal(_ body: [String: String], reply: @escaping @MainActor @Sendable (Any?, String?) -> Void) throws {
        var root = body["root"] ?? ""
        guard !root.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw LauncherError("请先选择素材所在的文件夹。")
        }
        root = ((root as NSString).expandingTildeInPath as NSString).standardizingPath
        var isDirectory: ObjCBool = false
        guard root.hasPrefix("/"), manager.fileExists(atPath: root, isDirectory: &isDirectory),
              isDirectory.boolValue, manager.isReadableFile(atPath: root) else {
            throw LauncherError("这个文件夹不存在或无法读取。\n\(root)")
        }
        let admin = body["admin"] ?? ""
        let password = body["password"] ?? ""
        guard admin.utf8.count <= 128, password.utf8.count <= 256 else { throw LauncherError("账号或密码太长。") }
        library.start(root: root, admin: admin, password: password) { [weak self] result in
            guard let self else { return }
            do {
                let url = try result.get()
                try self.updateSettings { $0.mode = "local"; $0.root = root }
                reply(["url": url.absoluteString], nil)
            } catch { reply(nil, self.language.text(error.localizedDescription)) }
        }
    }

    private func makeMenu() -> NSMenu {
        let menu = NSMenu()
        let appMenu = NSMenu(title: language.text("VRC 素材库"))
        appMenu.addItem(withTitle: language.text("关于 VRC 素材库"), action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        appMenu.addItem(.separator())
        appMenu.addItem(withTitle: language.text("退出 VRC 素材库"), action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")

        let libraryMenu = NSMenu(title: language.text("素材库"))
        for (label, action, shortcut) in [
            ("切换素材库", #selector(switchLibrary), "l"), ("重新载入", #selector(reloadPage), "r"),
            ("打开下载文件夹", #selector(revealDownloads), ""), ("找回本地管理员", #selector(recoverAdmin), ""),
        ] {
            libraryMenu.addItem(withTitle: language.text(label), action: action, keyEquivalent: shortcut).target = self
        }
        let editMenu = NSMenu(title: language.text("编辑"))
        for (label, action, shortcut) in [
            ("撤销", "undo:", "z"), ("剪切", "cut:", "x"), ("复制", "copy:", "c"),
            ("粘贴", "paste:", "v"), ("全选", "selectAll:", "a"),
        ] {
            editMenu.addItem(withTitle: language.text(label), action: Selector(action), keyEquivalent: shortcut)
        }
        for submenu in [appMenu, libraryMenu, editMenu] {
            let item = NSMenuItem()
            item.submenu = submenu
            menu.addItem(item)
        }
        return menu
    }

    func validateMenuItem(_ menuItem: NSMenuItem) -> Bool {
        if menuItem.action == #selector(recoverAdmin) { return settings.mode == "local" && library.url != nil && library.hasAccounts }
        return true
    }

    func toolbarAllowedItemIdentifiers(_ toolbar: NSToolbar) -> [NSToolbarItem.Identifier] {
        [Self.switchItem, Self.downloadsItem]
    }

    func toolbarDefaultItemIdentifiers(_ toolbar: NSToolbar) -> [NSToolbarItem.Identifier] {
        toolbarAllowedItemIdentifiers(toolbar)
    }

    func toolbar(_ toolbar: NSToolbar, itemForItemIdentifier identifier: NSToolbarItem.Identifier,
                 willBeInsertedIntoToolbar flag: Bool) -> NSToolbarItem? {
        let item = NSToolbarItem(itemIdentifier: identifier)
        configureToolbarItem(item)
        return item
    }

    private func configureToolbarItem(_ item: NSToolbarItem) {
        let isSwitch = item.itemIdentifier == Self.switchItem
        item.label = language.text(isSwitch ? "切换素材库" : "打开下载文件夹")
        item.toolTip = item.label
        item.image = NSImage(systemSymbolName: isSwitch ? "arrow.left.arrow.right" : "arrow.down.to.line", accessibilityDescription: item.label)
        item.target = self
        item.action = isSwitch ? #selector(switchLibrary) : #selector(revealDownloads)
    }
}
