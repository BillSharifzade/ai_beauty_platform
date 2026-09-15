import UIKit

/// Registers the background refresh that polls the notification centre:
/// no push service yet, and a check every fifteen minutes or so costs
/// nothing a person notices. Registration must happen before launch ends,
/// which is why it lives here and not in a view.
final class AppDelegate: NSObject, UIApplicationDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        Notify.register()
        return true
    }

    func applicationDidEnterBackground(_ application: UIApplication) {
        Notify.schedule()
    }
}
