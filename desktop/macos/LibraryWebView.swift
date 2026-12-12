import AppKit
import WebKit

@MainActor
enum LibraryWebView {
    // WebKit paints separately in its web process and in the host view's layer.
    static let supportsTransparency = WKWebViewConfiguration.instancesRespond(to: NSSelectorFromString("_setDrawsBackground:"))
        && WKWebView.instancesRespond(to: NSSelectorFromString("_setBackgroundColor:"))

    static func make(configuration: WKWebViewConfiguration) -> WKWebView {
        if supportsTransparency {
            configuration.setValue(false, forKey: "drawsBackground")
        }
        let view = WKWebView(frame: .zero, configuration: configuration)
        if supportsTransparency {
            view.setValue(NSColor.clear, forKey: "backgroundColor")
            view.underPageBackgroundColor = .clear
        }
        return view
    }

    static func makeContentView(for view: WKWebView) -> NSVisualEffectView {
        let material = NSVisualEffectView()
        material.material = .underWindowBackground
        material.blendingMode = .behindWindow
        material.state = .inactive

        let titlebar = LibraryTitlebarTint()
        titlebar.translatesAutoresizingMaskIntoConstraints = false
        view.translatesAutoresizingMaskIntoConstraints = false
        material.addSubview(titlebar)
        material.addSubview(view)
        let contentTop = material.safeAreaLayoutGuide.topAnchor
        NSLayoutConstraint.activate([
            titlebar.topAnchor.constraint(equalTo: material.topAnchor),
            titlebar.bottomAnchor.constraint(equalTo: contentTop),
            titlebar.leadingAnchor.constraint(equalTo: material.leadingAnchor),
            titlebar.trailingAnchor.constraint(equalTo: material.trailingAnchor),
            view.topAnchor.constraint(equalTo: contentTop),
            view.bottomAnchor.constraint(equalTo: material.bottomAnchor),
            view.leadingAnchor.constraint(equalTo: material.leadingAnchor),
            view.trailingAnchor.constraint(equalTo: material.trailingAnchor),
        ])
        return material
    }

    static func setGlass(_ enabled: Bool, window: NSWindow, content: NSVisualEffectView) {
        if enabled {
            window.styleMask.insert(.fullSizeContentView)
            window.titlebarAppearsTransparent = true
        } else {
            window.titlebarAppearsTransparent = false
            window.styleMask.remove(.fullSizeContentView)
        }
        content.state = enabled ? .followsWindowActiveState : .inactive
        window.isOpaque = !enabled
        window.backgroundColor = enabled ? .clear : .windowBackgroundColor
        content.layoutSubtreeIfNeeded()
    }

    static let appearanceScript = """
    (() => {
      const root = document.documentElement;
      if (!root) return;
      function syncAppearance() {
        const theme = root.dataset.theme;
        const glass = \(supportsTransparency) && root.dataset.material === 'glass';
        root.classList.toggle('desktop', glass);
        // AppKit already tints the backdrop. A lighter page tint lets it show through the panels.
        if (glass) root.style.setProperty('--desk-mix', theme === 'dark' ? '34%' : '16%');
        else root.style.removeProperty('--desk-mix');
        window.webkit.messageHandlers.vrcWindowAppearance.postMessage({
          theme: theme === 'light' || theme === 'dark' ? theme : 'system',
          glass,
        });
      }
      new MutationObserver(syncAppearance).observe(root, { attributeFilter: ['data-theme', 'data-material'] });
      window.addEventListener('pageshow', syncAppearance);
      syncAppearance();
    })();
    """
}

private final class LibraryTitlebarTint: NSView {
    override var mouseDownCanMoveWindow: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        NSColor.windowBackgroundColor.withAlphaComponent(0.8).setFill()
        NSBezierPath(rect: dirtyRect).fill()
    }

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        needsDisplay = true
    }
}
