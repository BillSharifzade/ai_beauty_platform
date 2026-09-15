import SwiftUI

private let SKIN: [(String, String, String)] = [
    ("dry", "Сухая", "стягивает, шелушится"), ("normal", "Нормальная", "ровная, без блеска"), ("combination", "Комбинированная", "блестит Т-зона"),
    ("oily", "Жирная", "блеск к середине дня"), ("sensitive", "Чувствительная", "краснеет от нового"),
]
private let CONCERNS: [(String, String)] = [
    ("dehydration", "Обезвоженность"), ("acne", "Высыпания"), ("redness", "Покраснения"), ("pores", "Поры"),
    ("pigmentation", "Пигментация"), ("dullness", "Тусклость"), ("aging", "Возрастные изменения"), ("barrier", "Ослабленный барьер"),
]

/// The person: skin profile, the people they buy for, what the shop remembers, settings, sign out.
struct ProfileView: View {
    @Environment(Session.self) private var session
    @AppStorage("theme") private var theme = "system"
    @State private var model: ProfileModel?

    var body: some View {
        NavigationStack {
            Group {
                if let model {
                    ProfileContent(model: model, session: session, theme: $theme)
                } else {
                    ProgressView().tint(.brand)
                }
            }
            .navigationTitle("Профиль")
            .navigationBarTitleDisplayMode(.large)
        }
        .task { if model == nil { model = ProfileModel(api: session.api) } }
    }
}

private struct ProfileContent: View {
    let model: ProfileModel
    let session: Session
    @Binding var theme: String

    @State private var skin = ""
    @State private var concerns: Set<String> = []
    @State private var avoid: [String] = []
    @State private var avoidDraft = ""
    @State private var budget = ""
    @State private var cycleOn = false
    @State private var cycleLength = "28"
    @State private var cycleLast = ""
    @State private var familyDraft: FamilyMember?
    @State private var loaded = false

