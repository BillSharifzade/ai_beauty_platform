package tj.hayat.beauty.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import android.app.Activity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.platform.LocalView
import androidx.core.view.WindowCompat
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/* The shop's colours: one flat magenta, greys, and the glass tints. */
val Brand = Color(0xFFF400A1)
val BrandDark = Color(0xFFD1008A)
val BrandSoft = Color(0x14F400A1)

data class Palette(
    val bg: Color,
    val surface: Color,
    val surface2: Color,
    val text: Color,
    val muted: Color,
    val faint: Color,
    val line: Color,
    val glass: Color,       // the pane's own fill, under the blur
    val glassStrong: Color, // bars and sheets
    val glassLine: Color,   // the light ring on top
    val ok: Color,
    val warn: Color,
    val danger: Color,
    val isDark: Boolean,
)

val LightPalette = Palette(
    bg = Color(0xFFF7F7F8), surface = Color(0xFFFFFFFF), surface2 = Color(0xFFF0F0F3),
    text = Color(0xFF0B0B0D), muted = Color(0xFF5C5C66), faint = Color(0xFF9A9AA6), line = Color(0xFFE6E6EB),
    // The glass tints are deliberately thin: at 84% white the blur behind a
    // pane was invisible and the dock read as a solid pill. At 45–60% the
    // orbs and whatever scrolls underneath show through as soft colour, which
    // is what makes the sign-in card look like glass rather than paper.
    glass = Color(0x73FFFFFF), glassStrong = Color(0x99FFFFFF), glassLine = Color(0xCCFFFFFF),
    ok = Color(0xFF0F8A5F), warn = Color(0xFFC2660A), danger = Color(0xFFD1293D), isDark = false,
)
val DarkPalette = Palette(
    bg = Color(0xFF0B0B0D), surface = Color(0xFF16161A), surface2 = Color(0xFF202026),
    text = Color(0xFFF5F5F7), muted = Color(0xFFA7A7B3), faint = Color(0xFF6E6E7A), line = Color(0xFF2A2A31),
    glass = Color(0x5C1C1C22), glassStrong = Color(0x8A1C1C22), glassLine = Color(0x33FFFFFF),
    ok = Color(0xFF2FBF86), warn = Color(0xFFF0A24A), danger = Color(0xFFFF5C6E), isDark = true,
)

val LocalPalette = staticCompositionLocalOf { LightPalette }

val Shapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(22.dp),
    extraLarge = RoundedCornerShape(28.dp),
)

private fun typography(p: Palette) = Typography(
    displaySmall = TextStyle(fontSize = 30.sp, lineHeight = 34.sp, fontWeight = FontWeight.SemiBold, letterSpacing = (-0.6).sp, color = p.text),
    headlineSmall = TextStyle(fontSize = 22.sp, lineHeight = 26.sp, fontWeight = FontWeight.SemiBold, letterSpacing = (-0.3).sp, color = p.text),
    titleLarge = TextStyle(fontSize = 18.sp, lineHeight = 23.sp, fontWeight = FontWeight.SemiBold, color = p.text),
    titleMedium = TextStyle(fontSize = 16.sp, lineHeight = 21.sp, fontWeight = FontWeight.Medium, color = p.text),
    titleSmall = TextStyle(fontSize = 14.sp, lineHeight = 19.sp, fontWeight = FontWeight.Medium, color = p.text),
    bodyLarge = TextStyle(fontSize = 16.sp, lineHeight = 23.sp, color = p.text),
    bodyMedium = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, color = p.text),
    bodySmall = TextStyle(fontSize = 12.sp, lineHeight = 17.sp, color = p.muted),
    labelLarge = TextStyle(fontSize = 14.sp, lineHeight = 18.sp, fontWeight = FontWeight.Medium, color = p.text),
    labelMedium = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Medium, color = p.muted),
    labelSmall = TextStyle(fontSize = 11.sp, lineHeight = 14.sp, fontWeight = FontWeight.Medium, letterSpacing = 0.6.sp, color = p.faint),
)

private fun scheme(p: Palette): ColorScheme = if (p.isDark) darkColorScheme(
    primary = Brand, onPrimary = Color.White, secondary = BrandDark, background = p.bg, onBackground = p.text,
    surface = p.surface, onSurface = p.text, surfaceVariant = p.surface2, onSurfaceVariant = p.muted, outline = p.line, error = p.danger,
) else lightColorScheme(
    primary = Brand, onPrimary = Color.White, secondary = BrandDark, background = p.bg, onBackground = p.text,
    surface = p.surface, onSurface = p.text, surfaceVariant = p.surface2, onSurfaceVariant = p.muted, outline = p.line, error = p.danger,
)

@Composable
fun HayatTheme(theme: String = "system", content: @Composable () -> Unit) {
    val dark = when (theme) { "dark" -> true; "light" -> false; else -> isSystemInDarkTheme() }
    val palette = if (dark) DarkPalette else LightPalette
    // The clock and the icons in the status bar follow the app's own theme,
    // not the system's: a dark app under a light system still gets light icons.
    val view = LocalView.current
    if (!view.isInEditMode) {
        SideEffect {
            (view.context as? Activity)?.window?.let { w ->
                WindowCompat.getInsetsController(w, view).isAppearanceLightStatusBars = !dark
                WindowCompat.getInsetsController(w, view).isAppearanceLightNavigationBars = !dark
            }
        }
    }
    CompositionLocalProvider(LocalPalette provides palette) {
        MaterialTheme(colorScheme = scheme(palette), typography = typography(palette), shapes = Shapes, content = content)
    }
}
