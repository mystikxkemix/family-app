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

    /// Everything saved for one trip: its detail, weather and files.
    static func removeTrip(_ tripId: String) {
        remove(tripId)
        remove(weatherKey(tripId))
        removeFiles(tripId)
    }

    static func weatherKey(_ tripId: String) -> String { "weather-\(tripId)" }

    // MARK: PDF files, one folder per trip

    private static var filesFolder: URL {
        folder.appending(path: "files", directoryHint: .isDirectory)
    }

    private static func filesFolder(_ tripId: String) -> URL {
        filesFolder.appending(path: tripId, directoryHint: .isDirectory)
    }

    private static func pdf(_ tripId: String, _ fileId: String) -> URL {
        filesFolder(tripId).appending(path: "\(fileId).pdf")
    }

    static func readFile(_ tripId: String, _ fileId: String) -> Data? {
        try? Data(contentsOf: pdf(tripId, fileId))
    }

    static func hasFile(_ tripId: String, _ fileId: String) -> Bool {
        FileManager.default.fileExists(atPath: pdf(tripId, fileId).path)
    }

    static func writeFile(_ data: Data, tripId: String, fileId: String) {
        var directory = folder
        try? FileManager.default.createDirectory(at: filesFolder(tripId), withIntermediateDirectories: true)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? directory.setResourceValues(values)
        try? data.write(to: pdf(tripId, fileId), options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
    }

    /// Bytes used by all the saved files.
    static func filesSize() -> Int {
        guard let all = FileManager.default.enumerator(at: filesFolder, includingPropertiesForKeys: [.fileSizeKey]) else { return 0 }
        var total = 0
        for case let url as URL in all where url.pathExtension == "pdf" {
            total += (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0
        }
        return total
    }

    static func removeFiles(_ tripId: String) {
        try? FileManager.default.removeItem(at: filesFolder(tripId))
    }

    /// Removes the saved files of a trip that no longer has them.
    static func pruneFiles(_ tripId: String, keep fileIds: Set<String>) {
        let url = filesFolder(tripId)
        for name in (try? FileManager.default.contentsOfDirectory(atPath: url.path)) ?? []
        where !fileIds.contains((name as NSString).deletingPathExtension) {
            try? FileManager.default.removeItem(at: url.appending(path: name))
        }
    }

    /// Removes the files of the trips not in the list.
    static func pruneFileTrips(keep tripIds: Set<String>) {
        for name in (try? FileManager.default.contentsOfDirectory(atPath: filesFolder.path)) ?? [] where !tripIds.contains(name) {
            removeFiles(name)
        }
    }

    static func clear() {
        try? FileManager.default.removeItem(at: folder)
    }
}
