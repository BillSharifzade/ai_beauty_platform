# Hayat Beauty — Android

Kotlin + Jetpack Compose, one module, minSdk 26, targetSdk 36. The chat is the
first screen; the tracker («Уход») and the profile are a tab away. Liquid
glass everywhere something floats — top bars, the composer, the dock, the
drawer, chips, secondary buttons, the sign-in card — the same material as the
web app's GlassSurface: `ui/glass/LiquidGlass.kt` captures what is behind a
pane and runs an AGSL shader over it (rim refraction, colour fringe, light
blur, saturation, frost) on Android 13+; Android 12 gets blur and frost,
older phones frost alone. Content cards stay solid so the glass has
something to look through. No third-party glass library.

## Build

    cd mobile && ./gradlew assembleDebug        # app/build/outputs/apk/debug/app-debug.apk
    ./gradlew testDebugUnitTest                  # model decoding, money and plural helpers
    ./gradlew lintDebug

JDK 17+, Android SDK with platform 36 (the wrapper fetches Gradle 8.14.2).

## Run

The app talks to the Go API on the server, `http://46.101.104.210:8520`
(`BuildConfig.DEFAULT_BASE_URL`), and only to it: there is no server field in
the app any more. For a local stack build with
`./gradlew assembleDebug -PbaseUrl=http://10.0.2.2:8520` (emulator) or your
machine's LAN address (phone).

    emulator -avd Pixel_API36 -gpu host &  adb install -r app/build/outputs/apk/debug/app-debug.apk

Use the host GPU: the SwiftShader renderer dies on the glass shader.

## What is where

- `data/Models.kt` — the API's shapes (kotlinx.serialization, unknown keys ignored).
- `net/Api.kt` — one method per route (OkHttp), bearer token from `Prefs`.
- `ui/glass/Glass.kt` — the material: `Wash` (the brand orbs behind everything,
  themselves a glass source), `glassSource` on every scrolling list,
  `Modifier.glass(shape)` on what floats; `LiquidGlass.kt` is the capture and
  the shader. A pane inside a list only looks through what is behind the list. `AppRoot.kt` holds the dock (a glass
  bar with a pane that slides — or drags — between tabs) and the drawer of chats.
- `ui/product/ProductSheet.kt` — a product's reviews: stars, histogram, the
  form for someone who bought it (text, up to six photos), «Спросить».
- `ui/chat` — the drawer of past chats, messages, plan ribbon, «Да, собирай», the basket sheet
  (variants, exclude, gift wrap, pickup shop), camera → `/vision/recognise`,
  voice → system speech recognizer, 👍/👎, lifecycle banner, chips, «Вам подойдёт».
- `ui/care` — today (weather, UV, season, cycle tip, rhythm flags, morning /
  evening / makeup plan with ticks and step guides, streak, challenges),
  diary (six-week calendar, five scales, flags, note, entries), shelf (plan
  products, expiry timeline); profile (skin profile with cycle opt-in, family
  cards, what the shop remembers, notifications, theme, server, sign out).
- `work/NotifyWorker.kt` — polls `/me/notifications` every 15 minutes and
  shows the new ones as system notifications (no push service yet).

The camera is the phone's own app through an intent, so the manifest declares
no camera permission — declaring one without holding it is exactly what makes
the capture intent throw.

Not built yet: iOS, offline cache, deep-link routing beyond opening the app.

## Release build

`./gradlew assembleRelease` makes a signed, R8-shrunk APK (about 2 MB) when
`keystore.properties` and `keystore/hayat-release.jks` are present next to
this file. Both are ignored by git: **back the keystore and its password up**,
an app signed with a different key cannot update an installed one. Without the
files the build still succeeds and produces an unsigned APK. The signed result
is copied to `HayatBeauty-release.apk`; the debug one to `HayatBeauty-debug.apk`.
