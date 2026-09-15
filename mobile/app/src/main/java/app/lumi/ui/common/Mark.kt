package app.lumi.ui.common

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import app.lumi.ui.theme.Brand

/**
 * The brand mark: a monoline L with the light in its crook, white on the
 * berry tile. The same 64-unit drawing as the web's Brand.tsx, so the mark
 * on the sign-in screen is the one on the site's sidebar.
 */
@Composable
fun Mark(size: Dp = 52.dp, modifier: Modifier = Modifier) {
    Canvas(modifier.size(size)) {
        val k = this.size.width / 64f
        drawRoundRect(Brand, cornerRadius = CornerRadius(18f * k, 18f * k))
        val l = Path().apply {
            moveTo(22f * k, 17f * k)
            lineTo(22f * k, 42f * k)
            // The soft inner corner: a quarter circle of radius 5 about (27, 42).
            arcTo(Rect(22f * k, 37f * k, 32f * k, 47f * k), 180f, -90f, false)
            lineTo(44f * k, 47f * k)
        }
        drawPath(l, Color.White, style = Stroke(width = 7f * k, cap = StrokeCap.Round, join = StrokeJoin.Round))
        drawCircle(Color.White, radius = 5.5f * k, center = Offset(40f * k, 28f * k))
    }
}
