package tj.hayat.beauty.ui.glass

import android.graphics.RuntimeShader
import android.os.Handler
import android.os.Looper
import android.graphics.Shader
import android.os.Build
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.BlurEffect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RenderEffect
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.TileMode
import androidx.compose.ui.graphics.asComposeRenderEffect
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.graphics.rememberGraphicsLayer
import androidx.compose.ui.platform.LocalGraphicsContext
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.modifier.modifierLocalConsumer
import androidx.compose.ui.modifier.modifierLocalOf
import androidx.compose.ui.modifier.modifierLocalProvider
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.runtime.DisposableEffect
import kotlin.math.roundToInt

/**
 * Liquid glass — the same material as the web app's GlassSurface (React
 * Bits), done the Android way.
 *
 * The web version is an SVG displacement map used as a backdrop filter:
 * what is behind the pane is bent at the rim as if seen through a thick
 * curved edge, the three colour channels are bent by slightly different
 * amounts (the chromatic fringe of real glass), a little blur, then a frost.
 * Here the backdrop is captured into a graphics layer, and an AGSL shader
 * does the same four things on it: refraction along the rim, RGB split,
 * saturation and frost, over a light blur.
 *
 * How the backdrop is captured: everything that may sit under a pane is a
 * *source* — the orbs behind the app, every scrolling list — and records
 * itself into its own layer as it draws. A pane records the sources under
 * it, offset by where they are relative to itself, into a layer of its own
 * with the shader as its render effect, and draws that under its content.
 * A pane inside a source (a chip inside a list) looks only through sources
 * *behind* its own — the orbs — never through a sibling list: while two
 * screens cross-fade, a chip in each list drawing the other list is a cycle
 * in the render tree, and HWUI walks it until the stack runs out.
 *
 * Android 13+ runs the shader. Android 12 gets blur and frost (no lens);
 * older phones get frost alone, a little denser so text stays legible.
 */
class GlassState {
    internal val sources = mutableStateListOf<GlassSource>()
}

internal class GlassSource(val layer: GraphicsLayer, val zIndex: Float) {
    var position by mutableStateOf(Offset.Zero)
}

private val LocalSource = modifierLocalOf<GlassSource?> { null }

/** Marks the content a glass pane will look through. Lower zIndex draws first. */
fun Modifier.liquidSource(state: GlassState, zIndex: Float = 0f): Modifier = composed {
    val graphics = LocalGraphicsContext.current
    val layer = remember { graphics.createGraphicsLayer() }
    val source = remember(layer) { GlassSource(layer, zIndex) }
    DisposableEffect(source) {
        state.sources.add(source)
        onDispose {
            state.sources.remove(source)
            // Panes that recorded this layer re-record on the next frame,
            // because they read the list; the layer outlives that frame so
            // no display list ever points at a released render node.
            Handler(Looper.getMainLooper()).postDelayed({ graphics.releaseGraphicsLayer(layer) }, 1500)
        }
    }
    this
        .modifierLocalProvider(LocalSource) { source }
        .onGloballyPositioned { source.position = it.positionInRoot() }
        .drawWithContent {
            layer.record { this@drawWithContent.drawContent() }
            drawLayer(layer)
        }
}

/** What the shader is told about the pane. */
internal data class GlassLook(
    val frost: Color,
    val page: Color,
    val saturation: Float,
    val blur: Dp,
    val band: Dp,
    val strength: Dp,
    val chroma: Float,
)

/**
 * The backdrop of a glass pane: the sources under it, bent, split, blurred
 * and frosted. Draws behind the pane's content; the caller clips to the
 * shape and draws the rim and sheen on top.
 */
internal fun Modifier.liquidBackdrop(state: GlassState, shape: Shape, look: GlassLook): Modifier = composed {
    val layer = rememberGraphicsLayer()
    var position by remember { mutableStateOf(Offset.Zero) }
    var enclosing by remember { mutableStateOf<GlassSource?>(null) }
    val shader = remember { if (Build.VERSION.SDK_INT >= 33) RuntimeShader(LIQUID_GLASS) else null }
    // The effect is rebuilt only when the pane's size changes.
    val cache = remember { EffectCache() }

    this
        .modifierLocalConsumer { enclosing = LocalSource.current }
        .onGloballyPositioned { position = it.positionInRoot() }
        .drawBehind {
            // The layer is larger than the pane by a margin, so the lens can
            // pull in what lies just beyond the rim.
            val margin = (look.strength * 2 + look.blur * 2).toPx().roundToInt()
            val w = size.width.roundToInt() + margin * 2
            val h = size.height.roundToInt() + margin * 2
            val behind = enclosing?.zIndex
            val sources = state.sources
                .filter { !it.layer.isReleased && (behind == null || it.zIndex < behind) }
                .sortedBy { it.zIndex }
            if (w <= 0 || h <= 0) return@drawBehind

            layer.record(IntSize(w, h)) {
                sources.forEach { s ->
                    val dx = s.position.x - position.x + margin
                    val dy = s.position.y - position.y + margin
                    translate(dx, dy) { drawLayer(s.layer) }
                }
            }

            val radius = (shape as? RoundedCornerShape)?.topStart?.toPx(size, this) ?: 0f
            layer.renderEffect = cache.effect(w, h, margin.toFloat(), radius, look, shader, this)
            translate(-margin.toFloat(), -margin.toFloat()) { drawLayer(layer) }

            // Below Android 13 the frost is not in the shader; below 12
            // there is no blur either, so the frost is denser.
            if (Build.VERSION.SDK_INT < 33) {
                val extra = if (Build.VERSION.SDK_INT < 31) 0.2f else 0f
                drawRect(look.frost.copy(alpha = (look.frost.alpha + extra).coerceAtMost(0.96f)))
            }
        }
}

