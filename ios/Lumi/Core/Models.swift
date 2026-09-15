import Foundation

/* The API's shapes, as the web client and the Android app read them. Keys
 * arrive in snake_case and are converted by the decoder; every field the
 * server may omit is optional or carries a default. */

struct User: Codable, Hashable {
    let id: Int64
    let phone: String
    var name: String?
    var role: String?
}

struct AuthResponse: Codable {
    let user: User
    let token: String
}

struct SessionSummary: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<EmptyString> var title: String
    @Default<EmptyString> var stage: String
    @Default<Zero> var messageCount: Int
    @Default<False> var hasConfirmedCart: Bool
    @Default<EmptyString> var updatedAt: String
}

struct PlanItem: Codable, Hashable {
    @Default<EmptyString> var query: String
    var qty: Double?
    var unit: String?
    @Default<False> var optional: Bool
    var picked: String?
    var productId: Int64?
    var imageUrl: String?
    var price: Double?
    var reason: String?
}

struct PlanView: Codable, Hashable {
    @Default<EmptyString> var goal: String
    @Default<EmptyList<PlanItem>> var items: [PlanItem]
    var total: Double?
    var budget: Double?
    var note: String?
}

struct ChatMessage: Codable, Hashable, Identifiable {
    let id: Int64
    let role: String
    @Default<EmptyString> var content: String
    var cartId: Int64?
    var plan: PlanView?
    @Default<EmptyString> var createdAt: String
}

struct Refinement: Codable, Hashable {
    @Default<EmptyString> var question: String
    @Default<EmptyList<String>> var options: [String]
}

struct SendMessageResponse: Codable {
    @Default<EmptyString> var type: String
    @Default<EmptyString> var stage: String
    var messageId: Int64?
    var plan: PlanView?
    var reply: String?
    var cart: Cart?
    var origin: String?
    var options: [String]?
    var refinement: Refinement?
}

struct SessionDetail: Codable {
    var session: SessionSummary?
    @Default<EmptyList<ChatMessage>> var messages: [ChatMessage]
    var cart: Cart?
    var refinement: Refinement?
}

struct CartOption: Codable, Hashable {
    let productId: Int64
    @Default<EmptyString> var name: String
    var brand: String?
    @Default<ZeroString> var price: String
    @Default<Zero> var stock: Int
    @Default<False> var chosen: Bool
    var qty: Double?
    var lineTotal: String?
    var issue: String?
    var imageUrl: String?
    var reason: String?
}

struct CartItem: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<EmptyString> var query: String
    @Default<EmptyString> var source: String
    @Default<EmptyString> var sourceName: String
    @Default<EmptyString> var role: String
    @Default<False> var excluded: Bool
    @Default<EmptyList<CartOption>> var options: [CartOption]
    @Default<ZeroString> var total: String
    var issue: String?
    var note: String?

    var chosen: CartOption? { options.first { $0.chosen } ?? options.first }
}

struct MissingItem: Codable, Hashable {
    @Default<Zero> var itemId: Int
    @Default<EmptyString> var query: String
    @Default<EmptyString> var reason: String
}

struct CartGoal: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<EmptyString> var goal: String
    @Default<EmptyList<CartItem>> var items: [CartItem]
    @Default<EmptyList<MissingItem>> var missing: [MissingItem]
    @Default<False> var complete: Bool
    @Default<ZeroString> var total: String
}

struct CartShop: Codable, Hashable {
    @Default<EmptyString> var source: String
    @Default<EmptyString> var sourceName: String
    @Default<ZeroString> var total: String
}

struct Cart: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<Draft> var status: String
    @Default<EmptyList<CartGoal>> var goals: [CartGoal]
    @Default<EmptyList<CartShop>> var shops: [CartShop]
    @Default<ZeroString> var total: String
    @Default<Zero> var itemCount: Int
    var confirmedAt: String?
    @Default<Zero> var pointsRedeemed: Int
    var toPay: String?
    @Default<Zero> var pointsEarned: Int

    var confirmed: Bool { status == "confirmed" }
}

struct Suggestion: Codable, Hashable {
    let text: String
    @Default<Popular> var kind: String
}

struct Recommendation: Codable, Hashable, Identifiable {
    let productId: Int64
    @Default<EmptyString> var name: String
    var brand: String?
    @Default<ZeroDouble> var price: Double
    var imageUrl: String?
    var stepRu: String?
    @Default<EmptyString> var kind: String
    @Default<EmptyString> var reason: String
    var id: Int64 { productId }
}

struct LifecycleDue: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<Zero> var productId: Int
    @Default<EmptyString> var name: String
    var brand: String?
    var imageUrl: String?
    @Default<ZeroDouble> var price: Double
    @Default<True> var inStock: Bool
    @Default<EmptyString> var endsOn: String
    @Default<EmptyString> var status: String
    @Default<Zero> var daysLeft: Int
    var stepRu: String?
}

