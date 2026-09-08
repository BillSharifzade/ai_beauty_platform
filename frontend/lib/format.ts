/** Number formatting, one way, everywhere. */

const whole = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 0 });
const one = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 1 });

export function num(v: number | undefined | null): string {
  return whole.format(v ?? 0);
}

export function money(v: number | undefined | null, currency = ""): string {
  const text = whole.format(v ?? 0);
  return currency ? `${text} ${currency}` : text;
}

/** «1,2 млн», «12 тыс», «840» — for axes and tiles, where width is scarce. */
export function compact(v: number): string {
  const abs = Math.abs(v);
  if (abs >= 1_000_000) return `${one.format(v / 1_000_000)} млн`;
  if (abs >= 10_000) return `${whole.format(v / 1_000)} тыс`;
  if (abs >= 1_000) return `${one.format(v / 1_000)} тыс`;
  return whole.format(v);
}

export function pct(v: number): string {
  return `${one.format(v)}%`;
}

/** «5 сент.» */
export function shortDate(iso: string): string {
  const d = new Date(`${iso.slice(0, 10)}T12:00:00`);
  return Number.isNaN(d.getTime())
    ? iso
    : d.toLocaleDateString("ru-RU", { day: "numeric", month: "short" });
}

/** «05.09.26» */
export function numDate(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime())
    ? iso
    : d.toLocaleDateString("ru-RU", { day: "2-digit", month: "2-digit", year: "2-digit" });
}

/** «05.09, 14:16» */
export function dateTime(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime())
    ? iso
    : d.toLocaleString("ru-RU", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" });
}

export function plural(n: number, one: string, few: string, many: string): string {
  const rest = n % 100;
  if (rest >= 11 && rest <= 14) return many;
  switch (rest % 10) {
    case 1:
      return one;
    case 2:
    case 3:
    case 4:
      return few;
    default:
      return many;
  }
}
