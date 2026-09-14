package tj.hayat.beauty.ui.chat

import android.content.Intent
import android.speech.RecognizerIntent
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.*
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.core.content.FileProvider
import kotlinx.coroutines.launch
import tj.hayat.beauty.App
import tj.hayat.beauty.data.*
import tj.hayat.beauty.ui.common.*
import tj.hayat.beauty.ui.glass.LocalGlass
import tj.hayat.beauty.ui.glass.glass
import tj.hayat.beauty.ui.glass.glassSource
import tj.hayat.beauty.ui.product.ProductSheet
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.BrandSoft
import tj.hayat.beauty.ui.theme.LocalPalette
import java.io.File
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Locale

/**
 * The chat: the app's first screen, laid out the way the assistants people
 * already know are — a drawer of past conversations on the left, a clean
 * transcript in the middle, one composer at the bottom with a «+» for the
 * camera and the gallery. The shop answers on the page under its mark; the
 * person speaks in a bubble on the right. A plan comes as a card with the
 * products in a row, «Да, собирай» under it, the basket in a sheet. Any
 * product named anywhere opens its sheet: reviews, stars, «Спросить».
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(bottomInset: Dp, vm: ChatViewModel, onMenu: () -> Unit) {
    val p = LocalPalette.current
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    var cartOpen by remember { mutableStateOf(false) }
    var product by remember { mutableStateOf<ProductRef?>(null) }
    val name by App.instance.prefs.name.collectAsState(initial = "")
    val imeBottom = WindowInsets.ime.getBottom(LocalDensity.current)
    val keyboardUp = imeBottom > 0

    // Camera: a JPEG into the app's cache, straight to the recogniser. The
    // phone's own camera app takes the picture, so no permission is needed
    // — and none is declared, which is what used to make this throw.
    var photoFile by remember { mutableStateOf<File?>(null) }
    val takePhoto = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { ok -> if (ok) photoFile?.let { vm.recognise(it) } }
    val pickPhoto = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) scope.launch {
            val f = File(ctx.cacheDir, "photos/pick-${System.currentTimeMillis()}.jpg").apply { parentFile?.mkdirs() }
            runCatching { ctx.contentResolver.openInputStream(uri)?.use { i -> f.outputStream().use { o -> i.copyTo(o) } } }
                .onSuccess { vm.recognise(f) }
                .onFailure { vm.fail("Не удалось прочитать фото") }
        }
    }
    val speak = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val said = r.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        if (!said.isNullOrBlank()) vm.draft = (vm.draft + " " + said).trim()
    }
    val startCamera: () -> Unit = {
        runCatching {
            val f = File(ctx.cacheDir, "photos/shot-${System.currentTimeMillis()}.jpg").apply { parentFile?.mkdirs() }
            photoFile = f
            takePhoto.launch(FileProvider.getUriForFile(ctx, "tj.hayat.beauty.files", f))
        }.onFailure { vm.fail("Камера недоступна на этом устройстве") }
        Unit
    }
    val startGallery: () -> Unit = { pickPhoto.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }
    val startVoice: () -> Unit = {
        runCatching {
            speak.launch(Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
                putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                putExtra(RecognizerIntent.EXTRA_LANGUAGE, "ru-RU")
                putExtra(RecognizerIntent.EXTRA_PROMPT, "Скажите, что подобрать")
            })
        }.onFailure { vm.fail("Голосовой ввод недоступен") }
        Unit
    }

    LaunchedEffect(vm.messages.size, vm.sending, keyboardUp) {
        if (vm.messages.isNotEmpty()) listState.animateScrollToItem(vm.messages.size + 3)
    }

    run {
        Box(Modifier.fillMaxSize()) {
            StatusScrim(Modifier.align(Alignment.TopCenter).zIndex(1f))

            // ---- the transcript, or the greeting. Padded by the keyboard, so
            // the last message stays above the composer while typing.
            val underComposer = (if (keyboardUp) 0.dp else bottomInset) + (if (vm.cart != null) 140.dp else 96.dp)
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize().imePadding().glassSource(LocalGlass.current),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 108.dp, bottom = underComposer),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                if (vm.fresh) {
                    item { Greeting(name, vm, onProduct = { product = it }) }
                } else {
                    items(vm.messages, key = { it.id }) { m -> MessageRow(m, vm, onOpenCart = { cartOpen = true }, onProduct = { product = it }) }
                    vm.vision?.let { v -> item { VisionCard(v, onAsk = { vm.send(it) }, onProduct = { product = it }, onDismiss = vm::dismissVision) } }
                    if (vm.refinement != null || vm.options.isNotEmpty()) item {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            vm.refinement?.let { Text(it.question, style = MaterialTheme.typography.bodyMedium) }
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                (vm.refinement?.options ?: vm.options).forEach { o -> Pill(o, accent = true) { vm.send(o) } }
                                if (vm.stage == "clarifying") Pill("Собирай как есть") { vm.skipQuestions() }
                            }
                        }
                    }
                    if (vm.sending) item { Typing() }
                }
            }

            // ---- top bar on glass
            Row(
                Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(horizontal = 16.dp, vertical = 8.dp).zIndex(2f)
                    .fillMaxWidth().glass(CircleShape, strong = true).padding(horizontal = 6.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(onClick = onMenu) { Icon(Icons.Outlined.Menu, "Чаты", tint = p.text) }
                Text(
                    if (vm.fresh) "Hayat Beauty" else vm.title.ifBlank { "Новый чат" },
                    style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f), textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                )
                IconButton(onClick = { vm.newChat() }) { Icon(Icons.Outlined.EditNote, "Новый чат", tint = p.text) }
            }

            // ---- composer on glass, above the dock — or above the keyboard.
            Column(
                Modifier.align(Alignment.BottomCenter).imePadding().padding(bottom = if (keyboardUp) 8.dp else bottomInset).padding(horizontal = 12.dp).zIndex(2f),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                AnimatedVisibility(vm.error.isNotBlank()) {
                    Row(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).background(p.danger.copy(alpha = 0.14f)).padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(vm.error, style = MaterialTheme.typography.bodySmall.copy(color = p.danger), modifier = Modifier.weight(1f))
                        TextButton(onClick = vm::clearError) { Text("Ок", color = p.danger) }
                    }
                }
                vm.cart?.let { c -> CartChip(c) { cartOpen = true } }
                Composer(vm, onCamera = startCamera, onGallery = startGallery, onVoice = startVoice)
            }
        }
    }

    if (cartOpen && vm.cart != null) CartSheet(vm, onClose = { cartOpen = false }, onProduct = { product = it })
    product?.let { ref -> ProductSheet(ref, onClose = { product = null }, onAsk = { vm.send(it) }) }
}

/* ---- Drawer: past conversations ------------------------------------------ */

