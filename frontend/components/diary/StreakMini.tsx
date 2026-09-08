"use client";

import type { SkinTrend, Streak } from "@/lib/types";
import { plural } from "@/lib/format";
import { Skeleton } from "@/components/ui";
import { ArrowRightIcon } from "@/components/icons";
import { ShareCard } from "./ShareCard";

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

/**
 * The streak, small: the number, the last seven days as bars, and the two
 * buttons that follow from it — share it, or open the six-week calendar.
 */
export function StreakMini({
  streak,
  trends,
  onOpenDiary,
}: {
  streak: Streak | null;
  trends: SkinTrend[] | null;
  onOpenDiary: () => void;
}) {
  if (!streak) {
    return (
      <div className="card sm" aria-busy="true">
        <Skeleton height="2.4rem" width="50%" />
        <Skeleton height="1.2rem" />
      </div>
    );
  }
  const week = streak.days.slice(-7);
  return (
    <div className="card sm">
      <div className="sm-head">
        <span className="label">Дни ухода</span>
        <span className="muted text-xs">лучшая серия {streak.best}</span>
      </div>
      <div className="sm-row">
        <span className="sm-num">{streak.current}</span>
        <span className="sm-caption">
          {plural(streak.current, "день", "дня", "дней")} подряд
          <span className="muted text-xs">полный уход утром и вечером</span>
        </span>
      </div>
      <div className="sm-week" role="img" aria-label="Последняя неделя">
        {week.map((d) => {
          const any = d.morning > 0 || d.evening > 0;
          const wd = (new Date(`${d.day}T12:00:00`).getDay() + 6) % 7;
          return (
            <span className="sm-day" key={d.day} title={d.day}>
              <span className={`sm-dot ${d.complete ? "is-full" : any ? "is-part" : ""} ${d.day === streak.today ? "is-today" : ""}`} />
              {WEEKDAYS[wd]}
            </span>
          );
        })}
      </div>
      <div className="sm-actions">
        <ShareCard streak={streak} trends={trends} />
        <button type="button" className="btn btn-ghost btn-sm" onClick={onOpenDiary}>
          Календарь <ArrowRightIcon />
        </button>
      </div>
    </div>
  );
}
