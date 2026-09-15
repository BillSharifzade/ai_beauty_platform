import SwiftUI

/// The tracker: today, the diary and the shelf behind a segmented control in
/// the (glass) navigation bar.
struct CareView: View {
    @Environment(Session.self) private var session
    @State private var model: CareModel?
    @State private var screen = "today"
    @State private var product: ProductRef?
    @State private var locator = LocationOnce()

    var body: some View {
        NavigationStack {
            Group {
                if let model {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            switch screen {
                            case "today": TodayList(model: model, onLocate: { locate(model) })
                            case "diary": DiaryList(model: model)
                            default: ShelfList(model: model, onProduct: { product = $0 })
                            }
                        }
                        .padding(16)
                    }
                    .scrollEdgeEffectStyle(.soft, for: .top)
                    .scrollDismissesKeyboard(.interactively)
                } else {
                    ProgressView().tint(.brand)
                }
            }
            .toolbar {
                ToolbarItem(placement: .principal) {
                    Picker("", selection: $screen) {
                        Text("Сегодня").tag("today")
                        Text("Дневник").tag("diary")
                        Text("Средства").tag("shelf")
                    }
                    .pickerStyle(.segmented)
                    .frame(maxWidth: 320)
                }
            }
            .navigationBarTitleDisplayMode(.inline)
        }
        .task { if model == nil { model = CareModel(api: session.api) } }
        .sheet(item: $product) { ref in
            ProductSheet(ref: ref).onDisappear { model?.reloadPurchases() }
        }
        .alert("Не получилось", isPresented: Binding(get: { !(model?.error.isEmpty ?? true) }, set: { if !$0 { model?.error = "" } })) {
            Button("Ок") { model?.error = "" }
        } message: { Text(model?.error ?? "") }
    }

    private func locate(_ model: CareModel) {
        Task {
            if let c = await locator.request() { await model.load(lat: c.latitude, lon: c.longitude) }
        }
    }
}

private func uvRu(_ level: String) -> String {
    switch level {
    case "low": return "низкий"
    case "moderate": return "умеренный"
    case "high": return "высокий"
    case "very_high": return "очень высокий"
    case "extreme": return "экстремальный"
    default: return level
    }
}

// ---- Today ---------------------------------------------------------------

private struct TodayList: View {
    let model: CareModel
    var onLocate: () -> Void