    private var filled: Int { [!skin.isEmpty, !concerns.isEmpty, !avoid.isEmpty, !budget.isEmpty].filter { $0 }.count }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                head
                skinCard
                familyCard
                memoryCard
                if !model.notifications.isEmpty { notificationsCard }
                settingsCard
            }
            .padding(16)
        }
        .scrollEdgeEffectStyle(.soft, for: .top)
        .scrollDismissesKeyboard(.interactively)
        .onChange(of: model.profile, initial: true) { _, p in
            guard let p, !loaded else { return }
            loaded = true
            skin = p.skinType ?? ""
            concerns = Set(p.concerns)
            avoid = p.avoidInci
            budget = p.budget.map { $0.truncatingRemainder(dividingBy: 1) == 0 ? String(Int($0)) : String($0) } ?? ""
            cycleOn = p.cycleOptIn
            cycleLength = p.cycleLength.map(String.init) ?? "28"
            cycleLast = p.cycleLastOn ?? ""
        }
    }

    private var head: some View {
        Card {
            HStack(spacing: 12) {
                Circle().fill(.brand).frame(width: 52, height: 52)
                    .overlay(Text(String((session.name.isEmpty ? session.phone : session.name).prefix(2)).uppercased()).font(.headline).foregroundStyle(.white))
                VStack(alignment: .leading, spacing: 2) {
                    Text(session.name.isEmpty ? "Профиль" : session.name).font(.title3.weight(.semibold))
                    Text("+\(session.phone)").font(.caption).foregroundStyle(.secondary)
                }
            }
            ProgressView(value: Double(filled) / 4).tint(.brand)
            Text(filled == 4 ? "профиль заполнен — план собирается под вас" : "заполнено \(filled) из 4: тип кожи, задачи, что обойти, бюджет")
                .font(.caption).foregroundStyle(.secondary)
        }
    }

    private var skinCard: some View {
        Card {
            Text("О вашей коже").font(.title3.weight(.semibold))
            Eyebrow(text: "Тип кожи")
            FlowLayout(spacing: 8) {
                ForEach(Array(SKIN.enumerated()), id: \.offset) { _, s in
                    Chip(text: "\(s.1) · \(s.2)", selected: skin == s.0) { skin = skin == s.0 ? "" : s.0 }
                }
            }
            Eyebrow(text: "Что беспокоит").padding(.top, 6)
            FlowLayout(spacing: 8) {
                ForEach(Array(CONCERNS.enumerated()), id: \.offset) { _, c in
                    Chip(text: c.1, selected: concerns.contains(c.0)) {
                        if concerns.contains(c.0) { concerns.remove(c.0) } else { concerns.insert(c.0) }
                    }
                }
            }
            Eyebrow(text: "Не использовать · INCI").padding(.top, 6)
            HStack(spacing: 8) {
                field("Retinol, Parfum…", text: $avoidDraft)
                GhostButton(title: "Добавить", enabled: !avoidDraft.trimmingCharacters(in: .whitespaces).isEmpty) {
                    let v = avoidDraft.trimmingCharacters(in: .whitespaces)
                    if !avoid.contains(v) { avoid.append(v) }
                    avoidDraft = ""
                }
            }
            if !avoid.isEmpty {
                FlowLayout(spacing: 8) {
                    ForEach(avoid, id: \.self) { a in Chip(text: "\(a) ×") { avoid.removeAll { $0 == a } } }
                }
            }
            Eyebrow(text: "Ориентир по бюджету, сомони").padding(.top, 6)
            field("500", text: $budget).keyboardType(.numberPad)
            Toggle(isOn: $cycleOn) {
                VStack(alignment: .leading, spacing: 1) {
                    Text("Учитывать цикл").font(.subheadline.weight(.medium))
                    Text("по желанию; выключите — и данные удалятся").font(.caption).foregroundStyle(.secondary)
                }
            }
            .tint(.brand)
            .padding(.top, 6)
            if cycleOn {
                HStack(spacing: 8) {
                    field("28 дней", text: $cycleLength).keyboardType(.numberPad)
                    field("первый день: 2026-09-01", text: $cycleLast)
                }
            }
            if !model.error.isEmpty { Notice(text: model.error, tone: .danger) }
            HStack {
                Text(model.saved ? "Сохранено · план соберётся заново" : "После сохранения план соберётся заново сам.")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                PrimaryButton(title: "Сохранить", busy: model.busy) {
                    var p = SkinProfile()
                    p.skinType = skin.isEmpty ? nil : skin
                    p.concerns = Array(concerns)
                    p.avoidInci = avoid
                    p.budget = Double(budget)
                    p.cycleOptIn = cycleOn
                    p.cycleLength = cycleOn ? Int(cycleLength) : nil
                    p.cycleLastOn = cycleOn && !cycleLast.isEmpty ? cycleLast : nil
                    Task { await model.save(p) }
                }
            }
            .padding(.top, 6)
        }
    }

    private var familyCard: some View {
        Card {
            Text("Близкие").font(.title3.weight(.semibold))
            Text("Кому вы ещё покупаете — ассистент будет помнить их кожу.").font(.caption).foregroundStyle(.secondary)
            ForEach(model.family) { m in
                Divider()
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(m.name).font(.subheadline.weight(.medium))
                        Text([m.relation, m.ageGroup, SKIN.first { $0.0 == m.skinType }.map { "кожа \($0.1.lowercased())" }, m.note]
                            .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                            .font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    }
                    Spacer()
                    Button("Изменить") { familyDraft = m }.font(.subheadline)
                    Button("Убрать", role: .destructive) { model.deleteFamily(m.id) }.font(.subheadline)
                }
                .padding(.vertical, 6)
            }
            if let d = familyDraft {
                familyForm(d)
            } else {
                GhostButton(title: "+ Добавить человека") { familyDraft = FamilyMember() }.padding(.top, 6)
            }
        }
    }

    private func familyForm(_ d: FamilyMember) -> some View {
        let draft = Binding(get: { familyDraft ?? d }, set: { familyDraft = $0 })
        return VStack(alignment: .leading, spacing: 8) {
            field("Имя", text: draft.name)
            HStack(spacing: 8) {
                field("Кто: муж, дочь", text: draft.relation)
                field("Возраст", text: draft.ageGroup)
            }
            FlowLayout(spacing: 8) {
                ForEach(Array(SKIN.enumerated()), id: \.offset) { _, s in
                    Chip(text: s.1, selected: draft.wrappedValue.skinType == s.0) {
                        draft.wrappedValue.skinType = draft.wrappedValue.skinType == s.0 ? "" : s.0
                    }
                }
            }
            field("Заметка: не любит запахи", text: draft.note)
            HStack(spacing: 8) {
                GhostButton(title: "Отмена") { familyDraft = nil }
                PrimaryButton(title: "Сохранить", enabled: !draft.wrappedValue.name.isEmpty, busy: model.busy) {
                    Task { if await model.saveFamily(draft.wrappedValue) { familyDraft = nil } }
                }
            }
        }
        .padding(.top, 8)
    }

    private var memoryCard: some View {
        let c = model.client
        return Card {
            HStack {
                Text("Что мы о вас знаем").font(.title3.weight(.semibold))
                Spacer()
                Toggle("", isOn: Binding(get: { c?.card?.memoryEnabled ?? true }, set: { model.setMemory($0) })).labelsHidden().tint(.brand)
            }
            Text("Карточка, которую читает ассистент: профиль, чеки, план и ваши слова в чатах. Любую заметку можно удалить; память можно выключить.")
                .font(.caption).foregroundStyle(.secondary)
            if let c {
                if let brands = c.card?.brands, !brands.isEmpty { Text("Берёте марки: \(brands.joined(separator: ", "))").font(.subheadline) }
                Text("Покупок по чекам: \(c.card?.purchases ?? 0) · разговоров: \(c.card?.chats ?? 0) · баллов Refresh: \(c.points)").font(.caption).foregroundStyle(.secondary)
                ForEach(c.notes) { n in
                    Divider()
                    HStack {
                        Text(n.text).font(.subheadline)
                        Spacer()
                        Button("Удалить") { model.deleteNote(n.id) }.font(.subheadline).foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 4)
                }
            }
        }
    }

    private var notificationsCard: some View {
        Card {
            Text("Уведомления").font(.title3.weight(.semibold))
            ForEach(model.notifications.prefix(8)) { n in
                Divider()
                Button { model.markRead(n.id) } label: {
                    HStack(alignment: .top, spacing: 10) {
                        Circle().fill(n.readAt == nil ? Color.brand : Color(.separator)).frame(width: 8, height: 8).padding(.top, 6)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(n.title).font(.subheadline.weight(.medium)).multilineTextAlignment(.leading)
                            Text(n.body).font(.caption).foregroundStyle(.secondary).lineLimit(3).multilineTextAlignment(.leading)
                        }
                        Spacer()
                    }
                    .padding(.vertical, 6)
                }
                .buttonStyle(.plain)
            }
        }
    }

    private var settingsCard: some View {
        Card {
            Text("Оформление").font(.title3.weight(.semibold))
            Picker("", selection: $theme) {
                Text("Как в системе").tag("system")
                Text("Светлая").tag("light")
                Text("Тёмная").tag("dark")
            }
            .pickerStyle(.segmented)
            GhostButton(title: "Выйти", full: true) { session.signOut() }.padding(.top, 10)
        }
    }

    private func field(_ placeholder: String, text: Binding<String>) -> some View {
        TextField(placeholder, text: text)
            .padding(.horizontal, 12)
            .frame(minHeight: 44)
            .frame(maxWidth: .infinity)
            .background(Color(.systemBackground).opacity(0.8), in: .rect(cornerRadius: 14))
            .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(.quaternary, lineWidth: 1))
    }
}
