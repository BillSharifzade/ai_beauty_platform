package tj.hayat.beauty.ui.care

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.launch
import tj.hayat.beauty.App
import tj.hayat.beauty.data.*
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/** The tracker's state: today's plans and ticks, the context, the diary, the shelf. */
class CareViewModel : ViewModel() {
    private val api get() = App.instance.api
    val today: String = SimpleDateFormat("yyyy-MM-dd", Locale.US).format(Date())

    var tab by mutableStateOf("morning")
    var routines by mutableStateOf<Map<String, Routine>>(emptyMap()); private set
    var routineLoading by mutableStateOf(true); private set
    var checks by mutableStateOf<List<Check>>(emptyList()); private set
    var context by mutableStateOf<SkinContext?>(null); private set
    var streak by mutableStateOf<Streak?>(null); private set
    var entries by mutableStateOf<List<SkinEntry>>(emptyList()); private set
    var timeline by mutableStateOf<List<TimelineItem>>(emptyList()); private set
    var challenges by mutableStateOf<List<Challenge>>(emptyList()); private set
    var lifecycle by mutableStateOf<List<LifecycleDue>>(emptyList()); private set
    var purchases by mutableStateOf<List<Purchase>>(emptyList()); private set
    var busy by mutableStateOf(false); private set
    var error by mutableStateOf(""); private set

    init { load() }

    fun load(lat: Double? = null, lon: Double? = null) = viewModelScope.launch {
        api.event("app_open", "tracker")
        runCatching { api.context(lat, lon) }.onSuccess { context = it }
        runCatching { api.checks(today) }.onSuccess { checks = it }
        runCatching { api.streak() }.onSuccess { streak = it }
        runCatching { api.entries() }.onSuccess { entries = it }
        runCatching { api.timeline() }.onSuccess { timeline = it }
        runCatching { api.challenges() }.onSuccess { challenges = it }
        runCatching { api.lifecycle() }.onSuccess { lifecycle = it }
        runCatching { api.purchases() }.onSuccess { purchases = it }
        loadRoutine("morning"); loadRoutine("evening")
        routineLoading = false
    }

    private suspend fun loadRoutine(t: String) {
        runCatching { if (t == "makeup") api.makeup() else api.routine(t) }.onSuccess { routines = routines + (t to it) }
    }

    fun selectTab(t: String) {
        tab = t
        if (t == "makeup" && routines["makeup"] == null) viewModelScope.launch { loadRoutine("makeup") }
    }

    fun rebuild() = viewModelScope.launch {
        if (tab == "makeup") return@launch
        busy = true
        try { routines = routines + (tab to api.rebuildRoutine(tab)) } catch (e: Exception) { error = e.message ?: "Не удалось собрать" } finally { busy = false }
    }

    fun check(stepNo: Int, done: Boolean) {
        val next = Check(today, tab, stepNo, done)
        checks = checks.filter { !(it.timeOfDay == tab && it.stepNo == stepNo) } + next
        viewModelScope.launch {
            try { api.setCheck(next); runCatching { api.streak() }.onSuccess { streak = it } }
            catch (e: Exception) { checks = checks.filter { !(it.timeOfDay == tab && it.stepNo == stepNo) } }
        }
    }

    fun toggleFlag(key: String) = viewModelScope.launch {
        val on = context?.rhythm?.today?.contains(key) == true
        runCatching { api.setDayFlag(key, !on) }.onSuccess { context = it }
    }

    fun saveEntry(e: SkinEntry, flags: Set<String>, onDone: () -> Unit) = viewModelScope.launch {
        busy = true
        try { api.saveEntry(e, flags); runCatching { api.entries() }.onSuccess { entries = it }; runCatching { api.streak() }.onSuccess { streak = it }; onDone() }
        catch (ex: Exception) { error = ex.message ?: "Не удалось сохранить" } finally { busy = false }
    }

    fun deleteEntry(date: String) = viewModelScope.launch {
        runCatching { api.deleteEntry(date) }
        entries = entries.filter { it.date != date }
    }

    fun reloadPurchases() = viewModelScope.launch { runCatching { api.purchases() }.onSuccess { purchases = it } }
    fun join(id: Long) = viewModelScope.launch { runCatching { api.joinChallenge(id) }.onSuccess { challenges = it } }
    fun clearError() { error = "" }
}
