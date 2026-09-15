import Foundation

private let moneyFormatter: NumberFormatter = {
    let f = NumberFormatter()
    f.locale = Locale(identifier: "ru_RU")
    f.numberStyle = .decimal
    f.groupingSeparator = " "
    f.maximumFractionDigits = 2
    return f
}()

func money(_ v: Double) -> String {
    moneyFormatter.maximumFractionDigits = v.truncatingRemainder(dividingBy: 1) == 0 ? 0 : 2
    return (moneyFormatter.string(from: NSNumber(value: v)) ?? "\(v)") + " с."
}

func money(_ s: String) -> String { Double(s).map(money) ?? s }

func plural(_ n: Int, _ one: String, _ few: String, _ many: String) -> String {
    let m = n % 100
    if (11...19).contains(m) { return many }
    switch n % 10 {
    case 1: return one
    case 2, 3, 4: return few
    default: return many
    }
}

private let isoDay: DateFormatter = {
    let f = DateFormatter()
    f.locale = Locale(identifier: "en_US_POSIX")
    f.dateFormat = "yyyy-MM-dd"
    return f
}()

func today() -> String { isoDay.string(from: Date()) }

func parseDay(_ iso: String) -> Date? { isoDay.date(from: String(iso.prefix(10))) }

/// «14 сент.» — a day without the year, in Russian.
func dayLabel(_ iso: String, year: Bool = false) -> String {
    guard let d = parseDay(iso) else { return String(iso.prefix(10)) }
    let f = DateFormatter()
    f.locale = Locale(identifier: "ru_RU")
    f.dateFormat = year ? "d MMM yyyy" : "d MMM"
    return f.string(from: d)
}

/// The weekday and date the tracker heads the day with.
func longToday() -> String {
    let f = DateFormatter()
    f.locale = Locale(identifier: "ru_RU")
    f.dateFormat = "EEEE, d MMMM"
    let s = f.string(from: Date())
    return s.prefix(1).uppercased() + s.dropFirst()
}

/// Сегодня / Вчера / На этой неделе / Раньше, for the drawer's groups.
func whenLabel(_ iso: String) -> String {
    guard let d = parseDay(iso) else { return "Раньше" }
    let cal = Calendar.current
    let days = cal.dateComponents([.day], from: cal.startOfDay(for: d), to: cal.startOfDay(for: Date())).day ?? 99
    switch days {
    case ...0: return "Сегодня"
    case 1: return "Вчера"
    case 2..<7: return "На этой неделе"
    default: return "Раньше"
    }
}

/// Digits only, the country code stripped if someone typed it, nine at most.
func phoneDigits(_ raw: String) -> String {
    var d = raw.filter(\.isNumber)
    if d.count > 9, d.hasPrefix("992") { d = String(d.dropFirst(3)) }
    return String(d.prefix(9))
}

/// 900000001 → 900 00 00 01.
func groupedPhone(_ digits: String) -> String {
    let d = Array(digits)
    var out = ""
    for (i, ch) in d.enumerated() {
        if i == 3 || i == 5 || i == 7 { out.append(" ") }
        out.append(ch)
    }
    return out
}

func hourGreeting() -> String {
    switch Calendar.current.component(.hour, from: Date()) {
    case 5...11: return "Доброе утро"
    case 12...17: return "Добрый день"
    default: return "Добрый вечер"
    }
}
