package tj.hayat.beauty.ui.care

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.location.LocationManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.core.content.ContextCompat
import androidx.lifecycle.viewmodel.compose.viewModel
import tj.hayat.beauty.data.*
import tj.hayat.beauty.ui.common.*
import tj.hayat.beauty.ui.glass.LocalGlass
import tj.hayat.beauty.ui.glass.glass
import tj.hayat.beauty.ui.glass.glassSource
import tj.hayat.beauty.ui.product.ProductSheet
import tj.hayat.beauty.ui.product.Stars
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.BrandSoft
import tj.hayat.beauty.ui.theme.LocalPalette
import java.text.SimpleDateFormat
import java.util.Locale

/** The tracker: today, the diary and the shelf behind a glass segmented control. */
@Composable
fun CareScreen(bottomInset: Dp, vm: CareViewModel = viewModel()) {
    val p = LocalPalette.current
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var screen by rememberSaveable { mutableStateOf("today") }
    var product by remember { mutableStateOf<ProductRef?>(null) }

    // The weather for where the person is, with their consent; the shop's city otherwise.
    val askLocation = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        if (ok) {
            val lm = ctx.getSystemService(Context.LOCATION_SERVICE) as LocationManager
            val loc = runCatching { lm.getLastKnownLocation(LocationManager.NETWORK_PROVIDER) ?: lm.getLastKnownLocation(LocationManager.GPS_PROVIDER) }.getOrNull()
            if (loc != null) vm.load(loc.latitude, loc.longitude)
        }
    }

    Box(Modifier.fillMaxSize()) {
        StatusScrim(Modifier.align(Alignment.TopCenter).zIndex(1f))
        when (screen) {
            "today" -> TodayList(vm, bottomInset) { if (ContextCompat.checkSelfPermission(ctx, Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED) askLocation.launch(Manifest.permission.ACCESS_COARSE_LOCATION) else askLocation.launch(Manifest.permission.ACCESS_COARSE_LOCATION) }
            "diary" -> DiaryList(vm, bottomInset)
            else -> ShelfList(vm, bottomInset, onProduct = { product = it })
        }
        Row(
            Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(horizontal = 16.dp, vertical = 8.dp).zIndex(2f)
                .fillMaxWidth().glass(CircleShape, strong = true).padding(5.dp),
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            listOf("today" to "Сегодня", "diary" to "Дневник", "shelf" to "Средства").forEach { (k, label) ->
                val on = screen == k
                Box(Modifier.weight(1f).clip(CircleShape).background(if (on) p.surface else Color.Transparent).clickable { screen = k }.padding(vertical = 10.dp), contentAlignment = Alignment.Center) {
                    Text(label, style = MaterialTheme.typography.labelLarge.copy(color = if (on) p.text else p.muted))
                }
            }
        }
        if (vm.error.isNotBlank()) Snackbar(Modifier.align(Alignment.BottomCenter).padding(bottom = bottomInset + 8.dp, start = 16.dp, end = 16.dp), action = { TextButton(onClick = vm::clearError) { Text("Ок") } }) { Text(vm.error) }
    }
    product?.let { ref -> ProductSheet(ref, onClose = { product = null; vm.reloadPurchases() }) }
}

private fun dayLabel(iso: String): String = runCatching {
    val d = SimpleDateFormat("yyyy-MM-dd", Locale.US).parse(iso)!!
    SimpleDateFormat("d MMM", Locale("ru")).format(d)
}.getOrDefault(iso)

/* ---- Today ---------------------------------------------------------------- */

