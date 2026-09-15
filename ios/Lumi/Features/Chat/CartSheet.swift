import SwiftUI

/// The basket: goals, the chosen product per line with its alternatives,
/// gift wrap and pickup, «Подтвердить список». A system sheet, glass on iOS 26.
struct CartSheet: View {
    let model: ChatModel
    @Environment(\.dismiss) private var dismiss
    @State private var gift = false
    @State private var card = ""
    @State private var pickup = ""
    @State private var product: ProductRef?

    var body: some View {
        NavigationStack {
            Group {
                if let cart = model.cart {
                    content(cart)
                } else {
                    Text("Списка пока нет").foregroundStyle(.secondary)
                }
            }
            .navigationTitle(model.cart?.confirmed == true ? "Список подтверждён" : "Ваш список")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    if let cart = model.cart {
                        Text(money(cart.total)).font(.headline).foregroundStyle(.brand)
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .sheet(item: $product) { ref in ProductSheet(ref: ref, onAsk: { model.send($0); dismiss() }) }
    }

    private func content(_ cart: Cart) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                ForEach(cart.goals) { g in
                    Eyebrow(text: g.goal)
                    ForEach(g.items) { item in
                        itemCard(item, confirmed: cart.confirmed)
                    }
                    if !g.missing.isEmpty {
                        Notice(text: "Не нашлось: " + g.missing.map(\.query).joined(separator: ", "), tone: .warn)
                    }
                }
                if !cart.confirmed {
                    options(cart)
                    PrimaryButton(title: "Подтвердить список", full: true, busy: model.busy) {
                        Task { _ = await model.confirm(gift: gift, card: card, pickup: pickup) }
                    }
                } else {
                    Notice(text: "Покажите список на кассе — соберут по магазинам." + (cart.pointsEarned > 0 ? " Начислено \(cart.pointsEarned) баллов Refresh." : "") + " Купленное можно оценить в «Моих средствах».", tone: .ok)
                }
                if !model.error.isEmpty { Notice(text: model.error, tone: .danger) }
            }
            .padding(20)
        }
    }

    private func itemCard(_ item: CartItem, confirmed: Bool) -> some View {
        let chosen = item.chosen
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Button {
                    if let c = chosen { product = ProductRef(id: c.productId, name: c.name, imageUrl: c.imageUrl, price: Double(c.price), brand: c.brand) }
                } label: {
                    HStack(spacing: 10) {
                        Thumb(url: model.api.absolute(chosen?.imageUrl), size: 44)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(chosen?.name ?? item.query).font(.subheadline.weight(.medium)).lineLimit(2).multilineTextAlignment(.leading)
                                .foregroundStyle(item.excluded ? .secondary : .primary)
                            Text([item.sourceName.isEmpty ? nil : item.sourceName, chosen.map { $0.stock > 0 ? "в наличии" : "нет в наличии" }].compactMap { $0 }.joined(separator: " · "))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer(minLength: 4)
                    }
                }
                .buttonStyle(.plain)
                Text(money(item.total)).font(.subheadline.weight(.semibold))
                if !confirmed {
                    Button { model.exclude(itemId: item.id, excluded: !item.excluded) } label: {
                        Image(systemName: item.excluded ? "circle" : "checkmark.circle.fill")
                            .font(.title3)
                            .foregroundStyle(item.excluded ? Color.secondary : Color.brand)
                    }
                    .buttonStyle(.plain)
                }
            }
            if !confirmed, item.options.count > 1 {
                Eyebrow(text: "Другие варианты")
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(item.options.filter { !$0.chosen }, id: \.productId) { o in
                            Button { model.select(itemId: item.id, productId: o.productId) } label: {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(o.name).font(.caption).lineLimit(2).multilineTextAlignment(.leading)
                                    Text(money(o.price)).font(.caption.weight(.semibold)).foregroundStyle(.brand)
                                }
                                .padding(8)
                                .frame(width: 140, alignment: .leading)
                            }
                            .buttonStyle(.glass)
                            .tint(.primary)
                        }
                    }
                }
            }
            if let i = item.issue { Text(i).font(.caption).foregroundStyle(.orange) }
            if let n = item.note { Text(n).font(.caption).foregroundStyle(.secondary) }
        }
        .padding(10)
        .background(Color(.secondarySystemFill), in: .rect(cornerRadius: 16))
    }

    private func options(_ cart: Cart) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Toggle("Это подарок — упаковать", isOn: $gift).tint(.brand)
            if gift {
                TextField("Текст открытки", text: $card)
                    .padding(.horizontal, 12).frame(minHeight: 44)
                    .background(Color(.systemBackground).opacity(0.75), in: .rect(cornerRadius: 14))
            }
            Eyebrow(text: "Самовывоз")
            FlowLayout(spacing: 8) {
                Chip(text: "не нужен", selected: pickup.isEmpty) { pickup = "" }
                ForEach(Array(cart.shops.enumerated()), id: \.offset) { _, s in
                    Chip(text: s.sourceName.isEmpty ? s.source : s.sourceName, selected: pickup == s.source) { pickup = s.source }
                }
            }
        }
        .padding(12)
        .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(.quaternary, lineWidth: 1))
    }
}
