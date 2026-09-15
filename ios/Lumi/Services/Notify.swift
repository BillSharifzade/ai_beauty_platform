import BackgroundTasks
import Foundation
import UserNotifications

/// The notification centre, polled: `/me/notifications` every quarter hour
/// or so while the app is in the background, unread ones shown as local
/// notifications once each.
enum Notify {
    static let taskId = "app.lumi.ios.notify"
    private static let shownKey = "shownNotifications"

    static func requestPermission() async {
        _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge])
    }

    static func register() {
        _ = BGTaskScheduler.shared.register(forTaskWithIdentifier: taskId, using: nil) { task in
            guard let refresh = task as? BGAppRefreshTask else { task.setTaskCompleted(success: false); return }
            handle(refresh)
        }
    }

    static func schedule() {
        let request = BGAppRefreshTaskRequest(identifier: taskId)
        request.earliestBeginDate = Date(timeIntervalSinceNow: 15 * 60)
        try? BGTaskScheduler.shared.submit(request)
    }

    private static func handle(_ task: BGAppRefreshTask) {
        schedule()
        let job = Task {
            await poll()
            task.setTaskCompleted(success: true)
        }
        task.expirationHandler = { job.cancel() }
    }

    /// Reads the centre and shows what is new. Also called when the app
    /// comes to the foreground.
    static func poll() async {
        guard let token = Keychain.get("token") else { return }
        let api = API()
        api.token = { token }
        guard let items = try? await api.notifications() else { return }
        var shown = Set(UserDefaults.standard.stringArray(forKey: shownKey) ?? [])
        for n in items where n.readAt == nil && !shown.contains(String(n.id)) {
            let content = UNMutableNotificationContent()
            content.title = n.title
            content.body = n.body
            content.sound = .default
            try? await UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: "hb-\(n.id)", content: content, trigger: nil))
            shown.insert(String(n.id))
        }
        UserDefaults.standard.set(Array(shown.suffix(300)), forKey: shownKey)
    }
}