@Composable
private fun TodayList(vm: CareViewModel, bottomInset: Dp, onLocate: () -> Unit) {
    val p = LocalPalette.current
    val routine = vm.routines[vm.tab]
    val done = vm.checks.filter { it.timeOfDay == vm.tab && it.done }.map { it.stepNo }.toSet()
    val steps = routine?.steps.orEmpty()
    val total = steps.count { it.productId != null }
    LazyColumn(Modifier.fillMaxSize().imePadding().glassSource(LocalGlass.current), contentPadding = PaddingValues(16.dp, 108.dp, 16.dp, bottomInset + 24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item {
            val w = vm.context?.weather
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(SimpleDateFormat("EEEE, d MMMM", Locale("ru")).format(java.util.Date()).replaceFirstChar { it.uppercase() }, style = MaterialTheme.typography.headlineSmall)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (w != null) {
                        Pill("${w.tempC.toInt()}° ${w.text} · ${w.place}")
                        Pill("УФ ${w.uvMax.toInt()}${w.uvLevel?.let { " · " + uvRu(it) } ?: ""}${w.uvHours?.let { " · $it" } ?: ""}", accent = w.uvMax >= 6)
                    }
                    vm.context?.season?.takeIf { it.key != "mid" }?.let { Pill(it.title, accent = true) }
                    Pill("Моё место") { onLocate() }
                }
            }
        }
        val tips = vm.context?.tips.orEmpty()
        if (tips.isNotEmpty()) item {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) { tips.take(4).forEach { t -> Notice(t.text, if (t.kind == "spf" || t.kind == "uv") "warn" else "info") } }
        }
        vm.context?.flags?.let { flags -> item {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Eyebrow("Ритм дня · меняет советы, не план")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    flags.forEach { f -> Pill(f.label, selected = vm.context?.rhythm?.today?.contains(f.key) == true) { vm.toggleFlag(f.key) } }
                }
            }
        } }
        if (vm.lifecycle.isNotEmpty()) item {
            val l = vm.lifecycle.first()
            Row(Modifier.fillMaxWidth().glass(MaterialTheme.shapes.large).padding(12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Thumb(l.imageUrl, 40.dp)
                Column(Modifier.weight(1f)) {
                    Text("Похоже, заканчивается", style = MaterialTheme.typography.labelSmall)
                    Text(l.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                Text("в чате", color = Brand, style = MaterialTheme.typography.labelLarge)
            }
        }
        item {
            Card {
                Row(Modifier.fillMaxWidth().clip(CircleShape).background(p.surface2).padding(3.dp), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                    listOf("morning" to "Утро", "evening" to "Вечер", "makeup" to "Макияж").forEach { (k, label) ->
                        val on = vm.tab == k
                        Box(Modifier.weight(1f).clip(CircleShape).background(if (on) p.surface else Color.Transparent).clickable { vm.selectTab(k) }.padding(vertical = 9.dp), contentAlignment = Alignment.Center) {
                            Text(label, style = MaterialTheme.typography.labelLarge.copy(color = if (on) p.text else p.muted))
                        }
                    }
                }
                Spacer(Modifier.height(12.dp))
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Box(contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(progress = { if (total == 0) 0f else done.size.toFloat() / total }, modifier = Modifier.size(56.dp), color = Brand, trackColor = p.surface2, strokeWidth = 6.dp)
                        Text(if (total == 0) "—" else "${done.size}/$total", style = MaterialTheme.typography.labelLarge)
                    }
                    Column(Modifier.weight(1f)) {
                        Text(when { total == 0 -> "Плана пока нет"; done.size == total -> "Всё сделано"; else -> "${done.size} из $total шагов" }, style = MaterialTheme.typography.titleMedium)
                        Text(when (vm.tab) { "makeup" -> "базовый макияж по порядку"; "morning" -> "утренний уход"; else -> "вечерний уход" }, style = MaterialTheme.typography.bodySmall)
                    }
                    if (vm.tab != "makeup") GhostButton("Заново") { vm.rebuild() }
                }
                Spacer(Modifier.height(8.dp))
                if (vm.routineLoading && routine == null) { Skeleton(56.dp); Spacer(Modifier.height(8.dp)); Skeleton(56.dp) }
                steps.forEach { s ->
                    Divider()
                    StepRow(s, done = s.stepNo in done, empty = s.productId == null, note = vm.context?.rhythm?.stepNotes?.firstOrNull { it.kind == s.kind }) { vm.check(s.stepNo, it) }
                }
                routine?.rationale?.let { Spacer(Modifier.height(8.dp)); Text(it, style = MaterialTheme.typography.bodySmall) }
                if (routine != null && routine.total > 0) Text("Набор: ${money(routine.total)}", style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 6.dp))
            }
        }
        item { StreakCard(vm.streak) }
        if (vm.challenges.isNotEmpty()) item {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                SectionHead("Челленджи", "серия и записи — за баллы")
                vm.challenges.forEach { c ->
                    Card {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) { Text(c.title, style = MaterialTheme.typography.titleSmall); Text(c.text, style = MaterialTheme.typography.bodySmall) }
                            Text("+${c.points}", color = Brand, fontWeight = FontWeight.SemiBold)
                        }
                        Spacer(Modifier.height(8.dp))
                        if (c.joined) LinearProgressIndicator(progress = { (c.progress.toFloat() / c.target).coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth().height(6.dp).clip(CircleShape), color = Brand, trackColor = p.surface2, gapSize = 0.dp, drawStopIndicator = {})
                        else GhostButton("Участвую") { vm.join(c.id) }
                    }
                }
            }
        }
    }
}

