package tj.hayat.beauty.ui.product

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AddPhotoAlternate
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.StarOutline
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import kotlinx.coroutines.launch
import tj.hayat.beauty.App
import tj.hayat.beauty.data.ProductRef
import tj.hayat.beauty.data.ProductReviews
import tj.hayat.beauty.data.Review
import tj.hayat.beauty.net.ApiException
import tj.hayat.beauty.ui.common.*
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.LocalPalette
import java.io.File
import java.text.SimpleDateFormat
import java.util.Locale

/**
 * A product, opened from wherever it is named — a plan, the basket, the
 * shelf, a recommendation. The sheet shows what buyers say about it and,
 * for someone who bought it, lets them say their piece: stars, a few lines,
 * photos. «Спросить ассистента» hands the product to the chat.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProductSheet(ref: ProductRef, onClose: () -> Unit, onAsk: ((String) -> Unit)? = null) {
    val p = LocalPalette.current
    val api = App.instance.api
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()

    var data by remember(ref.id) { mutableStateOf<ProductReviews?>(null) }
    var error by remember { mutableStateOf("") }
    var writing by remember { mutableStateOf(false) }
    var rating by remember { mutableStateOf(0) }
    var text by remember { mutableStateOf("") }
    var photos by remember { mutableStateOf<List<Pair<Uri, String?>>>(emptyList()) } // local uri → file id once uploaded
    var busy by remember { mutableStateOf(false) }
    var base by remember { mutableStateOf("") }

    LaunchedEffect(ref.id) {
        base = api.absolute("/").orEmpty().trimEnd('/')
        try { data = api.productReviews(ref.id) } catch (e: Exception) { error = e.message ?: "Не удалось загрузить" }
    }
    val absolute: (String?) -> String? = { u -> if (u != null && u.startsWith("/")) base + u else u }

    val pick = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(6)) { uris ->
        if (uris.isEmpty()) return@rememberLauncherForActivityResult
        val room = 6 - photos.size
        val chosen = uris.take(room.coerceAtLeast(0))
        photos = photos + chosen.map { it to null }
        chosen.forEach { uri ->
            scope.launch {
                val f = File(ctx.cacheDir, "photos/review-${System.currentTimeMillis()}-${uri.hashCode()}.jpg").apply { parentFile?.mkdirs() }
                val mime = ctx.contentResolver.getType(uri) ?: "image/jpeg"
                runCatching {
                    ctx.contentResolver.openInputStream(uri)?.use { i -> f.outputStream().use { o -> i.copyTo(o) } }
                    api.uploadReviewPhoto(f, mime)
                }.onSuccess { up -> photos = photos.map { if (it.first == uri) uri to up.fileId else it } }
                    .onFailure { photos = photos.filter { it.first != uri }; error = "Фото не загрузилось" }
            }
        }
    }

    val startWriting = {
        val mine = data?.mine
        rating = mine?.rating ?: 0
        text = mine?.text.orEmpty()
        photos = mine?.photos?.map { Uri.parse(absolute(it.url)) to it.fileId }.orEmpty()
        writing = true
    }

    val submit: () -> Unit = {
        scope.launch {
            busy = true; error = ""
            try {
                api.saveReview(ref.id, rating, text.trim(), photos.mapNotNull { it.second })
                data = api.productReviews(ref.id)
                writing = false
            } catch (e: ApiException) { error = e.message ?: "Не удалось сохранить" } catch (e: Exception) { error = "Сервер не отвечает" } finally { busy = false }
        }
    }

    ModalBottomSheet(onDismissRequest = onClose, containerColor = p.surface, dragHandle = { BottomSheetDefaults.DragHandle(color = p.line) }) {
        LazyColumn(Modifier.padding(horizontal = 20.dp).heightIn(max = 680.dp), contentPadding = PaddingValues(bottom = 36.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            item {
                val d = data?.product
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                    Thumb(d?.imageUrl ?: ref.imageUrl, 72.dp, RoundedCornerShape(16.dp))
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        Text(d?.name ?: ref.name, style = MaterialTheme.typography.titleLarge, maxLines = 3, overflow = TextOverflow.Ellipsis)
                        val meta = listOfNotNull(d?.brand ?: ref.brand, (d?.price ?: ref.price)?.takeIf { it > 0 }?.let { money(it) }).joinToString(" · ")
                        if (meta.isNotBlank()) Text(meta, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            item {
                val d = data
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (d == null) Skeleton(20.dp, 160.dp) else {
                        Stars(d.avg.toInt().coerceIn(0, 5), size = 18.dp)
                        Text(
                            if (d.count == 0) "Отзывов пока нет" else "${"%.1f".format(Locale.US, d.avg)} · ${d.count} ${plural(d.count, "отзыв", "отзыва", "отзывов")}",
                            style = MaterialTheme.typography.titleSmall,
                        )
                    }
                    Spacer(Modifier.weight(1f))
                    if (onAsk != null) TextButton(onClick = { onAsk("Расскажите про ${data?.product?.name ?: ref.name}"); onClose() }) {
                        Text("Спросить", color = Brand, fontWeight = FontWeight.SemiBold)
                    }
                }
            }
            if (data != null && data!!.count > 0) item { Histogram(data!!.stars, data!!.count) }
            item {
                val d = data
                when {
                    d == null -> {}
                    writing -> ReviewForm(
                        rating = rating, onRating = { rating = it }, text = text, onText = { text = it },
                        photos = photos, onAddPhotos = { pick.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                        onRemovePhoto = { uri -> photos = photos.filter { it.first != uri } },
                        busy = busy, canSend = rating in 1..5 && photos.all { it.second != null },
                        onCancel = { writing = false }, onSend = submit,
                    )
                    d.canReview -> PrimaryButton(if (d.mine != null) "Изменить мой отзыв" else "Оценить товар", Modifier.fillMaxWidth()) { startWriting() }
                    else -> Notice(d.reason ?: "Отзыв можно оставить после покупки.")
                }
                if (error.isNotBlank()) { Spacer(Modifier.height(8.dp)); Notice(error, "danger") }
            }
            val items = data?.items.orEmpty()
            if (items.isNotEmpty()) item { Eyebrow("Отзывы покупателей") }
            items(items, key = { it.id }) { r -> ReviewRow(r, absolute) { if (r.mine) startWriting() } }
            if (data != null && items.isEmpty() && !writing) item {
                Text("Пока никто не написал. Первый отзыв — от того, кто купил.", style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

/** Five stars, the first `n` lit. */
@Composable
fun Stars(n: Int, size: androidx.compose.ui.unit.Dp = 16.dp, onPick: ((Int) -> Unit)? = null) {
    val p = LocalPalette.current
    Row(horizontalArrangement = Arrangement.spacedBy(if (onPick != null) 6.dp else 1.dp)) {
        (1..5).forEach { i ->
            Icon(
                if (i <= n) Icons.Rounded.Star else Icons.Rounded.StarOutline, contentDescription = null,
                tint = if (i <= n) Brand else p.faint,
                modifier = Modifier.size(size).then(if (onPick != null) Modifier.clickable { onPick(i) } else Modifier),
            )
        }
    }
}

