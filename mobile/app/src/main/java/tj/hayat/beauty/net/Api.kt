package tj.hayat.beauty.net

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.KSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.add
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.asRequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import tj.hayat.beauty.data.*
import java.io.File
import java.util.concurrent.TimeUnit

class ApiException(val status: Int, message: String, val code: String = "") : Exception(message)

/**
 * The API, one method per route. OkHttp plus kotlinx.serialization — no code
 * generation, one place to read what the app asks the server for.
 *
 * The bearer token and the base address come from Prefs on every call, so a
 * sign-in or a changed server address takes effect without restarting.
 */
class Api(private val prefs: Prefs) {
    val json = Json { ignoreUnknownKeys = true; explicitNulls = false; coerceInputValues = true }

    private val http = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(180, TimeUnit.SECONDS) // the planner can think for a while
        .writeTimeout(60, TimeUnit.SECONDS)
        .build()

    val client: OkHttpClient get() = http

    private val jsonType = "application/json; charset=utf-8".toMediaType()

    private suspend fun raw(method: String, path: String, body: RequestBody? = null): String = withContext(Dispatchers.IO) {
        val base = prefs.baseUrlNow()
        val token = prefs.tokenNow()
        val b = Request.Builder().url(base + path)
        if (token != null) b.header("Authorization", "Bearer $token")
        when (method) {
            "GET" -> b.get()
            "DELETE" -> b.delete(body)
            else -> b.method(method, body ?: "{}".toRequestBody(jsonType))
        }
        http.newCall(b.build()).execute().use { r ->
            val text = r.body?.string().orEmpty()
            if (!r.isSuccessful) {
                val err = runCatching { json.decodeFromString(ApiError.serializer(), text) }.getOrNull()
                throw ApiException(r.code, err?.error?.ifBlank { null } ?: "Ошибка ${r.code}", err?.code.orEmpty())
            }
            text
        }
    }

    private suspend fun <T> get(path: String, s: KSerializer<T>): T = json.decodeFromString(s, raw("GET", path))
    private suspend fun <T> post(path: String, body: JsonObject?, s: KSerializer<T>): T =
        json.decodeFromString(s, raw("POST", path, (body?.toString() ?: "{}").toRequestBody(jsonType)))
    private suspend fun <T> put(path: String, body: JsonObject, s: KSerializer<T>): T =
        json.decodeFromString(s, raw("PUT", path, body.toString().toRequestBody(jsonType)))
    private suspend fun delete(path: String) { raw("DELETE", path) }

    /* ---- auth ---- */
    suspend fun login(phone: String, password: String) =
        post("/auth/login", buildJsonObject { put("phone", phone); put("password", password) }, AuthResponse.serializer())
    suspend fun register(phone: String, password: String, name: String) =
        post("/auth/register", buildJsonObject { put("phone", phone); put("password", password); put("name", name) }, AuthResponse.serializer())
    suspend fun me() = get("/auth/me", User.serializer())

