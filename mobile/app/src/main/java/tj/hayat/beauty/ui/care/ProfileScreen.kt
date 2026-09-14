package tj.hayat.beauty.ui.care

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import kotlinx.coroutines.launch
import tj.hayat.beauty.App
import tj.hayat.beauty.data.*
import tj.hayat.beauty.ui.common.*
import tj.hayat.beauty.ui.glass.LocalGlass
import tj.hayat.beauty.ui.glass.glass
import tj.hayat.beauty.ui.glass.glassSource
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.LocalPalette

private val SKIN = listOf("dry" to "Сухая", "normal" to "Нормальная", "combination" to "Комбинированная", "oily" to "Жирная", "sensitive" to "Чувствительная")
private val SKIN_HINT = mapOf("dry" to "стягивает, шелушится", "normal" to "ровная, без блеска", "combination" to "блестит Т-зона", "oily" to "блеск к середине дня", "sensitive" to "краснеет от нового")
private val CONCERNS = listOf("dehydration" to "Обезвоженность", "acne" to "Высыпания", "redness" to "Покраснения", "pores" to "Поры", "pigmentation" to "Пигментация", "dullness" to "Тусклость", "aging" to "Возрастные изменения", "barrier" to "Ослабленный барьер")

class ProfileViewModel : ViewModel() {
    private val api get() = App.instance.api
    var profile by mutableStateOf<SkinProfile?>(null); private set
    var client by mutableStateOf<Client360?>(null); private set
    var family by mutableStateOf<List<FamilyMember>>(emptyList()); private set
    var notifications by mutableStateOf<List<Notification>>(emptyList()); private set
    var busy by mutableStateOf(false); private set
    var saved by mutableStateOf(false); private set
    var error by mutableStateOf(""); private set

    init { load() }
    fun load() = viewModelScope.launch {
        runCatching { api.profile() }.onSuccess { profile = it }.onFailure { profile = SkinProfile() }
        runCatching { api.profile360() }.onSuccess { client = it }
        runCatching { api.family() }.onSuccess { family = it }
        runCatching { api.notifications() }.onSuccess { notifications = it }
    }
    fun save(p: SkinProfile) = viewModelScope.launch {
        busy = true; saved = false
        try { profile = api.saveProfile(p); saved = true } catch (e: Exception) { error = e.message ?: "Не удалось сохранить" } finally { busy = false }
    }
    fun saveFamily(m: FamilyMember, onDone: () -> Unit) = viewModelScope.launch {
        busy = true
        try { api.saveFamily(m); family = api.family(); onDone() } catch (e: Exception) { error = e.message ?: "Ошибка" } finally { busy = false }
    }
    fun deleteFamily(id: Long) = viewModelScope.launch { runCatching { api.deleteFamily(id) }; family = family.filter { it.id != id } }
    fun setMemory(on: Boolean) = viewModelScope.launch { runCatching { api.setMemory(on) }; runCatching { api.profile360() }.onSuccess { client = it } }
    fun deleteNote(id: Long) = viewModelScope.launch { runCatching { api.deleteNote(id) }; runCatching { api.profile360() }.onSuccess { client = it } }
    fun markRead(id: Long) = viewModelScope.launch { runCatching { api.markNotification(id) }; notifications = notifications.map { if (it.id == id) it.copy(readAt = "now") else it } }
    fun clearError() { error = "" }
}