/** The drawer of past chats. Lives at the shell, above the dock, so its
 *  whole height is reachable; the chat only asks for it to open. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ChatDrawer(vm: ChatViewModel, onClose: () -> Unit, onPick: (Long) -> Unit, onNew: () -> Unit) {
    val p = LocalPalette.current
    val name by App.instance.prefs.name.collectAsState(initial = "")
    val phone by App.instance.prefs.phone.collectAsState(initial = "")
    val haptic = LocalHapticFeedback.current
    var query by remember { mutableStateOf("") }
    val shown = vm.sessions.filter { query.isBlank() || it.title.contains(query, ignoreCase = true) }
    val groups = shown.groupBy { whenLabel(it.updatedAt) }
    ModalDrawerSheet(drawerContainerColor = Color.Transparent, drawerShape = RoundedCornerShape(topEnd = 28.dp, bottomEnd = 28.dp), windowInsets = WindowInsets(0)) {
        Column(
            Modifier.fillMaxHeight().width(300.dp).glass(RoundedCornerShape(topEnd = 28.dp, bottomEnd = 28.dp), strong = true)
                .statusBarsPadding().navigationBarsPadding().padding(horizontal = 14.dp, vertical = 12.dp),
        ) {
            Row(
                Modifier.fillMaxWidth().clip(CircleShape).background(p.surface.copy(alpha = 0.7f)).border(1.dp, p.line, CircleShape).padding(horizontal = 14.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(Icons.Outlined.Search, null, tint = p.faint, modifier = Modifier.size(18.dp))
                BasicTextField(
                    value = query, onValueChange = { query = it }, singleLine = true, modifier = Modifier.weight(1f).padding(vertical = 8.dp),
                    textStyle = MaterialTheme.typography.bodyMedium, cursorBrush = SolidColor(Brand),
                    decorationBox = { inner -> Box { if (query.isEmpty()) Text("Поиск по чатам", style = MaterialTheme.typography.bodyMedium.copy(color = p.faint)); inner() } },
                )
            }
            Spacer(Modifier.height(10.dp))
            Row(
                Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).clickable(onClick = onNew).padding(horizontal = 10.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box(Modifier.size(30.dp).clip(RoundedCornerShape(9.dp)).background(Brand), contentAlignment = Alignment.Center) { Icon(Icons.Rounded.Add, null, tint = Color.White, modifier = Modifier.size(18.dp)) }
                Text("Новый чат", style = MaterialTheme.typography.titleSmall)
            }
            LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp), contentPadding = PaddingValues(vertical = 6.dp)) {
                if (shown.isEmpty()) item { Text(if (vm.sessions.isEmpty()) "Чатов пока нет" else "Ничего не нашлось", style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(10.dp)) }
                listOf("Сегодня", "Вчера", "На этой неделе", "Раньше").forEach { label ->
                    val rows = groups[label] ?: return@forEach
                    item(key = "h-$label") { Text(label, style = MaterialTheme.typography.labelSmall, modifier = Modifier.padding(start = 10.dp, top = 10.dp, bottom = 4.dp)) }
                    items(rows, key = { it.id }) { s ->
                        val open = s.id == vm.sessionId
                        Row(
                            Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).background(if (open) p.surface.copy(alpha = 0.8f) else Color.Transparent)
                                .combinedClickable(onClick = { onPick(s.id) }, onLongClick = { haptic.performHapticFeedback(HapticFeedbackType.LongPress); vm.delete(s.id) })
                                .padding(horizontal = 10.dp, vertical = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(s.title.ifBlank { "Без названия" }, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                            if (s.hasConfirmedCart) Box(Modifier.padding(start = 8.dp).size(6.dp).clip(CircleShape).background(Brand))
                            if (open) IconButton(onClick = { vm.delete(s.id) }, modifier = Modifier.size(26.dp)) { Icon(Icons.Outlined.DeleteOutline, "Удалить", tint = p.faint, modifier = Modifier.size(16.dp)) }
                        }
                    }
                }
            }
            HorizontalDivider(color = p.line)
            Row(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Box(Modifier.size(34.dp).clip(CircleShape).background(Brand), contentAlignment = Alignment.Center) { Text((name.ifBlank { phone }).take(1).uppercase(), color = Color.White, fontWeight = FontWeight.Bold) }
                Column(Modifier.weight(1f)) {
                    Text(name.ifBlank { "Профиль" }, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text("+$phone", style = MaterialTheme.typography.bodySmall)
                }
                TextButton(onClick = onClose) { Text("Закрыть", color = p.muted) }
            }
        }
    }
}

private fun whenLabel(iso: String): String {
    val d = runCatching { SimpleDateFormat("yyyy-MM-dd", Locale.US).parse(iso.take(10)) }.getOrNull() ?: return "Раньше"
    val day = 86_400_000L
    val today = Calendar.getInstance().apply { set(Calendar.HOUR_OF_DAY, 0); set(Calendar.MINUTE, 0); set(Calendar.SECOND, 0); set(Calendar.MILLISECOND, 0) }.timeInMillis
    val diff = (today - d.time) / day
    return when {
        diff <= 0 -> "Сегодня"
        diff == 1L -> "Вчера"
        diff < 7 -> "На этой неделе"
        else -> "Раньше"
    }
}

/* ---- Composer ------------------------------------------------------------- */

