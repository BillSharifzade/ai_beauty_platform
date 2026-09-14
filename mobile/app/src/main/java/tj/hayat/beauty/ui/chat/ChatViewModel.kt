package tj.hayat.beauty.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.launch
import tj.hayat.beauty.App
import tj.hayat.beauty.data.*
import tj.hayat.beauty.net.ApiException
import java.io.File

/**
 * The chat's state: the open conversation, its messages and basket, the
 * list of past conversations, the chips under an empty chat. One object,
 * survives rotation, talks to the API on the IO dispatcher.
 */
class ChatViewModel : ViewModel() {
    private val api get() = App.instance.api

    var sessions by mutableStateOf<List<SessionSummary>>(emptyList()); private set
    var sessionId by mutableStateOf<Long?>(null); private set
    var title by mutableStateOf(""); private set
    var stage by mutableStateOf(""); private set
    var messages by mutableStateOf<List<ChatMessage>>(emptyList()); private set
    var cart by mutableStateOf<Cart?>(null); private set
    var refinement by mutableStateOf<Refinement?>(null); private set
    var options by mutableStateOf<List<String>>(emptyList()); private set
    var suggestions by mutableStateOf<List<Suggestion>>(emptyList()); private set
    var recommendations by mutableStateOf<List<Recommendation>>(emptyList()); private set
    var lifecycle by mutableStateOf<List<LifecycleDue>>(emptyList()); private set
    var vision by mutableStateOf<VisionResult?>(null); private set
    var sending by mutableStateOf(false); private set
    var busy by mutableStateOf(false); private set
    var error by mutableStateOf(""); private set
    var draft by mutableStateOf("")
    /** Stars for the products on screen, by product id; filled as cards appear. */
    var ratings by mutableStateOf<Map<Long, ReviewSummary>>(emptyMap()); private set

    val latestPlanId: Long? get() = messages.lastOrNull { it.plan != null }?.id
    val fresh: Boolean get() = messages.isEmpty() && vision == null

    init {
        viewModelScope.launch {
            runCatching { api.suggestions() }.onSuccess { suggestions = it }
            runCatching { api.recommendations() }.onSuccess { recommendations = it; loadRatings(it.map { r -> r.productId }) }
            runCatching { api.lifecycle() }.onSuccess { lifecycle = it }
            runCatching { api.sessions() }.onSuccess { sessions = it }
            api.event("app_open", "chat")
        }
    }

    fun newChat() {
        sessionId = null; title = ""; stage = ""; messages = emptyList(); cart = null; refinement = null; options = emptyList(); vision = null; error = ""
    }

    fun open(id: Long) = viewModelScope.launch {
        busy = true
        try {
            val d = api.session(id)
            sessionId = id
            title = d.session?.title.orEmpty()
            stage = d.session?.stage.orEmpty()
            messages = d.messages
            cart = d.cart
            refinement = d.refinement
            options = emptyList()
            vision = null
            loadRatings(d.messages.flatMap { m -> m.plan?.items?.mapNotNull { it.productId }.orEmpty() })
        } catch (e: Exception) { error = e.message ?: "Не удалось открыть чат" } finally { busy = false }
    }

    fun delete(id: Long) = viewModelScope.launch {
        runCatching { api.deleteSession(id) }
        sessions = sessions.filter { it.id != id }
        if (sessionId == id) newChat()
    }

    fun send(text: String) {
        val content = text.trim()
        if (content.isEmpty() || sending) return
        viewModelScope.launch {
            sending = true; error = ""; options = emptyList(); refinement = null
            try {
                val id = sessionId ?: api.createSession().id.also { sessionId = it }
                // The bubble appears at once; the id is local until the server's list comes back.
                messages = messages + ChatMessage(id = -System.currentTimeMillis(), role = "user", content = content)
                draft = ""
                val r = api.send(id, content)
                apply(r)
                refresh(id)
            } catch (e: ApiException) {
                error = e.message ?: "Ошибка"
            } catch (e: Exception) {
                error = "Сервер не отвечает"
            } finally { sending = false }
        }
    }

