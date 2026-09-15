import Foundation
import Observation

@Observable
@MainActor
final class ProfileModel {
    let api: API
    private(set) var profile: SkinProfile?
    private(set) var client: Client360?
    private(set) var family: [FamilyMember] = []
    private(set) var notifications: [AppNotification] = []
    private(set) var busy = false
    private(set) var saved = false
    var error = ""

    init(api: API) {
        self.api = api
        Task { [self] in await load() }
    }

    func load() async {
        profile = (try? await api.profile()) ?? SkinProfile()
        if let c = try? await api.profile360() { client = c }
        if let f = try? await api.family() { family = f }
        if let n = try? await api.notifications() { notifications = n }
    }

    func save(_ p: SkinProfile) async {
        busy = true; saved = false
        defer { busy = false }
        do { profile = try await api.saveProfile(p); saved = true }
        catch { self.error = (error as? APIError)?.message ?? "Не удалось сохранить" }
    }

    func saveFamily(_ m: FamilyMember) async -> Bool {
        busy = true
        defer { busy = false }
        do {
            _ = try await api.saveFamily(m)
            family = try await api.family()
            return true
        } catch {
            self.error = (error as? APIError)?.message ?? "Ошибка"
            return false
        }
    }

    func deleteFamily(_ id: Int) {
        Task { [self] in
            try? await api.deleteFamily(id)
            family.removeAll { $0.id == id }
        }
    }

    func setMemory(_ on: Bool) {
        Task { [self] in
            try? await api.setMemory(on)
            if let c = try? await api.profile360() { client = c }
        }
    }

    func deleteNote(_ id: Int64) {
        Task { [self] in
            try? await api.deleteNote(id)
            if let c = try? await api.profile360() { client = c }
        }
    }

    func markRead(_ id: Int64) {
        Task { [self] in
            try? await api.markNotification(id)
            if let i = notifications.firstIndex(where: { $0.id == id }) { notifications[i].readAt = "now" }
        }
    }
}
