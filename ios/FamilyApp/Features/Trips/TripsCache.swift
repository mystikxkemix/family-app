import Foundation

/// The last answers of the trips routes, to read a trip without network (in a
/// plane, abroad). Files are readable only after the first unlock of the phone,
/// not backed up, and removed on logout.
enum TripsCache {
    static let listKey = "list"
    static let membersKey = "members"

    private static var folder: URL {
        URL.applicationSupportDirectory.appending(path: "trips-cache", directoryHint: .isDirectory)
    }

    private static func file(_ key: String) -> URL {
        folder.appending(path: "\(key).json")
    }

    static func write(_ data: Data, key: String) {
        var directory = folder
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? directory.setResourceValues(values)
        try? data.write(to: file(key), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    /// The saved answer and when it was saved.
    static func read(_ key: String) -> (data: Data, date: Date)? {
        let url = file(key)
        guard let data = try? Data(contentsOf: url),
              let date = (try? url.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate
        else { return nil }
        return (data, date)
    }

    static func remove(_ key: String) {
        try? FileManager.default.removeItem(at: file(key))
    }

    static func clear() {
        try? FileManager.default.removeItem(at: folder)
    }
}