    var body: some View {
        let routine = model.routines[model.tab]
        let done = Set(model.checks.filter { $0.timeOfDay == model.tab && $0.done }.map(\.stepNo))
        let steps = routine?.steps ?? []
        let total = steps.filter { $0.productId != nil }.count

        VStack(alignment: .leading, spacing: 6) {
            Text(longToday()).font(.title2.weight(.semibold))
            FlowLayout(spacing: 8) {
                if let w = model.context?.weather {
                    Chip(text: "\(Int(w.tempC))° \(w.text) · \(w.place)")
                    Chip(text: "УФ \(Int(w.uvMax))" + (w.uvLevel.map { " · " + uvRu($0) } ?? "") + (w.uvHours.map { " · " + $0 } ?? ""), accent: w.uvMax >= 6)
                }
                if let s = model.context?.season, s.key != "mid" { Chip(text: s.title, accent: true) }
                Chip(text: "Моё место", action: onLocate)
            }
        }

        let tips = model.context?.tips ?? []
        if !tips.isEmpty {
            VStack(spacing: 6) {
                ForEach(Array(tips.prefix(4).enumerated()), id: \.offset) { _, t in
                    Notice(text: t.text, tone: (t.kind == "spf" || t.kind == "uv") ? .warn : .info)
                }
            }
        }

        if let flags = model.context?.flags {
            VStack(alignment: .leading, spacing: 6) {
                Eyebrow(text: "Ритм дня · меняет советы, не план")
                FlowLayout(spacing: 8) {
                    ForEach(flags) { f in
                        Chip(text: f.label, selected: model.context?.rhythm?.today.contains(f.key) ?? false) { model.toggleFlag(f.key) }
                    }
                }
            }
        }

        if let l = model.lifecycle.first {
            HStack(spacing: 10) {
                Thumb(url: model.api.absolute(l.imageUrl), size: 40)
                VStack(alignment: .leading, spacing: 2) {
                    Eyebrow(text: "Похоже, заканчивается")
                    Text(l.name).font(.subheadline.weight(.medium)).lineLimit(1)
                }
                Spacer()
                Text("в чате").font(.subheadline.weight(.medium)).foregroundStyle(.brand)
            }
            .padding(12)
            .glassEffect(.regular, in: .rect(cornerRadius: 22))
        }

        Card {
            Picker("", selection: Binding(get: { model.tab }, set: { model.selectTab($0) })) {
                Text("Утро").tag("morning")
                Text("Вечер").tag("evening")
                Text("Макияж").tag("makeup")
            }
            .pickerStyle(.segmented)

            HStack(spacing: 12) {
                Gauge(value: total == 0 ? 0 : Double(done.count) / Double(total)) {
                    EmptyView()
                } currentValueLabel: {
                    Text(total == 0 ? "—" : "\(done.count)/\(total)").font(.caption.weight(.semibold))
                }
                .gaugeStyle(.accessoryCircularCapacity)
                .tint(.brand)
                VStack(alignment: .leading, spacing: 2) {
                    Text(total == 0 ? "Плана пока нет" : done.count == total ? "Всё сделано" : "\(done.count) из \(total) шагов").font(.headline)
                    Text(model.tab == "makeup" ? "базовый макияж по порядку" : model.tab == "morning" ? "утренний уход" : "вечерний уход").font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if model.tab != "makeup" { GhostButton(title: "Заново") { model.rebuild() } }
            }
            if model.routineLoading, routine == nil {
                Skeleton(height: 56); Skeleton(height: 56)
            }
            ForEach(steps) { s in
                Divider()
                StepRow(step: s, done: done.contains(s.stepNo), empty: s.productId == nil,
                        note: model.context?.rhythm?.stepNotes.first { $0.kind == s.kind }, api: model.api) { model.check(s.stepNo, $0) }
            }
            if let r = routine?.rationale { Text(r).font(.caption).foregroundStyle(.secondary).padding(.top, 8) }
            if let r = routine, r.total > 0 { Text("Набор: \(money(r.total))").font(.subheadline.weight(.medium)).padding(.top, 6) }
        }

        StreakCard(streak: model.streak)

        if !model.challenges.isEmpty {
            HStack(alignment: .bottom) {
                Text("Челленджи").font(.title3.weight(.semibold))
                Spacer()
                Text("серия и записи — за баллы").font(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 4)
            ForEach(model.challenges) { c in
                Card {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(c.title).font(.subheadline.weight(.medium))
                            Text(c.text).font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Text("+\(c.points)").font(.subheadline.weight(.semibold)).foregroundStyle(.brand)
                    }
                    if c.joined {
                        ProgressView(value: min(1, Double(c.progress) / Double(max(1, c.target)))).tint(.brand)
                    } else {
                        GhostButton(title: "Участвую") { model.join(c.id) }
                    }
                }
            }
        }
    }
}

private struct StepRow: View {
    let step: RoutineStep
    let done: Bool
    let empty: Bool
    let note: StepNote?
    let api: API
    var onCheck: (Bool) -> Void
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 12) {
                Tick(checked: done, enabled: !empty, onChange: onCheck)
                Thumb(url: api.absolute(step.imageUrl), size: 44)
                VStack(alignment: .leading, spacing: 2) {
                    Eyebrow(text: "\(step.stepNo). \(step.kind)")
                    if empty {
                        Text(step.note ?? "в наличии сейчас ничего не подошло под этот шаг").font(.caption).foregroundStyle(.secondary)
                    } else {
                        Text(step.name ?? "").font(.subheadline.weight(.medium)).strikethrough(done).foregroundStyle(done ? .secondary : .primary).lineLimit(2)
                    }
                    let meta = [step.brand, step.frequency ?? step.when].compactMap { $0 }.joined(separator: " · ")
                    if !meta.isEmpty { Text(meta).font(.caption).foregroundStyle(.secondary) }
                    if let n = note {
                        Text(n.skip ? "сегодня лучше пропустить · \(n.text)" : n.text).font(.caption).foregroundStyle(n.skip ? Color.orange : Color.secondary)
                    }
                }
                Spacer()
                if let p = step.price { Text(money(p)).font(.subheadline.weight(.medium)) }
            }
            .contentShape(Rectangle())
            .onTapGesture { if !empty, step.guide != nil { withAnimation(.snappy) { open.toggle() } } }
            if open, let g = step.guide {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Сколько: \(g.amount)").font(.caption)
                    Text(g.how).font(.caption).foregroundStyle(.secondary)
                    if g.waitSeconds > 0 { Text("Подождите \(g.waitSeconds / 60) мин перед следующим шагом").font(.caption).foregroundStyle(.secondary) }
                    if let d = step.daysSupply, d > 0 { Text("Хватит примерно на \(d) дн.").font(.caption).foregroundStyle(.secondary) }
                }
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color(.secondarySystemFill), in: .rect(cornerRadius: 14))
                .padding(.leading, 56)
            }
        }
        .padding(.vertical, 6)
    }
}

