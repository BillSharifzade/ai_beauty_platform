# Lumi — iOS

SwiftUI, iOS 26, one target. The same app as `mobile/` (Android): the chat is
the first screen, the tracker («Уход») and the profile a tab away, the same
API (`http://46.101.104.210:8520`, compiled in, no server field).

Everything that floats is Apple's own Liquid Glass — nothing is imitated:

- the tab bar is the system `TabView` (floating glass, shrinks on scroll via
  `.tabBarMinimizeBehavior(.onScrollDown)`, the pane slides between tabs);
  the basket rides above it as `.tabViewBottomAccessory`, the way Music
  carries the player;
- navigation bars, toolbars, menus, sheets, alerts, the segmented control in
  the tracker's bar are all system chrome, glass on iOS 26;
- the sign-in card, the composer, the drawer of chats, the tracker's banner
  are `.glassEffect(.regular, in: …)`; the greeting's suggestion rows are
  interactive glass inside a `GlassEffectContainer`;
- chips and secondary buttons are `.buttonStyle(.glass)`, the primary button
  `.buttonStyle(.glassProminent)` tinted with the brand colour;
- the wash of brand-coloured orbs (`UI/Wash.swift`) sits behind every screen
  so the glass always has colour to bend; content cards stay solid.

## Build

Requires a Mac with Xcode 26 and [XcodeGen](https://github.com/yonaskolb/XcodeGen):

    cd ios
    brew install xcodegen
    xcodegen generate
    open Lumi.xcodeproj

Set your team under *Signing & Capabilities*, pick a device or the iOS 26
simulator, run. The project file is generated from `project.yml` and is not
committed; regenerate it after adding files.

This code was written on Linux without a Swift toolchain, against the iOS 26
SDK from memory: expect the first build to need a handful of one-line fixes
(a renamed modifier, an argument label), not a redesign. Anything that does
not need UIKit (`Core/`) was type-checked on Linux.

## What is where

- `App/` — the entry point; `AppDelegate` registers the background refresh.
- `Core/` — `Models` (the API's shapes; `@Default<…>` gives missing keys a
  default, as kotlinx.serialization does on Android), `API` (one method per
  route, `URLSession` async/await, multipart uploads), `Session` (token in
  the keychain, name and phone in `UserDefaults`), `Format` (money, plurals,
  dates, the +992 phone grouping).
- `UI/` — colours, the wash, the shared components (`Card`, `Chip`,
  `PrimaryButton`, `GhostButton`, `Thumb`, `Stars`, `Tick`, `Notice`).
- `Features/Root` — `RootView` (sign-in or the shell), `Shell` (the tab view
  and the basket accessory).
- `Features/Auth` — the sign-in card.
- `Features/Chat` — `ChatModel`, the transcript, `Composer` («+» menu for
  camera and gallery, dictation while the field is empty), `ChatDrawer`
  (search, «Новый чат», chats by day, long press to delete), `PlanCard`,
  `VisionCard`, `CartSheet`.
- `Features/Product` — the product sheet: reviews, histogram, the form with
  up to six photos for someone who bought it, «Спросить».
- `Features/Care` — today (weather, UV, rhythm flags, the plan with ticks and
  step guides, streak, challenges), diary (six-week calendar, five scales),
  shelf (purchases with «Оценить», plan products, expiry timeline).
- `Features/Profile` — skin profile, family, what the shop remembers,
  notifications, appearance, sign out.
- `Services/` — `Speech` (`SFSpeechRecognizer`, Russian), `CameraPicker`
  (`UIImagePickerController`), `LocationOnce` (`CLLocationManager`, one fix),
  `Notify` (`BGAppRefreshTask` polling `/me/notifications` into local
  notifications; no push service yet).

## Permissions and transport

`project.yml` carries the usage strings (camera, microphone, speech, location,
photos) and `NSAllowsArbitraryLoads`, because the API is plain HTTP on an IP
address and ATS exceptions cannot name an IP. Replace that with an
`NSExceptionDomains` entry once the server has a domain and TLS; App Review
will ask about it otherwise.

Not built yet: offline cache, push (APNs), deep links.