@Composable
private fun Histogram(stars: List<Int>, total: Int) {
    val p = LocalPalette.current
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        (5 downTo 1).forEach { s ->
            val n = stars.getOrNull(s - 1) ?: 0
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("$s", style = MaterialTheme.typography.labelMedium, modifier = Modifier.width(10.dp))
                Icon(Icons.Rounded.Star, null, tint = p.faint, modifier = Modifier.size(12.dp))
                Box(Modifier.weight(1f).height(6.dp).clip(CircleShape).background(p.surface2)) {
                    Box(Modifier.fillMaxWidth(if (total == 0) 0f else n.toFloat() / total).fillMaxHeight().clip(CircleShape).background(Brand))
                }
                Text("$n", style = MaterialTheme.typography.labelMedium, modifier = Modifier.width(24.dp))
            }
        }
    }
}

@Composable
private fun ReviewForm(
    rating: Int, onRating: (Int) -> Unit, text: String, onText: (String) -> Unit,
    photos: List<Pair<Uri, String?>>, onAddPhotos: () -> Unit, onRemovePhoto: (Uri) -> Unit,
    busy: Boolean, canSend: Boolean, onCancel: () -> Unit, onSend: () -> Unit,
) {
    val p = LocalPalette.current
    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.large).background(p.surface2).padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Text("Ваш отзыв", style = MaterialTheme.typography.titleMedium)
        Stars(rating, size = 30.dp, onPick = onRating)
        Field(text, onText, "Что понравилось, что нет, кому подошло", singleLine = false)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            LazyRow(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                items(photos, key = { it.first.toString() }) { (uri, id) ->
                    Box(Modifier.size(56.dp).clip(RoundedCornerShape(10.dp)).background(p.surface).clickable { onRemovePhoto(uri) }) {
                        AsyncImage(model = uri, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
                        if (id == null) Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.35f)), contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(Modifier.size(16.dp), color = Color.White, strokeWidth = 2.dp)
                        }
                    }
                }
                if (photos.size < 6) item {
                    Box(Modifier.size(56.dp).clip(RoundedCornerShape(10.dp)).border(1.dp, p.line, RoundedCornerShape(10.dp)).clickable(onClick = onAddPhotos), contentAlignment = Alignment.Center) {
                        Icon(Icons.Outlined.AddPhotoAlternate, "Добавить фото", tint = p.muted)
                    }
                }
            }
        }
        Text("Фото по желанию, до шести. Отзыв видят все покупатели и читает ассистент.", style = MaterialTheme.typography.bodySmall)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            GhostButton("Отмена", Modifier.weight(1f), onClick = onCancel)
            PrimaryButton("Отправить", Modifier.weight(1f), enabled = canSend, busy = busy, onClick = onSend)
        }
    }
}