private struct StreakCard: View {
    let streak: Streak?
    var body: some View {
        Card {
            HStack(alignment: .lastTextBaseline, spacing: 8) {
                Text("\(streak?.current ?? 0)").font(.system(size: 34, weight: .semibold)).foregroundStyle(.brand)
                VStack(alignment: .leading, spacing: 1) {
                    Text("\(plural(streak?.current ?? 0, "день", "дня", "дней")) подряд").font(.subheadline.weight(.medium))
                    Text("лучшая серия \(streak?.best ?? 0) · полный уход утром и вечером").font(.caption).foregroundStyle(.secondary)
                }
            }
            HStack(spacing: 4) {
                ForEach((streak?.days ?? []).suffix(14)) { d in
                    RoundedRectangle(cornerRadius: 3)
                        .fill(d.complete ? Color.brand : (d.morning + d.evening > 0 ? Color.brandSoft : Color(.secondarySystemFill)))
                        .frame(height: 10)
                }
            }
        }
    }
}

// ---- Diary ---------------------------------------------------------------

private struct DiaryList: View {
    let model: CareModel
    @State private var date = today()
    @State private var values: [String: Int] = [:]
    @State private var flags: Set<String> = []
    @State private var note = ""
    @State private var loadedFor = ""

    private let axes = [("hydration", "Увлажнённость"), ("oiliness", "Жирность"), ("irritation", "Раздражение"), ("breakouts", "Высыпания"), ("overall", "В целом")]