@Composable
private fun Composer(vm: ChatViewModel, onCamera: () -> Unit, onGallery: () -> Unit, onVoice: () -> Unit) {
    val p = LocalPalette.current
    var menu by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().glass(RoundedCornerShape(28.dp), strong = true).padding(start = 6.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.Bottom,
    ) {
        Box {
            IconButton(onClick = { menu = true }) { Icon(Icons.Rounded.Add, "Добавить фото", tint = p.text) }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }, shape = MaterialTheme.shapes.medium, containerColor = p.surface) {
                DropdownMenuItem(text = { Text("Сфотографировать") }, leadingIcon = { Icon(Icons.Outlined.PhotoCamera, null) }, onClick = { menu = false; onCamera() })
                DropdownMenuItem(text = { Text("Из галереи") }, leadingIcon = { Icon(Icons.Outlined.Image, null) }, onClick = { menu = false; onGallery() })
            }
        }
        BasicTextField(
            value = vm.draft, onValueChange = { vm.draft = it },
            modifier = Modifier.weight(1f).padding(vertical = 11.dp, horizontal = 4.dp).heightIn(min = 22.dp, max = 132.dp),
            textStyle = MaterialTheme.typography.bodyLarge, cursorBrush = SolidColor(Brand), maxLines = 6,
            decorationBox = { inner ->
                Box { if (vm.draft.isEmpty()) Text("Спросите о коже, макияже, волосах…", style = MaterialTheme.typography.bodyLarge.copy(color = p.faint), maxLines = 1, overflow = TextOverflow.Ellipsis); inner() }
            },
        )
        val can = vm.draft.isNotBlank() && !vm.sending
        if (vm.draft.isBlank()) IconButton(onClick = onVoice) { Icon(Icons.Outlined.Mic, "Голос", tint = p.text) }
        Box(
            Modifier.padding(start = 2.dp).size(40.dp).clip(CircleShape).background(if (can) Brand else p.surface2).clickable(enabled = can) { vm.send(vm.draft) },
            contentAlignment = Alignment.Center,
        ) {
            if (vm.sending) CircularProgressIndicator(Modifier.size(16.dp), color = p.faint, strokeWidth = 2.dp)
            else Icon(Icons.Rounded.ArrowUpward, "Отправить", tint = if (can) Color.White else p.faint)
        }
    }
}

