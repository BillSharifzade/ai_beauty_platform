import PhotosUI
import SwiftUI

/*
 * The chat: the app's first screen, laid out the way the assistants people
 * already know are — a drawer of past conversations from the left, a clean
 * transcript, one composer at the bottom with a «+» for the camera and the
 * gallery. The shop answers on the page under its mark; the person speaks
 * in a bubble on the right. A plan comes as a card with the products in a
 * row, «Да, собирай» under it, the basket in a sheet. Any product named
 * anywhere opens its sheet: reviews, stars, «Спросить».
 */
struct ChatView: View {
    @Bindable var model: ChatModel
    @Environment(Session.self) private var session
    @State private var drawerOpen = false
    @State private var product: ProductRef?
    @State private var showCamera = false
    @State private var showGallery = false
    @State private var picked: PhotosPickerItem?
    @State private var speech = SpeechRecognizer()

    var body: some View {
        NavigationStack {
            transcript
                .safeAreaInset(edge: .bottom, spacing: 0) {
                    Composer(model: model, speech: speech, onCamera: { showCamera = true }, onGallery: { showGallery = true })
                }
                .navigationTitle(model.fresh ? "Lumi" : (model.title.isEmpty ? "Новый чат" : model.title))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Button { withAnimation(.snappy) { drawerOpen = true } } label: { Image(systemName: "line.3.horizontal") }
                            .accessibilityLabel("Чаты")
                    }
                    ToolbarItem(placement: .topBarTrailing) {
                        Button { model.newChat() } label: { Image(systemName: "square.and.pencil") }
                            .accessibilityLabel("Новый чат")
                    }
                }
        }
        .overlay { ChatDrawer(model: model, open: $drawerOpen) }
        .sheet(item: $product) { ref in
            ProductSheet(ref: ref, onAsk: { model.send($0) })
        }
        .sheet(isPresented: $model.cartOpen) {
            CartSheet(model: model, onProduct: { product = $0 })
        }
        .fullScreenCover(isPresented: $showCamera) {
            CameraPicker { model.recognise($0) }.ignoresSafeArea()
        }
        .photosPicker(isPresented: $showGallery, selection: $picked, matching: .images)
        .onChange(of: picked) { _, item in
            guard let item else { return }
            Task {
                if let data = try? await item.loadTransferable(type: Data.self), let image = UIImage(data: data) {
                    model.recognise(image)
                } else {
                    model.fail("Не удалось прочитать фото")
                }
                picked = nil
            }
        }
        .onChange(of: speech.transcript) { _, text in
            if speech.listening { model.draft = text }
        }
        .onChange(of: speech.error) { _, e in
            if let e { model.fail(e); speech.error = nil }
        }
    }

    private var transcript: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 16) {
                    if model.fresh {
                        Greeting(model: model, name: session.name, onProduct: { product = $0 })
                    } else {
                        ForEach(model.messages) { m in
                            MessageRow(message: m, model: model, onOpenCart: { model.cartOpen = true }, onProduct: { product = $0 })
                        }
                        if let v = model.vision {
                            VisionCard(result: v, onAsk: { model.send($0) }, onProduct: { product = $0 }, onDismiss: { model.dismissVision() })
                        }
                        if model.refinement != nil || !model.options.isEmpty {
                            refinementChips
                        }
                        if model.sending { Typing() }
                    }
                    if !model.error.isEmpty {
                        HStack {
                            Text(model.error).font(.subheadline).foregroundStyle(.red)
                            Spacer()
                            Button("Ок") { model.clearError() }.font(.subheadline)
                        }
                        .padding(12)
                        .background(.red.opacity(0.12), in: .rect(cornerRadius: 16))
                    }
                    Color.clear.frame(height: 1).id("bottom")
                }
                .padding(.horizontal, 16)
                .padding(.top, 8)
            }
            .scrollDismissesKeyboard(.interactively)
            .scrollEdgeEffectStyle(.soft, for: .top)
            .onChange(of: model.messages.count) { _, _ in
                withAnimation { proxy.scrollTo("bottom", anchor: .bottom) }
            }
            .onChange(of: model.sending) { _, _ in
                withAnimation { proxy.scrollTo("bottom", anchor: .bottom) }
            }
        }
    }

    private var refinementChips: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let q = model.refinement?.question, !q.isEmpty { Text(q).font(.subheadline) }
            FlowLayout(spacing: 8) {
                ForEach(model.refinement?.options ?? model.options, id: \.self) { o in
                    Chip(text: o, accent: true) { model.send(o) }
                }
                if model.stage == "clarifying" {
                    Chip(text: "Собирай как есть") { model.skipQuestions() }
                }
            }
        }
    }
}

