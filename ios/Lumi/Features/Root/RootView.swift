import SwiftUI

/// Sign-in or the app, in the person's chosen appearance.
struct RootView: View {
    @Environment(Session.self) private var session
    @AppStorage("theme") private var theme = "system"

    var body: some View {
        Group {
            if session.signedIn {
                Shell(session: session)
            } else {
                AuthView()
            }
        }
        .preferredColorScheme(theme == "dark" ? .dark : theme == "light" ? .light : nil)
        .tint(.brand)
    }
}

enum AppTab: Hashable { case chat, care, profile }

/*
 * The shell: the chat is the first screen, the tracker and the profile a tab
 * away. The tab bar is the system's — on iOS 26 a floating Liquid Glass
 * dock that shrinks as the content scrolls and slides its pane between
 * tabs — and the basket rides above it as the tab view's bottom accessory,
 * the way Music carries the player.
 */
struct Shell: View {
    @State private var tab: AppTab = .chat
    @State private var chat: ChatModel
    @Environment(\.scenePhase) private var phase

    init(session: Session) {
        _chat = State(initialValue: ChatModel(api: session.api))
    }

    var body: some View {
        TabView(selection: $tab) {
            Tab("Чат", systemImage: "bubble.left.and.text.bubble.right", value: AppTab.chat) {
                ChatView(model: chat)
            }
            Tab("Уход", systemImage: "sun.max", value: AppTab.care) {
                CareView()
            }
            Tab("Профиль", systemImage: "person", value: AppTab.profile) {
                ProfileView()
            }
        }
        .tabBarMinimizeBehavior(.onScrollDown)
        .tabViewBottomAccessory {
            if tab == .chat, let cart = chat.cart {
                CartAccessory(cart: cart) { chat.cartOpen = true }
            }
        }
        .background(Wash())
        .sensoryFeedback(.selection, trigger: tab)
        .task { await Notify.requestPermission() }
        .onChange(of: phase) { _, now in
            if now == .active { Task { await Notify.poll() } }
        }
    }
}

/// The basket above the dock: count and total, tap to open.
struct CartAccessory: View {
    let cart: Cart
    var open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 8) {
                Image(systemName: "bag").foregroundStyle(.brand)
                Text(cart.confirmed ? "Список подтверждён" : "Список")
                    .fontWeight(.medium)
                Text("·").foregroundStyle(.secondary)
                Text("\(cart.itemCount) \(plural(cart.itemCount, "позиция", "позиции", "позиций"))").foregroundStyle(.secondary)
                Spacer(minLength: 8)
                Text(money(cart.total)).fontWeight(.semibold).foregroundStyle(.brand)
                Image(systemName: "chevron.up").font(.caption).foregroundStyle(.secondary)
            }
            .font(.subheadline)
            .padding(.horizontal, 14)
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.plain)
    }
}