struct LifecycleAnswer: Codable {
    @Default<True> var ok: Bool
    var message: String?
    var sessionId: Int64?
}

struct AppNotification: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<EmptyString> var kind: String
    @Default<EmptyString> var title: String
    @Default<EmptyString> var body: String
    @Default<EmptyString> var createdAt: String
    var readAt: String?
}

struct VisionMatch: Codable, Hashable {
    var productId: Int64?
    @Default<EmptyString> var name: String
    var brand: String?
    var price: Double?
    var imageUrl: String?
    @Default<False> var exact: Bool
    var label: String?
}

struct VisionResult: Codable, Hashable {
    @Default<EmptyString> var kind: String
    var notes: String?
    @Default<EmptyList<VisionMatch>> var matches: [VisionMatch]
    var notice: String?
}

// ---- The tracker ----

struct StepGuide: Codable, Hashable {
    @Default<EmptyString> var amount: String
    @Default<EmptyString> var how: String
    @Default<Zero> var waitSeconds: Int
    var tip: String?
}

struct RoutineStep: Codable, Hashable, Identifiable {
    let stepNo: Int
    @Default<EmptyString> var kind: String
    var productId: Int64?
    var name: String?
    var price: Double?
    @Default<EmptyList<Int>> var daysOfWeek: [Int]
    var note: String?
    var when: String?
    var frequency: String?
    var brand: String?
    var imageUrl: String?
    var guide: StepGuide?
    var daysSupply: Int?
    var id: Int { stepNo }
}

struct Routine: Codable, Hashable {
    var id: Int64?
    @Default<Morning> var timeOfDay: String
    @Default<EmptyList<RoutineStep>> var steps: [RoutineStep]
    @Default<ZeroDouble> var total: Double
    var rationale: String?
    var notices: [String]?
}

struct Check: Codable, Hashable {
    let day: String
    let timeOfDay: String
    let stepNo: Int
    let done: Bool
}

struct ChecksResponse: Codable {
    @Default<EmptyString> var day: String
    @Default<EmptyList<Check>> var checks: [Check]
}

struct StreakDay: Codable, Hashable, Identifiable {
    let day: String
    @Default<Zero> var morning: Int
    @Default<Zero> var morningTotal: Int
    @Default<Zero> var evening: Int
    @Default<Zero> var eveningTotal: Int
    @Default<False> var complete: Bool
    var id: String { day }
}

struct Streak: Codable, Hashable {
    @Default<EmptyList<StreakDay>> var days: [StreakDay]
    @Default<Zero> var current: Int
    @Default<Zero> var best: Int
    @Default<EmptyString> var today: String
}

struct SkinEntry: Codable, Hashable, Identifiable {
    let date: String
    var hydration: Int?
    var oiliness: Int?
    var irritation: Int?
    var breakouts: Int?
    var overall: Int?
    var context: [String: JSONValue]?
    var note: String?
    var id: String { date }
}

struct EntriesResponse: Codable {
    @Default<EmptyList<SkinEntry>> var entries: [SkinEntry]
}

struct Weather: Codable, Hashable {
    @Default<EmptyString> var place: String
    @Default<ZeroDouble> var tempC: Double
    @Default<ZeroDouble> var humidity: Double
    @Default<ZeroDouble> var uvIndex: Double
    @Default<ZeroDouble> var uvMax: Double
    @Default<EmptyString> var text: String
    var uvLevel: String?
    var uvHours: String?
}

struct Tip: Codable, Hashable {
    @Default<EmptyString> var kind: String
    @Default<EmptyString> var text: String
}

struct DayFlag: Codable, Hashable, Identifiable {
    let key: String
    let label: String
    var id: String { key }
}

struct StepNote: Codable, Hashable {
    @Default<EmptyString> var kind: String
    @Default<EmptyString> var text: String
    @Default<False> var skip: Bool
}

struct Rhythm: Codable, Hashable {
    @Default<EmptyList<String>> var today: [String]
    @Default<EmptyList<Tip>> var tips: [Tip]
    @Default<EmptyList<StepNote>> var stepNotes: [StepNote]
}

struct Season: Codable, Hashable {
    @Default<Mid> var key: String
    @Default<EmptyString> var title: String
    @Default<EmptyString> var why: String
}

struct CyclePhase: Codable, Hashable {
    @Default<EmptyString> var phaseRu: String
    @Default<Zero> var day: Int
    @Default<EmptyString> var tip: String
}

struct SkinContext: Codable, Hashable {
    var weather: Weather?
    @Default<EmptyList<Tip>> var tips: [Tip]
    var today: String?
    var rhythm: Rhythm?
    var flags: [DayFlag]?
    var season: Season?
    var cycle: CyclePhase?
}

