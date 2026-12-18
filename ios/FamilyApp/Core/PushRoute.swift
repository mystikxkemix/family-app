import Foundation
import Observation

/// Where a tapped push notification leads. Built from the `Data` the API puts
/// in the payload (`kind`, `projectId`, `taskId`). An unknown kind gives nil:
/// the tap then only reloads the data, as before.
enum PushRoute: Equatable, Sendable {
    /// A project, then the edit sheet of one of its tasks.
    case task(projectID: String, taskID: String)
    /// A project (a batch of assigned tasks).
    case project(projectID: String)

    init?(userInfo: [AnyHashable: Any]) {
        guard let kind = userInfo["kind"] as? String,
              let projectID = userInfo["projectId"] as? String, !projectID.isEmpty else { return nil }
        switch kind {
        case "task":
            guard let taskID = userInfo["taskId"] as? String, !taskID.isEmpty else {
                self = .project(projectID: projectID)
                return
            }
            self = .task(projectID: projectID, taskID: taskID)
        case "project":
            self = .project(projectID: projectID)
        default:
            return nil
        }
    }

    var projectID: String {
        switch self {
        case .task(let projectID, _), .project(let projectID): projectID
        }
    }
}

/// Holds the route of the last tapped push until the screens used it. It
/// survives a cold start: the tap arrives before the user interface exists.
@MainActor
@Observable
final class PushRouter {
    static let shared = PushRouter()

    /// Set by the tap; the screens clear it once they have opened the target.
    var pending: PushRoute?
}
