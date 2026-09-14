package tj.hayat.beauty.ui.auth

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextFieldColors
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import tj.hayat.beauty.App
import tj.hayat.beauty.R
import tj.hayat.beauty.net.ApiException
import tj.hayat.beauty.ui.common.Notice
import tj.hayat.beauty.ui.common.PrimaryButton
import tj.hayat.beauty.ui.glass.GlassState
import tj.hayat.beauty.ui.glass.LocalGlass
import tj.hayat.beauty.ui.glass.Wash
import tj.hayat.beauty.ui.glass.glass
import tj.hayat.beauty.ui.theme.Brand
import tj.hayat.beauty.ui.theme.BrandDark
import tj.hayat.beauty.ui.theme.LocalPalette
import tj.hayat.beauty.ui.theme.Palette

/**
 * Sign in or register.
 *
 * The screen is the brand first and a form second: the mark and the wordmark
 * over soft orbs of the shop's colour, and one glass card that blurs them. The
 * card holds the two modes as a segmented switch rather than a line of text
 * under the button, a phone field that already knows the country, and a
 * password the person can look at. The server is the one compiled in: a
 * customer has no address to type.
 */
@Composable
fun AuthScreen() {
    val app = App.instance
    val scope = rememberCoroutineScope()
    val haze = remember { GlassState() }
    val p = LocalPalette.current
    val focus = LocalFocusManager.current

    var register by rememberSaveable { mutableStateOf(false) }
    var phone by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    var name by rememberSaveable { mutableStateOf("") }
    var showPassword by rememberSaveable { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }

    val canSubmit = phone.length == 9 && password.isNotBlank() && (!register || password.length >= 6) && !busy

    val submit: () -> Unit = {
        if (canSubmit) scope.launch {
            busy = true; error = ""
            focus.clearFocus()
            try {
                val full = "992$phone"
                val res = if (register) app.api.register(full, password, name.trim()) else app.api.login(full, password)
                app.prefs.setSession(res.token, res.user.phone, res.user.name.orEmpty())
            } catch (e: ApiException) {
                error = e.message ?: "Не удалось войти"
            } catch (e: Exception) {
                error = "Сервер не отвечает — проверьте сеть"
            } finally {
                busy = false
            }
        }
    }

    CompositionLocalProvider(LocalGlass provides haze) {
        Wash {
            Column(
                Modifier
                    .fillMaxSize()
                    .systemBarsPadding()
                    .imePadding()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 22.dp, vertical = 28.dp),
                verticalArrangement = Arrangement.Center,
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                BrandHeader()
                Spacer(Modifier.height(26.dp))

                Column(
                    Modifier
                        .fillMaxWidth()
                        .glass(MaterialTheme.shapes.extraLarge, strong = true)
                        .padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    ModeSwitch(register) { register = it; error = "" }

                    AnimatedVisibility(register) {
                        LabeledField(
                            value = name, onChange = { name = it }, label = "Имя", placeholder = "Как к вам обращаться",
                            keyboard = KeyboardType.Text, ime = ImeAction.Next, onAction = { focus.moveFocus(FocusDirection.Down) },
                        )
                    }

                    PhoneField(phone, { phone = it }, onNext = { focus.moveFocus(FocusDirection.Down) })

                    PasswordField(
                        value = password, onChange = { password = it }, shown = showPassword, onToggle = { showPassword = !showPassword },
                        hint = if (register) "Не короче 6 символов" else null, onDone = submit,
                    )

                    AnimatedVisibility(error.isNotBlank()) { Notice(error, "danger") }

                    Spacer(Modifier.height(2.dp))
                    PrimaryButton(
                        if (register) "Создать аккаунт" else "Войти",
                        Modifier.fillMaxWidth(), enabled = canSubmit, busy = busy, onClick = submit,
                    )
                }

                Spacer(Modifier.height(18.dp))
                Text("Hayat Beauty · Душанбе", style = MaterialTheme.typography.labelSmall)
            }
        }
    }
}

/** The mark and the wordmark, with a soft glow the glass card picks up. */
@Composable
private fun BrandHeader() {
    val p = LocalPalette.current
    Box(Modifier.size(88.dp), contentAlignment = Alignment.Center) {
        Box(
            Modifier
                .size(88.dp)
                .background(Brush.radialGradient(listOf(Brand.copy(alpha = if (p.isDark) 0.45f else 0.3f), Color.Transparent))),
        )
        Box(
            Modifier
                .size(60.dp)
                .clip(RoundedCornerShape(19.dp))
                .background(Brush.linearGradient(listOf(Brand, BrandDark)))
                .border(1.dp, Color.White.copy(alpha = 0.35f), RoundedCornerShape(19.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                painterResource(R.drawable.ic_launcher_foreground), contentDescription = null,
                tint = Color.White, modifier = Modifier.size(64.dp),
            )
        }
    }
    Spacer(Modifier.height(14.dp))
    Text("Hayat Beauty", style = MaterialTheme.typography.displaySmall)
    Spacer(Modifier.height(6.dp))
    Text(
        "Уход, подобранный под вашу кожу — из того, что есть на полке.",
        style = MaterialTheme.typography.bodyMedium.copy(color = p.muted),
        textAlign = TextAlign.Center,
        modifier = Modifier.padding(horizontal = 12.dp),
    )
}

/** Вход | Регистрация, one sliding thumb. */
@Composable
private fun ModeSwitch(register: Boolean, onChange: (Boolean) -> Unit) {
    val p = LocalPalette.current
    BoxWithConstraints(
        Modifier
            .fillMaxWidth()
            .height(44.dp)
            .clip(CircleShape)
            .background(p.surface2)
            .padding(4.dp),
    ) {
        val half = maxWidth / 2
        val x by animateDpAsState(if (register) half else 0.dp, label = "mode")
        Box(
            Modifier
                .offset(x = x)
                .width(half)
                .fillMaxHeight()
                .clip(CircleShape)
                .background(p.surface)
                .border(1.dp, p.line, CircleShape),
        )
        Row(Modifier.fillMaxSize()) {
            listOf("Вход" to false, "Регистрация" to true).forEach { (label, value) ->
                val on = register == value
                Box(
                    Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(CircleShape)
                        .clickable { onChange(value) },
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        label,
                        style = MaterialTheme.typography.labelLarge.copy(
                            color = if (on) p.text else p.muted,
                            fontWeight = if (on) FontWeight.SemiBold else FontWeight.Medium,
                        ),
                    )
                }
            }
        }
    }
}

