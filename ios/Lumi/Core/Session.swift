import Foundation
import Observation

/// Who is signed in. The token is in the keychain; the name and phone in
/// UserDefaults, for the greeting and the drawer.
@Observable
@MainActor
final class Session {
    private(set) var token: String?
    private(set) var phone: String
    private(set) var name: String

    let api: API

    init() {
        let defaults = UserDefaults.standard
        token = Keychain.get("token")
        phone = defaults.string(forKey: "phone") ?? ""
        name = defaults.string(forKey: "name") ?? ""
        api = API()
        // Read from the keychain on every call rather than through self, so
        // the closure has no actor to hop to.
        api.token = { Keychain.get("token") }
    }

    var signedIn: Bool { token != nil }

    func signIn(_ response: AuthResponse) {
        Keychain.set(response.token, for: "token")
        token = response.token
        phone = response.user.phone
        name = response.user.name ?? ""
        UserDefaults.standard.set(phone, forKey: "phone")
        UserDefaults.standard.set(name, forKey: "name")
    }

    func signOut() {
        Keychain.delete("token")
        token = nil
        phone = ""
        name = ""
        UserDefaults.standard.removeObject(forKey: "phone")
        UserDefaults.standard.removeObject(forKey: "name")
    }
}
