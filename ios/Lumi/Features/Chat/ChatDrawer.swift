import SwiftUI

/// The drawer of past chats: search, «Новый чат», conversations grouped by
/// day, the account at the foot. A Liquid Glass panel that slides in from
/// the left over a scrim; a long press on a row deletes it.
struct ChatDrawer: View {
    let model: ChatModel
    @Binding var open: Bool
    @Environment(Session.self) private var session
    @State private var query = ""
    @State private var drag: CGFloat = 0

    private let width: CGFloat = 300
    private let groups = ["Сегодня", "Вчера", "На этой неделе", "Раньше"]

    var body: some View {
        ZStack(alignment: .leading) {
            Color.black.opacity(open ? 0.32 : 0)
                .ignoresSafeArea()
                .onTapGesture { close() }
            panel
                .offset(x: open ? drag : -width - 60)
                .gesture(
                    DragGesture()
                        .onChanged { v in drag = min(0, v.translation.width) }
                        .onEnded { v in
                            if v.translation.width < -80 { close() }
                            drag = 0
                        }
                )
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .animation(.snappy(duration: 0.32), value: open)
        .allowsHitTesting(open)
    }

    private func close() {
        open = false
    }

    private var shown: [SessionSummary] {
        let q = query.trimmingCharacters(in: .whitespaces)
        return model.sessions.filter { q.isEmpty || $0.title.localizedCaseInsensitiveContains(q) }
    }

    private var panel: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Поиск по чатам", text: $query)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .background(Color(.systemBackground).opacity(0.6), in: .capsule)

            Button { model.newChat(); close() } label: {
                HStack(spacing: 10) {
                    RoundedRectangle(cornerRadius: 9).fill(.brand).frame(width: 30, height: 30)
                        .overlay(Image(systemName: "plus").font(.body.weight(.bold)).foregroundStyle(.white))
                    Text("Новый чат").font(.subheadline.weight(.medium))
                }
                .padding(10)
            }
            .buttonStyle(.plain)

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 2) {
                    if shown.isEmpty {
                        Text(model.sessions.isEmpty ? "Чатов пока нет" : "Ничего не нашлось")
                            .font(.caption).foregroundStyle(.secondary).padding(10)
                    }
                    let grouped = Dictionary(grouping: shown) { whenLabel($0.updatedAt) }
                    ForEach(groups, id: \.self) { label in
                        if let rows = grouped[label] {
                            Eyebrow(text: label).padding(.leading, 10).padding(.top, 10).padding(.bottom, 4)
                            ForEach(rows) { s in
                                row(s)
                            }
                        }
                    }
                }
                .padding(.vertical, 6)
            }

            Divider()

            HStack(spacing: 10) {
                Circle().fill(.brand).frame(width: 34, height: 34)
                    .overlay(Text(String((session.name.isEmpty ? session.phone : session.name).prefix(1)).uppercased()).font(.subheadline.weight(.bold)).foregroundStyle(.white))
                VStack(alignment: .leading, spacing: 1) {
                    Text(session.name.isEmpty ? "Профиль" : session.name).font(.subheadline.weight(.medium)).lineLimit(1)
                    Text("+\(session.phone)").font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Button("Закрыть") { close() }.font(.subheadline).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 10)
        }
        .padding(14)
        .safeAreaPadding(.vertical)
        .frame(width: width)
        .frame(maxHeight: .infinity)
        .glassEffect(.regular, in: UnevenRoundedRectangle(topLeadingRadius: 0, bottomLeadingRadius: 0, bottomTrailingRadius: 28, topTrailingRadius: 28))
        .ignoresSafeArea()
    }

    private func row(_ s: SessionSummary) -> some View {
        let current = s.id == model.sessionId
        return Button { model.open(s.id); close() } label: {
            HStack {
                Text(s.title.isEmpty ? "Без названия" : s.title).font(.subheadline).lineLimit(1)
                Spacer()
                if s.hasConfirmedCart { Circle().fill(.brand).frame(width: 6, height: 6) }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 9)
            .background(current ? Color(.systemBackground).opacity(0.8) : .clear, in: .rect(cornerRadius: 14))
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button(role: .destructive) { model.delete(s.id) } label: { Label("Удалить", systemImage: "trash") }
        }
    }
}