@Composable
private fun CartChip(c: Cart, onOpen: () -> Unit) {
    val p = LocalPalette.current
    Row(
        Modifier.glass(CircleShape, strong = true).clickable(onClick = onOpen).padding(start = 14.dp, end = 10.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(Icons.Outlined.ShoppingBag, null, tint = Brand, modifier = Modifier.size(16.dp))
        Text(
            "${if (c.status == "confirmed") "Подтверждён" else "Список"} · ${c.itemCount} · ${money(c.total)}",
            style = MaterialTheme.typography.labelLarge.copy(color = p.text),
        )
        Icon(Icons.Outlined.ChevronRight, null, tint = p.faint, modifier = Modifier.size(16.dp))
    }
}

/* ---- The empty chat ------------------------------------------------------- */

@Composable
private fun Greeting(name: String, vm: ChatViewModel, onProduct: (ProductRef) -> Unit) {
    val p = LocalPalette.current
    val hour = Calendar.getInstance().get(Calendar.HOUR_OF_DAY)
    val hello = when (hour) { in 5..11 -> "Доброе утро"; in 12..17 -> "Добрый день"; else -> "Добрый вечер" }
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Spacer(Modifier.height(36.dp))
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Box(Modifier.size(52.dp).clip(RoundedCornerShape(15.dp)).background(Brand), contentAlignment = Alignment.Center) { Text("HB", color = Color.White, fontWeight = FontWeight.Bold) }
            Text("$hello${if (name.isNotBlank()) ", ${name.substringBefore(' ')}" else ""}", style = MaterialTheme.typography.displaySmall, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
            Text(
                "Расскажите, что подобрать — уход, макияж, волосы, подарок. Соберу из того, что сейчас есть на полке Hayat Beauty.",
                style = MaterialTheme.typography.bodyMedium.copy(color = p.muted), textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                modifier = Modifier.padding(horizontal = 12.dp),
            )
        }
        Spacer(Modifier.height(4.dp))
        if (vm.lifecycle.isNotEmpty()) LifecycleBanner(vm)
        if (vm.suggestions.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                vm.suggestions.take(4).forEach { s ->
                    Row(
                        Modifier.fillMaxWidth().clip(MaterialTheme.shapes.large).background(p.surface).border(1.dp, p.line, MaterialTheme.shapes.large)
                            .clickable { vm.send(s.text) }.padding(horizontal = 14.dp, vertical = 13.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Icon(if (s.kind == "personal") Icons.Outlined.AutoAwesome else Icons.Outlined.ChatBubbleOutline, null, tint = if (s.kind == "personal") Brand else p.faint, modifier = Modifier.size(18.dp))
                        Text(s.text, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f), maxLines = 2, overflow = TextOverflow.Ellipsis)
                        Icon(Icons.Outlined.ArrowOutward, null, tint = p.faint, modifier = Modifier.size(16.dp))
                    }
                }
            }
        }
        if (vm.recommendations.isNotEmpty()) {
            Eyebrow("Вам подойдёт")
            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                items(vm.recommendations, key = { it.productId }) { r ->
                    Column(
                        Modifier.width(172.dp).clip(MaterialTheme.shapes.large).background(p.surface).border(1.dp, p.line, MaterialTheme.shapes.large)
                            .clickable { onProduct(ProductRef(r.productId, r.name, r.imageUrl, r.price, r.brand)) }.padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Thumb(r.imageUrl, 64.dp)
                        Text(r.name, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        Text(r.reason, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(money(r.price), style = MaterialTheme.typography.labelLarge.copy(color = Brand), modifier = Modifier.weight(1f))
                            RatingBadge(vm.ratings[r.productId])
                        }
                    }
                }
            }
        }
    }
}

