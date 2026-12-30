import AppKit
import Foundation

// TenRein macOS Menu Bar Tray (NSStatusBar)
// Shows ONLY traffic-light indicators + Harness names.
// Clicking any harness row jumps straight to that harness in `trn desktop`.

struct WidgetAggregate: Decodable {
    let light: String
    let blink: Bool
    let needs_me: Int
    let total: Int
}

struct WidgetItem: Decodable {
    let id: String
    let label: String
    let light: String
    let blink: Bool
}

struct WidgetPayload: Decodable {
    let aggregate: WidgetAggregate
    let items: [WidgetItem]
}

func nsColor(for light: String) -> NSColor {
    switch light {
    case "green":  return NSColor(calibratedRed: 0.13, green: 0.77, blue: 0.37, alpha: 1.0)
    case "yellow": return NSColor(calibratedRed: 0.92, green: 0.70, blue: 0.03, alpha: 1.0)
    case "orange": return NSColor(calibratedRed: 0.98, green: 0.45, blue: 0.09, alpha: 1.0)
    case "red":    return NSColor(calibratedRed: 0.94, green: 0.27, blue: 0.27, alpha: 1.0)
    case "blue":   return NSColor(calibratedRed: 0.23, green: 0.51, blue: 0.96, alpha: 1.0)
    default:       return NSColor(calibratedRed: 0.45, green: 0.50, blue: 0.58, alpha: 1.0)
    }
}

func trafficSquareImage(light: String, size: CGFloat = 11) -> NSImage {
    let img = NSImage(size: NSSize(width: size, height: size))
    img.lockFocus()
    let rect = NSRect(x: 1, y: 1, width: size - 2, height: size - 2)
    nsColor(for: light).setFill()
    NSBezierPath(rect: rect).fill()
    NSColor(calibratedWhite: 0.12, alpha: 0.85).setStroke()
    let border = NSBezierPath(rect: rect)
    border.lineWidth = 1.0
    border.stroke()
    img.unlockFocus()
    img.isTemplate = false
    return img
}

class TrayDelegate: NSObject, NSApplicationDelegate {
    let baseURL: String
    let token: String
    var statusItem: NSStatusItem!
    var timer: Timer?
    var items: [WidgetItem] = []

    init(baseURL: String, token: String) {
        self.baseURL = baseURL.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        self.token = token
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        if let btn = statusItem.button {
            btn.image = trafficSquareImage(light: "off", size: 12)
            btn.imagePosition = .imageLeading
            btn.title = ""
        }
        rebuildMenu(agg: WidgetAggregate(light: "off", blink: false, needs_me: 0, total: 0), list: [])
        poll()
        timer = Timer.scheduledTimer(withTimeInterval: 2.0, repeats: true) { [weak self] _ in
            self?.poll()
        }
    }

    func poll() {
        guard let url = URL(string: baseURL + "/api/widget") else { return }
        var req = URLRequest(url: url)
        req.timeoutInterval = 2.0
        if !token.isEmpty {
            req.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
        }
        URLSession.shared.dataTask(with: req) { [weak self] data, resp, err in
            guard let self = self else { return }
            if err != nil {
                // Server exited: quit tray cleanly.
                DispatchQueue.main.async { NSApp.terminate(nil) }
                return
            }
            guard let data = data,
                  let payload = try? JSONDecoder().decode(WidgetPayload.self, from: data) else { return }
            DispatchQueue.main.async {
                self.rebuildMenu(agg: payload.aggregate, list: payload.items)
            }
        }.resume()
    }

    func rebuildMenu(agg: WidgetAggregate, list: [WidgetItem]) {
        self.items = list
        if let btn = statusItem.button {
            btn.image = trafficSquareImage(light: agg.light, size: 12)
            btn.title = agg.needs_me > 0 ? " \(agg.needs_me)" : ""
        }
        let menu = NSMenu()
        if list.isEmpty {
            let empty = NSMenuItem(title: "No active harnesses", action: nil, keyEquivalent: "")
            empty.isEnabled = false
            menu.addItem(empty)
        } else {
            // ONLY traffic light + Harness name!
            for it in list {
                let mi = NSMenuItem(title: it.label, action: #selector(openHarness(_:)), keyEquivalent: "")
                mi.target = self
                mi.representedObject = it.id
                mi.image = trafficSquareImage(light: it.light, size: 11)
                menu.addItem(mi)
            }
        }
        menu.addItem(NSMenuItem.separator())
        let openAll = NSMenuItem(title: "Open TenRein Console", action: #selector(openConsole), keyEquivalent: "o")
        openAll.target = self
        menu.addItem(openAll)

        let quitItem = NSMenuItem(title: "Quit TenRein", action: #selector(quitApp), keyEquivalent: "q")
        quitItem.target = self
        menu.addItem(quitItem)

        statusItem.menu = menu
    }

    func post(path: String, body: [String: String]) {
        guard let url = URL(string: baseURL + path) else { return }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if !token.isEmpty {
            req.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
        }
        req.httpBody = try? JSONSerialization.data(withJSONObject: body)
        URLSession.shared.dataTask(with: req) { _, _, _ in }.resume()
    }

    @objc func openHarness(_ sender: NSMenuItem) {
        let id = (sender.representedObject as? String) ?? ""
        post(path: "/api/window/open", body: ["id": id])
    }

    @objc func openConsole() {
        post(path: "/api/window/open", body: ["id": ""])
    }

    @objc func quitApp() {
        post(path: "/api/quit", body: [:])
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            NSApp.terminate(nil)
        }
    }
}

let args = CommandLine.arguments
guard args.count >= 2 else {
    fputs("usage: tenrein-tray <base-url> [token]\n", stderr)
    exit(2)
}
let baseURL = args[1]
let token = args.count >= 3 ? args[2] : ""

let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let delegate = TrayDelegate(baseURL: baseURL, token: token)
app.delegate = delegate
app.run()
