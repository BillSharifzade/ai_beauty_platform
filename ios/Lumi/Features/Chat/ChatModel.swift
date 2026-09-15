import Foundation
import Observation
import UIKit

/*
 * The chat's state: the open conversation, its messages and basket, the
 * list of past conversations, the chips under an empty chat. One object for
 * the whole shell, so the basket accessory above the dock can read it.
 */
@Observable
@MainActor
final class ChatModel {
    let api: API

    private(set) var sessions: [SessionSummary] = []
    private(set) var sessionId: Int64?
    private(set) var title = ""
    private(set) var stage = ""
    private(set) var messages: [ChatMessage] = []
    private(set) var cart: Cart?
    private(set) var refinement: Refinement?
    private(set) var options: [String] = []
    private(set) var suggestions: [Suggestion] = []
    private(set) var recommendations: [Recommendation] = []
    private(set) var lifecycle: [LifecycleDue] = []
    private(set) var vision: VisionResult?
    private(set) var sending = false
    private(set) var busy = false
    private(set) var error = ""
    /// Stars for the products on screen, by product id; filled as cards appear.
    private(set) var ratings: [Int64: ReviewSummary] = [:]
    var draft = ""
    var cartOpen = false

    var latestPlanId: Int64? { messages.last { $0.plan != nil }?.id }
    var fresh: Bool { messages.isEmpty && vision == nil }

    init(api: API) {
        self.api = api
        Task { [self] in await load() }
    }

    func load() async {
        if let s = try? await api.suggestions() { suggestions = s }
        if let r = try? await api.recommendations() { recommendations = r; loadRatings(r.map(\.productId)) }
        if let l = try? await api.lifecycle() { lifecycle = l }
        if let s = try? await api.sessions() { sessions = s }
        await api.event("app_open", screen: "chat")
    }

    func newChat() {
        sessionId = nil; title = ""; stage = ""; messages = []; cart = nil
        refinement = nil; options = []; vision = nil; error = ""
    }

    func open(_ id: Int64) {
        Task { [self] in
            busy = true
            defer { busy = false }
            do {
                let d = try await api.session(id)
                sessionId = id
                title = d.session?.title ?? ""
                stage = d.session?.stage ?? ""
                messages = d.messages
                cart = d.cart
                refinement = d.refinement
                options = []
                vision = nil
                loadRatings(d.messages.flatMap { $0.plan?.items.compactMap(\.productId) ?? [] })
            } catch {
                self.error = describe(error, "Не удалось открыть чат")
            }
        }
    }

    func delete(_ id: Int64) {
        Task { [self] in
            try? await api.deleteSession(id)
            sessions.removeAll { $0.id == id }
            if sessionId == id { newChat() }
        }
    }

    func send(_ text: String) {
        let content = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !content.isEmpty, !sending else { return }
        Task { [self] in
            sending = true; error = ""; options = []; refinement = nil
            defer { sending = false }
            do {
                let id: Int64
                if let sessionId { id = sessionId } else {
                    id = try await api.createSession().id
                    sessionId = id
                }
                // The bubble appears at once; the id is local until the server's list comes back.
                messages.append(ChatMessage(id: -Int64(Date().timeIntervalSince1970 * 1000), role: "user", content: content, createdAt: ""))
                draft = ""
                let r = try await api.send(id, content: content)
                apply(r)
                try await refresh(id)
            } catch {
                self.error = describe(error, "Сервер не отвечает")
            }
        }
    }

    private func refresh(_ id: Int64) async throws {
        let d = try await api.session(id)
        messages = d.messages
        cart = d.cart
        title = d.session?.title ?? ""
        stage = d.session?.stage ?? ""
        if let s = try? await api.sessions() { sessions = s }
        loadRatings(d.messages.flatMap { $0.plan?.items.compactMap(\.productId) ?? [] })
    }

    private func apply(_ r: SendMessageResponse) {
        stage = r.stage
        if let c = r.cart { cart = c }
        options = r.options ?? []
        refinement = r.refinement
    }

    func approve(_ messageId: Int64) {
        guard let id = sessionId else { return }
        Task { [self] in
            sending = true
            defer { sending = false }
            do { apply(try await api.approve(id, messageId: messageId)); try await refresh(id) }
            catch { self.error = describe(error, "Не удалось собрать") }
        }
    }

    func skipQuestions() {
        guard let id = sessionId else { return }
        Task { [self] in
            sending = true
            defer { sending = false }
            do { apply(try await api.skipQuestions(id)); try await refresh(id) }
            catch { self.error = describe(error, "Ошибка") }
        }
    }

    func select(itemId: Int64, productId: Int64) {
        Task { [self] in
            busy = true
            defer { busy = false }
            do { cart = try await api.selectOption(itemId: itemId, productId: productId) }
            catch { self.error = describe(error, "Ошибка") }
        }
    }

    func exclude(itemId: Int64, excluded: Bool) {
        Task { [self] in
            busy = true
            defer { busy = false }
            do { cart = try await api.excludeItem(itemId: itemId, excluded: excluded) }
            catch { self.error = describe(error, "Ошибка") }
        }
    }

    func confirm(gift: Bool, card: String, pickup: String) async -> Bool {
        guard let id = sessionId else { return false }
        busy = true
        defer { busy = false }
        do {
            try await api.confirmCart(id, giftWrap: gift, giftCard: card, pickup: pickup)
            try await refresh(id)
            return true
        } catch {
            self.error = describe(error, "Не удалось подтвердить")
            return false
        }
    }

    func vote(messageId: Int64, _ v: Int) {
        guard let id = sessionId else { return }
        Task { [self] in try? await api.vote(id, messageId: messageId, vote: v) }
    }

    func answerLifecycle(_ item: LifecycleDue, _ answer: String) {
        Task { [self] in
            busy = true
            defer { busy = false }
            do {
                let r = try await api.answerLifecycle(item.id, answer: answer)
                lifecycle.removeAll { $0.id == item.id }
                if answer == "ended", let s = r.sessionId { open(s) }
            } catch { self.error = describe(error, "Ошибка") }
        }
    }

    func recognise(_ image: UIImage) {
        guard let jpeg = image.jpegForUpload() else { fail("Не удалось прочитать фото"); return }
        Task { [self] in
            sending = true; error = ""
            defer { sending = false }
            do { vision = try await api.recognise(jpeg: jpeg, sessionId: sessionId) }
            catch { self.error = describe(error, "Не разобрал фото") }
        }
    }

    func dismissVision() { vision = nil }
    func clearError() { error = "" }
    /// A failure the screen itself found (no camera, an unreadable photo).
    func fail(_ message: String) { error = message }

    /// Fetches the stars for products not asked about yet; one call per batch.
    private func loadRatings(_ ids: [Int64]) {
        let missing = Array(Set(ids.filter { ratings[$0] == nil }))
        guard !missing.isEmpty else { return }
        Task { [self] in
            guard let list = try? await api.reviewSummaries(missing) else { return }
            for id in missing {
                ratings[id] = list.first { $0.productId == id } ?? ReviewSummary(productId: id, count: 0, avg: 0)
            }
        }
    }

    private func describe(_ error: Error, _ fallback: String) -> String {
        if let e = error as? APIError { return e.message }
        return fallback
    }
}