/** «★ 4.6 · 12» on a card, when the product has reviews. */
@Composable
fun RatingBadge(s: ReviewSummary?) {
    val p = LocalPalette.current
    if (s == null || s.count == 0) return
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(3.dp)) {
        Icon(Icons.Rounded.Star, null, tint = Brand, modifier = Modifier.size(12.dp))
        Text("${"%.1f".format(Locale.US, s.avg)} · ${s.count}", style = MaterialTheme.typography.labelMedium.copy(color = p.muted))
    }
}

@Composable
private fun LifecycleBanner(vm: ChatViewModel) {
    val p = LocalPalette.current
    val item = vm.lifecycle.first()
    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.large).background(p.surface).border(1.dp, p.line, MaterialTheme.shapes.large).padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(if (item.status == "expired") "Пора заменить" else "Похоже, заканчивается", style = MaterialTheme.typography.titleMedium)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Thumb(item.imageUrl, 44.dp)
            Column(Modifier.weight(1f)) {
                Text(item.name, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(if (item.daysLeft < 0) "по расчёту закончился ${-item.daysLeft} дн. назад" else "хватит ещё ${item.daysLeft} дн.", style = MaterialTheme.typography.bodySmall)
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            PrimaryButton(if (item.status == "expired") "Да, заменить" else "Да, закончился", busy = vm.busy) { vm.answerLifecycle(item, "ended") }
            GhostButton("Ещё есть") { vm.answerLifecycle(item, "still") }
            TextButton(onClick = { vm.answerLifecycle(item, "never") }) { Text("Не нужно", color = p.muted) }
        }
        if (vm.lifecycle.size > 1) Text("и ещё ${vm.lifecycle.size - 1} — в «Моих средствах»", style = MaterialTheme.typography.bodySmall)
    }
}

