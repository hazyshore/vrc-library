import AppKit
import Darwin
import WebKit

@main
struct WebViewTransparencyTest {
    @MainActor static func main() {
        guard LibraryWebView.supportsTransparency else {
            fputs("WebKit transparency is unavailable on this runner.\n", stderr)
            exit(1)
        }
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let test = TransparencyTest()
        app.delegate = test
        withExtendedLifetime(test) { app.run() }
    }
}

@MainActor
private final class TransparencyTest: NSObject, NSApplicationDelegate, WKScriptMessageHandler {
    private let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 960, height: 120),
                                  styleMask: [.titled], backing: .buffered, defer: false)
    private var expectedTheme = "light"
    private var sampling = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        guard let styles = try? String(contentsOfFile: "native/static/styles.css", encoding: .utf8) else {
            fail("Could not load the library stylesheet from the repository.")
        }
        let configuration = WKWebViewConfiguration()
        let controller = configuration.userContentController
        controller.add(self, contentWorld: .defaultClient, name: "vrcWindowAppearance")
        controller.addUserScript(WKUserScript(source: LibraryWebView.appearanceScript, injectionTime: .atDocumentEnd,
                                              forMainFrameOnly: true, in: .defaultClient))
        let view = LibraryWebView.make(configuration: configuration)
        window.toolbar = NSToolbar(identifier: "transparency-test")
        window.toolbarStyle = .unifiedCompact
        window.contentView = LibraryWebView.makeContentView(for: view)
        window.makeKeyAndOrderFront(nil)
        view.loadHTMLString("""
        <!doctype html><html data-theme="light" data-material="glass"><style>
        \(styles)
        #bands { display: flex; height: 100%; }
        #bands > * { width: 25%; padding: 0; border: 0; }
        #solid { background: #1e5aa0; }
        </style><div id="bands"><div></div><main class="main"></main><aside class="sidebar"></aside><div id="solid"></div></div>
        """, baseURL: nil)
        DispatchQueue.main.asyncAfter(deadline: .now() + 20) { self.fail("Timed out waiting for the WebKit snapshot.") }
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let webView = message.webView, message.frameInfo.isMainFrame,
              let appearance = message.body as? [String: Any], let theme = appearance["theme"] as? String,
              let glass = appearance["glass"] as? Bool, theme == expectedTheme, !sampling,
              let content = window.contentView as? NSVisualEffectView else { return }

        LibraryWebView.setGlass(glass, window: window, content: content)
        if theme == "system" {
            guard !glass, window.isOpaque, content.state == .inactive,
                  !window.styleMask.contains(.fullSizeContentView), !window.titlebarAppearsTransparent else {
                fail("Normal theme kept window glass enabled.")
            }
            exit(0)
        }
        let titlebar = content.subviews.first { $0 !== webView }
        guard glass, !window.isOpaque, window.backgroundColor.alphaComponent < 0.05,
              content.blendingMode == .behindWindow, content.state == .followsWindowActiveState,
              window.styleMask.contains(.fullSizeContentView), window.titlebarAppearsTransparent,
              let titlebar, titlebar.frame.height > 0, !webView.frame.isEmpty,
              webView.superview === content, abs(titlebar.frame.minY - webView.frame.maxY) < 1 else {
            fail("The titlebar tint and library content do not occupy separate regions on the window backdrop.")
        }
        let titlebarOpacity = checkTitlebarTint(titlebar)
        sampling = true
        webView.displayIfNeeded()
        webView.takeSnapshot(with: nil) { image, error in
            guard let cgImage = image?.cgImage(forProposedRect: nil, context: nil, hints: nil) else {
                self.fail(error?.localizedDescription ?? "WebKit returned no snapshot.")
            }
            let bitmap = NSBitmapImageRep(cgImage: cgImage)
            let y = bitmap.pixelsHigh / 2
            let positions = [1, 3, 5, 7].map { bitmap.pixelsWide * $0 / 8 }
            let alpha = positions.compactMap { bitmap.colorAt(x: $0, y: y)?.alphaComponent }
            let panelOpacity: CGFloat = theme == "light" ? 0.16 : 0.34
            guard alpha.count == 4, alpha[0] < 0.05, abs(alpha[1] - panelOpacity) < 0.03,
                  abs(alpha[2] - panelOpacity) < 0.03, alpha[3] > 0.95 else {
                self.fail("Unexpected \(theme) glass pixels (page, main, sidebar, solid): \(alpha).")
            }
            let backgroundAlpha = webView.layer?.backgroundColor?.alpha ?? 0
            guard backgroundAlpha < 0.05 else { self.fail("The WebKit host layer still draws an opaque background.") }
            print("\(theme) glass alpha (page, main, sidebar, solid): \(alpha); titlebar tint alpha: \(titlebarOpacity); host background alpha: \(backgroundAlpha)")
            self.sampling = false
            if theme == "light" {
                self.expectedTheme = "dark"
                webView.evaluateJavaScript("document.documentElement.dataset.theme = 'dark'", completionHandler: nil)
            } else {
                self.expectedTheme = "system"
                webView.evaluateJavaScript(
                    "delete document.documentElement.dataset.material; delete document.documentElement.dataset.theme;",
                    completionHandler: nil
                )
            }
        }
    }

    private func checkTitlebarTint(_ titlebar: NSView) -> CGFloat {
        guard let bitmap = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1, pixelsHigh: 1,
                                           bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                           colorSpaceName: .deviceRGB, bytesPerRow: 4, bitsPerPixel: 32),
              let context = NSGraphicsContext(bitmapImageRep: bitmap) else {
            fail("Could not allocate a titlebar sample.")
        }
        bitmap.setColor(NSColor.clear, atX: 0, y: 0)
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        titlebar.draw(NSRect(x: 0, y: 0, width: 1, height: 1))
        NSGraphicsContext.restoreGraphicsState()
        guard let alpha = bitmap.colorAt(x: 0, y: 0)?.alphaComponent, abs(alpha - 0.8) < 0.03 else {
            fail("The titlebar tint did not paint the expected backing color.")
        }
        return alpha
    }

    private func fail(_ message: String) -> Never {
        fputs(message + "\n", stderr)
        exit(1)
    }
}