private class EffectCache {
    private var key: String? = null
    private var effect: RenderEffect? = null

    fun effect(w: Int, h: Int, inset: Float, radius: Float, look: GlassLook, shader: RuntimeShader?, density: androidx.compose.ui.unit.Density): RenderEffect? {
        if (Build.VERSION.SDK_INT < 31) return null
        val k = "$w:$h:$inset:$radius:$look"
        if (k == key) return effect
        key = k
        val blur = with(density) { look.blur.toPx() }
        effect = if (shader == null || Build.VERSION.SDK_INT < 33) {
            if (blur > 0f) BlurEffect(blur, blur, TileMode.Clamp) else null
        } else {
            with(density) {
                shader.setFloatUniform("size", w.toFloat(), h.toFloat())
                shader.setFloatUniform("inset", inset)
                shader.setFloatUniform("radius", radius)
                shader.setFloatUniform("band", look.band.toPx())
                shader.setFloatUniform("strength", look.strength.toPx())
                shader.setFloatUniform("chroma", look.chroma)
                shader.setFloatUniform("saturation", look.saturation)
                shader.setFloatUniform("frost", look.frost.red, look.frost.green, look.frost.blue, look.frost.alpha)
                shader.setFloatUniform("page", look.page.red, look.page.green, look.page.blue)
            }
            val lens = android.graphics.RenderEffect.createRuntimeShaderEffect(shader, "content")
            val chained = if (blur > 0f) {
                android.graphics.RenderEffect.createChainEffect(lens, android.graphics.RenderEffect.createBlurEffect(blur, blur, Shader.TileMode.CLAMP))
            } else lens
            chained.asComposeRenderEffect()
        }
        return effect
    }
}

/*
 * The shader. `content` is the blurred backdrop; coordinates are the layer's,
 * with the pane inset by `inset` on every side. Inside a band along the rim
 * the sample point is pushed outward — the way a thick edge of glass shows
 * what lies beyond it — more the closer to the rim; red is pushed a little
 * further than green, blue a little less, which is the colour fringe. Then
 * saturation, then the frost mixed in. Where no source lies behind the pane
 * the page colour stands in, so a pane over nothing is the page, not black.
 */
private const val LIQUID_GLASS = """
uniform shader content;
uniform float2 size;
uniform float inset;
uniform float radius;
uniform float band;
uniform float strength;
uniform float chroma;
uniform float saturation;
uniform float4 frost;
uniform float3 page;

float sdf(float2 p, float2 b, float r) {
    float2 q = abs(p) - b + r;
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}

float2 rimNormal(float2 p, float2 b, float r) {
    float2 q = abs(p) - b + r;
    if (q.x > 0.0 && q.y > 0.0) return normalize(q) * sign(p);
    if (q.x > q.y) return float2(sign(p.x), 0.0);
    return float2(0.0, sign(p.y));
}

half3 sampleOn(float2 uv) {
    half4 s = content.eval(uv);
    return s.rgb + half3(page) * (1.0 - s.a);
}

half4 main(float2 coord) {
    float2 hb = (size - 2.0 * inset) * 0.5;
    float2 p = coord - size * 0.5;
    float d = sdf(p, hb, radius);
    float t = clamp(1.0 + d / band, 0.0, 1.0);
    t = t * t * t;
    float2 push = rimNormal(p, hb, radius) * (strength * t);
    half r = sampleOn(coord + push * (1.0 + chroma)).r;
    half g = sampleOn(coord + push).g;
    half b = sampleOn(coord + push * (1.0 - chroma)).b;
    half3 c = half3(r, g, b);
    half l = dot(c, half3(0.299, 0.587, 0.114));
    c = mix(half3(l), c, half(saturation));
    c = mix(c, half3(frost.rgb), half(frost.a));
    return half4(c, 1.0);
}
"""
