import AppKit
import Foundation

let source = FileHandle.standardInput.readDataToEndOfFile()
guard let number = String(data: source, encoding: .utf8),
      number.range(of: #"^YH-[0-9A-F]{12}$"#, options: .regularExpression) != nil,
      let bitmap = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: 960,
        pixelsHigh: 160,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
      ),
      let graphics = NSGraphicsContext(bitmapImageRep: bitmap) else { exit(1) }

NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = graphics
NSColor.white.setFill()
NSBezierPath(rect: NSRect(x: 0, y: 0, width: 960, height: 160)).fill()
(number as NSString).draw(
  at: NSPoint(x: 32, y: 44),
  withAttributes: [
    .foregroundColor: NSColor.black,
    .font: NSFont.monospacedSystemFont(ofSize: 64, weight: .medium),
  ]
)
NSGraphicsContext.restoreGraphicsState()

guard let image = bitmap.representation(using: .png, properties: [:]) else { exit(2) }
FileHandle.standardOutput.write(image)
