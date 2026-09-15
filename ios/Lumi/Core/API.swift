import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

struct APIError: LocalizedError {
    let status: Int
    let message: String
    let code: String
    var errorDescription: String? { message }
}

/*
 * The API, one method per route — the same list the Android app has in
 * net/Api.kt. URLSession with async/await; JSON keys converted from
 * snake_case by the decoder. The bearer token is read on every call, so a
 * sign-in takes effect without restarting.
 */
final class API {
    static let baseURL = URL(string: "http://46.101.104.210:8520")!

    var token: () -> String? = { nil }

    private let session: URLSession
    private let decoder: JSONDecoder

    init() {
        let config = URLSessionConfiguration.default
        config.timeoutIntervalForRequest = 180   // the planner can think for a while
        config.timeoutIntervalForResource = 300
        session = URLSession(configuration: config)
        decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
    }

    /// A server-relative link («/files/…») made absolute; anything else as is.
    func absolute(_ url: String?) -> URL? {
        guard let url, !url.isEmpty else { return nil }
        if url.hasPrefix("/") { return URL(string: url, relativeTo: API.baseURL)?.absoluteURL }
        return URL(string: url)
    }

    // ---- transport ----

    private func request(_ method: String, _ path: String, body: Data? = nil, contentType: String? = nil) async throws -> Data {
        var req = URLRequest(url: API.baseURL.appendingPathComponent(path).absoluteURL)
        // appendingPathComponent escapes «?», so query strings are set by hand.
        if let q = path.firstIndex(of: "?") {
            var comps = URLComponents(url: API.baseURL, resolvingAgainstBaseURL: false)!
            comps.path = String(path[..<q])
            comps.percentEncodedQuery = String(path[path.index(after: q)...])
            req.url = comps.url
        }
        req.httpMethod = method
        if let token = token() { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body {
            req.httpBody = body
            req.setValue(contentType ?? "application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
        } else if method != "GET" && method != "DELETE" {
            req.httpBody = Data("{}".utf8)
            req.setValue("application/json; charset=utf-8", forHTTPHeaderField: "Content-Type")
        }
        let (data, response) = try await session.data(for: req)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let err = try? decoder.decode(APIErrorBody.self, from: data)
            let message = (err?.error.isEmpty == false) ? err!.error : "Ошибка \(status)"
            throw APIError(status: status, message: message, code: err?.code ?? "")
        }
        return data
    }

    private func get<T: Decodable>(_ path: String, _ type: T.Type = T.self) async throws -> T {
        try decoder.decode(T.self, from: try await request("GET", path))
    }

    private func send<T: Decodable>(_ method: String, _ path: String, _ body: [String: Any]?, _ type: T.Type = T.self) async throws -> T {
        let data = try body.map { try JSONSerialization.data(withJSONObject: $0) }
        return try decoder.decode(T.self, from: try await request(method, path, body: data))
    }

    private func post<T: Decodable>(_ path: String, _ body: [String: Any]? = nil, _ type: T.Type = T.self) async throws -> T {
        try await send("POST", path, body, type)
    }

    private func put<T: Decodable>(_ path: String, _ body: [String: Any], _ type: T.Type = T.self) async throws -> T {
        try await send("PUT", path, body, type)
    }

    private func delete(_ path: String) async throws {
        _ = try await request("DELETE", path)
    }

    /// One file plus text fields, as multipart/form-data.
    private func upload<T: Decodable>(_ path: String, field: String, data: Data, filename: String, mime: String, fields: [String: String] = [:], _ type: T.Type = T.self) async throws -> T {
        let boundary = "hb-\(UUID().uuidString)"
        var body = Data()
        func line(_ s: String) { body.append(Data(s.utf8)) }
        for (k, v) in fields {
            line("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(k)\"\r\n\r\n\(v)\r\n")
        }
        line("--\(boundary)\r\nContent-Disposition: form-data; name=\"\(field)\"; filename=\"\(filename)\"\r\nContent-Type: \(mime)\r\n\r\n")
        body.append(data)
        line("\r\n--\(boundary)--\r\n")
        let out = try await request("POST", path, body: body, contentType: "multipart/form-data; boundary=\(boundary)")
        return try decoder.decode(T.self, from: out)
    }

    // ---- auth ----

    func login(phone: String, password: String) async throws -> AuthResponse {
        try await post("/auth/login", ["phone": phone, "password": password])
    }

    func register(phone: String, password: String, name: String) async throws -> AuthResponse {
        try await post("/auth/register", ["phone": phone, "password": password, "name": name])
    }

    // ---- chat ----

    func sessions() async throws -> [SessionSummary] { try await get("/sessions", SessionsResponse.self).sessions }
    func createSession() async throws -> SessionSummary { try await post("/sessions") }
    func session(_ id: Int64) async throws -> SessionDetail { try await get("/sessions/\(id)") }
    func deleteSession(_ id: Int64) async throws { try await delete("/sessions/\(id)") }
    func send(_ sessionId: Int64, content: String) async throws -> SendMessageResponse {
        try await post("/sessions/\(sessionId)/messages", ["content": content])
    }
    func approve(_ sessionId: Int64, messageId: Int64) async throws -> SendMessageResponse {
        try await post("/sessions/\(sessionId)/approve", ["message_id": messageId])
    }
    func skipQuestions(_ sessionId: Int64) async throws -> SendMessageResponse { try await post("/sessions/\(sessionId)/skip-questions") }
    func selectOption(itemId: Int64, productId: Int64) async throws -> Cart {
        try await post("/cart/items/\(itemId)/select", ["product_id": productId])
    }
    func excludeItem(itemId: Int64, excluded: Bool) async throws -> Cart {
        try await post("/cart/items/\(itemId)/exclude", ["excluded": excluded])
    }
    func confirmCart(_ sessionId: Int64, giftWrap: Bool, giftCard: String, pickup: String) async throws {
        _ = try await post("/sessions/\(sessionId)/cart/confirm", [
            "redeem_points": 0, "gift_wrap": giftWrap, "gift_card": giftCard, "pickup_source": pickup, "pickup_slot": "",
        ], JSONValue.self)
    }
    func vote(_ sessionId: Int64, messageId: Int64, vote: Int, note: String = "") async throws {
        _ = try await post("/sessions/\(sessionId)/messages/\(messageId)/vote", ["vote": vote, "note": note], Ok.self)
    }
    func suggestions() async throws -> [Suggestion] { try await get("/chat/suggestions", ItemsOf<Suggestion>.self).items }
    func recommendations() async throws -> [Recommendation] { try await get("/me/recommendations", ItemsOf<Recommendation>.self).items }
    func lifecycle() async throws -> [LifecycleDue] { try await get("/me/lifecycle", ItemsOf<LifecycleDue>.self).items }
    func answerLifecycle(_ id: Int64, answer: String) async throws -> LifecycleAnswer {
        try await post("/me/lifecycle/\(id)/answer", ["answer": answer])
    }
    func notifications() async throws -> [AppNotification] { try await get("/me/notifications", ItemsOf<AppNotification>.self).items }
    func markNotification(_ id: Int64) async throws { _ = try await post("/me/notifications/\(id)", ["action": "read"], Ok.self) }
    func event(_ kind: String, screen: String) async {
        _ = try? await post("/me/events", ["kind": kind, "payload": ["screen": screen, "app": "ios"]], Ok.self)
    }
    func recognise(jpeg: Data, source: String = "lumi:online", sessionId: Int64?) async throws -> VisionResult {
        var fields = ["source": source]
        if let sessionId { fields["session_id"] = String(sessionId) }
        return try await upload("/vision/recognise", field: "photo", data: jpeg, filename: "photo.jpg", mime: "image/jpeg", fields: fields)
    }

    // ---- reviews ----

    func productReviews(_ productId: Int64) async throws -> ProductReviews { try await get("/products/\(productId)/reviews") }
    func saveReview(_ productId: Int64, rating: Int, text: String, photos: [String]) async throws -> Review {
        try await post("/products/\(productId)/reviews", ["rating": rating, "text": text, "photos": photos])
    }
    func deleteMyReview(_ productId: Int64) async throws { try await delete("/products/\(productId)/reviews/mine") }
    func reviewSummaries(_ ids: [Int64]) async throws -> [ReviewSummary] {
        if ids.isEmpty { return [] }
        return try await get("/reviews/summary?ids=" + ids.map(String.init).joined(separator: ","), ItemsOf<ReviewSummary>.self).items
    }
    func purchases() async throws -> [Purchase] { try await get("/me/purchases", ItemsOf<Purchase>.self).items }
    func uploadReviewPhoto(jpeg: Data) async throws -> UploadedFile {
        try await upload("/me/files", field: "file", data: jpeg, filename: "photo.jpg", mime: "image/jpeg")
    }

    // ---- tracker ----

    func routine(_ time: String) async throws -> Routine { try await get("/skin/routine?time=\(time)") }
    func rebuildRoutine(_ time: String) async throws -> Routine { try await post("/skin/routine?time=\(time)") }
    func makeup() async throws -> Routine { try await get("/skin/makeup") }
    func checks(day: String) async throws -> [Check] { try await get("/skin/checks?day=\(day)", ChecksResponse.self).checks }
    func setCheck(_ c: Check) async throws -> Check {
        try await put("/skin/checks", ["day": c.day, "time_of_day": c.timeOfDay, "step_no": c.stepNo, "done": c.done])
    }
    func streak(days: Int = 42) async throws -> Streak { try await get("/skin/streak?days=\(days)") }
    func context(lat: Double? = nil, lon: Double? = nil) async throws -> SkinContext {
        if let lat, let lon { return try await get("/skin/context?lat=\(lat)&lon=\(lon)") }
        return try await get("/skin/context")
    }
    func setDayFlag(_ key: String, on: Bool) async throws -> SkinContext { try await put("/skin/context/day", ["key": key, "on": on]) }
    func entries(days: Int = 42) async throws -> [SkinEntry] { try await get("/skin/entries?days=\(days)", EntriesResponse.self).entries }
    func saveEntry(_ e: SkinEntry, flags: Set<String>) async throws -> SkinEntry {
        var body: [String: Any] = ["date": e.date]
        if let v = e.hydration { body["hydration"] = v }
        if let v = e.oiliness { body["oiliness"] = v }
        if let v = e.irritation { body["irritation"] = v }
        if let v = e.breakouts { body["breakouts"] = v }
        if let v = e.overall { body["overall"] = v }
        if !flags.isEmpty { body["context"] = Dictionary(uniqueKeysWithValues: flags.map { ($0, true) }) }
        if let n = e.note, !n.isEmpty { body["note"] = n }
        return try await post("/skin/entries", body)
    }
    func deleteEntry(_ date: String) async throws { try await delete("/skin/entries/\(date)") }
    func profile() async throws -> SkinProfile { try await get("/skin/profile") }
    func saveProfile(_ p: SkinProfile) async throws -> SkinProfile {
        var body: [String: Any] = ["concerns": p.concerns, "avoid_inci": p.avoidInci, "cycle_opt_in": p.cycleOptIn]
        if let v = p.skinType { body["skin_type"] = v }
        if let v = p.budget { body["budget"] = v }
        if let v = p.cycleLength { body["cycle_length"] = v }
        if let v = p.cycleLastOn { body["cycle_last_on"] = v }
        return try await put("/skin/profile", body)
    }
    func timeline() async throws -> [TimelineItem] { try await get("/skin/timeline", ItemsOf<TimelineItem>.self).items }
    func challenges() async throws -> [Challenge] { try await get("/skin/challenges", ItemsOf<Challenge>.self).items }
    func joinChallenge(_ id: Int64) async throws -> [Challenge] { try await post("/skin/challenges/\(id)/join", nil, ItemsOf<Challenge>.self).items }
    func family() async throws -> [FamilyMember] { try await get("/me/family", ItemsOf<FamilyMember>.self).items }
    func saveFamily(_ m: FamilyMember) async throws -> FamilyMember {
        let body: [String: Any] = [
            "name": m.name, "relation": m.relation, "age_group": m.ageGroup, "skin_type": m.skinType,
            "concerns": m.concerns, "avoid_inci": m.avoidInci, "note": m.note,
        ]
        if m.id == 0 { return try await post("/me/family", body) }
        return try await put("/me/family/\(m.id)", body)
    }
    func deleteFamily(_ id: Int) async throws { try await delete("/me/family/\(id)") }
    func profile360() async throws -> Client360 { try await get("/me/profile") }
    func setMemory(_ on: Bool) async throws { _ = try await put("/me/settings", ["memory_enabled": on], Ok.self) }
    func deleteNote(_ id: Int64) async throws { try await delete("/me/notes/\(id)") }
}
