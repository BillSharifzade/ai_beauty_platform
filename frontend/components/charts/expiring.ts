import { compact } from "@/lib/format";

/** The twelve weeks on the chart, and what lies beyond them in the caption. */
export function expiringHint(
  weeks: { week: string; value: number; units: number }[],
  currency: string,
): string {
  const later = weeks.find((w) => w.week === "later");
  const base = `себестоимость партий, ${currency}`;
  return later && later.value > 0
    ? `${base} · ещё ${compact(later.value)} со сроком позже 12 недель`
    : base;
}
