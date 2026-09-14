"use client";

import type { SkinEntry, Streak } from "@/lib/types";
import { Skeleton } from "@/components/ui";

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

export function isoDate(d: Date): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

/**
 * The one calendar of the diary: six weeks, a cell per day.
 *
 * The fill is the care (every planned step ticked, some, none), the dot is a
 * diary entry, the ring is today, the outline is the day being written.
 * Tapping a day opens it below — yesterday is the common case, people
 * remember at breakfast what they meant to note at night.
 */
export function DiaryCalendar({
  streak,
  entries,
  selected,
  onSelect,
}: {
  streak: Streak | null;
  entries: SkinEntry[];
  selected: string;
  onSelect: (date: string) => void;
}) {
  if (!streak) {
    return (
      <div className="card cal" aria-busy="true">
        <Skeleton height="1.2rem" width="40%" />
        <Skeleton height="14rem" />
      </div>
    );
  }

  const written = new Set(entries.map((e) => e.date));
  const first = streak.days[0];
  const offset = first ? (new Date(`${first.day}T12:00:00`).getDay() + 6) % 7 : 0;
  const months = new Set<string>();

  return (
    <div className="card cal">
      <div className="cal-head">
        <h3>Шесть недель</h3>
        <span className="cal-legend">
          <span><i className="full" />весь уход</span>
          <span><i className="part" />частично</span>
          <span><i className="dot" />есть запись</span>
        </span>
      </div>
      <div className="cal-grid" role="listbox" aria-label="Календарь дневника">
        {WEEKDAYS.map((w) => (
          <span className="cal-weekday" key={w}>
            {w}
          </span>
        ))}
        {Array.from({ length: offset }, (_, i) => (
          <span className="cal-day-pad" key={`pad-${i}`} />
        ))}
        {streak.days.map((d) => {
          const date = new Date(`${d.day}T12:00:00`);
          const any = d.morning > 0 || d.evening > 0;
          const future = d.day > streak.today;
          const monthKey = `${date.getFullYear()}-${date.getMonth()}`;
          const firstOfMonth = !months.has(monthKey);
          months.add(monthKey);
          const cls = [
            "cal-day",
            d.complete ? "cal-day--full" : any ? "cal-day--part" : "",
            d.day === streak.today ? "cal-day--today" : "",
            d.day === selected ? "cal-day--selected" : "",
            future ? "cal-day--future" : "",
          ]
            .filter(Boolean)
            .join(" ");
          const label = date.toLocaleDateString("ru-RU", { day: "numeric", month: "long" });
          return (
            <button
              key={d.day}
              type="button"
              role="option"
              aria-selected={d.day === selected}
              className={cls}
              disabled={future}
              onClick={() => onSelect(d.day)}
              title={`${label}: утро ${d.morning}/${d.morning_total}, вечер ${d.evening}/${d.evening_total}${written.has(d.day) ? " · запись есть" : ""}`}
            >
              {firstOfMonth ? date.toLocaleDateString("ru-RU", { day: "numeric", month: "short" }).replace(".", "") : date.getDate()}
              {written.has(d.day) && <span className="cal-day-dot" aria-hidden="true" />}
            </button>
          );
        })}
      </div>
    </div>
  );
}