    private suspend fun refresh(id: Long) {
        val d = api.session(id)
        messages = d.messages
        cart = d.cart
        title = d.session?.title.orEmpty()
        stage = d.session?.stage.orEmpty()
        runCatching { api.sessions() }.onSuccess { sessions = it }
        loadRatings(d.messages.flatMap { m -> m.plan?.items?.mapNotNull { it.productId }.orEmpty() })
    }

    /** Fetches the stars for products not asked about yet; one call per batch. */
    private fun loadRatings(ids: Collection<Long>) {
        val missing = ids.filter { it !in ratings }.distinct()
        if (missing.isEmpty()) return
        viewModelScope.launch {
            runCatching { api.reviewSummaries(missing) }.onSuccess { list ->
                ratings = ratings + missing.associateWith { id -> list.firstOrNull { it.productId == id } ?: ReviewSummary(id, 0, 0.0) }
            }
        }
    }

    /** A failure the screen itself found (no camera, an unreadable photo). */
    fun fail(message: String) { error = message }

    private fun apply(r: SendMessageResponse) {
        stage = r.stage
        r.cart?.let { cart = it }
        options = r.options.orEmpty()
        refinement = r.refinement
    }

    fun approve(messageId: Long) = viewModelScope.launch {
        val id = sessionId ?: return@launch
        sending = true
        try { apply(api.approve(id, messageId)); refresh(id) } catch (e: Exception) { error = e.message ?: "Не удалось собрать" } finally { sending = false }
    }

    fun skipQuestions() = viewModelScope.launch {
        val id = sessionId ?: return@launch
        sending = true
        try { apply(api.skipQuestions(id)); refresh(id) } catch (e: Exception) { error = e.message ?: "Ошибка" } finally { sending = false }
    }

    fun select(itemId: Long, productId: Long) = viewModelScope.launch {
        busy = true
        try { cart = api.selectOption(itemId, productId) } catch (e: Exception) { error = e.message ?: "Ошибка" } finally { busy = false }
    }

    fun exclude(itemId: Long, excluded: Boolean) = viewModelScope.launch {
        busy = true
        try { cart = api.excludeItem(itemId, excluded) } catch (e: Exception) { error = e.message ?: "Ошибка" } finally { busy = false }
    }

    fun confirm(giftWrap: Boolean, giftCard: String, pickup: String, onDone: () -> Unit) = viewModelScope.launch {
        val id = sessionId ?: return@launch
        busy = true
        try {
            api.confirmCart(id, giftWrap, giftCard, pickup)
            refresh(id)
            onDone()
        } catch (e: ApiException) { error = e.message ?: "Не удалось подтвердить" } catch (e: Exception) { error = "Сервер не отвечает" } finally { busy = false }
    }

    fun vote(messageId: Long, v: Int, note: String = "") = viewModelScope.launch {
        val id = sessionId ?: return@launch
        runCatching { api.vote(id, messageId, v, note) }
    }

    fun answerLifecycle(item: LifecycleDue, answer: String) = viewModelScope.launch {
        busy = true
        try {
            val r = api.answerLifecycle(item.id, answer)
            lifecycle = lifecycle.filter { it.id != item.id }
            if (answer == "ended" && r.sessionId != null) open(r.sessionId)
        } catch (e: Exception) { error = e.message ?: "Ошибка" } finally { busy = false }
    }

    fun recognise(file: File) = viewModelScope.launch {
        sending = true; error = ""
        try {
            vision = api.recognise(file, "hayat:hb-online", sessionId)
        } catch (e: ApiException) { error = e.message ?: "Не разобрал фото" } catch (e: Exception) { error = "Сервер не отвечает" } finally { sending = false }
    }

    fun dismissVision() { vision = null }
    fun clearError() { error = "" }
}