/* ---- Messages ------------------------------------------------------------- */

@Composable
private fun MessageRow(m: ChatMessage, vm: ChatViewModel, onOpenCart: () -> Unit, onProduct: (ProductRef) -> Unit) {
    val p = LocalPalette.current
    if (m.role == "user") {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
            Text(
                m.content, style = MaterialTheme.typography.bodyLarge,
                modifier = Modifier.widthIn(max = 300.dp).clip(RoundedCornerShape(20.dp, 20.dp, 6.dp, 20.dp))
                    .background(if (p.isDark) Color(0xFF2C1424) else Color(0xFFFDEEF8)).padding(horizontal = 14.dp, vertical = 10.dp),
            )
        }
        return
    }
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Box(Modifier.size(26.dp).clip(RoundedCornerShape(8.dp)).background(Brand), contentAlignment = Alignment.Center) { Text("HB", color = Color.White, style = MaterialTheme.typography.labelSmall.copy(color = Color.White)) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (m.content.isNotBlank()) Text(m.content, style = MaterialTheme.typography.bodyLarge)
            m.plan?.let { plan -> PlanCard(plan, approvable = vm.stage == "proposed" && m.id == vm.latestPlanId, busy = vm.sending, ratings = vm.ratings, onProduct = onProduct) { vm.approve(m.id) } }
            if (m.cartId != null && m.cartId == vm.cart?.id) {
                val c = vm.cart!!
                Row(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.large).background(BrandSoft).clickable(onClick = onOpenCart).padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(if (c.status == "confirmed") "Список подтверждён" else "Список собран", style = MaterialTheme.typography.titleSmall)
                        Text("${c.itemCount} ${plural(c.itemCount, "позиция", "позиции", "позиций")} · ${money(c.total)}", style = MaterialTheme.typography.bodySmall)
                    }
                    Text("Открыть", color = Brand, fontWeight = FontWeight.SemiBold)
                }
            }
            if (m.id > 0) VoteRow { v -> vm.vote(m.id, v) }
        }
    }
}

@Composable
private fun VoteRow(onVote: (Int) -> Unit) {
    val p = LocalPalette.current
    var v by remember { mutableStateOf(0) }
    Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
        IconButton(onClick = { v = 1; onVote(1) }, modifier = Modifier.size(28.dp)) { Icon(if (v == 1) Icons.Outlined.ThumbUp else Icons.Outlined.ThumbUpOffAlt, "Полезно", tint = if (v == 1) Brand else p.faint, modifier = Modifier.size(16.dp)) }
        IconButton(onClick = { v = -1; onVote(-1) }, modifier = Modifier.size(28.dp)) { Icon(if (v == -1) Icons.Outlined.ThumbDown else Icons.Outlined.ThumbDownOffAlt, "Не то", tint = if (v == -1) Brand else p.faint, modifier = Modifier.size(16.dp)) }
    }
}

@Composable
private fun Typing() {
    val p = LocalPalette.current
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(26.dp).clip(RoundedCornerShape(8.dp)).background(Brand))
        CircularProgressIndicator(Modifier.size(16.dp), color = Brand, strokeWidth = 2.dp)
        Text("подбираю с полки…", style = MaterialTheme.typography.bodySmall.copy(color = p.muted))
    }
}

