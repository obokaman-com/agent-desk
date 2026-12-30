// The program of “Agent Desk.app”. A double click starts the engine and opens the board. agent-desk://start, the Start of the page, only starts it:
// the URL is compared whole and never gets to a shell. `launcher notify <title> <text> <key>` is how the engine shows a notice with the icon of the
// app, and a click on it opens the board on what has that key. It fails if he does not let it.
import AppKit
import UserNotifications

final class Launcher: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate {
  private var busy = 0

  func applicationWillFinishLaunching(_: Notification) { UNUserNotificationCenter.current().delegate = self }

  func applicationDidFinishLaunching(_ note: Notification) {
    // After a click on a notice, or with a URL, it is macOS that says what for.
    if note.userInfo?[NSApplication.launchIsDefaultUserInfoKey] as? Bool ?? true { open() }
    leave(after: 10)
  }

  func applicationShouldHandleReopen(_: NSApplication, hasVisibleWindows _: Bool) -> Bool {
    open()
    return false
  }

  func application(_: NSApplication, open urls: [URL]) {
    if urls.contains(where: { $0.absoluteString == "agent-desk://start" }) { start([]) }
  }

  func userNotificationCenter(_: UNUserNotificationCenter, didReceive click: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void) {
    if click.actionIdentifier == UNNotificationDefaultActionIdentifier {
      start(["open", click.notification.request.content.userInfo["key"] as? String ?? ""])
    }
    done()
  }

  private func open() {
    start(["open"])
    // Here he knows who asks. It answers at once if he has already said.
    busy += 1
    var asked = true
    let end = { if asked { asked = false; self.busy -= 1; self.leave(after: 2) } }
    UNUserNotificationCenter.current().requestAuthorization(options: [.alert]) { _, _ in DispatchQueue.main.async(execute: end) }
    DispatchQueue.main.asyncAfter(deadline: .now() + 60, execute: end)
  }

  private func start(_ how: [String]) {
    busy += 1
    let script = Bundle.main.path(forResource: "start", ofType: "sh")!
    DispatchQueue.global().async {
      let sh = Process(), said = Pipe()
      sh.executableURL = URL(fileURLWithPath: "/bin/sh")
      sh.arguments = [script] + how
      sh.standardInput = FileHandle.nullDevice
      sh.standardOutput = said
      sh.standardError = said
      var words = "", failed = true
      do {
        try sh.run()
        words = String(decoding: said.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        sh.waitUntilExit()
        failed = sh.terminationStatus != 0
      } catch { words = error.localizedDescription }
      DispatchQueue.main.async {
        if failed, !how.isEmpty { self.tell(words) }
        self.busy -= 1
        self.leave(after: 2)
      }
    }
  }

  private func tell(_ words: String) {
    let alert = NSAlert()
    alert.alertStyle = .warning
    alert.messageText = "Agent Desk"
    alert.informativeText = words
    NSApp.activate(ignoringOtherApps: true)
    let late = Timer(timeInterval: 300, repeats: false) { _ in NSApp.abortModal() }
    RunLoop.main.add(late, forMode: .modalPanel)
    alert.runModal()
    late.invalidate()
  }

  private func leave(after seconds: Double) {
    DispatchQueue.main.asyncAfter(deadline: .now() + seconds) { if self.busy == 0 { NSApp.terminate(nil) } }
  }
}

func notify(_ title: String, _ text: String, _ key: String) -> Never {
  let center = UNUserNotificationCenter.current()
  // It asks him if he has not said yet, and answers at once if he has.
  center.requestAuthorization(options: [.alert]) { allowed, _ in
    guard allowed else { exit(1) }
    let content = UNMutableNotificationContent()
    content.title = title
    content.body = text
    content.userInfo = ["key": key]
    // The one about the same thing makes way for it.
    center.add(UNNotificationRequest(identifier: key.isEmpty ? UUID().uuidString : key, content: content, trigger: nil)) { exit($0 == nil ? 0 : 1) }
  }
  sleep(60)
  exit(1)
}

let args = CommandLine.arguments
if args.count == 5, args[1] == "notify" { notify(args[2], args[3], args[4]) }
let launcher = Launcher()
NSApplication.shared.delegate = launcher
NSApp.setActivationPolicy(.accessory)
NSApp.run()
