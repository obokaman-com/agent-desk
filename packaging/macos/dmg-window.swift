// Draws what is seen of the DMG: swift dmg-window.swift <folder of the mascot> <version> <window.tiff> <volume.iconset>
// What is behind its icons, of 640x400 points, once and at twice the size, with the places that dmg-window.applescript gives to them; and the icon
// of the volume, which is that of the app with the mascot in a box.
import Cocoa

let given = CommandLine.arguments
func picture(_ name: String) throws -> String { try String(contentsOfFile: "\(given[1])/\(name).svg", encoding: .utf8) }
let (wave, idle) = (try picture("wave"), try picture("idle"))
let size = NSSize(width: 640, height: 400)
let iconsAt = [CGPoint(x: 172, y: 206), CGPoint(x: 468, y: 206)] // from the top, as the Finder counts
let well = NSSize(width: 176, height: 188)

func color(_ hex: Int, _ alpha: CGFloat = 1) -> NSColor {
  NSColor(srgbRed: CGFloat(hex >> 16) / 255, green: CGFloat(hex >> 8 & 255) / 255, blue: CGFloat(hex & 255) / 255, alpha: alpha)
}
func mix(_ a: Int, _ b: Int, _ t: CGFloat) -> NSColor { color(a).blended(withFraction: min(1, max(0, t)), of: color(b))! }

func light(_ at: CGPoint, _ radius: CGFloat, _ c: NSColor) {
  NSGradient(starting: c, ending: c.withAlphaComponent(0))!.draw(fromCenter: at, radius: 0, toCenter: at, radius: radius, options: [])
}

func write(_ text: String, _ font: NSFont, _ c: NSColor, _ at: CGPoint, kern: CGFloat = 0) {
  (text as NSString).draw(at: at, withAttributes: [.font: font, .foregroundColor: c, .kern: kern])
}
func width(_ text: String, _ font: NSFont, kern: CGFloat = 0) -> CGFloat { (text as NSString).size(withAttributes: [.font: font, .kern: kern]).width }

// The first frame of a picture of the mascot, in squares of that side, with its canvas of 32x24 from that corner.
func drawMascot(_ mascot: String, _ corner: CGPoint, _ side: CGFloat) {
  let frame = mascot.components(separatedBy: "<g ")[1].components(separatedBy: "</g>")[0]
  for path in frame.matches(of: #/<path fill="#([0-9a-f]{6})" d="([^"]+)"/#) {
    color(Int(path.1, radix: 16)!).setFill()
    for m in path.2.matches(of: #/M(\d+) (\d+)h(\d+)v(\d+)/#) {
      let (x, y, w, h) = (CGFloat(Int(m.1)!), CGFloat(Int(m.2)!), CGFloat(Int(m.3)!), CGFloat(Int(m.4)!))
      NSRect(x: corner.x + x * side, y: corner.y + y * side, width: w * side, height: h * side).fill()
    }
  }
}

func drawWindow() {
  let all = NSRect(origin: .zero, size: size)
  NSGradient(colors: [color(0x13131f), color(0x0c0c13), color(0x07080d)])!.draw(in: all, angle: 90)
  // The light of the board, which falls from the top edge.
  light(CGPoint(x: 300, y: -70), 400, color(0x7a54e0, 0.42))
  light(CGPoint(x: 670, y: -20), 330, color(0x3f78f2, 0.36))

  // Far away, some squares of the size of the mascot's. The same ones each time.
  var seed: UInt64 = 7
  func next(_ below: Int) -> Int { seed = seed &* 6364136223846793005 &+ 1442695040888963407; return Int((seed >> 33) % UInt64(below)) }
  for _ in 0 ..< 110 {
    color(0xc9b3ff, CGFloat(4 + next(16)) / 100).setFill()
    NSRect(x: next(320) * 2, y: next(200) * 2, width: 2, height: 2).fill()
  }

  for at in iconsAt {
    let box = NSRect(x: at.x - well.width / 2, y: at.y - 82, width: well.width, height: well.height)
    NSGradient(starting: color(0xffffff, 0.10), ending: color(0xffffff, 0.045))!.draw(in: NSBezierPath(roundedRect: box, xRadius: 20, yRadius: 20), angle: 90)
    color(0xffffff, 0.13).setStroke()
    let edge = NSBezierPath(roundedRect: box.insetBy(dx: 0.5, dy: 0.5), xRadius: 19.5, yRadius: 19.5)
    edge.lineWidth = 1
    edge.stroke()
    // The Finder writes the names in black or in white, as the Mac is in light or in dark: over this, both are read.
    color(0x74739c).setFill()
    NSBezierPath(roundedRect: NSRect(x: at.x - 58, y: at.y + 69, width: 116, height: 24), xRadius: 12, yRadius: 12).fill()
  }

  // The way, in squares that gather into an arrow.
  let side: CGFloat = 4, from: CGFloat = 276, y = iconsAt[0].y - 2
  func square(_ i: Int, _ j: Int, _ alpha: CGFloat) {
    mix(0xab83ff, 0x4177fd, CGFloat(i) / 21).withAlphaComponent(alpha).setFill()
    NSRect(x: from + CGFloat(i) * side, y: y + CGFloat(j) * side, width: side, height: side).fill()
  }
  for i in [0, 3, 6, 8] { for j in 0 ... 1 { square(i, j, 0.35 + CGFloat(i) * 0.06) } }
  for i in 10 ... 20 { for j in 0 ... 1 { square(i, j, 1) } }
  for k in 0 ... 4 { for i in (19 - k) ... (20 - k) { square(i, -1 - k, 1); square(i, 2 + k, 1) } }
  square(21, 0, 1); square(21, 1, 1)

  // Standing on the edge of the second one: its feet are on the row 23.
  drawMascot(wave, CGPoint(x: iconsAt[1].x - 8, y: iconsAt[1].y - 82 - 23 * 3), 3)

  let name = NSFont.systemFont(ofSize: 25, weight: .bold), small = NSFont.monospacedSystemFont(ofSize: 11, weight: .medium), said = NSFont.systemFont(ofSize: 13)
  let x: CGFloat = 84
  write("Agent Desk", name, color(0xf3f3f6), CGPoint(x: x, y: 40), kern: -0.4)
  write(given[2], small, color(0x9697a5), CGPoint(x: x + width("Agent Desk", name, kern: -0.4) + 9, y: 54))
  write("Issues in, pull requests out.", said, color(0xb9bac4), CGPoint(x: 85, y: 72))

  let how = "Drag Agent Desk to Applications, and open it from there"
  write(how, said, color(0xb9bac4), CGPoint(x: (size.width - width(how, said)) / 2, y: 345))
}