private fun uvRu(level: String) = when (level) { "low" -> "низкий"; "moderate" -> "умеренный"; "high" -> "высокий"; "very_high" -> "очень высокий"; "extreme" -> "экстремальный"; else -> level }

@Composable
private fun StepRow(s: RoutineStep, done: Boolean, empty: Boolean, note: StepNote?, onCheck: (Boolean) -> Unit) {
    val p = LocalPalette.current
    var open by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().animateContentSize().clickable(enabled = !empty) { open = !open }.padding(vertical = 10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Tick(done, enabled = !empty) { onCheck(it) }
            Thumb(s.imageUrl, 44.dp)
            Column(Modifier.weight(1f)) {
                Eyebrow("${s.stepNo}. ${s.kind}")
                if (empty) Text(s.note ?: "в наличии сейчас ничего не подошло под этот шаг", style = MaterialTheme.typography.bodySmall)
                else Text(s.name.orEmpty(), style = MaterialTheme.typography.titleSmall.copy(color = if (done) p.muted else p.text, textDecoration = if (done) TextDecoration.LineThrough else null), maxLines = 2, overflow = TextOverflow.Ellipsis)
                val meta = listOfNotNull(s.brand, s.frequency ?: s.`when`).joinToString(" · ")
                if (meta.isNotBlank()) Text(meta, style = MaterialTheme.typography.bodySmall)
                note?.let { Text(if (it.skip) "сегодня лучше пропустить · ${it.text}" else it.text, style = MaterialTheme.typography.bodySmall.copy(color = if (it.skip) p.warn else p.muted)) }
            }
            s.price?.let { Text(money(it), style = MaterialTheme.typography.labelLarge) }
        }
        if (open && s.guide != null) {
            Column(Modifier.padding(start = 56.dp, top = 8.dp).fillMaxWidth().clip(MaterialTheme.shapes.medium).background(p.surface2).padding(10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text("Сколько: ${s.guide.amount}", style = MaterialTheme.typography.bodySmall.copy(color = p.text))
                Text(s.guide.how, style = MaterialTheme.typography.bodySmall)
                if (s.guide.waitSeconds > 0) Text("Подождите ${s.guide.waitSeconds / 60} мин перед следующим шагом", style = MaterialTheme.typography.bodySmall)
                s.daysSupply?.takeIf { it > 0 }?.let { Text("Хватит примерно на $it дн.", style = MaterialTheme.typography.bodySmall) }
            }
        }
    }
}

