import PhotosUI
import SwiftUI

/*
 * A product, opened from wherever it is named — a plan, the basket, the
 * shelf, a recommendation. The sheet shows what buyers say about it and,
 * for someone who bought it, lets them say their piece: stars, a few lines,
 * photos. «Спросить» hands the product to the chat.
 */
struct ProductSheet: View {
    let ref: ProductRef
    var onAsk: ((String) -> Void)? = nil

    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var data: ProductReviews?
    @State private var error = ""
    @State private var writing = false
    @State private var rating = 0
    @State private var text = ""
    @State private var photos: [PendingPhoto] = []
    @State private var picked: [PhotosPickerItem] = []
    @State private var busy = false

    struct PendingPhoto: Identifiable {
        let id = UUID()
        var image: UIImage?
        var url: URL?
        var fileId: String?
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    header
                    summary
                    if let d = data, d.count > 0 { Histogram(stars: d.stars, total: d.count) }
                    if let d = data {
                        if writing {
                            form
                        } else if d.canReview {
                            PrimaryButton(title: d.mine != nil ? "Изменить мой отзыв" : "Оценить товар", full: true) { startWriting() }
                        } else {
                            Notice(text: d.reason ?? "Отзыв можно оставить после покупки.")
                        }
                    }
                    if !error.isEmpty { Notice(text: error, tone: .danger) }
                    if let d = data {
                        if !d.items.isEmpty { Eyebrow(text: "Отзывы покупателей") }
                        ForEach(d.items) { r in ReviewRow(review: r, onEdit: { startWriting() }) }
                        if d.items.isEmpty, !writing {
                            Text("Пока никто не написал. Первый отзыв — от того, кто купил.").font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding(20)
            }
            .navigationTitle("Товар")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    if let onAsk {
                        Button("Спросить") {
                            onAsk("Расскажите про \(data?.product.name ?? ref.name)")
                            dismiss()
                        }
                    }
                }
            }
        }
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .task(id: ref.id) { await load() }
        .onChange(of: picked) { _, items in
            guard !items.isEmpty else { return }
            Task { await add(items) }
        }
    }

    private var header: some View {
        HStack(spacing: 14) {
            Thumb(url: session.api.absolute(data?.product.imageUrl ?? ref.imageUrl), size: 72, radius: 16)
            VStack(alignment: .leading, spacing: 3) {
                Text(data?.product.name ?? ref.name).font(.title3.weight(.semibold)).lineLimit(3)
                let price = data?.product.price ?? ref.price
                let meta = [data?.product.brand ?? ref.brand, price.flatMap { $0 > 0 ? money($0) : nil }].compactMap { $0 }.joined(separator: " · ")
                if !meta.isEmpty { Text(meta).font(.caption).foregroundStyle(.secondary) }
            }
        }
    }

    private var summary: some View {
        HStack(spacing: 10) {
            if let d = data {
                Stars(n: Int(d.avg.rounded(.down)), size: 18)
                Text(d.count == 0 ? "Отзывов пока нет" : "\(d.avg, specifier: "%.1f") · \(d.count) \(plural(d.count, "отзыв", "отзыва", "отзывов"))")
                    .font(.subheadline.weight(.medium))
            } else {
                Skeleton(height: 20, width: 160)
            }
        }
    }

    private var form: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Ваш отзыв").font(.headline)
            Stars(n: rating, size: 30) { rating = $0 }
            TextField("Что понравилось, что нет, кому подошло", text: $text, axis: .vertical)
                .lineLimit(3...8)
                .padding(12)
                .background(Color(.systemBackground).opacity(0.8), in: .rect(cornerRadius: 14))
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(photos) { p in
                        ZStack {
                            if let image = p.image {
                                Image(uiImage: image).resizable().scaledToFill()
                            } else if let url = p.url {
                                AsyncImage(url: url) { $0.resizable().scaledToFill() } placeholder: { Color(.secondarySystemFill) }
                            }
                            if p.fileId == nil { Color.black.opacity(0.35); ProgressView().tint(.white) }
                        }
                        .frame(width: 56, height: 56)
                        .clipShape(.rect(cornerRadius: 10))
                        .onTapGesture { photos.removeAll { $0.id == p.id } }
                    }
                    if photos.count < 6 {
                        PhotosPicker(selection: $picked, maxSelectionCount: 6 - photos.count, matching: .images) {
                            Image(systemName: "photo.badge.plus").foregroundStyle(.secondary)
                                .frame(width: 56, height: 56)
                                .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(.quaternary, lineWidth: 1))
                        }
                    }
                }
            }
            Text("Фото по желанию, до шести. Отзыв видят все покупатели и читает ассистент.").font(.caption).foregroundStyle(.secondary)
            HStack(spacing: 8) {
                GhostButton(title: "Отмена", full: true) { writing = false }
                PrimaryButton(title: "Отправить", full: true, enabled: (1...5).contains(rating) && photos.allSatisfy { $0.fileId != nil }, busy: busy) { submit() }
            }
        }
        .padding(14)
        .background(Color(.secondarySystemFill), in: .rect(cornerRadius: 22))
    }

    private func load() async {
        do { data = try await session.api.productReviews(ref.id) }
        catch { self.error = (error as? APIError)?.message ?? "Не удалось загрузить" }
    }

    private func startWriting() {
        let mine = data?.mine
        rating = mine?.rating ?? 0
        text = mine?.text ?? ""
        photos = mine?.photos.map { PendingPhoto(image: nil, url: session.api.absolute($0.url), fileId: $0.fileId) } ?? []
        writing = true
    }

    private func add(_ items: [PhotosPickerItem]) async {
        picked = []
        for item in items where photos.count < 6 {
            guard let data = try? await item.loadTransferable(type: Data.self), let image = UIImage(data: data), let jpeg = image.jpegForUpload() else {
                error = "Фото не загрузилось"; continue
            }
            let pending = PendingPhoto(image: image, url: nil, fileId: nil)
            photos.append(pending)
            do {
                let up = try await session.api.uploadReviewPhoto(jpeg: jpeg)
                if let i = photos.firstIndex(where: { $0.id == pending.id }) { photos[i].fileId = up.fileId }
            } catch {
                photos.removeAll { $0.id == pending.id }
                self.error = "Фото не загрузилось"
            }
        }
    }

    private func submit() {
        busy = true
        error = ""
        Task {
            defer { busy = false }
            do {
                _ = try await session.api.saveReview(ref.id, rating: rating, text: text.trimmingCharacters(in: .whitespacesAndNewlines), photos: photos.compactMap(\.fileId))
                data = try await session.api.productReviews(ref.id)
                writing = false
            } catch let e as APIError {
                error = e.message
            } catch {
                self.error = "Сервер не отвечает"
            }
        }
    }
}