    private var current: SkinEntry? { model.entries.first { $0.date == date } }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("Дневник кожи").font(.title2.weight(.semibold))
            Text("\(model.entries.count) \(plural(model.entries.count, "запись", "записи", "записей")) за шесть недель · без диагнозов").font(.caption).foregroundStyle(.secondary)
        }

        Card {
            Eyebrow(text: "Шесть недель · уход и записи")
            calendar
        }

        Card {
            Text(date == model.todayKey ? "Сегодня" : dayLabel(date)).font(.title3.weight(.semibold))
            if current != nil { Text("запись есть, можно исправить").font(.caption).foregroundStyle(.secondary) }
            ForEach(Array(axes.enumerated()), id: \.offset) { _, axis in
                let (key, label) = axis
                Text(label).font(.subheadline.weight(.medium)).padding(.top, 8)
                HStack(spacing: 6) {
                    ForEach(1...5, id: \.self) { n in
                        let on = values[key] == n
                        Button { values[key] = on ? nil : n } label: {
                            Text("\(n)").font(.subheadline.weight(.medium))
                                .frame(maxWidth: .infinity).frame(height: 40)
                                .background(on ? Color.brand : Color(.secondarySystemFill), in: .rect(cornerRadius: 12))
                                .foregroundStyle(on ? .white : .primary)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            Eyebrow(text: "Что было").padding(.top, 10)
            FlowLayout(spacing: 8) {
                ForEach(model.context?.flags ?? []) { f in
                    Chip(text: f.label, selected: flags.contains(f.key)) {
                        if flags.contains(f.key) { flags.remove(f.key) } else { flags.insert(f.key) }
                    }
                }
            }
            TextField("Заметка: например, попробовала новую сыворотку", text: $note, axis: .vertical)
                .lineLimit(2...5)
                .padding(12)
                .background(Color(.systemBackground).opacity(0.8), in: .rect(cornerRadius: 14))
                .padding(.top, 10)
            let answered = values.values.count
            HStack {
                Text(answered == 0 ? "Отметьте хотя бы одну шкалу" : "\(answered) из 5 отмечено").font(.caption).foregroundStyle(.secondary)
                Spacer()
                if current != nil { Button("Удалить", role: .destructive) { model.deleteEntry(date) }.font(.subheadline) }
                PrimaryButton(title: current != nil ? "Сохранить" : "Записать день", enabled: answered > 0, busy: model.busy) {
                    Task {
                        await model.saveEntry(SkinEntry(date: date, hydration: values["hydration"], oiliness: values["oiliness"], irritation: values["irritation"], breakouts: values["breakouts"], overall: values["overall"], note: note), flags: flags)
                    }
                }
            }
            .padding(.top, 10)
        }

        if !model.entries.isEmpty {
            Card {
                Eyebrow(text: "Записи")
                ForEach(model.entries.prefix(14)) { e in
                    Divider()
                    Button { date = e.date } label: {
                        HStack(alignment: .top) {
                            Text(dayLabel(e.date)).font(.subheadline.weight(.medium)).frame(width: 64, alignment: .leading)
                            Text(summary(e)).font(.caption).foregroundStyle(.secondary).lineLimit(2).multilineTextAlignment(.leading)
                            Spacer()
                        }
                        .padding(.vertical, 6)
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        Color.clear.frame(height: 0)
            .onChange(of: date, initial: true) { _, _ in reload() }
            .onChange(of: model.entries) { _, _ in reload() }
    }

    private func reload() {
        let key = date + "|" + (current.map { "\($0.hashValue)" } ?? "none")
        guard key != loadedFor else { return }
        loadedFor = key
        values = [:]
        if let c = current {
            values["hydration"] = c.hydration; values["oiliness"] = c.oiliness; values["irritation"] = c.irritation
            values["breakouts"] = c.breakouts; values["overall"] = c.overall
            flags = Set(c.context?.keys ?? [])
            note = c.note ?? ""
        } else {
            flags = []
            note = ""
        }
    }

    private func summary(_ e: SkinEntry) -> String {
        [e.hydration.map { "увл \($0)" }, e.oiliness.map { "жирн \($0)" }, e.irritation.map { "разд \($0)" },
         e.breakouts.map { "высып \($0)" }, e.overall.map { "общ \($0)" }, e.note.flatMap { $0.isEmpty ? nil : $0 }]
            .compactMap { $0 }.joined(separator: " · ")
    }

    private var calendar: some View {
        let days = model.streak?.days ?? []
        let written = Set(model.entries.map(\.date))
        let offset = days.first.flatMap { parseDay($0.day) }.map { (Calendar.current.component(.weekday, from: $0) + 5) % 7 } ?? 0
        let cells: [StreakDay?] = Array(repeating: nil, count: offset) + days.map { Optional($0) }
        let columns = Array(repeating: GridItem(.flexible(), spacing: 4), count: 7)
        return LazyVGrid(columns: columns, spacing: 4) {
            ForEach(Array(cells.enumerated()), id: \.offset) { _, d in
                if let d {
                    let future = d.day > model.todayKey
                    let bg: Color = d.complete ? .brand : (d.morning + d.evening > 0 ? .brandSoft : Color(.secondarySystemFill))
                    Button { if !future { date = d.day } } label: {
                        ZStack(alignment: .bottom) {
                            RoundedRectangle(cornerRadius: 8).fill(future ? Color.clear : bg)
                            RoundedRectangle(cornerRadius: 8).strokeBorder(d.day == date ? Color.primary : Color.clear, lineWidth: 2)
                            Text(String(Int(d.day.suffix(2)) ?? 0)).font(.caption.weight(.medium))
                                .foregroundStyle(d.complete ? Color.white : (future ? Color.gray : Color.primary))
                                .frame(maxHeight: .infinity)
                            if written.contains(d.day) {
                                Circle().fill(d.complete ? Color.white : Color.primary).frame(width: 4, height: 4).padding(.bottom, 3)
                            }
                        }
                        .aspectRatio(1, contentMode: .fit)
                    }
                    .buttonStyle(.plain)
                    .disabled(future)
                } else {
                    Color.clear.aspectRatio(1, contentMode: .fit)
                }
            }
        }
    }
}

// ---- Shelf ---------------------------------------------------------------

private struct ShelfList: View {
    let model: CareModel
    var onProduct: (ProductRef) -> Void

    var body: some View {
        let shelf = ((model.routines["morning"]?.steps ?? []) + (model.routines["evening"]?.steps ?? []))
            .filter { $0.productId != nil }
            .reduce(into: [RoutineStep]()) { acc, s in if !acc.contains(where: { $0.productId == s.productId }) { acc.append(s) } }
        let unrated = model.purchases.filter { !$0.reviewed }.count

        Text("Мои средства").font(.title2.weight(.semibold))

        if !model.purchases.isEmpty {
            Card {
                HStack(alignment: .lastTextBaseline) {
                    Eyebrow(text: "Куплено · \(model.purchases.count)")
                    Spacer()
                    if unrated > 0 { Text("\(unrated) без отзыва").font(.caption.weight(.medium)).foregroundStyle(.brand) }
                }
                Text("Оцените то, что попробовали: отзыв увидят другие покупатели, а ассистент будет советовать точнее.").font(.caption).foregroundStyle(.secondary)
                ForEach(model.purchases.prefix(12)) { b in
                    Divider()
                    Button { onProduct(ProductRef(id: b.productId, name: b.name, imageUrl: b.imageUrl, price: b.price, brand: b.brand)) } label: {
                        HStack(spacing: 10) {
                            Thumb(url: model.api.absolute(b.imageUrl), size: 44)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(b.name).font(.subheadline.weight(.medium)).lineLimit(2).multilineTextAlignment(.leading)
                                if b.reviewed {
                                    HStack(spacing: 6) { Stars(n: b.myRating, size: 11); Text("ваш отзыв").font(.caption).foregroundStyle(.secondary) }
                                } else {
                                    Text([b.brand, "куплено \(dayLabel(b.boughtAt))"].compactMap { $0 }.joined(separator: " · ")).font(.caption).foregroundStyle(.secondary)
                                }
                            }
                            Spacer()
                            if !b.reviewed { Text("Оценить").font(.subheadline.weight(.medium)).foregroundStyle(.brand) }
                            else if b.count > 0 { Text("\(b.avg, specifier: "%.1f") · \(b.count)").font(.caption.weight(.medium)).foregroundStyle(.secondary) }
                        }
                        .padding(.vertical, 6)
                    }
                    .buttonStyle(.plain)
                }
            }
        }

        Card {
            Eyebrow(text: "В плане ухода")
            if shelf.isEmpty { Text("Плана пока нет — соберите его на вкладке «Сегодня».").font(.caption).foregroundStyle(.secondary) }
            ForEach(shelf) { s in
                Divider()
                Button { if let id = s.productId { onProduct(ProductRef(id: id, name: s.name ?? "", imageUrl: s.imageUrl, price: s.price, brand: s.brand)) } } label: {
                    HStack(spacing: 10) {
                        Thumb(url: model.api.absolute(s.imageUrl), size: 40)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(s.name ?? "").font(.subheadline.weight(.medium)).lineLimit(2).multilineTextAlignment(.leading)
                            Text([s.brand, s.kind].compactMap { $0 }.joined(separator: " · ")).font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                        if let p = s.price { Text(money(p)).font(.subheadline.weight(.medium)) }
                    }
                    .padding(.vertical, 6)
                }
                .buttonStyle(.plain)
            }
        }

        Card {
            Eyebrow(text: "Сроки · когда закончится и до какого срока хранится")
            if model.timeline.isEmpty { Text("По чекам пока нечего отслеживать.").font(.caption).foregroundStyle(.secondary) }
            let span = max(30, model.timeline.map(\.daysLeft).max() ?? 0)
            ForEach(model.timeline) { t in
                Divider()
                HStack(spacing: 10) {
                    Thumb(url: model.api.absolute(t.imageUrl), size: 36)
                    VStack(alignment: .leading, spacing: 4) {
                        Text(t.name).font(.subheadline.weight(.medium)).lineLimit(1)
                        Text("закончится \(dayLabel(t.endsOn)) · хранится до \(dayLabel(t.expiresOn))").font(.caption).foregroundStyle(.secondary)
                        ProgressView(value: min(1, max(0, Double(t.daysLeft) / Double(span))))
                            .tint(t.daysLeft < 0 ? Color.red : t.daysLeft <= 7 ? Color.orange : Color.brand)
                    }
                    Text(t.daysLeft < 0 ? "вышел" : "\(t.daysLeft) дн.").font(.subheadline.weight(.medium))
                        .foregroundStyle(t.daysLeft < 0 ? Color.red : t.daysLeft <= 7 ? Color.orange : Color.primary)
                }
                .padding(.vertical, 6)
            }
        }
    }
}
