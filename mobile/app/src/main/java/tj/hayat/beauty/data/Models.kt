package tj.hayat.beauty.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement

/* The API's shapes, as the web client reads them. Every field the server may
 * omit is nullable with a default, so an older or newer backend never crashes
 * the app over a key. */

@Serializable
data class User(val id: Long, val phone: String, val name: String? = null, val role: String = "customer")

@Serializable
data class AuthResponse(val user: User, val token: String, @SerialName("expires_at") val expiresAt: String = "")

@Serializable
data class SessionSummary(
    val id: Long,
    val title: String = "",
    val stage: String = "",
    @SerialName("message_count") val messageCount: Int = 0,
    @SerialName("has_confirmed_cart") val hasConfirmedCart: Boolean = false,
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class PlanItem(
    val query: String = "",
    val qty: Double? = null,
    val unit: String? = null,
    val optional: Boolean = false,
    val picked: String? = null,
    @SerialName("product_id") val productId: Long? = null,
    @SerialName("image_url") val imageUrl: String? = null,
    val price: Double? = null,
    val reason: String? = null,
)

@Serializable
data class PlanView(
    val goal: String = "",
    val items: List<PlanItem> = emptyList(),
    val total: Double? = null,
    val budget: Double? = null,
    val note: String? = null,
)

@Serializable
data class ChatMessage(
    val id: Long,
    val role: String,
    val content: String = "",
    @SerialName("cart_id") val cartId: Long? = null,
    val plan: PlanView? = null,
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class Refinement(val question: String = "", val options: List<String> = emptyList())

@Serializable
data class SendMessageResponse(
    val type: String = "",
    val stage: String = "",
    @SerialName("message_id") val messageId: Long? = null,
    val plan: PlanView? = null,
    val reply: String? = null,
    val cart: Cart? = null,
    val origin: String? = null,
    val options: List<String>? = null,
    val refinement: Refinement? = null,
)

@Serializable
data class SessionDetail(
    val session: SessionSummary? = null,
    val messages: List<ChatMessage> = emptyList(),
    val cart: Cart? = null,
    val refinement: Refinement? = null,
)

@Serializable
data class CartOption(
    @SerialName("product_id") val productId: Long,
    val id: String = "",
    val name: String = "",
    val brand: String? = null,
    val price: String = "0",
    val stock: Int = 0,
    val chosen: Boolean = false,
    val qty: Double? = null,
    @SerialName("line_total") val lineTotal: String? = null,
    val issue: String? = null,
    @SerialName("image_url") val imageUrl: String? = null,
    val reason: String? = null,
)

@Serializable
data class CartItem(
    val id: Long,
    val query: String = "",
    val source: String = "",
    @SerialName("source_name") val sourceName: String = "",
    val role: String = "",
    val excluded: Boolean = false,
    val options: List<CartOption> = emptyList(),
    val total: String = "0",
    val issue: String? = null,
    val note: String? = null,
)

@Serializable
data class MissingItem(@SerialName("item_id") val itemId: Long = 0, val query: String = "", val reason: String = "")

@Serializable
data class CartGoal(
    val id: Long,
    val goal: String = "",
    val items: List<CartItem> = emptyList(),
    val missing: List<MissingItem> = emptyList(),
    val complete: Boolean = false,
    val total: String = "0",
)

@Serializable
data class CartShop(val source: String = "", @SerialName("source_name") val sourceName: String = "", val total: String = "0")

@Serializable
data class Cart(
    val id: Long,
    val status: String = "draft",
    val goals: List<CartGoal> = emptyList(),
    val shops: List<CartShop> = emptyList(),
    val total: String = "0",
    @SerialName("item_count") val itemCount: Int = 0,
    @SerialName("confirmed_at") val confirmedAt: String? = null,
    @SerialName("points_redeemed") val pointsRedeemed: Int = 0,
    @SerialName("to_pay") val toPay: String? = null,
    @SerialName("points_earned") val pointsEarned: Int = 0,
)

@Serializable
data class Suggestion(val text: String, val kind: String = "popular")

@Serializable
data class Recommendation(
    @SerialName("product_id") val productId: Long,
    val name: String = "",
    val brand: String? = null,
    val price: Double = 0.0,
    @SerialName("image_url") val imageUrl: String? = null,
    @SerialName("step_ru") val stepRu: String? = null,
    val kind: String = "",
    val reason: String = "",
)

@Serializable
data class LifecycleDue(
    val id: Long,
    @SerialName("product_id") val productId: Long = 0,
    val name: String = "",
    val brand: String? = null,
    @SerialName("image_url") val imageUrl: String? = null,
    val price: Double = 0.0,
    @SerialName("in_stock") val inStock: Boolean = true,
    @SerialName("ends_on") val endsOn: String = "",
    val status: String = "",
    @SerialName("days_left") val daysLeft: Int = 0,
    @SerialName("step_ru") val stepRu: String? = null,
)

@Serializable
data class LifecycleAnswer(val ok: Boolean = true, val message: String? = null, @SerialName("session_id") val sessionId: Long? = null)

@Serializable
data class Notification(
    val id: Long,
    val kind: String = "",
    val title: String = "",
    val body: String = "",
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("read_at") val readAt: String? = null,
)

@Serializable
data class VisionMatch(
    @SerialName("product_id") val productId: Long? = null,
    val name: String = "",
    val brand: String? = null,
    val price: Double? = null,
    @SerialName("image_url") val imageUrl: String? = null,
    val exact: Boolean = false,
    val label: String? = null,
)

@Serializable
data class VisionResult(val kind: String = "", val notes: String? = null, val matches: List<VisionMatch> = emptyList(), val notice: String? = null)

/* ---- The tracker ---- */

@Serializable
data class StepGuide(val amount: String = "", val how: String = "", @SerialName("wait_seconds") val waitSeconds: Int = 0, val tip: String? = null)

@Serializable
data class RoutineStep(
    @SerialName("step_no") val stepNo: Int,
    val kind: String = "",
    @SerialName("product_id") val productId: Long? = null,
    val name: String? = null,
    val price: Double? = null,
    @SerialName("days_of_week") val daysOfWeek: List<Int> = emptyList(),
    val note: String? = null,
    val `when`: String? = null,
    val frequency: String? = null,
    val brand: String? = null,
    @SerialName("image_url") val imageUrl: String? = null,
    val guide: StepGuide? = null,
    @SerialName("days_supply") val daysSupply: Int? = null,
)

@Serializable
data class Routine(
    val id: Long? = null,
    @SerialName("time_of_day") val timeOfDay: String = "morning",
    val steps: List<RoutineStep> = emptyList(),
    val total: Double = 0.0,
    val rationale: String? = null,
    val notices: List<String>? = null,
)

@Serializable
data class Check(val day: String, @SerialName("time_of_day") val timeOfDay: String, @SerialName("step_no") val stepNo: Int, val done: Boolean)

@Serializable
data class ChecksResponse(val day: String = "", val checks: List<Check> = emptyList())

@Serializable
data class StreakDay(val day: String, val morning: Int = 0, @SerialName("morning_total") val morningTotal: Int = 0, val evening: Int = 0, @SerialName("evening_total") val eveningTotal: Int = 0, val complete: Boolean = false)

@Serializable
data class Streak(val days: List<StreakDay> = emptyList(), val current: Int = 0, val best: Int = 0, val today: String = "")

@Serializable
data class SkinEntry(
    val date: String,
    val hydration: Int? = null,
    val oiliness: Int? = null,
    val irritation: Int? = null,
    val breakouts: Int? = null,
    val overall: Int? = null,
    val context: Map<String, JsonElement>? = null,
    val note: String? = null,
)

@Serializable
data class EntriesResponse(val entries: List<SkinEntry> = emptyList())

@Serializable
data class Weather(
    val place: String = "",
    @SerialName("temp_c") val tempC: Double = 0.0,
    val humidity: Double = 0.0,
    @SerialName("uv_index") val uvIndex: Double = 0.0,
    @SerialName("uv_max") val uvMax: Double = 0.0,
    val text: String = "",
    @SerialName("uv_level") val uvLevel: String? = null,
    @SerialName("uv_hours") val uvHours: String? = null,
)

@Serializable
data class Tip(val kind: String = "", val text: String = "")

@Serializable
data class DayFlag(val key: String, val label: String)

@Serializable
data class StepNote(val kind: String = "", val text: String = "", val skip: Boolean = false)

@Serializable
data class Rhythm(val today: List<String> = emptyList(), val tips: List<Tip> = emptyList(), @SerialName("step_notes") val stepNotes: List<StepNote> = emptyList())

@Serializable
data class Season(val key: String = "mid", val title: String = "", val why: String = "")

@Serializable
data class CyclePhase(@SerialName("phase_ru") val phaseRu: String = "", val day: Int = 0, val tip: String = "")

@Serializable
data class SkinContext(
    val weather: Weather? = null,
    val tips: List<Tip> = emptyList(),
    val today: String? = null,
    val rhythm: Rhythm? = null,
    val flags: List<DayFlag>? = null,
    val season: Season? = null,
    val cycle: CyclePhase? = null,
)

@Serializable
data class SkinProfile(
    @SerialName("user_id") val userId: Long = 0,
    @SerialName("skin_type") val skinType: String? = null,
    val concerns: List<String> = emptyList(),
    @SerialName("avoid_inci") val avoidInci: List<String> = emptyList(),
    val budget: Double? = null,
    @SerialName("cycle_opt_in") val cycleOptIn: Boolean = false,
    @SerialName("cycle_length") val cycleLength: Int? = null,
    @SerialName("cycle_last_on") val cycleLastOn: String? = null,
)

@Serializable
data class TimelineItem(
    val id: Long,
    @SerialName("product_id") val productId: Long = 0,
    val name: String = "",
    @SerialName("image_url") val imageUrl: String? = null,
    @SerialName("ends_on") val endsOn: String = "",
    @SerialName("expires_on") val expiresOn: String = "",
    @SerialName("days_left") val daysLeft: Int = 0,
    val status: String = "",
)

@Serializable
data class Challenge(val id: Long, val title: String = "", val text: String = "", val target: Int = 1, val points: Int = 0, val joined: Boolean = false, val progress: Int = 0, val completed: Boolean = false)

@Serializable
data class FamilyMember(
    val id: Long = 0,
    val name: String = "",
    val relation: String = "",
    @SerialName("age_group") val ageGroup: String = "",
    @SerialName("skin_type") val skinType: String = "",
    val concerns: List<String> = emptyList(),
    @SerialName("avoid_inci") val avoidInci: List<String> = emptyList(),
    val note: String = "",
)

@Serializable
data class ClientCard(
    @SerialName("skin_type") val skinType: String? = null,
    val concerns: List<String>? = null,
    val brands: List<String>? = null,
    val notes: List<String>? = null,
    val purchases: Int = 0,
    val chats: Int = 0,
    @SerialName("memory_enabled") val memoryEnabled: Boolean = true,
    val streak: Int? = null,
)

@Serializable
data class ClientNote(val id: Long, val text: String = "", val source: String = "", @SerialName("created_at") val createdAt: String = "")

@Serializable
data class Client360(val card: ClientCard = ClientCard(), val notes: List<ClientNote> = emptyList(), val points: Int = 0)

@Serializable
data class ItemsOf<T>(val items: List<T> = emptyList())

@Serializable
data class Ok(val ok: Boolean = true)

@Serializable
data class ApiError(val error: String = "", val code: String = "")

/* ---- Reviews ---- */

@Serializable
data class ReviewPhoto(@SerialName("file_id") val fileId: String = "", val url: String = "")

@Serializable
data class Review(
    val id: Long,
    @SerialName("product_id") val productId: Long = 0,
    val author: String = "Покупатель",
    val rating: Int = 0,
    val text: String = "",
    val photos: List<ReviewPhoto> = emptyList(),
    @SerialName("created_at") val createdAt: String = "",
    val mine: Boolean = false,
)

@Serializable
data class ReviewedProduct(
    val id: Long,
    @SerialName("ext_id") val extId: String = "",
    val name: String = "",
    val brand: String? = null,
    val price: Double = 0.0,
    @SerialName("image_url") val imageUrl: String? = null,
)

@Serializable
data class ProductReviews(
    val product: ReviewedProduct,
    val count: Int = 0,
    val avg: Double = 0.0,
    val stars: List<Int> = listOf(0, 0, 0, 0, 0),
    @SerialName("can_review") val canReview: Boolean = false,
    val reason: String? = null,
    val mine: Review? = null,
    val items: List<Review> = emptyList(),
)

@Serializable
data class ReviewSummary(@SerialName("product_id") val productId: Long, val count: Int = 0, val avg: Double = 0.0)

@Serializable
data class Purchase(
    @SerialName("product_id") val productId: Long,
    @SerialName("ext_id") val extId: String = "",
    val name: String = "",
    val brand: String? = null,
    val price: Double = 0.0,
    @SerialName("image_url") val imageUrl: String? = null,
    @SerialName("bought_at") val boughtAt: String = "",
    val reviewed: Boolean = false,
    @SerialName("my_rating") val myRating: Int = 0,
    val count: Int = 0,
    val avg: Double = 0.0,
)

@Serializable
data class UploadedFile(@SerialName("file_id") val fileId: String, val kind: String = "", val url: String = "")

/** A product as a screen names it, enough to open its sheet. */
data class ProductRef(val id: Long, val name: String, val imageUrl: String? = null, val price: Double? = null, val brand: String? = null)