/** The plan: its products in a horizontal ribbon, the reasons under the names, «Да, собирай». */
@Composable
fun PlanCard(plan: PlanView, approvable: Boolean, busy: Boolean, ratings: Map<Long, ReviewSummary> = emptyMap(), onProduct: (ProductRef) -> Unit = {}, onApprove: () -> Unit) {
    val p = LocalPalette.current
    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.large).background(p.surface).border(1.dp, p.line, MaterialTheme.shapes.large).padding(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (plan.goal.isNotBlank()) Text(plan.goal, style = MaterialTheme.typography.titleMedium)
        LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            items(plan.items) { it ->
                Column(
                    Modifier.width(156.dp).clip(MaterialTheme.shapes.medium).background(p.surface2)
                        .then(if (it.productId != null) Modifier.clickable { onProduct(ProductRef(it.productId, it.picked ?: it.query, it.imageUrl, it.price)) } else Modifier)
                        .padding(10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Thumb(it.imageUrl, 64.dp)
                    Eyebrow(it.query)
                    Text(it.picked ?: "подбираю…", style = MaterialTheme.typography.titleSmall, maxLines = 3, overflow = TextOverflow.Ellipsis)
                    it.reason?.let { r -> Text(r, style = MaterialTheme.typography.bodySmall, maxLines = 3, overflow = TextOverflow.Ellipsis) }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        it.price?.let { pr -> Text(money(pr), style = MaterialTheme.typography.labelLarge.copy(color = Brand), modifier = Modifier.weight(1f)) }
                        it.productId?.let { id -> RatingBadge(ratings[id]) }
                    }
                }
            }
        }
        val total = plan.items.sumOf { it.price ?: 0.0 }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(if (total > 0) "Итого ${money(total)}" else "", style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f))
            if (approvable) PrimaryButton("Да, собирай", busy = busy, onClick = onApprove)
        }
    }
}

@Composable
private fun VisionCard(v: VisionResult, onAsk: (String) -> Unit, onProduct: (ProductRef) -> Unit, onDismiss: () -> Unit) {
    val p = LocalPalette.current
    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.large).background(p.surface).border(1.dp, p.line, MaterialTheme.shapes.large).padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("По фото", style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
            TextButton(onClick = onDismiss) { Text("Скрыть", color = p.muted) }
        }
        v.notice?.let { Notice(it) }
        v.matches.forEach { m ->
            Row(
                Modifier.fillMaxWidth().clickable { if (m.productId != null) onProduct(ProductRef(m.productId, m.name, m.imageUrl, m.price, m.brand)) else onAsk("Расскажите про ${m.name}") }.padding(vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Thumb(m.imageUrl, 40.dp)
                Column(Modifier.weight(1f)) {
                    Text(m.name, style = MaterialTheme.typography.titleSmall)
                    Text(listOfNotNull(m.brand, if (m.exact) "точное совпадение" else "похожее").joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                }
                m.price?.let { Text(money(it), style = MaterialTheme.typography.labelLarge.copy(color = Brand)) }
            }
        }
        if (v.matches.isEmpty()) Text(v.notes ?: "На полке такого не нашлось.", style = MaterialTheme.typography.bodyMedium)
        if (v.matches.size >= 2) Pill("Проверь мою полку: что лишнее, чего не хватает", accent = true) { onAsk("Проверь мою полку: что лишнее, чего не хватает и что конфликтует") }
    }
}