@Composable
private fun Label(text: String) {
    Text(text, style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(start = 4.dp, bottom = 6.dp))
}

@Composable
private fun fieldColors(p: Palette): TextFieldColors = OutlinedTextFieldDefaults.colors(
    focusedBorderColor = Brand, unfocusedBorderColor = p.line,
    focusedContainerColor = p.surface, unfocusedContainerColor = p.surface,
    cursorColor = Brand, focusedTextColor = p.text, unfocusedTextColor = p.text,
)

@Composable
private fun LabeledField(
    value: String, onChange: (String) -> Unit, label: String, placeholder: String,
    keyboard: KeyboardType, ime: ImeAction, onAction: () -> Unit,
) {
    val p = LocalPalette.current
    Column {
        Label(label)
        OutlinedTextField(
            value = value, onValueChange = onChange, modifier = Modifier.fillMaxWidth(), singleLine = true,
            placeholder = { Text(placeholder, color = p.faint) }, shape = MaterialTheme.shapes.medium,
            keyboardOptions = KeyboardOptions(keyboardType = keyboard, imeAction = ime),
            keyboardActions = KeyboardActions(onNext = { onAction() }, onDone = { onAction() }),
            colors = fieldColors(p),
        )
    }
}

/** The number after +992, nine digits, shown as 900 00 00 00. */
@Composable
private fun PhoneField(value: String, onChange: (String) -> Unit, onNext: () -> Unit) {
    val p = LocalPalette.current
    Column {
        Label("Телефон")
        OutlinedTextField(
            value = value, onValueChange = { onChange(phoneDigits(it)) }, modifier = Modifier.fillMaxWidth(), singleLine = true,
            placeholder = { Text("900 00 00 00", color = p.faint) }, shape = MaterialTheme.shapes.medium,
            leadingIcon = {
                Text("+992", style = MaterialTheme.typography.titleMedium.copy(color = p.text), modifier = Modifier.padding(start = 14.dp, end = 2.dp))
            },
            visualTransformation = PhoneGroups,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone, imeAction = ImeAction.Next),
            keyboardActions = KeyboardActions(onNext = { onNext() }),
            colors = fieldColors(p),
        )
    }
}

@Composable
private fun PasswordField(
    value: String, onChange: (String) -> Unit, shown: Boolean, onToggle: () -> Unit, hint: String?, onDone: () -> Unit,
) {
    val p = LocalPalette.current
    Column {
        Label("Пароль")
        OutlinedTextField(
            value = value, onValueChange = onChange, modifier = Modifier.fillMaxWidth(), singleLine = true,
            placeholder = { Text("••••••••", color = p.faint) }, shape = MaterialTheme.shapes.medium,
            visualTransformation = if (shown) VisualTransformation.None else PasswordVisualTransformation(),
            trailingIcon = {
                IconButton(onClick = onToggle) {
                    Icon(
                        if (shown) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                        contentDescription = if (shown) "Скрыть пароль" else "Показать пароль",
                        tint = p.muted,
                    )
                }
            },
            supportingText = hint?.let { { Text(it, style = MaterialTheme.typography.bodySmall.copy(color = p.faint)) } },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { onDone() }),
            colors = fieldColors(p),
        )
    }
}

/** Digits only, the country code stripped if someone typed it, nine at most. */
internal fun phoneDigits(raw: String): String {
    var d = raw.filter { it.isDigit() }
    if (d.length > 9 && d.startsWith("992")) d = d.drop(3)
    return d.take(9)
}

/** 900000001 → 900 00 00 01, with the caret mapped through the spaces. */
private object PhoneGroups : VisualTransformation {
    private val breaks = setOf(3, 5, 7)

    override fun filter(text: AnnotatedString): TransformedText {
        val digits = text.text
        val out = StringBuilder()
        val positions = IntArray(digits.length)
        digits.forEachIndexed { i, ch ->
            if (i in breaks) out.append(' ')
            positions[i] = out.length
            out.append(ch)
        }
        val shown = out.toString()
        val mapping = object : OffsetMapping {
            override fun originalToTransformed(offset: Int): Int =
                if (offset >= digits.length) shown.length else positions[offset]

            override fun transformedToOriginal(offset: Int): Int =
                shown.take(offset.coerceIn(0, shown.length)).count { it.isDigit() }
        }
        return TransformedText(AnnotatedString(shown), mapping)
    }
}