/** The round tick that fills with the brand and draws its mark. */
@Composable
fun Tick(checked: Boolean, enabled: Boolean = true, onChange: (Boolean) -> Unit) {
    val p = LocalPalette.current
    Box(
        Modifier.size(28.dp).clip(CircleShape).background(if (checked) Brand else p.surface)
            .border(2.dp, if (checked) Brand else if (enabled) p.line else p.surface2, CircleShape)
            .clickable(enabled = enabled) { onChange(!checked) },
        contentAlignment = Alignment.Center,
    ) { if (checked) Icon(Icons.Rounded.Check, null, tint = Color.White, modifier = Modifier.size(16.dp)) }
}

@Composable
private fun StreakCard(streak: Streak?) {
    val p = LocalPalette.current
    Card {
        Row(verticalAlignment = Alignment.Bottom) {
            Text("${streak?.current ?: 0}", style = MaterialTheme.typography.displaySmall.copy(color = Brand))
            Column(Modifier.padding(start = 8.dp, bottom = 4.dp)) {
                Text("${plural(streak?.current ?: 0, "день", "дня", "дней")} подряд", style = MaterialTheme.typography.titleSmall)
                Text("лучшая серия ${streak?.best ?: 0} · полный уход утром и вечером", style = MaterialTheme.typography.bodySmall)
            }
        }
        Spacer(Modifier.height(10.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            streak?.days?.takeLast(14)?.forEach { d ->
                Box(Modifier.weight(1f).height(10.dp).clip(RoundedCornerShape(3.dp)).background(if (d.complete) Brand else if (d.morning + d.evening > 0) BrandSoft else p.surface2))
            }
        }
    }
}

/* ---- Diary --------------------------------------------------------------- */

@Composable
private fun DiaryList(vm: CareViewModel, bottomInset: Dp) {
    val p = LocalPalette.current
    var date by rememberSaveable { mutableStateOf(vm.today) }
    val current = vm.entries.firstOrNull { it.date == date }
    val axes = listOf("hydration" to "Увлажнённость", "oiliness" to "Жирность", "irritation" to "Раздражение", "breakouts" to "Высыпания", "overall" to "В целом")
    var values by remember(date, current) { mutableStateOf(mapOf("hydration" to current?.hydration, "oiliness" to current?.oiliness, "irritation" to current?.irritation, "breakouts" to current?.breakouts, "overall" to current?.overall)) }
    var flags by remember(date, current) { mutableStateOf(current?.context?.keys?.toSet() ?: emptySet()) }
    var note by remember(date, current) { mutableStateOf(current?.note.orEmpty()) }
    val written = vm.entries.map { it.date }.toSet()

    LazyColumn(Modifier.fillMaxSize().imePadding().glassSource(LocalGlass.current), contentPadding = PaddingValues(16.dp, 108.dp, 16.dp, bottomInset + 24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item {
            Column {
                Text("Дневник кожи", style = MaterialTheme.typography.headlineSmall)
                Text("${vm.entries.size} ${plural(vm.entries.size, "запись", "записи", "записей")} за шесть недель · без диагнозов", style = MaterialTheme.typography.bodySmall)
            }
        }
        item {
            Card {
                Eyebrow("Шесть недель · уход и записи")
                Spacer(Modifier.height(8.dp))
                val days = vm.streak?.days.orEmpty()
                val cols = 7
                val offset = if (days.isNotEmpty()) (weekday(days.first().day) + 6) % 7 else 0
                val cells = List(offset) { null } + days
                cells.chunked(cols).forEach { row ->
                    Row(Modifier.fillMaxWidth().padding(vertical = 2.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        row.forEach { d ->
                            if (d == null) Spacer(Modifier.weight(1f).aspectRatio(1f)) else {
                                val future = d.day > vm.today
                                val bg = when { d.complete -> Brand; d.morning + d.evening > 0 -> BrandSoft; else -> p.surface2 }
                                Box(Modifier.weight(1f).aspectRatio(1f).clip(RoundedCornerShape(8.dp)).background(if (future) Color.Transparent else bg)
                                    .border(if (d.day == date) 2.dp else 0.dp, if (d.day == date) p.text else Color.Transparent, RoundedCornerShape(8.dp))
                                    .clickable(enabled = !future) { date = d.day }, contentAlignment = Alignment.Center) {
                                    Text(d.day.takeLast(2).trimStart('0'), style = MaterialTheme.typography.labelMedium.copy(color = if (d.complete) Color.White else if (future) p.faint else p.text))
                                    if (d.day in written) Box(Modifier.align(Alignment.BottomCenter).padding(bottom = 3.dp).size(4.dp).clip(CircleShape).background(if (d.complete) Color.White else p.text))
                                }
                            }
                        }
                        repeat(cols - row.size) { Spacer(Modifier.weight(1f).aspectRatio(1f)) }
                    }
                }
            }
        }
        item {
            Card {
                Text(when (date) { vm.today -> "Сегодня"; else -> dayLabel(date) }, style = MaterialTheme.typography.titleLarge)
                if (current != null) Text("запись есть, можно исправить", style = MaterialTheme.typography.bodySmall)
                Spacer(Modifier.height(8.dp))
                axes.forEach { (k, label) ->
                    Text(label, style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp, bottom = 4.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        (1..5).forEach { n ->
                            val on = values[k] == n
                            Box(Modifier.weight(1f).height(40.dp).clip(MaterialTheme.shapes.small).background(if (on) Brand else p.surface2).clickable { values = values + (k to if (on) null else n) }, contentAlignment = Alignment.Center) {
                                Text("$n", color = if (on) Color.White else p.text, fontWeight = FontWeight.Medium)
                            }
                        }
                    }
                }
                Spacer(Modifier.height(10.dp))
                Eyebrow("Что было")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 6.dp)) {
                    vm.context?.flags?.forEach { f -> Pill(f.label, selected = f.key in flags) { flags = if (f.key in flags) flags - f.key else flags + f.key } }
                }
                Spacer(Modifier.height(10.dp))
                Field(note, { note = it }, "Заметка: например, попробовала новую сыворотку", singleLine = false)
                Spacer(Modifier.height(10.dp))
                val answered = values.values.count { it != null }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(if (answered == 0) "Отметьте хотя бы одну шкалу" else "$answered из 5 отмечено", style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
                    if (current != null) TextButton(onClick = { vm.deleteEntry(date) }) { Text("Удалить", color = p.danger) }
                    PrimaryButton(if (current != null) "Сохранить" else "Записать день", enabled = answered > 0, busy = vm.busy) {
                        vm.saveEntry(SkinEntry(date, values["hydration"], values["oiliness"], values["irritation"], values["breakouts"], values["overall"], note = note), flags) {}
                    }
                }
            }
        }
        if (vm.entries.isNotEmpty()) item {
            Card {
                Eyebrow("Записи")
                vm.entries.take(14).forEach { e ->
                    Divider()
                    Row(Modifier.fillMaxWidth().clickable { date = e.date }.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(dayLabel(e.date), style = MaterialTheme.typography.titleSmall, modifier = Modifier.width(64.dp))
                        Text(listOfNotNull(e.hydration?.let { "увл $it" }, e.oiliness?.let { "жирн $it" }, e.irritation?.let { "разд $it" }, e.breakouts?.let { "высып $it" }, e.overall?.let { "общ $it" }, e.note?.takeIf { it.isNotBlank() }).joinToString(" · "),
                            style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f), maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
    }
}

private fun weekday(iso: String): Int = runCatching {
    val c = java.util.Calendar.getInstance(); c.time = SimpleDateFormat("yyyy-MM-dd", Locale.US).parse(iso)!!; c.get(java.util.Calendar.DAY_OF_WEEK) - 1
}.getOrDefault(0)

/* ---- Shelf --------------------------------------------------------------- */

@Composable
private fun ShelfList(vm: CareViewModel, bottomInset: Dp, onProduct: (ProductRef) -> Unit) {
    val p = LocalPalette.current
    val shelf = (vm.routines["morning"]?.steps.orEmpty() + vm.routines["evening"]?.steps.orEmpty()).filter { it.productId != null }.distinctBy { it.productId }
    val unrated = vm.purchases.count { !it.reviewed }
    LazyColumn(Modifier.fillMaxSize().imePadding().glassSource(LocalGlass.current), contentPadding = PaddingValues(16.dp, 108.dp, 16.dp, bottomInset + 24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item { Text("Мои средства", style = MaterialTheme.typography.headlineSmall) }
        if (vm.purchases.isNotEmpty()) item {
            Card {
                Row(verticalAlignment = Alignment.Bottom) {
                    Eyebrow("Куплено · ${vm.purchases.size}")
                    Spacer(Modifier.weight(1f))
                    if (unrated > 0) Text("$unrated без отзыва", style = MaterialTheme.typography.labelSmall.copy(color = Brand))
                }
                Text("Оцените то, что попробовали: отзыв увидят другие покупатели, а ассистент будет советовать точнее.", style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 4.dp))
                vm.purchases.take(12).forEach { b ->
                    Divider()
                    Row(
                        Modifier.clickable { onProduct(ProductRef(b.productId, b.name, b.imageUrl, b.price, b.brand)) }.padding(vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Thumb(b.imageUrl, 44.dp)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                            Text(b.name, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                if (b.reviewed) { Stars(b.myRating, size = 12.dp); Text("ваш отзыв", style = MaterialTheme.typography.bodySmall) }
                                else Text(listOfNotNull(b.brand, "куплено ${dayLabel(b.boughtAt.take(10))}").joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                            }
                        }
                        if (!b.reviewed) Text("Оценить", color = Brand, style = MaterialTheme.typography.labelLarge)
                        else if (b.count > 0) Text("${"%.1f".format(Locale.US, b.avg)} · ${b.count}", style = MaterialTheme.typography.labelMedium)
                    }
                }
            }
        }
        item {
            Card {
                Eyebrow("В плане ухода")
                if (shelf.isEmpty()) Text("Плана пока нет — соберите его на вкладке «Сегодня».", style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp))
                shelf.forEach { s ->
                    Divider()
                    Row(
                        Modifier.clickable { s.productId?.let { id -> onProduct(ProductRef(id, s.name.orEmpty(), s.imageUrl, s.price, s.brand)) } }.padding(vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Thumb(s.imageUrl, 40.dp)
                        Column(Modifier.weight(1f)) { Text(s.name.orEmpty(), style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis); Text(listOfNotNull(s.brand, s.kind).joinToString(" · "), style = MaterialTheme.typography.bodySmall) }
                        s.price?.let { Text(money(it), style = MaterialTheme.typography.labelLarge) }
                    }
                }
            }
        }
        item {
            Card {
                Eyebrow("Сроки · когда закончится и до какого срока хранится")
                if (vm.timeline.isEmpty()) Text("По чекам пока нечего отслеживать.", style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp))
                val span = maxOf(30, vm.timeline.maxOfOrNull { it.daysLeft } ?: 0)
                vm.timeline.forEach { t ->
                    Divider()
                    Row(Modifier.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Thumb(t.imageUrl, 36.dp)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(t.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text("закончится ${dayLabel(t.endsOn)} · хранится до ${dayLabel(t.expiresOn)}", style = MaterialTheme.typography.bodySmall)
                            LinearProgressIndicator(progress = { (t.daysLeft.toFloat() / span).coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth().height(5.dp).clip(CircleShape),
                                color = when { t.daysLeft < 0 -> p.danger; t.daysLeft <= 7 -> p.warn; else -> Brand }, trackColor = p.surface2, gapSize = 0.dp, drawStopIndicator = {})
                        }
                        Text(if (t.daysLeft < 0) "вышел" else "${t.daysLeft} дн.", style = MaterialTheme.typography.labelLarge.copy(color = when { t.daysLeft < 0 -> p.danger; t.daysLeft <= 7 -> p.warn; else -> p.text }))
                    }
                }
            }
        }
    }
}
