"use client";

import type { Streak } from "@/lib/types";
import { plural } from "@/lib/format";
import { Skeleton } from "@/components/ui";

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

/**
 * Six weeks of care as a grid.
 *
 * A full cell is a day every planned step was ticked; a half cell is a day
 * something was; an empty one is a day nothing was. The streak is the
 * number of full cells in a row ending today, and it is the number a person
 * keeps a tracker for.
 */
export function StreakCalendar({ streak }: { streak: Streak | null }) {
  if (!streak) {
    return (
      <div className="card streak" aria-busy="true">
        <Skeleton height="1.2rem" width="40%" />
        <Skeleton height="8rem" />
      </div>
    );
  }

  const first = streak.days[0];
  const offset = first ? (new Date(`${first.day}T12:00:00`).getDay() + 6) % 7 : 0;

  return (
    <div className="card streak">
      <div className="streak-head">
        <div>
          <strong className="streak-num">
            {streak.current} {plural(streak.current, "день", "дня", "дней")} подряд
          </strong>
          <span className="muted text-sm">
            {" "}
            · лучшая серия {streak.best} {plural(streak.best, "день", "дня", "дней")}
          </span>
        </div>
        <span className="streak-legend">
          <span className="streak-cell streak-cell--full" /> весь уход
          <span className="streak-cell streak-cell--part" /> частично
        </span>
      </div>

      <div className="streak-grid" role="img" aria-label="Календарь ухода за шесть недель">
        {WEEKDAYS.map((w) => (
          <span className="streak-weekday" key={w}>
            {w}
          </span>
        ))}
        {Array.from({ length: offset }, (_, i) => (
          <span key={`pad-${i}`} />
        ))}
        {streak.days.map((d) => {
          const any = d.morning > 0 || d.evening > 0;
          const cls = [
            "streak-cell",
            d.complete ? "streak-cell--full" : any ? "streak-cell--part" : "",
            d.day === streak.today ? "streak-cell--today" : "",
          ]
            .filter(Boolean)
            .join(" ");
          const date = new Date(`${d.day}T12:00:00`);
          return (
            <span
              key={d.day}
              className={cls}
              title={`${date.toLocaleDateString("ru-RU", { day: "numeric", month: "long" })}: утро ${d.morning}/${d.morning_total}, вечер ${d.evening}/${d.evening_total}`}
            >
              {date.getDate()}
            </span>
          );
        })}
      </div>
    </div>
  );
}
