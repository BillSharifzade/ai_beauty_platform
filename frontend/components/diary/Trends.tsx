"use client";

import type { SkinTrend } from "@/lib/types";

const AXIS_LABEL: Record<string, string> = {
  hydration: "Увлажнённость",
  oiliness: "Жирность",
  irritation: "Раздражение",
  breakouts: "Высыпания",
  overall: "В целом",
};

/**
 * The last two weeks against the two before.
 *
 * Two averages and the gap between them — the backend refuses to fit a line
 * to eleven self-reported integers, and this component refuses to draw one.
 * The direction is the backend's sentence, verbatim: "выше, чем в прошлый
 * период", never "лучше". Whether higher is better depends on the axis, and
 * the person knows which; the diary does not tell them how to feel about it.
 */
export function Trends({ trends }: { trends: SkinTrend[] | null }) {
  if (trends === null) {
    return (
      <div className="card diary-trends" aria-busy="true">
        {[0, 1, 2].map((i) => (
          <div className="diary-trend" key={i}>
            <span className="skeleton" style={{ width: "6rem", height: "0.9rem" }} />
            <span className="skeleton" style={{ width: "4rem", height: "1.8rem" }} />
          </div>
        ))}
      </div>
    );
  }

  if (trends.length === 0) {
    return (
      <div className="card">
        <div className="empty-state">
          <h3>Пока нечего сравнивать</h3>
          <p>
            Заполняйте дневник несколько дней подряд — сравнение появится, когда
            в каждом из двух периодов будет хотя бы по пять записей.
          </p>
        </div>
      </div>
    );
  }

  return (
    <div className="card diary-trends">
      {trends.map((t) => {
        const delta = t.delta;
        const sign = delta > 0 ? "+" : "";
        const tone = !t.meaningful
          ? ""
          : delta > 0
            ? "diary-trend-delta--up"
            : "diary-trend-delta--down";

        return (
          <div className="diary-trend" key={t.axis}>
            <span className="diary-trend-axis">{AXIS_LABEL[t.axis] ?? t.axis}</span>
            <span className="diary-trend-value">
              {t.recent.toFixed(1)}
              {t.previous_n > 0 && (
                <span className={`diary-trend-delta ${tone}`.trim()}>
                  {sign}
                  {delta.toFixed(1)}
                </span>
              )}
            </span>
            <span className="diary-trend-note">
              {t.meaningful
                ? t.direction
                : `${t.recent_n} и ${t.previous_n} записей — ${t.direction}`}
            </span>
          </div>
        );
      })}
    </div>
  );
}
