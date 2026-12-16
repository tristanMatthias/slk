// slk-notify is the executable of slk.app, a tiny app that exists so
// notifications come from slk, with its icon, and a click comes back to slk.
//
// Posting:  slk-notify --title T [--subtitle S] [--body B] [--group G]
//                      [--link L] [--socket PATH] [--app BUNDLE-ID]
// Clicked:  macOS launches the app with no arguments and hands it the
//           response: it tells slk over the socket which message it was,
//           and brings the terminal forward.
import Cocoa
import UserNotifications

final class Notifier: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
    let args: [String: String]

    init(args: [String: String]) { self.args = args }

    func applicationDidFinishLaunching(_ note: Notification) {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        guard let title = args["title"] else {
            // Launched for a click: the response arrives in a moment.
            DispatchQueue.main.asyncAfter(deadline: .now() + 10) { NSApp.terminate(nil) }
            return
        }
        center.requestAuthorization(options: [.alert, .sound]) { ok, err in
            guard ok else {
                fputs("slk-notify: notifications aren't allowed: \(err?.localizedDescription ?? "denied in System Settings")\n", stderr)
                exit(2)
            }
            let c = UNMutableNotificationContent()
            c.title = title
            c.subtitle = self.args["subtitle"] ?? ""
            c.body = self.args["body"] ?? ""
            c.sound = .default
            c.threadIdentifier = self.args["group"] ?? "slk"
            c.userInfo = ["link": self.args["link"] ?? "", "socket": self.args["socket"] ?? "", "app": self.args["app"] ?? ""]
            let req = UNNotificationRequest(identifier: UUID().uuidString, content: c, trigger: nil)
            center.add(req) { err in
                if let err { fputs("slk-notify: \(err.localizedDescription)\n", stderr) }
                exit(err == nil ? 0 : 1)
            }
        }
    }

    // Shown even though this app is, technically, in front.
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        done([.banner, .list, .sound])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler done: @escaping () -> Void) {
        let info = response.notification.request.content.userInfo
        let link = info["link"] as? String ?? ""
        if let path = info["socket"] as? String, !path.isEmpty {
            tell(path, "open " + link + "\n")
        }
        if let app = info["app"] as? String, !app.isEmpty,
           let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: app) {
            NSWorkspace.shared.openApplication(at: url, configuration: NSWorkspace.OpenConfiguration()) { _, _ in
                DispatchQueue.main.async { done(); NSApp.terminate(nil) }
            }
            return
        }
        done()
        NSApp.terminate(nil)
    }
}

// tell writes line to the unix socket at path; slk listens there while it runs.
func tell(_ path: String, _ line: String) {
    let fd = socket(AF_UNIX, SOCK_STREAM, 0)
    guard fd >= 0 else { return }
    defer { close(fd) }
    var addr = sockaddr_un()
    addr.sun_family = sa_family_t(AF_UNIX)
    let bytes = Array(path.utf8)
    guard bytes.count < MemoryLayout.size(ofValue: addr.sun_path) else { return }
    withUnsafeMutableBytes(of: &addr.sun_path) { buf in
        for (i, b) in bytes.enumerated() { buf[i] = b }
    }
    let ok = withUnsafePointer(to: &addr) {
        $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
            connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) == 0
        }
    }
    if ok { _ = line.withCString { write(fd, $0, strlen($0)) } }
}

var args: [String: String] = [:]
var it = CommandLine.arguments.dropFirst().makeIterator()
while let k = it.next() {
    if k.hasPrefix("--"), let v = it.next() { args[String(k.dropFirst(2))] = v }
}
let app = NSApplication.shared
let notifier = Notifier(args: args)
app.delegate = notifier
app.setActivationPolicy(.accessory)
app.run()
