package tj.hayat.beauty.ui.common

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import tj.hayat.beauty.ui.glass.glass
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.BrandSoft
import tj.hayat.beauty.ui.theme.LocalPalette
import java.text.NumberFormat
import java.util.Locale

fun money(v: Double): String {
    val f = NumberFormat.getNumberInstance(Locale("ru", "RU"))
    f.maximumFractionDigits = if (v % 1.0 == 0.0) 0 else 2
    return f.format(v) + " с."
}

fun money(s: String): String = s.toDoubleOrNull()?.let { money(it) } ?: s

fun plural(n: Int, one: String, few: String, many: String): String {
    val m = n % 100
    if (m in 11..19) return many
    return when (n % 10) { 1 -> one; 2, 3, 4 -> few; else -> many }
}

/** A product photo, or a soft placeholder with a bottle silhouette. */
@Composable
fun Thumb(url: String?, size: Dp = 44.dp, shape: Shape = RoundedCornerShape(10.dp)) {
    val p = LocalPalette.current
    Box(Modifier.size(size).clip(shape).background(p.surface2), contentAlignment = Alignment.Center) {
        if (!url.isNullOrBlank()) {
            AsyncImage(model = url, contentDescription = null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
        } else {
            Box(Modifier.size(size * 0.28f, size * 0.5f).clip(RoundedCornerShape(3.dp)).background(BrandSoft))
        }
    }
}

/** A solid card on the wash: the content layer, never glass. */
@Composable
fun Card(modifier: Modifier = Modifier, padding: Dp = 16.dp, content: @Composable ColumnScope.() -> Unit) {
    val p = LocalPalette.current
    Column(
        modifier
            .fillMaxWidth()
            .clip(MaterialTheme.shapes.large)
            .background(p.surface)
            .border(1.dp, p.line, MaterialTheme.shapes.large)
            .padding(padding)
            .animateContentSize(),
        content = content,
    )
}

@Composable
fun SectionHead(title: String, side: String? = null, modifier: Modifier = Modifier) {
    Row(modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.Bottom) {
        Text(title, style = MaterialTheme.typography.titleLarge, modifier = Modifier.weight(1f))
        if (side != null) Text(side, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
fun Eyebrow(text: String) {
    Text(text.uppercase(), style = MaterialTheme.typography.labelSmall)
}

/**
 * A pill: the chip everywhere — filters, flags, suggestions. A plain pill is
 * glass, like every other small floating control; a selected one is ink and
 * an accented one a wash of the brand, so state still reads at a glance.
 */
@Composable
fun Pill(text: String, selected: Boolean = false, accent: Boolean = false, onClick: (() -> Unit)? = null) {
    val p = LocalPalette.current
    val fg = when { selected -> p.bg; accent -> Brand; else -> p.text }
    val face = when {
        selected -> Modifier.clip(CircleShape).background(p.text)
        accent -> Modifier.clip(CircleShape).background(BrandSoft).border(1.dp, Brand.copy(alpha = 0.25f), CircleShape)
        else -> Modifier.glass(CircleShape)
    }
    Box(
        face
            .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
            .padding(horizontal = 14.dp, vertical = 9.dp),
    ) {
        Text(text, style = MaterialTheme.typography.labelLarge.copy(color = fg), maxLines = 2)
    }
}

@Composable
fun PrimaryButton(text: String, modifier: Modifier = Modifier, enabled: Boolean = true, busy: Boolean = false, onClick: () -> Unit) {
    Button(
        onClick = onClick,
        enabled = enabled && !busy,
        modifier = modifier.height(48.dp),
        shape = CircleShape,
        colors = ButtonDefaults.buttonColors(containerColor = Brand, contentColor = Color.White),
    ) {
        if (busy) CircularProgressIndicator(Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp)
        else Text(text, fontWeight = FontWeight.SemiBold)
    }
}

/** The secondary button: a glass pill beside the solid brand one. */
@Composable
fun GhostButton(text: String, modifier: Modifier = Modifier, enabled: Boolean = true, onClick: () -> Unit) {
    val p = LocalPalette.current
    Box(
        modifier
            .height(44.dp)
            .glass(CircleShape)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 20.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, style = MaterialTheme.typography.labelLarge.copy(color = if (enabled) p.text else p.faint))
    }
}

@Composable
fun Field(value: String, onChange: (String) -> Unit, placeholder: String, modifier: Modifier = Modifier, keyboard: KeyboardType = KeyboardType.Text, password: Boolean = false, singleLine: Boolean = true) {
    val p = LocalPalette.current
    OutlinedTextField(
        value = value, onValueChange = onChange, modifier = modifier.fillMaxWidth(), singleLine = singleLine,
        placeholder = { Text(placeholder, color = p.faint) }, shape = MaterialTheme.shapes.medium,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        visualTransformation = if (password) androidx.compose.ui.text.input.PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
        colors = OutlinedTextFieldDefaults.colors(focusedBorderColor = Brand, unfocusedBorderColor = p.line, focusedContainerColor = p.surface, unfocusedContainerColor = p.surface),
    )
}

@Composable
fun Notice(text: String, tone: String = "info") {
    val p = LocalPalette.current
    val (bg, fg) = when (tone) {
        "warn" -> p.warn.copy(alpha = 0.14f) to p.text
        "danger" -> p.danger.copy(alpha = 0.12f) to p.danger
        "ok" -> p.ok.copy(alpha = 0.12f) to p.text
        else -> p.surface2 to p.muted
    }
    Text(text, style = MaterialTheme.typography.bodyMedium.copy(color = fg), modifier = Modifier.fillMaxWidth().clip(MaterialTheme.shapes.medium).background(bg).padding(12.dp))
}

@Composable
fun Skeleton(height: Dp, width: Dp? = null, modifier: Modifier = Modifier) {
    val p = LocalPalette.current
    Box(modifier.then(if (width != null) Modifier.width(width) else Modifier.fillMaxWidth()).height(height).clip(MaterialTheme.shapes.small).background(p.surface2))
}

/**
 * Under the clock: the page colour fading out over the status bar and a
 * little below it, so text scrolling under the system bar dims before it
 * reaches the icons instead of colliding with them.
 */
@Composable
fun StatusScrim(modifier: Modifier = Modifier) {
    val p = LocalPalette.current
    val h = WindowInsets.statusBars.asPaddingValues().calculateTopPadding() + 28.dp
    Box(modifier.fillMaxWidth().height(h).background(Brush.verticalGradient(0f to p.bg, 0.4f to p.bg, 1f to p.bg.copy(alpha = 0f))))
}

@Composable
fun Divider() {
    val p = LocalPalette.current
    HorizontalDivider(color = p.line)
}