/* ---- The basket ----------------------------------------------------------- */

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CartSheet(vm: ChatViewModel, onClose: () -> Unit, onProduct: (ProductRef) -> Unit) {
    val p = LocalPalette.current
    val cart = vm.cart ?: return
    val confirmed = cart.status == "confirmed"
    var gift by remember { mutableStateOf(false) }
    var card by remember { mutableStateOf("") }
    var pickup by remember { mutableStateOf("") }
    ModalBottomSheet(onDismissRequest = onClose, containerColor = p.surface, dragHandle = { BottomSheetDefaults.DragHandle(color = p.line) }) {
        LazyColumn(Modifier.padding(horizontal = 20.dp).heightIn(max = 640.dp), contentPadding = PaddingValues(bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item {
                Row(verticalAlignment = Alignment.Bottom) {
                    Text(if (confirmed) "Список подтверждён" else "Ваш список", style = MaterialTheme.typography.headlineSmall, modifier = Modifier.weight(1f))
                    Text(money(cart.total), style = MaterialTheme.typography.titleLarge.copy(color = Brand))
                }
            }
            cart.goals.forEach { g ->
                item { Eyebrow(g.goal) }
                items(g.items, key = { it.id }) { it ->
                    val chosen = it.options.firstOrNull { o -> o.chosen } ?: it.options.firstOrNull()
                    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).background(p.surface2).padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Row(
                            Modifier.then(if (chosen != null) Modifier.clickable { onProduct(ProductRef(chosen.productId, chosen.name, chosen.imageUrl, chosen.price.toDoubleOrNull(), chosen.brand)) } else Modifier),
                            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Thumb(chosen?.imageUrl, 44.dp)
                            Column(Modifier.weight(1f)) {
                                Text(chosen?.name ?: it.query, style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                                    color = if (it.excluded) p.faint else p.text)
                                Text(listOfNotNull(it.sourceName.ifBlank { null }, chosen?.let { c -> if (c.stock > 0) "в наличии" else "нет в наличии" }).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                            }
                            Text(money(it.total), style = MaterialTheme.typography.labelLarge)
                            if (!confirmed) Checkbox(checked = !it.excluded, onCheckedChange = { on -> vm.exclude(it.id, !on) }, colors = CheckboxDefaults.colors(checkedColor = Brand))
                        }
                        if (!confirmed && it.options.size > 1) {
                            Text("Другие варианты", style = MaterialTheme.typography.labelSmall)
                            LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                items(it.options.filter { o -> !o.chosen }, key = { o -> o.productId }) { o ->
                                    Column(Modifier.width(140.dp).clip(MaterialTheme.shapes.small).background(p.surface).border(1.dp, p.line, MaterialTheme.shapes.small).clickable { vm.select(it.id, o.productId) }.padding(8.dp)) {
                                        Text(o.name, style = MaterialTheme.typography.bodySmall.copy(color = p.text), maxLines = 2, overflow = TextOverflow.Ellipsis)
                                        Text(money(o.price), style = MaterialTheme.typography.labelMedium.copy(color = Brand))
                                    }
                                }
                            }
                        }
                        it.issue?.let { i -> Text(i, style = MaterialTheme.typography.bodySmall.copy(color = p.warn)) }
                        it.note?.let { n -> Text(n, style = MaterialTheme.typography.bodySmall.copy(color = p.muted)) }
                    }
                }
                if (g.missing.isNotEmpty()) item { Notice("Не нашлось: " + g.missing.joinToString { m -> m.query }, "warn") }
            }
            if (!confirmed) {
                item {
                    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).border(1.dp, p.line, MaterialTheme.shapes.medium).padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(gift, { gift = it }, colors = CheckboxDefaults.colors(checkedColor = Brand)); Text("Это подарок — упаковать")
                        }
                        if (gift) Field(card, { card = it }, "Текст открытки")
                        Text("Самовывоз", style = MaterialTheme.typography.labelSmall)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Pill("не нужен", selected = pickup.isEmpty()) { pickup = "" }
                            cart.shops.forEach { s -> Pill(s.sourceName.ifBlank { s.source }, selected = pickup == s.source) { pickup = s.source } }
                        }
                    }
                }
                item { PrimaryButton("Подтвердить список", Modifier.fillMaxWidth(), busy = vm.busy) { vm.confirm(gift, card, pickup) { } } }
            } else {
                item { Notice("Покажите список на кассе — соберут по магазинам. ${if (cart.pointsEarned > 0) "Начислено ${cart.pointsEarned} баллов Refresh." else ""} Купленное можно оценить в «Моих средствах».", "ok") }
            }
        }
    }
}
