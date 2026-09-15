import Foundation
import Observation

/// The tracker's state: today's plans and ticks, the context, the diary, the shelf.
@Observable
@MainActor
final class CareModel {
    let api: API
    let todayKey = today()

    var tab = "morning"
    private(set) var routines: [String: Routine] = [:]
    private(set) var routineLoading = true
    private(set) var checks: [Check] = []
    private(set) var context: SkinContext?
    private(set) var streak: Streak?
    private(set) var entries: [SkinEntry] = []
    private(set) var timeline: [TimelineItem] = []
    private(set) var challenges: [Challenge] = []
    private(set) var lifecycle: [LifecycleDue] = []
    private(set) var purchases: [Purchase] = []
    private(set) var busy = false
    var error = ""

    init(api: API) {
        self.api = api
        Task { [self] in await load() }
    }

    func load(lat: Double? = nil, lon: Double? = nil) async {
        await api.event("app_open", screen: "tracker")
        if let c = try? await api.context(lat: lat, lon: lon) { context = c }
        if let c = try? await api.checks(day: todayKey) { checks = c }
        if let s = try? await api.streak() { streak = s }
        if let e = try? await api.entries() { entries = e }
        if let t = try? await api.timeline() { timeline = t }
        if let c = try? await api.challenges() { challenges = c }
        if let l = try? await api.lifecycle() { lifecycle = l }
        if let p = try? await api.purchases() { purchases = p }
        await loadRoutine("morning")
        await loadRoutine("evening")
        routineLoading = false
    }

    private func loadRoutine(_ t: String) async {
        if let r = try? await (t == "makeup" ? api.makeup() : api.routine(t)) { routines[t] = r }
    }

    func selectTab(_ t: String) {
        tab = t
        if t == "makeup", routines["makeup"] == nil { Task { [self] in await loadRoutine("makeup") } }
    }

    func rebuild() {
        guard tab != "makeup" else { return }
        Task { [self] in
            busy = true
            defer { busy = false }
            do { routines[tab] = try await api.rebuildRoutine(tab) }
            catch { self.error = (error as? APIError)?.message ?? "Не удалось собрать" }
        }
    }

    func check(_ stepNo: Int, _ done: Bool) {
        let next = Check(day: todayKey, timeOfDay: tab, stepNo: stepNo, done: done)
        checks.removeAll { $0.timeOfDay == tab && $0.stepNo == stepNo }
        checks.append(next)
        Task { [self] in
            do {
                _ = try await api.setCheck(next)
                if let s = try? await api.streak() { streak = s }
            } catch {
                checks.removeAll { $0.timeOfDay == tab && $0.stepNo == stepNo }
            }
        }
    }

    func toggleFlag(_ key: String) {
        let on = context?.rhythm?.today.contains(key) ?? false
        Task { [self] in if let c = try? await api.setDayFlag(key, on: !on) { context = c } }
    }

    func saveEntry(_ e: SkinEntry, flags: Set<String>) async {
        busy = true
        defer { busy = false }
        do {
            _ = try await api.saveEntry(e, flags: flags)
            if let list = try? await api.entries() { entries = list }
            if let s = try? await api.streak() { streak = s }
        } catch {
            self.error = (error as? APIError)?.message ?? "Не удалось сохранить"
        }
    }

    func deleteEntry(_ date: String) {
        Task { [self] in
            try? await api.deleteEntry(date)
            entries.removeAll { $0.date == date }
        }
    }

    func reloadPurchases() {
        Task { [self] in if let p = try? await api.purchases() { purchases = p } }
    }

    func join(_ id: Int64) {
        Task { [self] in if let c = try? await api.joinChallenge(id) { challenges = c } }
    }
}
