import AppKit
import WebKit

// A controlled capture target. All commands arrive through its private control
// directory; it never reads user documents or clipboard contents.
final class Fixture: NSObject, NSApplicationDelegate, WKNavigationDelegate {
    var windows: [NSWindow] = []
    var counter = 0
    var drifting = false
    var valueTypeControls: [NSView] = []
    var rolePresenceControls: [NSView] = []
    var smallFrame: NSRect?
    var webCommand = "web"
    var label = NSTextField(labelWithString: "appshot-counter-0")
    let directory: URL

    init(directory: URL) { self.directory = directory }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        let command = webCommand
        let complete = { [self] in
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { [self] in
                try? Data(command.utf8).write(to: directory.appendingPathComponent("completed"), options: .atomic)
            }
        }
        if command == "web-focus" || command == "web-focus-empty" {
            let end = command == "web-focus-empty" ? 6 : 14
            webView.evaluateJavaScript("document.getElementById('field').focus(); document.getElementById('field').setSelectionRange(6,\(end))") { _, error in
                if error == nil { complete() }
            }
        } else {
            complete()
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        FileHandle.standardError.write(Data("fixture: applicationDidFinishLaunching\n".utf8))
        for index in 0..<2 {
            let window = NSWindow(contentRect: NSRect(x: 100 + index * 80, y: 120 + index * 60, width: 480, height: 300), styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
            window.title = "Appshot Same Title"
            window.isReleasedWhenClosed = false
            let content = NSView(frame: window.contentView!.bounds)
            window.contentView = content
            let text = NSTextField(labelWithString: "appshot-distinctive-window-\(index)")
            text.frame = NSRect(x: 20, y: 230, width: 420, height: 28)
            text.toolTip = "appshot-help-hint"
            content.addSubview(text)
            let input = NSTextField(frame: NSRect(x: 20, y: 95, width: 260, height: 28))
            input.placeholderString = "appshot-placeholder-hint"
            input.setAccessibilityValueDescription("appshot-value-description-hint")
            content.addSubview(input)
            let marker = NSBox(frame: NSRect(x: 20, y: 50, width: 80, height: 40))
            marker.boxType = .custom
            marker.isTransparent = false
            marker.borderWidth = 0
            marker.fillColor = index == 0 ? NSColor(red: 1, green: 0, blue: 1, alpha: 1) : NSColor(red: 1, green: 1, blue: 0, alpha: 1)
            content.addSubview(marker)
            let secure = NSSecureTextField(frame: NSRect(x: 20, y: 180, width: 260, height: 28))
            secure.stringValue = "appshot-secret-must-never-appear"
            secure.placeholderString = "appshot-secure-placeholder-secret"
            secure.toolTip = "appshot-secure-help-secret"
            secure.setAccessibilityValueDescription("appshot-secure-value-description-secret")
            content.addSubview(secure)
            let scroll = NSScrollView(frame: NSRect(x: 300, y: 50, width: 150, height: 150))
            scroll.hasVerticalScroller = true
            scroll.scrollerStyle = .legacy
            scroll.autohidesScrollers = false
            let editor = NSTextView(frame: NSRect(x: 0, y: 0, width: 130, height: 900))
            editor.string = "appshot-visible-editor\n" + String(repeating: "fixture filler line\n", count: 40) + "appshot-offscreen-document-secret"
            scroll.documentView = editor
            content.addSubview(scroll)
            if index == 0 {
                label.frame = NSRect(x: 20, y: 130, width: 420, height: 28)
                content.addSubview(label)
            }
            window.orderFront(nil)
            windows.append(window)
        }
        let screens = NSScreen.screens.map { screen -> [String: Any] in
            ["display_id": (screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as! NSNumber).uint32Value,
             "scale": screen.backingScaleFactor]
        }
        if let data = try? JSONSerialization.data(withJSONObject: screens, options: .sortedKeys) {
            try? data.write(to: directory.appendingPathComponent("screens.json"), options: .atomic)
        }
        windows[0].makeKeyAndOrderFront(nil)
        try? Data("\(ProcessInfo.processInfo.processIdentifier)".utf8).write(to: directory.appendingPathComponent("ready"), options: .atomic)
        Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { [self] _ in
            counter += 1
            if drifting { windows[0].setFrameOrigin(NSPoint(x: 100 + counter % 200, y: 120)) }
            label.stringValue = "appshot-counter-\(counter)"
            let commandURL = directory.appendingPathComponent("command")
            guard let command = try? String(contentsOf: commandURL, encoding: .utf8) else { return }
            try? FileManager.default.removeItem(at: commandURL)
            switch command.trimmingCharacters(in: .whitespacesAndNewlines) {
            case "add-value-type-controls":
                let label = NSTextField(labelWithString: "appshot-value-static-string")
                label.frame = NSRect(x: 20, y: 10, width: 210, height: 24)
                label.setAccessibilityTitle("appshot-value-static")
                let checkbox = NSButton(checkboxWithTitle: "appshot-value-checkbox", target: nil, action: nil)
                checkbox.frame = NSRect(x: 235, y: 10, width: 240, height: 24)
                let field = NSTextField(frame: NSRect(x: 20, y: 40, width: 210, height: 24))
                field.stringValue = ""
                field.setAccessibilityTitle("appshot-value-empty-string")
                let slider = NSSlider(value: 0.375, minValue: 0, maxValue: 1, target: nil, action: nil)
                slider.frame = NSRect(x: 235, y: 40, width: 240, height: 24)
                slider.setAccessibilityTitle("appshot-value-slider")
                for control in [label, checkbox, field, slider] {
                    windows[0].contentView!.addSubview(control)
                    valueTypeControls.append(control)
                }
            case "remove-value-type-controls":
                for control in valueTypeControls { control.removeFromSuperview() }
                valueTypeControls.removeAll()
            case "title-distinct", "title-empty", "title-restore":
                let window = windows[0]
                window.title = command == "title-distinct" ? "appshot-cg-title-marker" : command == "title-empty" ? "" : "Appshot Same Title"
                window.setAccessibilityTitle(command == "title-restore" ? "Appshot Same Title" : "appshot-ax-title-marker")
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { [self] in
                    var id = UnsafeRawPointer(bitPattern: UInt(window.windowNumber))
                    let ids = withUnsafeMutablePointer(to: &id) { CFArrayCreate(nil, $0, 1, nil) }
                    let entries = ids.flatMap { CGWindowListCreateDescriptionFromArray($0) as? [[String: Any]] } ?? []
                    let entry = entries.first ?? [:]
                    let name = entry[kCGWindowName as String] as? String
                    let report: [String: Any] = [
                        "window_id": window.windowNumber,
                        "owner_pid": entry[kCGWindowOwnerPID as String] as? NSNumber ?? -1,
                        "cg_number": entry[kCGWindowNumber as String] as? NSNumber ?? 0,
                        "cg_title_present": name != nil, "cg_title": name ?? "",
                        "ax_title": window.accessibilityTitle() ?? ""
                    ]
                    if let data = try? JSONSerialization.data(withJSONObject: report, options: .sortedKeys) {
                        try? data.write(to: directory.appendingPathComponent("title.json"), options: .atomic)
                    }
                    try? Data(command.utf8).write(to: directory.appendingPathComponent("completed"), options: .atomic)
                }
                return
            case "add-role-presence-controls":
                let button = NSButton(title: "appshot-empty-role-button", target: nil, action: nil)
                button.frame = NSRect(x: 20, y: 10, width: 210, height: 28)
                button.setAccessibilityRoleDescription("")
                let checkbox = NSButton(checkboxWithTitle: "appshot-empty-role-checkbox", target: nil, action: nil)
                checkbox.frame = NSRect(x: 235, y: 10, width: 240, height: 28)
                checkbox.setAccessibilityRoleDescription("")
                for control in [button, checkbox] {
                    windows[0].contentView!.addSubview(control)
                    rolePresenceControls.append(control)
                }
            case "remove-role-presence-controls":
                for control in rolePresenceControls { control.removeFromSuperview() }
                rolePresenceControls.removeAll()
            case "drift": drifting = true
            case "stop-drift": drifting = false
            case "minimize": windows[0].miniaturize(nil)
            case "restore": windows[0].deminiaturize(nil)
            case "occlude": windows[1].setFrame(windows[0].frame, display: true); windows[1].orderFront(nil)
            case "close-sheet": if let sheet = windows[0].attachedSheet { windows[0].endSheet(sheet); sheet.orderOut(nil) }
            case "move": windows[0].setFrameOrigin(NSPoint(x: 300, y: 300))
            case "resize-large", "resize-small":
                let window = windows[0]
                if command == "resize-large" {
                    smallFrame = window.frame
                    guard let screen = window.screen ?? NSScreen.main else { return }
                    let area = screen.visibleFrame
                    if area.width > 40 && area.height > 40 {
                        let width = min(1280, area.width - 40)
                        let height = min(900, area.height - 40)
                        window.setFrame(NSRect(x: area.midX - width / 2, y: area.midY - height / 2,
                                               width: width, height: height), display: true)
                    }
                } else if let frame = smallFrame {
                    window.setFrame(frame, display: true)
                    smallFrame = nil
                }
                window.orderFront(nil)
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { [self] in
                    window.contentView!.displayIfNeeded()
                    let frame = window.frame
                    let top = NSScreen.screens[0].frame.maxY
                    let report: [String: Any] = [
                        "window_id": window.windowNumber, "scale": window.backingScaleFactor,
                        "display_id": (window.screen?.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value ?? 0,
                        "rect": ["x": frame.minX, "y": top - frame.maxY,
                                 "width": frame.width, "height": frame.height]
                    ]
                    if let data = try? JSONSerialization.data(withJSONObject: report, options: .sortedKeys) {
                        try? data.write(to: directory.appendingPathComponent("resize.json"), options: .atomic)
                    }
                    try? Data(command.utf8).write(to: directory.appendingPathComponent("completed"), options: .atomic)
                }
                return
            case let placement where placement.hasPrefix("display "):
                guard let id = UInt32(placement.dropFirst(8)),
                      let screen = NSScreen.screens.first(where: {
                          ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value == id
                      }) else { return }
                let window = windows[0]
                let area = screen.visibleFrame
                window.setFrameOrigin(NSPoint(x: area.midX - window.frame.width / 2,
                                              y: area.midY - window.frame.height / 2))
                window.orderFront(nil)
                // Let screen/backing changes and rendering settle before acknowledging.
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { [self] in
                    window.contentView!.displayIfNeeded()
                    let frame = window.frame
                    let top = NSScreen.screens[0].frame.maxY
                    let report: [String: Any] = [
                        "display_id": id, "window_id": window.windowNumber,
                        "scale": window.backingScaleFactor,
                        "rect": ["x": frame.minX, "y": top - frame.maxY,
                                 "width": frame.width, "height": frame.height]
                    ]
                    if let data = try? JSONSerialization.data(withJSONObject: report, options: .sortedKeys) {
                        try? data.write(to: directory.appendingPathComponent("placement.json"), options: .atomic)
                    }
                    try? Data(command.utf8).write(to: directory.appendingPathComponent("completed"), options: .atomic)
                }
                return
            case "web":
                webCommand = command
                let web = WKWebView(frame: windows[0].contentView!.bounds)
                web.navigationDelegate = self
                windows[0].contentView = web
                windows[0].orderFront(nil)
                web.loadHTMLString("""
                    <!doctype html><html><head><title>Controlled appshot web fixture</title></head>
                    <body style="height:2300px">
                    <h1>appshot-web-visible-heading</h1>
                    <button>appshot-web-visible-button</button>
                    <a href="https://example.invalid/appshot-link?a=1&amp;b=2">appshot-web-visible-link</a>
                    <input type="password" value="appshot-web-secure-secret" aria-label="Fixture password">
                    <div role="img" aria-label="appshot-web-pixel-marker" style="width:80px;height:40px;background:rgb(255,0,255)"></div>
                    <p style="display:none">appshot-web-hidden-secret</p>
                    <a style="display:none" href="https://example.invalid/appshot-web-hidden-url">hidden link</a>
                    <a style="position:absolute;top:2100px" href="https://example.invalid/appshot-web-offscreen-url">offscreen link</a>
                    <p style="position:absolute;top:2000px">appshot-web-offscreen-secret</p>
                    <script>const secret = "appshot-web-script-secret";</script>
                    </body></html>
                    """, baseURL: URL(string: "https://example.invalid/appshot-fixture"))
                return
            case "web-styles":
                webCommand = command
                let web = WKWebView(frame: windows[0].contentView!.bounds)
                web.navigationDelegate = self
                windows[0].contentView = web
                windows[0].orderFront(nil)
                web.loadHTMLString("""
                    <!doctype html><html><head><title>Controlled appshot style matrix</title></head><body>
                    <p>style-flags-0000</p>
                    <p><s>style-flags-0001</s></p>
                    <p><u>style-flags-0010</u></p>
                    <p><u><s>style-flags-0011</s></u></p>
                    <p><i>style-flags-0100</i></p>
                    <p><i><s>style-flags-0101</s></i></p>
                    <p><i><u>style-flags-0110</u></i></p>
                    <p><i><u><s>style-flags-0111</s></u></i></p>
                    <p><b>style-flags-1000</b></p>
                    <p><b><s>style-flags-1001</s></b></p>
                    <p><b><u>style-flags-1010</u></b></p>
                    <p><b><u><s>style-flags-1011</s></u></b></p>
                    <p><b><i>style-flags-1100</i></b></p>
                    <p><b><i><s>style-flags-1101</s></i></b></p>
                    <p><b><i><u>style-flags-1110</u></i></b></p>
                    <p><b><i><u><s>style-flags-1111</s></u></i></b></p>
                    <p><b><a href="https://example.invalid/matrix-bold">style-bold-link</a></b></p>
                    <p><i><a href="http://example.invalid/matrix-italic">style-italic-link</a></i></p>
                    <p><b><i><s><a href="https://example.invalid/matrix-all?a=1&amp;b=2">style-all-link</a></s></i></b></p>
                    </body></html>
                    """, baseURL: URL(string: "http://example.invalid/appshot-fixture"))
                return
            case "web-focus", "web-focus-empty":
                webCommand = command
                let web = WKWebView(frame: windows[0].contentView!.bounds)
                web.navigationDelegate = self
                windows[0].contentView = web
                windows[0].orderFront(nil)
                web.loadHTMLString("""
                    <!doctype html><html><head><title>Controlled appshot web focus</title></head><body>
                    <h1>focus-heading</h1>
                    <input id="field" aria-label="Controlled focus field" value="focus-selected-suffix">
                    <p>focus-last-paragraph</p>
                    </body></html>
                    """, baseURL: URL(string:"https://example.invalid/appshot-focus"))
                return
            case "replace":
                windows[0].close()
                let replacement = NSWindow(contentRect: NSRect(x: 200, y: 200, width: 480, height: 300), styleMask: [.titled, .closable], backing: .buffered, defer: false)
                replacement.title = "Appshot Same Title"
                replacement.isReleasedWhenClosed = false
                replacement.orderFront(nil)
                windows[0] = replacement
            case "sheet":
                let sheet = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 280, height: 100), styleMask: [.titled], backing: .buffered, defer: false)
                let text = NSTextField(labelWithString: "appshot-distinctive-sheet")
                text.frame = NSRect(x: 15, y: 30, width: 250, height: 30)
                sheet.contentView!.addSubview(text)
                let marker = NSBox(frame: NSRect(x: 15, y: 5, width: 80, height: 20))
                marker.boxType = .custom
                marker.isTransparent = false
                marker.borderWidth = 0
                marker.fillColor = NSColor(red: 0, green: 1, blue: 1, alpha: 1)
                sheet.contentView!.addSubview(marker)
                windows[0].beginSheet(sheet)
                sheet.contentView!.displayIfNeeded()
            case "focus-window":
                windows[0].makeKeyAndOrderFront(nil)
                windows[0].makeFirstResponder(windows[0])
            case "focus-secure", "secure-empty", "secure-short", "secure-emoji":
                guard let field = windows[0].contentView!.subviews.compactMap({ $0 as? NSSecureTextField }).first else { return }
                switch command.trimmingCharacters(in: .whitespacesAndNewlines) {
                case "secure-empty": field.stringValue = ""
                case "secure-short": field.stringValue = "a"
                case "secure-emoji": field.stringValue = String(repeating: "😀", count: 80)
                default: break
                }
                windows[0].makeKeyAndOrderFront(nil)
                windows[0].makeFirstResponder(field)
            case "select":
                for view in windows[0].contentView!.subviews {
                    guard let input = view as? NSTextField, !(input is NSSecureTextField), input.isEditable else { continue }
                    input.stringValue = "appshot-prefix appshot-selected-text appshot-suffix"
                    windows[0].makeFirstResponder(input)
                    if let editor = input.currentEditor() as? NSTextView {
                        editor.setSelectedRange((input.stringValue as NSString).range(of: "appshot-selected-text"))
                    }
                }
            case "exit":
                try? Data(command.utf8).write(to: directory.appendingPathComponent("completed"), options: .atomic)
                NSApplication.shared.terminate(nil)
            default: break
            }
            try? Data(command.utf8).write(to: directory.appendingPathComponent("completed"), options: .atomic)
        }
    }
}

FileHandle.standardError.write(Data("fixture: initializing NSApplication\n".utf8))
let app = NSApplication.shared
FileHandle.standardError.write(Data("fixture: setting activation policy\n".utf8))
app.setActivationPolicy(.regular)
let fixture = Fixture(directory: URL(fileURLWithPath: CommandLine.arguments[1]))
app.delegate = fixture
FileHandle.standardError.write(Data("fixture: entering application run loop\n".utf8))
app.run()
