"use client";

import type { SkinEntry } from "@/lib/types";

const DAYS = 28;

export function isoDate(d: Date): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

/**
 * The last four weeks as a strip.
 *
 * A dot per day: filled where something was written, hollow where nothing
 * was. Tapping a day opens it for writing or correcting. Yesterday is the
 * common case — people remember at breakfast what they meant to note at night.
 */
export function MonthStrip({
  entries,
  selected,
  onSelect,
}: {
  entries: SkinEntry[];
  selected: string;
  onSelect: (date: string) => void;
}) {
  const filled = new Set(entries.map((entry) => entry.date));
  const today = new Date();

  const days = Array.from({ length: DAYS }, (_, i) => {
    const d = new Date(today.getFullYear(), today.getMonth(), today.getDate() - (DAYS - 1 - i));
    return d;
  });

  return (
    <div className="diary-strip" role="listbox" aria-label="Последние четыре недели">
      {days.map((d) => {
        const key = isoDate(d);
        const has = filled.has(key);
        const active = key === selected;
        const classes = [
          "diary-day",
          has ? "diary-day--filled" : "",
          active ? "diary-day--active" : "",
        ]
          .filter(Boolean)
          .join(" ");

        return (
          <button
            key={key}
            type="button"
            role="option"
            aria-selected={active}
            className={classes}
            onClick={() => onSelect(key)}
            title={d.toLocaleDateString("ru-RU", { day: "numeric", month: "long" })}
          >
            <span className="diary-day-dot" aria-hidden="true" />
            {d.getDate()}
          </button>
        );
      })}
    </div>
  );
}