// In a square of 512, of which the body takes 80%, as in the icon of the app (scripts/make-icons.ts).
func drawVolume() {
  let body = NSBezierPath(roundedRect: NSRect(x: 51, y: 51, width: 410, height: 410), xRadius: 92, yRadius: 92)
  NSGradient(starting: color(0x2b2d55), ending: color(0x0c0c13))!.draw(in: body, angle: 90)
  // The box, seen by its corner: each two squares to the side are one down. x goes from its middle, and y from its corners of the sides.
  let side: CGFloat = 12, top: CGFloat = 222
  func column(_ x: Int, _ y: Int, _ h: Int, _ hex: Int) {
    color(hex).setFill()
    NSRect(x: 256 + CGFloat(x) * side, y: top + CGFloat(y) * side, width: side, height: CGFloat(h) * side).fill()
  }
  // How far down its near edge is there; the far one is as much up.
  func edge(_ x: Int) -> Int { (12 - (x < 0 ? -x - 1 : x)) / 2 }
  for x in -12 ..< 12 { column(x, -edge(x), 2 * edge(x), 0x3a2d6e) } // the inside
  for x in 0 ..< 12 { column(x + 2, -edge(x) - 3, 3, 0x8f68e6); column(-x - 3, -edge(x) - 3, 3, 0xab83ff) } // the flaps behind
  drawMascot(idle, CGPoint(x: 256 - 16 * side, y: top - 17 * side), side)
  for x in -12 ..< 0 { column(x, edge(x), 9, 0xa57cf5) }
  for x in 0 ..< 12 { column(x, edge(x), 9, 0x7a55cf) }
  for x in -12 ..< 0 { column(x - 2, edge(x) + 1, 3, 0xd6c6ff) } // those before
  for x in 0 ..< 12 { column(x + 2, edge(x) + 1, 3, 0xb698f7) }
}

// Something drawn from its top left corner, with so many pixels for each point.
func pixels(_ size: NSSize, _ scale: CGFloat, _ draw: () -> Void) -> NSBitmapImageRep {
  let all = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size.width * scale), pixelsHigh: Int(size.height * scale), bitsPerSample: 8,
    samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!.retagging(with: .sRGB)!
  let to = NSGraphicsContext(bitmapImageRep: all)!.cgContext
  to.translateBy(x: 0, y: size.height * scale)
  to.scaleBy(x: scale, y: -scale)
  NSGraphicsContext.current = NSGraphicsContext(cgContext: to, flipped: true)
  draw()
  all.size = size
  return all
}

let window = NSImage(size: size)
for scale in [1, 2] as [CGFloat] { window.addRepresentation(pixels(size, scale, drawWindow)) }
try window.tiffRepresentation(using: .lzw, factor: 0)!.write(to: URL(fileURLWithPath: given[3]))

let icons = URL(fileURLWithPath: given[4])
try FileManager.default.createDirectory(at: icons, withIntermediateDirectories: true)
for points in [16, 32, 128, 256, 512] {
  for (times, end) in [(1, ""), (2, "@2x")] {
    let icon = pixels(NSSize(width: 512, height: 512), CGFloat(points * times) / 512, drawVolume)
    try icon.representation(using: .png, properties: [:])!.write(to: icons.appending(path: "icon_\(points)x\(points)\(end).png"))
  }
}