@Composable
private fun ReviewRow(r: Review, absolute: (String?) -> String?, onEdit: () -> Unit) {
    val p = LocalPalette.current
    Column(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).background(if (r.mine) p.surface2 else Color.Transparent).padding(if (r.mine) 12.dp else 0.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Box(Modifier.size(32.dp).clip(CircleShape).background(if (r.mine) Brand else p.surface2), contentAlignment = Alignment.Center) {
                Text(r.author.take(1).uppercase(), style = MaterialTheme.typography.labelLarge.copy(color = if (r.mine) Color.White else p.text))
            }
            Column(Modifier.weight(1f)) {
                Text(if (r.mine) "Вы" else r.author, style = MaterialTheme.typography.titleSmall)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Stars(r.rating, size = 12.dp)
                    Text(dayLabel(r.createdAt) + " · покупка подтверждена", style = MaterialTheme.typography.bodySmall)
                }
            }
            if (r.mine) TextButton(onClick = onEdit) { Text("Изменить", color = Brand) }
        }
        if (r.text.isNotBlank()) Text(r.text, style = MaterialTheme.typography.bodyMedium)
        if (r.photos.isNotEmpty()) LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            items(r.photos, key = { it.fileId }) { ph ->
                AsyncImage(model = absolute(ph.url), contentDescription = null, contentScale = ContentScale.Crop,
                    modifier = Modifier.size(84.dp).clip(RoundedCornerShape(12.dp)).background(p.surface2))
            }
        }
        if (!r.mine) HorizontalDivider(color = p.line, modifier = Modifier.padding(top = 6.dp))
    }
}

private fun dayLabel(iso: String): String = runCatching {
    val d = SimpleDateFormat("yyyy-MM-dd", Locale.US).parse(iso.take(10))!!
    SimpleDateFormat("d MMM yyyy", Locale("ru")).format(d)
}.getOrDefault(iso.take(10))