struct SkinProfile: Codable, Hashable {
    @Default<Zero> var userId: Int = 0
    var skinType: String? = nil
    @Default<EmptyList<String>> var concerns: [String] = []
    @Default<EmptyList<String>> var avoidInci: [String] = []
    var budget: Double? = nil
    @Default<False> var cycleOptIn: Bool = false
    var cycleLength: Int? = nil
    var cycleLastOn: String? = nil

    init() {}
}

struct TimelineItem: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<Zero> var productId: Int
    @Default<EmptyString> var name: String
    var imageUrl: String?
    @Default<EmptyString> var endsOn: String
    @Default<EmptyString> var expiresOn: String
    @Default<Zero> var daysLeft: Int
    @Default<EmptyString> var status: String
}

struct Challenge: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<EmptyString> var title: String
    @Default<EmptyString> var text: String
    @Default<One> var target: Int
    @Default<Zero> var points: Int
    @Default<False> var joined: Bool
    @Default<Zero> var progress: Int
    @Default<False> var completed: Bool
}

struct FamilyMember: Codable, Hashable, Identifiable {
    @Default<Zero> var id: Int = 0
    @Default<EmptyString> var name: String = ""
    @Default<EmptyString> var relation: String = ""
    @Default<EmptyString> var ageGroup: String = ""
    @Default<EmptyString> var skinType: String = ""
    @Default<EmptyList<String>> var concerns: [String] = []
    @Default<EmptyList<String>> var avoidInci: [String] = []
    @Default<EmptyString> var note: String = ""

    init() {}
}

struct ClientCard: Codable, Hashable {
    var skinType: String?
    var concerns: [String]?
    var brands: [String]?
    var notes: [String]?
    @Default<Zero> var purchases: Int
    @Default<Zero> var chats: Int
    @Default<True> var memoryEnabled: Bool
    var streak: Int?
}

struct ClientNote: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<EmptyString> var text: String
    @Default<EmptyString> var source: String
    @Default<EmptyString> var createdAt: String
}

struct Client360: Codable, Hashable {
    var card: ClientCard?
    @Default<EmptyList<ClientNote>> var notes: [ClientNote]
    @Default<Zero> var points: Int
}

struct ItemsOf<T: Codable & Hashable>: Codable {
    @Default<EmptyList<T>> var items: [T]
}

struct SessionsResponse: Codable {
    @Default<EmptyList<SessionSummary>> var sessions: [SessionSummary]
}

struct Ok: Codable {
    @Default<True> var ok: Bool
}

struct APIErrorBody: Codable {
    @Default<EmptyString> var error: String
    @Default<EmptyString> var code: String
}

// ---- Reviews ----

struct ReviewPhoto: Codable, Hashable, Identifiable {
    @Default<EmptyString> var fileId: String
    @Default<EmptyString> var url: String
    var id: String { fileId }
}

struct Review: Codable, Hashable, Identifiable {
    let id: Int64
    @Default<Zero> var productId: Int
    @Default<BuyerName> var author: String
    @Default<Zero> var rating: Int
    @Default<EmptyString> var text: String
    @Default<EmptyList<ReviewPhoto>> var photos: [ReviewPhoto]
    @Default<EmptyString> var createdAt: String
    @Default<False> var mine: Bool
}

struct ReviewedProduct: Codable, Hashable {
    let id: Int64
    @Default<EmptyString> var extId: String
    @Default<EmptyString> var name: String
    var brand: String?
    @Default<ZeroDouble> var price: Double
    var imageUrl: String?
}

struct ProductReviews: Codable, Hashable {
    let product: ReviewedProduct
    @Default<Zero> var count: Int
    @Default<ZeroDouble> var avg: Double
    @Default<FiveZeros> var stars: [Int]
    @Default<False> var canReview: Bool
    var reason: String?
    var mine: Review?
    @Default<EmptyList<Review>> var items: [Review]
}

struct ReviewSummary: Codable, Hashable {
    let productId: Int64
    @Default<Zero> var count: Int
    @Default<ZeroDouble> var avg: Double
}

struct Purchase: Codable, Hashable, Identifiable {
    let productId: Int64
    @Default<EmptyString> var extId: String
    @Default<EmptyString> var name: String
    var brand: String?
    @Default<ZeroDouble> var price: Double
    var imageUrl: String?
    @Default<EmptyString> var boughtAt: String
    @Default<False> var reviewed: Bool
    @Default<Zero> var myRating: Int
    @Default<Zero> var count: Int
    @Default<ZeroDouble> var avg: Double
    var id: Int64 { productId }
}

struct UploadedFile: Codable {
    let fileId: String
    @Default<EmptyString> var kind: String
    @Default<EmptyString> var url: String
}

/// A product as a screen names it: enough to open its sheet.
struct ProductRef: Identifiable, Hashable {
    let id: Int64
    let name: String
    var imageUrl: String? = nil
    var price: Double? = nil
    var brand: String? = nil
}