    /* ---- chat ---- */
    suspend fun sessions() = get("/sessions", SessionsResponse.serializer()).sessions
    suspend fun createSession() = post("/sessions", null, SessionSummary.serializer())
    suspend fun session(id: Long) = get("/sessions/$id", SessionDetail.serializer())
    suspend fun deleteSession(id: Long) = delete("/sessions/$id")
    suspend fun send(sessionId: Long, content: String) =
        post("/sessions/$sessionId/messages", buildJsonObject { put("content", content) }, SendMessageResponse.serializer())
    suspend fun approve(sessionId: Long, messageId: Long) =
        post("/sessions/$sessionId/approve", buildJsonObject { put("message_id", messageId) }, SendMessageResponse.serializer())
    suspend fun skipQuestions(sessionId: Long) = post("/sessions/$sessionId/skip-questions", null, SendMessageResponse.serializer())
    suspend fun cart(sessionId: Long) = get("/sessions/$sessionId/cart", Cart.serializer())
    suspend fun selectOption(itemId: Long, productId: Long) =
        post("/cart/items/$itemId/select", buildJsonObject { put("product_id", productId) }, Cart.serializer())
    suspend fun excludeItem(itemId: Long, excluded: Boolean) =
        post("/cart/items/$itemId/exclude", buildJsonObject { put("excluded", excluded) }, Cart.serializer())
    suspend fun confirmCart(sessionId: Long, giftWrap: Boolean = false, giftCard: String = "", pickup: String = "") =
        post("/sessions/$sessionId/cart/confirm", buildJsonObject {
            put("redeem_points", 0); put("gift_wrap", giftWrap); put("gift_card", giftCard); put("pickup_source", pickup); put("pickup_slot", "")
        }, JsonObject.serializer())
    suspend fun vote(sessionId: Long, messageId: Long, vote: Int, note: String = "") =
        post("/sessions/$sessionId/messages/$messageId/vote", buildJsonObject { put("vote", vote); put("note", note) }, Ok.serializer())
    suspend fun suggestions() = get("/chat/suggestions", ItemsOf.serializer(Suggestion.serializer())).items
    suspend fun recommendations() = get("/me/recommendations", ItemsOf.serializer(Recommendation.serializer())).items
    suspend fun lifecycle() = get("/me/lifecycle", ItemsOf.serializer(LifecycleDue.serializer())).items
    suspend fun answerLifecycle(id: Long, answer: String) =
        post("/me/lifecycle/$id/answer", buildJsonObject { put("answer", answer) }, LifecycleAnswer.serializer())
    suspend fun notifications() = get("/me/notifications", ItemsOf.serializer(Notification.serializer())).items
    suspend fun markNotification(id: Long) = post("/me/notifications/$id", buildJsonObject { put("action", "read") }, Ok.serializer())
    suspend fun priceAlert(productId: Long) = post("/products/$productId/alert", null, JsonObject.serializer())
    suspend fun event(kind: String, screen: String) = runCatching {
        post("/me/events", buildJsonObject { put("kind", kind); put("payload", buildJsonObject { put("screen", screen); put("app", "android") }) }, Ok.serializer())
    }

    suspend fun recognise(photo: File, source: String, sessionId: Long?): VisionResult = withContext(Dispatchers.IO) {
        val body = MultipartBody.Builder().setType(MultipartBody.FORM)
            .addFormDataPart("photo", photo.name, photo.asRequestBody("image/jpeg".toMediaType()))
            .addFormDataPart("source", source)
            .apply { if (sessionId != null) addFormDataPart("session_id", sessionId.toString()) }
            .build()
        json.decodeFromString(VisionResult.serializer(), raw("POST", "/vision/recognise", body))
    }

    /* ---- reviews ---- */
    suspend fun productReviews(productId: Long) = get("/products/$productId/reviews", ProductReviews.serializer())
    suspend fun saveReview(productId: Long, rating: Int, text: String, photos: List<String>) =
        post("/products/$productId/reviews", buildJsonObject {
            put("rating", rating); put("text", text); putJsonArray("photos") { photos.forEach { add(it) } }
        }, Review.serializer())
    suspend fun deleteMyReview(productId: Long) = delete("/products/$productId/reviews/mine")
    suspend fun reviewSummaries(ids: Collection<Long>): List<ReviewSummary> =
        if (ids.isEmpty()) emptyList() else get("/reviews/summary?ids=" + ids.joinToString(","), ItemsOf.serializer(ReviewSummary.serializer())).items
    suspend fun purchases() = get("/me/purchases", ItemsOf.serializer(Purchase.serializer())).items
    suspend fun uploadReviewPhoto(photo: File, mime: String = "image/jpeg"): UploadedFile = withContext(Dispatchers.IO) {
        val body = MultipartBody.Builder().setType(MultipartBody.FORM)
            .addFormDataPart("file", photo.name, photo.asRequestBody(mime.toMediaType()))
            .build()
        json.decodeFromString(UploadedFile.serializer(), raw("POST", "/me/files", body))
    }

    /** A server-relative link («/files/…») made absolute; anything else as is. */
    suspend fun absolute(url: String?): String? = if (url != null && url.startsWith("/")) prefs.baseUrlNow() + url else url

