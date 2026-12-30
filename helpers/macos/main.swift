// TenRein macOS GUI helper (FR-GUI-01, FR-GUI-06).
// Speaks newline-delimited JSON-RPC over stdin/stdout using native macOS
// Accessibility (AXUIElement), CoreGraphics window listing, and screencapture.
//
// Build: swiftc -O helpers/macos/main.swift -o bin/tenrein-gui-helper

import AppKit
import ApplicationServices
import CoreGraphics
import Foundation

struct Request: Decodable {
    let id: Int64
    let method: String
    let params: Params?
}

struct Params: Decodable {
    let window_id: String?
    let pid: Int32?
}

struct Bounds: Encodable {
    let x: Int
    let y: Int
    let w: Int
    let h: Int
}

struct WindowInfo: Encodable {
    let window_id: String
    let pid: Int32
    let process: String
    let app_id: String
    let title: String
    let bounds: Bounds
}

struct PermissionsResult: Encodable {
    let os: String
    let accessibility: Bool
    let screen_recording: Bool
    let notes: [String]
}

struct AXTextResult: Encodable {
    let text: String
    let elements: Int
}

struct ScreenshotResult: Encodable {
    let mime: String
    let data_base64: String
    let width: Int
    let height: Int
}

struct Response<T: Encodable>: Encodable {
    let id: Int64
    let result: T?
    let error: String?
}

func emit<T: Encodable>(id: Int64, result: T) {
    let resp = Response(id: id, result: result, error: nil)
    if let data = try? JSONEncoder().encode(resp), var line = String(data: data, encoding: .utf8) {
        line.append("\n")
        FileHandle.standardOutput.write(Data(line.utf8))
    }
}

func emitError(id: Int64, message: String) {
    let resp = Response<String>(id: id, result: nil, error: message)
    if let data = try? JSONEncoder().encode(resp), var line = String(data: data, encoding: .utf8) {
        line.append("\n")
        FileHandle.standardOutput.write(Data(line.utf8))
    }
}

func handlePermissions(id: Int64) {
    let ax = AXIsProcessTrusted()
    let sc = CGPreflightScreenCaptureAccess()
    var notes: [String] = []
    if !ax {
        notes.append("Grant Accessibility permission in System Settings -> Privacy & Security -> Accessibility.")
    }
    if !sc {
        notes.append("Grant Screen Recording permission in System Settings -> Privacy & Security -> Screen & System Audio Recording.")
    }
    emit(id: id, result: PermissionsResult(os: "darwin", accessibility: ax, screen_recording: sc, notes: notes))
}

func handleListWindows(id: Int64) {
    let options: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
    guard let list = CGWindowListCopyWindowInfo(options, kCGNullWindowID) as? [[String: Any]] else {
        emit(id: id, result: [WindowInfo]())
        return
    }
    var appCache: [Int32: (String, String)] = [:]
    var out: [WindowInfo] = []

    for w in list {
        let layer = (w[kCGWindowLayer as String] as? Int) ?? 0
        if layer != 0 { continue }
        guard let wid = w[kCGWindowNumber as String] as? Int,
              let pid = w[kCGWindowOwnerPID as String] as? Int32 else { continue }
        let owner = (w[kCGWindowOwnerName as String] as? String) ?? ""
        let title = (w[kCGWindowName as String] as? String) ?? ""
        let bdict = w[kCGWindowBounds as String] as? [String: Any]
        let x = Int((bdict?["X"] as? Double) ?? 0)
        let y = Int((bdict?["Y"] as? Double) ?? 0)
        let width = Int((bdict?["Width"] as? Double) ?? 0)
        let height = Int((bdict?["Height"] as? Double) ?? 0)
        if width < 80 || height < 80 { continue }

        let (procName, bundleID): (String, String)
        if let cached = appCache[pid] {
            (procName, bundleID) = cached
        } else {
            let app = NSRunningApplication(processIdentifier: pid)
            let p = app?.localizedName ?? owner
            let b = app?.bundleIdentifier ?? ""
            appCache[pid] = (p, b)
            (procName, bundleID) = (p, b)
        }
        out.append(WindowInfo(
            window_id: String(wid),
            pid: pid,
            process: procName,
            app_id: bundleID,
            title: title,
            bounds: Bounds(x: x, y: y, w: width, h: height)
        ))
    }
    emit(id: id, result: out)
}

