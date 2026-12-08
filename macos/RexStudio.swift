import Cocoa
import WebKit

class GlassPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { true }
}

class AppDelegate: NSObject, NSApplicationDelegate, WKScriptMessageHandler, WKNavigationDelegate {
    var statusItem: NSStatusItem!
    var panel: GlassPanel!
    var webView: WKWebView!
    var backendProcess: Process?
    let port = "19420"
    var attachToRex = true
    var userPinnedHidden = false
    var hasPositionedOnce = false
    var loadedOK = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.accessory)
        startBackendIfNeeded()
        setupStatusItem()
        setupGlassPanel()
        setupRexCompanionObserver()

        showPanel()
        waitAndLoadUI(attempt: 0)
    }

    func applicationWillTerminate(_ notification: Notification) {
        if let p = backendProcess, p.isRunning {
            p.terminate()
        }
    }

    // Native JS -> Swift bridge: fixes window dragging & Rex companion attach toggle!
    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        if message.name == "windowDrag" {
            if let ev = NSApp.currentEvent {
                panel.performDrag(with: ev)
            }
        } else if message.name == "attachMode" {
            if let val = message.body as? String {
                attachToRex = (val == "on")
                if !attachToRex {
                    panel.level = .floating
                }
            }
        }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        loadedOK = true
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        loadedOK = false
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) {
            self.waitAndLoadUI(attempt: 1)
        }
    }

    func waitAndLoadUI(attempt: Int) {
        guard attempt < 40 else { return }
        guard let checkURL = URL(string: "http://127.0.0.1:\(port)/api/canvas/state") else { return }
        var req = URLRequest(url: checkURL)
        req.timeoutInterval = 0.8
        URLSession.shared.dataTask(with: req) { _, resp, err in
            if err == nil, let http = resp as? HTTPURLResponse, http.statusCode == 200 {
                DispatchQueue.main.async {
                    self.loadUI()
                }
            } else {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) {
                    self.waitAndLoadUI(attempt: attempt + 1)
                }
            }
        }.resume()
    }

    func setupRexCompanionObserver() {
        NSWorkspace.shared.notificationCenter.addObserver(
            self,
            selector: #selector(frontAppChanged(_:)),
            name: NSWorkspace.didActivateApplicationNotification,
            object: nil
        )
    }

    @objc func frontAppChanged(_ note: Notification) {
        guard attachToRex else { return }
        guard let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication else { return }
        let bid = app.bundleIdentifier ?? ""
        let name = app.localizedName ?? ""

        if bid == "com.superlogical.rex" || name == "Rex" {
            if !userPinnedHidden && !panel.isVisible {
                panel.orderFront(nil)
            }
        } else if bid != "site.heystone.rexharness" {
            if panel.isVisible {
                panel.orderOut(nil)
            }
        }
    }

    func startBackendIfNeeded() {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let binPath = "\(home)/.local/bin/rex-hub"
        guard FileManager.default.isExecutableFile(atPath: binPath) else { return }

        let p = Process()
        p.executableURL = URL(fileURLWithPath: binPath)
        p.arguments = ["--serve", "--addr", "127.0.0.1:\(port)"]
        var env = ProcessInfo.processInfo.environment
        let extraPath = "\(home)/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
        env["PATH"] = extraPath + ":" + (env["PATH"] ?? "")
        p.environment = env
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        try? p.run()
        backendProcess = p
    }

    func setupStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let btn = statusItem.button {
            if let img = NSImage(systemSymbolName: "point.3.connected.trianglepath.dotted", accessibilityDescription: "RexHarness 中控室") {
                img.isTemplate = true
                btn.image = img
            } else {
                btn.title = "石"
            }
            btn.toolTip = "RexHarness 中控室（左键开关 / 右键菜单）"
            btn.action = #selector(statusBarClicked(_:))
            btn.target = self
            btn.sendAction(on: [.leftMouseUp, .rightMouseUp])
        }
    }

    @objc func statusBarClicked(_ sender: NSStatusBarButton) {
        guard let event = NSApp.currentEvent else {
            togglePanel()
            return
        }
        if event.type == .rightMouseUp {
            let menu = NSMenu()
            menu.addItem(withTitle: "显示 / 隐藏 RexHarness 中控室", action: #selector(togglePanel), keyEquivalent: "")
            menu.addItem(withTitle: "刷新状态", action: #selector(reloadUI), keyEquivalent: "r")
            menu.addItem(NSMenuItem.separator())
            menu.addItem(withTitle: "退出", action: #selector(quitApp), keyEquivalent: "q")
            statusItem.menu = menu
            statusItem.button?.performClick(nil)
            statusItem.menu = nil
        } else {
            togglePanel()
        }
    }

    func setupGlassPanel() {
        let width: CGFloat = 1180
        let height: CGFloat = 680
        let rect = NSRect(x: 0, y: 0, width: width, height: height)

        panel = GlassPanel(
            contentRect: rect,
            styleMask: [.borderless, .resizable],
            backing: .buffered,
            defer: false
        )
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.isMovableByWindowBackground = false
        panel.level = .floating
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        panel.minSize = NSSize(width: 820, height: 500)

        let vfx = NSVisualEffectView(frame: rect)
        vfx.autoresizingMask = [.width, .height]
        vfx.material = .hudWindow
        vfx.blendingMode = .behindWindow
        vfx.state = .active
        vfx.wantsLayer = true
        vfx.layer?.cornerRadius = 16
        vfx.layer?.masksToBounds = true

        let ucc = WKUserContentController()
        ucc.add(self, name: "windowDrag")
        ucc.add(self, name: "attachMode")

        let cfg = WKWebViewConfiguration()
        cfg.userContentController = ucc

        webView = WKWebView(frame: rect, configuration: cfg)
        webView.autoresizingMask = [.width, .height]
        webView.navigationDelegate = self
        webView.setValue(false, forKey: "drawsBackground")

        vfx.addSubview(webView)
        panel.contentView = vfx
    }

    func loadUI() {
        if let url = URL(string: "http://127.0.0.1:\(port)/") {
            var req = URLRequest(url: url)
            req.cachePolicy = .reloadIgnoringLocalCacheData
            webView.load(req)
        }
    }

    @objc func reloadUI() {
        waitAndLoadUI(attempt: 0)
    }

    @objc func togglePanel() {
        if panel.isVisible {
            userPinnedHidden = true
            panel.orderOut(nil)
        } else {
            userPinnedHidden = false
            showPanel()
            if !loadedOK {
                waitAndLoadUI(attempt: 0)
            }
        }
    }

    func showPanel() {
        if !hasPositionedOnce, let screen = NSScreen.main {
            let sf = screen.visibleFrame
            let pf = panel.frame
            let x = sf.midX - pf.width / 2
            let y = sf.maxY - pf.height - 28
            panel.setFrameOrigin(NSPoint(x: max(sf.minX + 16, x), y: max(sf.minY + 16, y)))
            hasPositionedOnce = true
        }
        panel.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    @objc func quitApp() {
        NSApp.terminate(nil)
    }
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.run()