// ---- Composer ------------------------------------------------------------

/// The composer: «+» for the camera and the gallery, the field, the mic
/// while the field is empty, the send button once it is not. One Liquid
/// Glass capsule that rides above the dock and, when the keyboard is up,
/// above the keyboard.
struct Composer: View {
    @Bindable var model: ChatModel
    var speech: SpeechRecognizer
    var onCamera: () -> Void
    var onGallery: () -> Void
    @FocusState private var focused: Bool

    var body: some View {
        HStack(alignment: .bottom, spacing: 6) {
            Menu {
                Button { onCamera() } label: { Label("Сфотографировать", systemImage: "camera") }
                Button { onGallery() } label: { Label("Из галереи", systemImage: "photo") }
            } label: {
                Image(systemName: "plus").font(.title3).frame(width: 40, height: 40)
            }
            .tint(.primary)

            TextField("Спросите о коже, макияже, волосах…", text: $model.draft, axis: .vertical)
                .lineLimit(1...6)
                .focused($focused)
                .padding(.vertical, 10)
                .padding(.horizontal, 4)
                .onSubmit { model.send(model.draft) }

            if model.draft.trimmingCharacters(in: .whitespaces).isEmpty && !model.sending {
                Button { speech.toggle() } label: {
                    Image(systemName: speech.listening ? "waveform" : "mic")
                        .font(.title3)
                        .foregroundStyle(speech.listening ? Color.brand : Color.primary)
                        .frame(width: 40, height: 40)
                }
                .symbolEffect(.variableColor.iterative, isActive: speech.listening)
                .accessibilityLabel("Голос")
            } else {
                Button {
                    if speech.listening { speech.stop() }
                    model.send(model.draft)
                } label: {
                    ZStack {
                        Circle().fill(model.sending ? Color(.tertiarySystemFill) : Color.brand)
                        if model.sending {
                            ProgressView().controlSize(.small)
                        } else {
                            Image(systemName: "arrow.up").font(.body.weight(.bold)).foregroundStyle(.white)
                        }
                    }
                    .frame(width: 38, height: 38)
                }
                .disabled(model.sending)
                .accessibilityLabel("Отправить")
            }
        }
        .padding(.leading, 6)
        .padding(.trailing, 6)
        .padding(.vertical, 5)
        .glassEffect(.regular, in: .rect(cornerRadius: 28))
        .padding(.horizontal, 12)
        .padding(.bottom, 6)
    }
}

// ---- The empty chat ------------------------------------------------------

struct Greeting: View {
    let model: ChatModel
    let name: String
    var onProduct: (ProductRef) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(spacing: 10) {
                Mark(size: 52)
                Text("\(hourGreeting())\(name.isEmpty ? "" : ", \(name.split(separator: " ").first.map(String.init) ?? name)")")
                    .font(.title.weight(.semibold))
                    .multilineTextAlignment(.center)
                Text("Расскажите, что подобрать — уход, макияж, волосы, подарок. Соберу из того, что сейчас есть на полке магазина.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 12)
            }
            .frame(maxWidth: .infinity)
            .padding(.top, 36)

            if let due = model.lifecycle.first { LifecycleBanner(item: due, model: model) }

            if !model.suggestions.isEmpty {
                GlassEffectContainer(spacing: 10) {
                    VStack(spacing: 8) {
                        ForEach(Array(model.suggestions.prefix(4).enumerated()), id: \.offset) { _, s in
                            Button { model.send(s.text) } label: {
                                HStack(spacing: 12) {
                                    Image(systemName: s.kind == "personal" ? "sparkles" : "bubble.left")
                                        .foregroundStyle(s.kind == "personal" ? Color.brand : Color.secondary)
                                        .frame(width: 20)
                                    Text(s.text).font(.subheadline).foregroundStyle(.primary).multilineTextAlignment(.leading).lineLimit(2)
                                    Spacer(minLength: 8)
                                    Image(systemName: "arrow.up.right").font(.caption).foregroundStyle(.tertiary)
                                }
                                .padding(.horizontal, 14)
                                .padding(.vertical, 13)
                                .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.plain)
                            .glassEffect(.regular.interactive(), in: .rect(cornerRadius: 22))
                        }
                    }
                }
            }

            if !model.recommendations.isEmpty {
                Eyebrow(text: "Вам подойдёт")
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 10) {
                        ForEach(model.recommendations) { r in
                            Button { onProduct(ProductRef(id: r.productId, name: r.name, imageUrl: r.imageUrl, price: r.price, brand: r.brand)) } label: {
                                VStack(alignment: .leading, spacing: 6) {
                                    Thumb(url: model.api.absolute(r.imageUrl), size: 64)
                                    Text(r.name).font(.subheadline.weight(.medium)).lineLimit(2).multilineTextAlignment(.leading)
                                    Text(r.reason).font(.caption).foregroundStyle(.secondary).lineLimit(2).multilineTextAlignment(.leading)
                                    HStack {
                                        Text(money(r.price)).font(.subheadline.weight(.semibold)).foregroundStyle(.brand)
                                        Spacer()
                                        RatingBadge(summary: model.ratings[r.productId])
                                    }
                                }
                                .padding(12)
                                .frame(width: 172, alignment: .leading)
                                .background(Color(.systemBackground).opacity(0.94), in: .rect(cornerRadius: 22))
                                .overlay(RoundedRectangle(cornerRadius: 22).strokeBorder(.quaternary, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 2)
                }
            }
        }
    }
}

struct LifecycleBanner: View {
    let item: LifecycleDue
    let model: ChatModel