func axStringAttr(_ el: AXUIElement, _ attr: String) -> String? {
    var val: CFTypeRef?
    let err = AXUIElementCopyAttributeValue(el, attr as CFString, &val)
    guard err == .success, let v = val else { return nil }
    if let s = v as? String {
        let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }
    return nil
}

func walkAX(_ el: AXUIElement, depth: Int, maxDepth: Int, maxNodes: Int, lines: inout [String], count: inout Int) {
    if depth > maxDepth || count >= maxNodes { return }
    count += 1

    for attr in [kAXTitleAttribute, kAXValueAttribute, kAXDescriptionAttribute] {
        if let s = axStringAttr(el, attr) {
            if s.count <= 400 && (lines.last != s) {
                lines.append(s)
            }
        }
    }

    var childrenVal: CFTypeRef?
    if AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &childrenVal) == .success,
       let children = childrenVal as? [AXUIElement] {
        for child in children {
            if count >= maxNodes { break }
            walkAX(child, depth: depth + 1, maxDepth: maxDepth, maxNodes: maxNodes, lines: &lines, count: &count)
        }
    }
}

func handleAXText(id: Int64, params: Params?) {
    guard AXIsProcessTrusted() else {
        emitError(id: id, message: "macOS Accessibility permission not granted")
        return
    }
    guard let pid = params?.pid, pid > 0 else {
        emitError(id: id, message: "pid is required")
        return
    }
    let appEl = AXUIElementCreateApplication(pid)
    var lines: [String] = []
    var count = 0
    var winVal: CFTypeRef?
    if AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute as CFString, &winVal) == .success,
       let winEl = winVal {
        walkAX(winEl as! AXUIElement, depth: 0, maxDepth: 14, maxNodes: 800, lines: &lines, count: &count)
    } else if AXUIElementCopyAttributeValue(appEl, kAXWindowsAttribute as CFString, &winVal) == .success,
              let wins = winVal as? [AXUIElement], let first = wins.first {
        walkAX(first, depth: 0, maxDepth: 14, maxNodes: 800, lines: &lines, count: &count)
    }
    emit(id: id, result: AXTextResult(text: lines.joined(separator: "\n"), elements: count))
}

func handleScreenshot(id: Int64, params: Params?) {
    guard CGPreflightScreenCaptureAccess() else {
        emitError(id: id, message: "macOS Screen Recording permission not granted")
        return
    }
    guard let wid = params?.window_id, !wid.isEmpty else {
        emitError(id: id, message: "window_id is required")
        return
    }
    let tmp = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("tenrein-cap-\(UUID().uuidString).png")
    defer { try? FileManager.default.removeItem(at: tmp) }

    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/usr/sbin/screencapture")
    proc.arguments = ["-l", wid, "-x", "-o", tmp.path]
    do {
        try proc.run()
        proc.waitUntilExit()
        guard proc.terminationStatus == 0 else {
            emitError(id: id, message: "screencapture failed (exit \(proc.terminationStatus))")
            return
        }
        let data = try Data(contentsOf: tmp)
        var w = 0, h = 0
        if let img = NSImage(data: data) {
            w = Int(img.size.width)
            h = Int(img.size.height)
        }
        emit(id: id, result: ScreenshotResult(mime: "image/png", data_base64: data.base64EncodedString(), width: w, height: h))
    } catch {
        emitError(id: id, message: "screenshot error: \(error.localizedDescription)")
    }
}

// Main stdio JSON-lines loop.
while let line = readLine(strippingNewline: true) {
    let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty { continue }
    guard let data = trimmed.data(using: .utf8),
          let req = try? JSONDecoder().decode(Request.self, from: data) else {
        emitError(id: 0, message: "invalid json request")
        continue
    }
    switch req.method {
    case "permissions":
        handlePermissions(id: req.id)
    case "list_windows":
        handleListWindows(id: req.id)
    case "ax_text":
        handleAXText(id: req.id, params: req.params)
    case "screenshot":
        handleScreenshot(id: req.id, params: req.params)
    default:
        emitError(id: req.id, message: "unknown method \(req.method)")
    }
}
