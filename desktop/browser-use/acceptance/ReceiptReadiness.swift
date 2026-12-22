import AppKit

// The real picker snapshots WindowServer once. AppKit visibility alone can
// precede that listing, and another window can have the same title.
func receiptListed(_ rows: [[String: Any]], pid: pid_t, number: Int, title: String) -> Bool {
    guard number > 0 else { return false }
    return rows.contains { row in
        guard (row[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value == pid,
              (row[kCGWindowNumber as String] as? NSNumber)?.intValue == number,
              (row[kCGWindowLayer as String] as? NSNumber)?.intValue == 0,
              (row[kCGWindowIsOnscreen as String] as? Bool) == true,
              (row[kCGWindowName as String] as? String) == title,
              let bounds = row[kCGWindowBounds as String] as? NSDictionary,
              let frame = CGRect(dictionaryRepresentation: bounds) else { return false }
        return frame.width > 1 && frame.height > 1
    }
}