    var body: some View {
        Card {
            Text(item.status == "expired" ? "Пора заменить" : "Похоже, заканчивается").font(.headline)
            HStack(spacing: 10) {
                Thumb(url: model.api.absolute(item.imageUrl), size: 44)
                VStack(alignment: .leading, spacing: 2) {
                    Text(item.name).font(.subheadline.weight(.medium)).lineLimit(2)
                    Text(item.daysLeft < 0 ? "по расчёту закончился \(-item.daysLeft) дн. назад" : "хватит ещё \(item.daysLeft) дн.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            FlowLayout(spacing: 8) {
                PrimaryButton(title: item.status == "expired" ? "Да, заменить" : "Да, закончился", busy: model.busy) { model.answerLifecycle(item, "ended") }
                GhostButton(title: "Ещё есть") { model.answerLifecycle(item, "still") }
                Button("Не нужно") { model.answerLifecycle(item, "never") }.foregroundStyle(.secondary)
            }
            if model.lifecycle.count > 1 {
                Text("и ещё \(model.lifecycle.count - 1) — в «Моих средствах»").font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}

// ---- Messages ------------------------------------------------------------

struct MessageRow: View {
    let message: ChatMessage
    let model: ChatModel
    var onOpenCart: () -> Void
    var onProduct: (ProductRef) -> Void
    @State private var vote = 0

    var body: some View {
        if message.role == "user" {
            HStack {
                Spacer(minLength: 48)
                Text(message.content)
                    .padding(.horizontal, 14).padding(.vertical, 10)
                    .background(.brandSoft, in: UnevenRoundedRectangle(topLeadingRadius: 20, bottomLeadingRadius: 20, bottomTrailingRadius: 6, topTrailingRadius: 20))
            }
        } else {
            HStack(alignment: .top, spacing: 10) {
                Mark(size: 26)
                VStack(alignment: .leading, spacing: 10) {
                    if !message.content.isEmpty {
                        Text(message.content).textSelection(.enabled)
                    }
                    if let plan = message.plan {
                        PlanCard(plan: plan, approvable: model.stage == "proposed" && message.id == model.latestPlanId, busy: model.sending, ratings: model.ratings, api: model.api, onProduct: onProduct) {
                            model.approve(message.id)
                        }
                    }
                    if let cartId = message.cartId, let cart = model.cart, cart.id == cartId {
                        Button(action: onOpenCart) {
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(cart.confirmed ? "Список подтверждён" : "Список собран").font(.subheadline.weight(.medium))
                                    Text("\(cart.itemCount) \(plural(cart.itemCount, "позиция", "позиции", "позиций")) · \(money(cart.total))").font(.caption).foregroundStyle(.secondary)
                                }
                                Spacer()
                                Text("Открыть").font(.subheadline.weight(.semibold)).foregroundStyle(.brand)
                            }
                            .padding(12)
                            .background(.brandSoft, in: .rect(cornerRadius: 22))
                        }
                        .buttonStyle(.plain)
                    }
                    if message.id > 0 {
                        HStack(spacing: 2) {
                            voteButton(1, "hand.thumbsup", "Полезно")
                            voteButton(-1, "hand.thumbsdown", "Не то")
                        }
                    }
                }
            }
        }
    }

    private func voteButton(_ v: Int, _ symbol: String, _ label: String) -> some View {
        Button {
            vote = v
            model.vote(messageId: message.id, v)
        } label: {
            Image(systemName: vote == v ? symbol + ".fill" : symbol)
                .font(.caption)
                .foregroundStyle(vote == v ? Color.brand : Color.secondary)
                .frame(width: 28, height: 28)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

struct Typing: View {
    var body: some View {
        HStack(spacing: 10) {
            Mark(size: 26)
            ProgressView().controlSize(.small).tint(.brand)
            Text("подбираю с полки…").font(.caption).foregroundStyle(.secondary)
        }
    }
}

/// The plan: its products in a horizontal ribbon, the reasons under the names, «Да, собирай».
struct PlanCard: View {
    let plan: PlanView
    let approvable: Bool
    let busy: Bool
    var ratings: [Int64: ReviewSummary] = [:]
    let api: API
    var onProduct: (ProductRef) -> Void = { _ in }
    var onApprove: () -> Void

    var body: some View {
        Card(padding: 12) {
            if !plan.goal.isEmpty { Text(plan.goal).font(.headline) }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ForEach(Array(plan.items.enumerated()), id: \.offset) { _, it in
                        Button {
                            if let id = it.productId { onProduct(ProductRef(id: id, name: it.picked ?? it.query, imageUrl: it.imageUrl, price: it.price)) }
                        } label: {
                            VStack(alignment: .leading, spacing: 4) {
                                Thumb(url: api.absolute(it.imageUrl), size: 64)
                                Eyebrow(text: it.query)
                                Text(it.picked ?? "подбираю…").font(.subheadline.weight(.medium)).lineLimit(3).multilineTextAlignment(.leading)
                                if let r = it.reason { Text(r).font(.caption).foregroundStyle(.secondary).lineLimit(3).multilineTextAlignment(.leading) }
                                HStack {
                                    if let p = it.price { Text(money(p)).font(.subheadline.weight(.semibold)).foregroundStyle(.brand) }
                                    Spacer()
                                    if let id = it.productId { RatingBadge(summary: ratings[id]) }
                                }
                            }
                            .padding(10)
                            .frame(width: 156, alignment: .leading)
                            .background(Color(.secondarySystemFill), in: .rect(cornerRadius: 16))
                        }
                        .buttonStyle(.plain)
                        .disabled(it.productId == nil)
                    }
                }
            }
            let total = plan.items.reduce(0.0) { $0 + ($1.price ?? 0) }
            HStack {
                if total > 0 { Text("Итого \(money(total))").font(.subheadline.weight(.medium)) }
                Spacer()
                if approvable { PrimaryButton(title: "Да, собирай", busy: busy, action: onApprove) }
            }
        }
    }
}

struct VisionCard: View {
    let result: VisionResult
    var onAsk: (String) -> Void
    var onProduct: (ProductRef) -> Void
    var onDismiss: () -> Void
    @Environment(Session.self) private var session

    var body: some View {
        Card(padding: 12) {
            HStack {
                Text("По фото").font(.headline)
                Spacer()
                Button("Скрыть", action: onDismiss).font(.subheadline).foregroundStyle(.secondary)
            }
            if let n = result.notice { Notice(text: n) }
            ForEach(Array(result.matches.enumerated()), id: \.offset) { _, m in
                Button {
                    if let id = m.productId { onProduct(ProductRef(id: id, name: m.name, imageUrl: m.imageUrl, price: m.price, brand: m.brand)) }
                    else { onAsk("Расскажите про \(m.name)") }
                } label: {
                    HStack(spacing: 10) {
                        Thumb(url: session.api.absolute(m.imageUrl), size: 40)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(m.name).font(.subheadline.weight(.medium)).multilineTextAlignment(.leading)
                            Text([m.brand, m.exact ? "точное совпадение" : "похожее"].compactMap { $0 }.joined(separator: " · ")).font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                        if let p = m.price { Text(money(p)).font(.subheadline.weight(.semibold)).foregroundStyle(.brand) }
                    }
                    .padding(.vertical, 4)
                }
                .buttonStyle(.plain)
            }
            if result.matches.isEmpty { Text(result.notes ?? "На полке такого не нашлось.").font(.subheadline) }
            if result.matches.count >= 2 {
                Chip(text: "Проверь мою полку: что лишнее, чего не хватает", accent: true) {
                    onAsk("Проверь мою полку: что лишнее, чего не хватает и что конфликтует")
                }
            }
        }
    }
}

/// Wraps its children onto as many lines as they need — chips, mostly.
struct FlowLayout: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? 0
        var x: CGFloat = 0, y: CGFloat = 0, rowHeight: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width { x = 0; y += rowHeight + spacing; rowHeight = 0 }
            x += size.width + spacing
            rowHeight = max(rowHeight, size.height)
        }
        return CGSize(width: width, height: y + rowHeight)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, rowHeight: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > bounds.minX, x + size.width > bounds.maxX { x = bounds.minX; y += rowHeight + spacing; rowHeight = 0 }
            s.place(at: CGPoint(x: x, y: y), proposal: .unspecified)
            x += size.width + spacing
            rowHeight = max(rowHeight, size.height)
        }
    }
}