/** The person: skin profile, the people they buy for, what the shop remembers, settings, sign out. */
@Composable
fun ProfileScreen(bottomInset: Dp, vm: ProfileViewModel = viewModel()) {
    val p = LocalPalette.current
    val app = App.instance
    val scope = rememberCoroutineScope()
    val name by app.prefs.name.collectAsState(initial = "")
    val phone by app.prefs.phone.collectAsState(initial = "")
    val theme by app.prefs.theme.collectAsState(initial = "system")
    val profile = vm.profile
    var skin by remember(profile) { mutableStateOf(profile?.skinType.orEmpty()) }
    var concerns by remember(profile) { mutableStateOf(profile?.concerns?.toSet() ?: emptySet()) }
    var avoid by remember(profile) { mutableStateOf(profile?.avoidInci ?: emptyList()) }
    var avoidDraft by remember { mutableStateOf("") }
    var budget by remember(profile) { mutableStateOf(profile?.budget?.let { if (it % 1.0 == 0.0) it.toInt().toString() else it.toString() }.orEmpty()) }
    var cycleOn by remember(profile) { mutableStateOf(profile?.cycleOptIn ?: false) }
    var cycleLength by remember(profile) { mutableStateOf(profile?.cycleLength?.toString() ?: "28") }
    var cycleLast by remember(profile) { mutableStateOf(profile?.cycleLastOn.orEmpty()) }
    var familyDraft by remember { mutableStateOf<FamilyMember?>(null) }
    val filled = listOf(skin.isNotBlank(), concerns.isNotEmpty(), avoid.isNotEmpty(), budget.isNotBlank()).count { it }

    Box(Modifier.fillMaxSize()) {
        StatusScrim(Modifier.align(Alignment.TopCenter).zIndex(1f))
        LazyColumn(Modifier.fillMaxSize().imePadding().glassSource(LocalGlass.current), contentPadding = PaddingValues(16.dp, 108.dp, 16.dp, bottomInset + 24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item {
                Card {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Box(Modifier.size(52.dp).clip(CircleShape).background(Brand), contentAlignment = Alignment.Center) { Text((name.ifBlank { phone }).take(2).uppercase(), color = Color.White, fontWeight = FontWeight.Bold) }
                        Column(Modifier.weight(1f)) { Text(name.ifBlank { "Профиль" }, style = MaterialTheme.typography.titleLarge); Text(phone, style = MaterialTheme.typography.bodySmall) }
                    }
                    Spacer(Modifier.height(10.dp))
                    LinearProgressIndicator(progress = { filled / 4f }, modifier = Modifier.fillMaxWidth().height(6.dp).clip(CircleShape), color = Brand, trackColor = p.surface2, gapSize = 0.dp, drawStopIndicator = {})
                    Text(if (filled == 4) "профиль заполнен — план собирается под вас" else "заполнено $filled из 4: тип кожи, задачи, что обойти, бюджет", style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp))
                }
            }
            item {
                Card {
                    Text("О вашей коже", style = MaterialTheme.typography.titleLarge)
                    Eyebrow("Тип кожи"); Spacer(Modifier.height(6.dp))
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        SKIN.forEach { (code, label) -> Pill("$label · ${SKIN_HINT[code]}", selected = skin == code) { skin = if (skin == code) "" else code } }
                    }
                    Spacer(Modifier.height(12.dp)); Eyebrow("Что беспокоит"); Spacer(Modifier.height(6.dp))
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        CONCERNS.forEach { (code, label) -> Pill(label, selected = code in concerns) { concerns = if (code in concerns) concerns - code else concerns + code } }
                    }
                    Spacer(Modifier.height(12.dp)); Eyebrow("Не использовать · INCI"); Spacer(Modifier.height(6.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Field(avoidDraft, { avoidDraft = it }, "Retinol, Parfum…", Modifier.weight(1f))
                        GhostButton("Добавить", enabled = avoidDraft.isNotBlank()) { avoid = (avoid + avoidDraft.trim()).distinct(); avoidDraft = "" }
                    }
                    if (avoid.isNotEmpty()) FlowRow(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        avoid.forEach { a -> Pill("$a ×") { avoid = avoid - a } }
                    }
                    Spacer(Modifier.height(12.dp)); Eyebrow("Ориентир по бюджету, сомони"); Spacer(Modifier.height(6.dp))
                    Field(budget, { budget = it.filter { c -> c.isDigit() } }, "500", keyboard = KeyboardType.Number)
                    Spacer(Modifier.height(12.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) { Text("Учитывать цикл", style = MaterialTheme.typography.titleSmall); Text("по желанию; выключите — и данные удалятся", style = MaterialTheme.typography.bodySmall) }
                        Switch(cycleOn, { cycleOn = it }, colors = SwitchDefaults.colors(checkedTrackColor = Brand))
                    }
                    if (cycleOn) Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Field(cycleLength, { cycleLength = it.filter { c -> c.isDigit() } }, "28 дней", Modifier.weight(1f), keyboard = KeyboardType.Number)
                        Field(cycleLast, { cycleLast = it }, "первый день: 2026-09-01", Modifier.weight(1.4f))
                    }
                    if (vm.error.isNotBlank()) { Spacer(Modifier.height(8.dp)); Notice(vm.error, "danger") }
                    Spacer(Modifier.height(12.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(if (vm.saved) "Сохранено · план соберётся заново" else "После сохранения план соберётся заново сам.", style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
                        PrimaryButton("Сохранить", busy = vm.busy) {
                            vm.save(SkinProfile(skinType = skin.ifBlank { null }, concerns = concerns.toList(), avoidInci = avoid, budget = budget.toDoubleOrNull(),
                                cycleOptIn = cycleOn, cycleLength = if (cycleOn) cycleLength.toIntOrNull() else null, cycleLastOn = if (cycleOn && cycleLast.isNotBlank()) cycleLast else null))
                        }
                    }
                }
            }
            item {
                Card {
                    Text("Близкие", style = MaterialTheme.typography.titleLarge)
                    Text("Кому вы ещё покупаете — ассистент будет помнить их кожу.", style = MaterialTheme.typography.bodySmall)
                    vm.family.forEach { m ->
                        Divider()
                        Row(Modifier.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text(m.name, style = MaterialTheme.typography.titleSmall)
                                Text(listOf(m.relation, m.ageGroup, SKIN.firstOrNull { it.first == m.skinType }?.second?.let { "кожа ${it.lowercase()}" }, m.note).filter { it?.isNotBlank() == true }.joinToString(" · "), style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            }
                            TextButton(onClick = { familyDraft = m }) { Text("Изменить") }
                            TextButton(onClick = { vm.deleteFamily(m.id) }) { Text("Убрать", color = p.danger) }
                        }
                    }
                    val d = familyDraft
                    if (d != null) {
                        Spacer(Modifier.height(8.dp))
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Field(d.name, { familyDraft = d.copy(name = it) }, "Имя")
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Field(d.relation, { familyDraft = d.copy(relation = it) }, "Кто: муж, дочь", Modifier.weight(1f))
                                Field(d.ageGroup, { familyDraft = d.copy(ageGroup = it) }, "Возраст", Modifier.weight(1f))
                            }
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                SKIN.forEach { (code, label) -> Pill(label, selected = d.skinType == code) { familyDraft = d.copy(skinType = if (d.skinType == code) "" else code) } }
                            }
                            Field(d.note, { familyDraft = d.copy(note = it) }, "Заметка: не любит запахи")
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                GhostButton("Отмена") { familyDraft = null }
                                PrimaryButton("Сохранить", enabled = d.name.isNotBlank(), busy = vm.busy) { vm.saveFamily(d) { familyDraft = null } }
                            }
                        }
                    } else {
                        Spacer(Modifier.height(8.dp)); GhostButton("+ Добавить человека") { familyDraft = FamilyMember() }
                    }
                }
            }
            item {
                val c = vm.client
                Card {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("Что мы о вас знаем", style = MaterialTheme.typography.titleLarge, modifier = Modifier.weight(1f))
                        Switch(c?.card?.memoryEnabled ?: true, { vm.setMemory(it) }, colors = SwitchDefaults.colors(checkedTrackColor = Brand))
                    }
                    Text("Карточка, которую читает ассистент: профиль, чеки, план и ваши слова в чатах. Любую заметку можно удалить; память можно выключить.", style = MaterialTheme.typography.bodySmall)
                    if (c != null) {
                        Spacer(Modifier.height(8.dp))
                        c.card.brands?.takeIf { it.isNotEmpty() }?.let { Text("Берёте марки: ${it.joinToString()}", style = MaterialTheme.typography.bodyMedium) }
                        Text("Покупок по чекам: ${c.card.purchases} · разговоров: ${c.card.chats} · баллов Refresh: ${c.points}", style = MaterialTheme.typography.bodySmall)
                        c.notes.forEach { n ->
                            Divider()
                            Row(Modifier.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(n.text, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
                                TextButton(onClick = { vm.deleteNote(n.id) }) { Text("Удалить", color = p.muted) }
                            }
                        }
                    }
                }
            }
            if (vm.notifications.isNotEmpty()) item {
                Card {
                    Text("Уведомления", style = MaterialTheme.typography.titleLarge)
                    vm.notifications.take(8).forEach { n ->
                        Divider()
                        Row(Modifier.clickable { vm.markRead(n.id) }.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Box(Modifier.size(8.dp).clip(CircleShape).background(if (n.readAt == null) Brand else p.line))
                            Column(Modifier.weight(1f)) { Text(n.title, style = MaterialTheme.typography.titleSmall); Text(n.body, style = MaterialTheme.typography.bodySmall, maxLines = 3, overflow = TextOverflow.Ellipsis) }
                        }
                    }
                }
            }
            item {
                Card {
                    Text("Оформление", style = MaterialTheme.typography.titleLarge)
                    Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        listOf("system" to "Как в системе", "light" to "Светлая", "dark" to "Тёмная").forEach { (k, label) -> Pill(label, selected = theme == k) { scope.launch { app.prefs.setTheme(k) } } }
                    }
                    Spacer(Modifier.height(14.dp))
                    GhostButton("Выйти", Modifier.fillMaxWidth()) { scope.launch { app.prefs.setSession(null, "", "") } }
                }
            }
        }
        Row(Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(horizontal = 16.dp, vertical = 8.dp).zIndex(2f).fillMaxWidth().glass(CircleShape, strong = true).padding(horizontal = 18.dp, vertical = 14.dp)) {
            Text("Профиль", style = MaterialTheme.typography.titleMedium)
        }
    }
}