    /* ---- tracker ---- */
    suspend fun routine(time: String) = get("/skin/routine?time=$time", Routine.serializer())
    suspend fun rebuildRoutine(time: String) = post("/skin/routine?time=$time", null, Routine.serializer())
    suspend fun makeup() = get("/skin/makeup", Routine.serializer())
    suspend fun checks(day: String) = get("/skin/checks?day=$day", ChecksResponse.serializer()).checks
    suspend fun setCheck(c: Check) = put("/skin/checks", buildJsonObject {
        put("day", c.day); put("time_of_day", c.timeOfDay); put("step_no", c.stepNo); put("done", c.done)
    }, Check.serializer())
    suspend fun streak(days: Int = 42) = get("/skin/streak?days=$days", Streak.serializer())
    suspend fun context(lat: Double? = null, lon: Double? = null) =
        get("/skin/context" + if (lat != null && lon != null) "?lat=$lat&lon=$lon" else "", SkinContext.serializer())
    suspend fun setDayFlag(key: String, on: Boolean) = put("/skin/context/day", buildJsonObject { put("key", key); put("on", on) }, SkinContext.serializer())
    suspend fun entries(days: Int = 42) = get("/skin/entries?days=$days", EntriesResponse.serializer()).entries
    suspend fun saveEntry(e: SkinEntry, flags: Set<String>) = post("/skin/entries", buildJsonObject {
        put("date", e.date)
        e.hydration?.let { put("hydration", it) }; e.oiliness?.let { put("oiliness", it) }
        e.irritation?.let { put("irritation", it) }; e.breakouts?.let { put("breakouts", it) }; e.overall?.let { put("overall", it) }
        if (flags.isNotEmpty()) put("context", buildJsonObject { flags.forEach { put(it, true) } })
        e.note?.takeIf { it.isNotBlank() }?.let { put("note", it) }
    }, SkinEntry.serializer())
    suspend fun deleteEntry(date: String) = delete("/skin/entries/$date")
    suspend fun profile() = get("/skin/profile", SkinProfile.serializer())
    suspend fun saveProfile(p: SkinProfile) = put("/skin/profile", buildJsonObject {
        p.skinType?.let { put("skin_type", it) }
        putJsonArray("concerns") { p.concerns.forEach { add(it) } }
        putJsonArray("avoid_inci") { p.avoidInci.forEach { add(it) } }
        p.budget?.let { put("budget", it) }
        put("cycle_opt_in", p.cycleOptIn)
        p.cycleLength?.let { put("cycle_length", it) }
        p.cycleLastOn?.let { put("cycle_last_on", it) }
    }, SkinProfile.serializer())
    suspend fun timeline() = get("/skin/timeline", ItemsOf.serializer(TimelineItem.serializer())).items
    suspend fun challenges() = get("/skin/challenges", ItemsOf.serializer(Challenge.serializer())).items
    suspend fun joinChallenge(id: Long) = post("/skin/challenges/$id/join", null, ItemsOf.serializer(Challenge.serializer())).items
    suspend fun family() = get("/me/family", ItemsOf.serializer(FamilyMember.serializer())).items
    suspend fun saveFamily(m: FamilyMember): FamilyMember {
        val body = buildJsonObject {
            put("name", m.name); put("relation", m.relation); put("age_group", m.ageGroup); put("skin_type", m.skinType)
            putJsonArray("concerns") { m.concerns.forEach { add(it) } }; putJsonArray("avoid_inci") { m.avoidInci.forEach { add(it) } }; put("note", m.note)
        }
        return if (m.id == 0L) post("/me/family", body, FamilyMember.serializer()) else put("/me/family/${m.id}", body, FamilyMember.serializer())
    }
    suspend fun deleteFamily(id: Long) = delete("/me/family/$id")
    suspend fun profile360() = get("/me/profile", Client360.serializer())
    suspend fun setMemory(on: Boolean) = put("/me/settings", buildJsonObject { put("memory_enabled", on) }, Ok.serializer())
    suspend fun deleteNote(id: Long) = delete("/me/notes/$id")

    @kotlinx.serialization.Serializable
    data class SessionsResponse(val sessions: List<SessionSummary> = emptyList())
}
