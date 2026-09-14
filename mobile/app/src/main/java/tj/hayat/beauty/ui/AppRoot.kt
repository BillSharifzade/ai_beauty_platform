package tj.hayat.beauty.ui

import android.Manifest
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.systemGestureExclusion
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.PersonOutline
import androidx.compose.material.icons.outlined.WbSunny
import androidx.compose.material.icons.rounded.ChatBubble
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.WbSunny
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import tj.hayat.beauty.App
import tj.hayat.beauty.ui.auth.AuthScreen
import tj.hayat.beauty.ui.care.CareScreen
import tj.hayat.beauty.ui.care.ProfileScreen
import tj.hayat.beauty.ui.chat.ChatDrawer
import tj.hayat.beauty.ui.chat.ChatScreen
import tj.hayat.beauty.ui.chat.ChatViewModel
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.rememberDrawerState
import androidx.lifecycle.viewmodel.compose.viewModel
import kotlinx.coroutines.launch
import tj.hayat.beauty.ui.glass.GlassState
import tj.hayat.beauty.ui.glass.LocalGlass
import tj.hayat.beauty.ui.glass.Wash
import tj.hayat.beauty.ui.glass.glass
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.HayatTheme
import tj.hayat.beauty.ui.theme.LocalPalette
import kotlin.math.roundToInt

enum class Tab(val label: String, val icon: ImageVector, val active: ImageVector) {
    Chat("Чат", Icons.Outlined.ChatBubbleOutline, Icons.Rounded.ChatBubble),
    Care("Уход", Icons.Outlined.WbSunny, Icons.Rounded.WbSunny),
    Profile("Профиль", Icons.Outlined.PersonOutline, Icons.Rounded.Person),
}

/** The dock's height without the system bar under it: what screens keep clear. */
private val DockHeight = 64.dp
private val DockMargin = 10.dp

/**
 * The shell: the chat is the first screen, the tracker and the profile a tab
 * away. The dock floats on glass over whatever scrolls underneath.
 */
@Composable
fun AppRoot(openHint: String? = null) {
    val app = App.instance
    val theme by app.prefs.theme.collectAsState(initial = "system")
    val token by app.prefs.token.collectAsState(initial = "…")
    HayatTheme(theme) {
        when (token) {
            "…" -> Wash {}
            null -> AuthScreen()
            else -> Shell(openHint)
        }
    }
}

@Composable
private fun Shell(openHint: String?) {
    val haze = remember { GlassState() }
    var tab by rememberSaveable { mutableStateOf(Tab.Chat) }
    val navBar = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val bottomInset: Dp = navBar + DockHeight + DockMargin * 2
    val chat: ChatViewModel = viewModel()
    val drawer = rememberDrawerState(DrawerValue.Closed)
    val scope = rememberCoroutineScope()

    // Notifications: ask once, politely, after sign-in.
    if (Build.VERSION.SDK_INT >= 33) {
        val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
        LaunchedEffect(Unit) { ask.launch(Manifest.permission.POST_NOTIFICATIONS) }
    }

    CompositionLocalProvider(LocalGlass provides haze) {
        // The drawer of chats wraps the whole shell, dock included, so its
        // full height is reachable and the scrim covers everything.
        ModalNavigationDrawer(
            drawerState = drawer,
            gesturesEnabled = tab == Tab.Chat,
            scrimColor = Color.Black.copy(alpha = 0.32f),
            drawerContent = {
                ChatDrawer(
                    vm = chat,
                    onClose = { scope.launch { drawer.close() } },
                    onPick = { id -> chat.open(id); tab = Tab.Chat; scope.launch { drawer.close() } },
                    onNew = { chat.newChat(); tab = Tab.Chat; scope.launch { drawer.close() } },
                )
            },
        ) {
            Wash {
                Box(Modifier.fillMaxSize()) {
                    AnimatedContent(tab, transitionSpec = { fadeIn() togetherWith fadeOut() }, label = "tab") { t ->
                        when (t) {
                            Tab.Chat -> ChatScreen(bottomInset = bottomInset, vm = chat, onMenu = { scope.launch { drawer.open() } })
                            Tab.Care -> CareScreen(bottomInset = bottomInset)
                            Tab.Profile -> ProfileScreen(bottomInset = bottomInset)
                        }
                    }
                }
                Dock(
                    tab = tab,
                    onSelect = { tab = it },
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .navigationBarsPadding()
                        .padding(horizontal = 20.dp, vertical = DockMargin)
                        .zIndex(2f),
                )
            }
        }
    }
}