private struct Histogram: View {
    let stars: [Int]
    let total: Int

    var body: some View {
        VStack(spacing: 4) {
            ForEach((1...5).reversed(), id: \.self) { s in
                let n = s - 1 < stars.count ? stars[s - 1] : 0
                HStack(spacing: 8) {
                    Text("\(s)").font(.caption.weight(.medium)).frame(width: 10)
                    Image(systemName: "star.fill").font(.system(size: 10)).foregroundStyle(.secondary)
                    GeometryReader { geo in
                        ZStack(alignment: .leading) {
                            Capsule().fill(Color(.secondarySystemFill))
                            Capsule().fill(.brand).frame(width: total == 0 ? 0 : geo.size.width * CGFloat(n) / CGFloat(total))
                        }
                    }
                    .frame(height: 6)
                    Text("\(n)").font(.caption.weight(.medium)).frame(width: 24, alignment: .trailing)
                }
            }
        }
    }
}

private struct ReviewRow: View {
    let review: Review
    var onEdit: () -> Void
    @Environment(Session.self) private var session

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Circle().fill(review.mine ? Color.brand : Color(.secondarySystemFill)).frame(width: 32, height: 32)
                    .overlay(Text(String(review.author.prefix(1)).uppercased()).font(.subheadline.weight(.semibold)).foregroundStyle(review.mine ? .white : .primary))
                VStack(alignment: .leading, spacing: 2) {
                    Text(review.mine ? "Вы" : review.author).font(.subheadline.weight(.medium))
                    HStack(spacing: 6) {
                        Stars(n: review.rating, size: 11)
                        Text("\(dayLabel(review.createdAt, year: true)) · покупка подтверждена").font(.caption).foregroundStyle(.secondary)
                    }
                }
                Spacer()
                if review.mine { Button("Изменить", action: onEdit).font(.subheadline) }
            }
            if !review.text.isEmpty { Text(review.text).font(.subheadline) }
            if !review.photos.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(review.photos) { ph in
                            AsyncImage(url: session.api.absolute(ph.url)) { $0.resizable().scaledToFill() } placeholder: { Color(.secondarySystemFill) }
                                .frame(width: 84, height: 84)
                                .clipShape(.rect(cornerRadius: 12))
                        }
                    }
                }
            }
            if !review.mine { Divider().padding(.top, 6) }
        }
        .padding(review.mine ? 12 : 0)
        .background(review.mine ? Color(.secondarySystemFill) : .clear, in: .rect(cornerRadius: 16))
    }
}
