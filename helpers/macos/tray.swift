import AppKit
import Foundation

// TenRein macOS Menu Bar Tray (NSStatusBar)
// Shows ONLY 3D circular traffic-light lamps + Harness names.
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

struct LampColors {
    let highlight: NSColor
    let mid: NSColor
    let dark: NSColor
}

func lampPalette(for light: String) -> LampColors {
    switch light {
    case "green":
        return LampColors(
            highlight: NSColor(calibratedRed: 0.72, green: 0.98, blue: 0.80, alpha: 1),
            mid:       NSColor(calibratedRed: 0.13, green: 0.77, blue: 0.37, alpha: 1),
            dark:      NSColor(calibratedRed: 0.06, green: 0.42, blue: 0.19, alpha: 1)
        )
    case "yellow":
        return LampColors(
            highlight: NSColor(calibratedRed: 1.00, green: 0.97, blue: 0.72, alpha: 1),
            mid:       NSColor(calibratedRed: 0.95, green: 0.73, blue: 0.06, alpha: 1),
            dark:      NSColor(calibratedRed: 0.56, green: 0.36, blue: 0.02, alpha: 1)
        )
    case "orange":
        return LampColors(
            highlight: NSColor(calibratedRed: 1.00, green: 0.86, blue: 0.68, alpha: 1),
            mid:       NSColor(calibratedRed: 0.97, green: 0.46, blue: 0.09, alpha: 1),
            dark:      NSColor(calibratedRed: 0.58, green: 0.21, blue: 0.03, alpha: 1)
        )
    case "red":
        return LampColors(
            highlight: NSColor(calibratedRed: 1.00, green: 0.74, blue: 0.74, alpha: 1),
            mid:       NSColor(calibratedRed: 0.94, green: 0.24, blue: 0.24, alpha: 1),
            dark:      NSColor(calibratedRed: 0.50, green: 0.08, blue: 0.08, alpha: 1)
        )
    case "blue":
        return LampColors(
            highlight: NSColor(calibratedRed: 0.78, green: 0.89, blue: 1.00, alpha: 1),
            mid:       NSColor(calibratedRed: 0.23, green: 0.51, blue: 0.96, alpha: 1),
            dark:      NSColor(calibratedRed: 0.10, green: 0.26, blue: 0.62, alpha: 1)
        )
    default:
        return LampColors(
            highlight: NSColor(calibratedRed: 0.55, green: 0.58, blue: 0.64, alpha: 1),
            mid:       NSColor(calibratedRed: 0.32, green: 0.35, blue: 0.41, alpha: 1),
            dark:      NSColor(calibratedRed: 0.16, green: 0.18, blue: 0.22, alpha: 1)
        )
    }
}

/// Draws a tactile 3D circular traffic-light lamp inside a recessed dark metal housing ring.
func trafficLampImage(light: String, size: CGFloat = 15) -> NSImage {
    let img = NSImage(size: NSSize(width: size, height: size))
    img.lockFocus()
    let pal = lampPalette(for: light)

    // 1. Recessed dark housing bezel
    let outer = NSRect(x: 0.5, y: 0.5, width: size - 1, height: size - 1)
    NSColor(calibratedRed: 0.12, green: 0.14, blue: 0.19, alpha: 1).setFill()
    NSBezierPath(ovalIn: outer).fill()
    NSColor(calibratedRed: 0.36, green: 0.40, blue: 0.48, alpha: 0.85).setStroke()
    let ring = NSBezierPath(ovalIn: outer)
    ring.lineWidth = 0.8
    ring.stroke()

    // 2. Convex radial-gradient glass dome
    let inset: CGFloat = 2.0
    let lensRect = NSRect(x: inset, y: inset, width: size - inset * 2, height: size - inset * 2)
    let lensPath = NSBezierPath(ovalIn: lensRect)
    if let grad = NSGradient(colorsAndLocations:
        (pal.highlight, 0.0),
        (pal.mid, 0.45),
        (pal.dark, 1.0)
    ) {
        grad.draw(in: lensPath, relativeCenterPosition: NSPoint(x: -0.28, y: 0.30))
    }

    // 3. Crisp top-left glass specular glint
    let glint = NSRect(x: size * 0.27, y: size * 0.56, width: size * 0.22, height: size * 0.14)
    NSColor(calibratedWhite: 1.0, alpha: 0.62).setFill()
    NSBezierPath(ovalIn: glint).fill()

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
            btn.image = trafficLampImage(light: "off", size: 15)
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
        URLSession.shared.dataTask(with: req) { [weak self] data, _, err in
            guard let self = self else { return }
            if err != nil {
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
            btn.image = trafficLampImage(light: agg.light, size: 15)
            btn.title = agg.needs_me > 0 ? " \(agg.needs_me)" : ""
        }
        let menu = NSMenu()
        if list.isEmpty {
            let empty = NSMenuItem(title: "No active harnesses", action: nil, keyEquivalent: "")
            empty.isEnabled = false
            menu.addItem(empty)
        } else {
            // ONLY 3D traffic-light lamp + Harness name!
            for it in list {
                let mi = NSMenuItem(title: it.label, action: #selector(openHarness(_:)), keyEquivalent: "")
                mi.target = self
                mi.representedObject = it.id
                mi.image = trafficLampImage(light: it.light, size: 15)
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