/**
 * The dock: one glass bar, three tabs, and a lighter pane that sits under the
 * open one. Tap a tab and the pane slides to it; or put a finger on the pane
 * and drag — it follows, and the screen changes as it passes each tab, the
 * way the tab bar on a recent iPhone behaves.
 */
@Composable
private fun Dock(tab: Tab, onSelect: (Tab) -> Unit, modifier: Modifier = Modifier) {
    val p = LocalPalette.current
    val haptic = LocalHapticFeedback.current
    val density = LocalDensity.current
    // The gesture coroutine lives across recompositions, so it reads the
    // current tab through this rather than the parameter it was created
    // with — with the captured value it stopped switching after one move.
    val current = rememberUpdatedState(tab)
    val select = rememberUpdatedState(onSelect)
    BoxWithConstraints(
        modifier
            .fillMaxWidth()
            .height(DockHeight)
            .systemGestureExclusion()
            .glass(CircleShape, strong = true)
            .padding(5.dp),
    ) {
        val n = Tab.entries.size
        val slotPx = with(density) { maxWidth.toPx() } / n
        // Where the pane is while a finger holds it; null when it is resting.
        var drag by remember { mutableStateOf<Float?>(null) }
        val rest by animateFloatAsState(
            targetValue = slotPx * tab.ordinal,
            animationSpec = spring(dampingRatio = 0.78f, stiffness = Spring.StiffnessMediumLow),
            label = "dock",
        )
        val x = drag ?: rest
        fun tabAt(px: Float) = Tab.entries[((px + slotPx / 2) / slotPx).toInt().coerceIn(0, n - 1)]

        Box(
            Modifier
                .offset { IntOffset(x.roundToInt(), 0) }
                .width(maxWidth / n)
                .fillMaxHeight()
                .clip(CircleShape)
                .background(if (p.isDark) Color.White.copy(alpha = 0.10f) else Color.White.copy(alpha = 0.62f))
                .border(1.dp, p.glassLine, CircleShape),
        )
        Row(
            Modifier
                .fillMaxSize()
                .pointerInput(slotPx) {
                    detectHorizontalDragGestures(
                        onDragStart = { at -> drag = (at.x - slotPx / 2).coerceIn(0f, slotPx * (n - 1)) },
                        onDragEnd = { drag = null },
                        onDragCancel = { drag = null },
                    ) { change, dx ->
                        change.consume()
                        val next = ((drag ?: rest) + dx).coerceIn(0f, slotPx * (n - 1))
                        drag = next
                        val under = tabAt(next)
                        if (under != current.value) {
                            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            select.value(under)
                        }
                    }
                },
        ) {
            Tab.entries.forEach { t ->
                val on = t == tab
                Column(
                    Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(CircleShape)
                        .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {
                            if (t != tab) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            onSelect(t)
                        },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center,
                ) {
                    Icon(if (on) t.active else t.icon, contentDescription = t.label, tint = if (on) Brand else p.muted, modifier = Modifier.size(22.dp))
                    Spacer(Modifier.height(2.dp))
                    Text(t.label, style = MaterialTheme.typography.labelSmall.copy(color = if (on) p.text else p.muted, letterSpacing = 0.2.sp))
                }
            }
        }
    }
}
