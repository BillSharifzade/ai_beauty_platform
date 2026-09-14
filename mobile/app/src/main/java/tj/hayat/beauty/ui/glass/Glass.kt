package tj.hayat.beauty.ui.glass

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.dp
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.LocalPalette

/**
 * The glass: one material for everything that floats — the top bars, the
 * composer, the dock, the drawer, chips, secondary buttons, the sign-in
 * card. It is the web app's liquid glass (see LiquidGlass.kt for the
 * material itself): the backdrop bent at the rim, colour-split, lightly
 * blurred, saturated a little, frosted — then a sheen along the top and a
 * rim that catches light, and a soft shadow.
 *
 * The backdrop is one thing too: `Wash` paints the same orbs of the shop's
 * colours behind every screen and marks them as a source, so a pane over an
 * empty stretch of page still has colour to bend.
 */
val LocalGlass = compositionLocalOf { GlassState() }

/** The wash: the page colour and soft orbs of the brand behind the whole app. */
@Composable
fun Wash(modifier: Modifier = Modifier, content: @Composable BoxScope.() -> Unit) {
    val p = LocalPalette.current
    val glass = LocalGlass.current
    Box(modifier.fillMaxSize().background(p.bg)) {
        Orbs(Modifier.fillMaxSize().liquidSource(glass, zIndex = -1f))
        content()
    }
}

/** Soft orbs of the shop's colours and two thin rings: what the glass bends. */
@Composable
fun Orbs(modifier: Modifier = Modifier) {
    val p = LocalPalette.current
    val k = if (p.isDark) 1.25f else 1f
    Canvas(modifier) {
        val w = size.width
        val h = size.height
        fun orb(color: Color, alpha: Float, cx: Float, cy: Float, r: Float) {
            drawCircle(
                Brush.radialGradient(listOf(color.copy(alpha = alpha * k), Color.Transparent), center = Offset(cx, cy), radius = r),
                radius = r, center = Offset(cx, cy),
            )
        }
        orb(Brand, 0.42f, w * 0.12f, h * 0.16f, w * 0.72f)
        orb(Color(0xFF7C8CFF), 0.3f, w * 0.95f, h * 0.36f, w * 0.62f)
        orb(Color(0xFFFF79CF), 0.34f, w * 0.5f, h * 0.9f, w * 0.75f)
        drawCircle(p.glassLine.copy(alpha = 0.55f), radius = w * 0.42f, center = Offset(w * 0.88f, h * 0.14f), style = Stroke(width = 1.5.dp.toPx()))
        drawCircle(p.glassLine.copy(alpha = 0.4f), radius = w * 0.3f, center = Offset(w * 0.08f, h * 0.78f), style = Stroke(width = 1.5.dp.toPx()))
    }
}

/** Marks the content a glass pane will look through. */
fun Modifier.glassSource(state: GlassState): Modifier = this.liquidSource(state)

/**
 * A glass pane. `strong` is for bars, the dock and sheets: a touch more
 * frost and blur, so text scrolling under them never competes with text on
 * them; the card and the chips keep the backdrop crisper, as the web card
 * does (frost 0.66, saturation 1.4, a blur of a few pixels).
 */
@Composable
fun Modifier.glass(shape: Shape, strong: Boolean = false, state: GlassState = LocalGlass.current): Modifier {
    val p = LocalPalette.current
    val look = GlassLook(
        frost = if (p.isDark) Color(0xFF16161A).copy(alpha = if (strong) 0.72f else 0.6f) else Color.White.copy(alpha = if (strong) 0.74f else 0.66f),
        page = p.bg,
        saturation = 1.4f,
        blur = if (strong) 6.dp else 2.dp,
        band = 22.dp,
        strength = 14.dp,
        chroma = 0.07f,
    )
    val sheen = if (p.isDark) 0.08f else if (strong) 0.30f else 0.24f
    val rim = p.glassLine
    val shadow = if (p.isDark) Color.Black.copy(alpha = 0.6f) else Color(0xFF3A1030).copy(alpha = 0.45f)
    return this
        .shadow(if (strong) 16.dp else 8.dp, shape, clip = false, ambientColor = shadow, spotColor = shadow)
        .clip(shape)
        .liquidBackdrop(state, shape, look)
        .drawBehind {
            // The sheen: light caught along the top, gone by the middle.
            drawRect(Brush.verticalGradient(0f to Color.White.copy(alpha = sheen), 0.55f to Color.Transparent))
        }
        .border(
            1.dp,
            Brush.linearGradient(
                0f to rim,
                0.45f to rim.copy(alpha = rim.alpha * 0.25f),
                0.75f to rim.copy(alpha = rim.alpha * 0.35f),
                1f to rim.copy(alpha = rim.alpha * 0.8f),
            ),
            shape,
        )
}
