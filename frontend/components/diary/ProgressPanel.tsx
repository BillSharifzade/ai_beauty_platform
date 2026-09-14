"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Progress } from "@/lib/types";
import { Skeleton } from "@/components/ui";

/**
 * «Что изменилось»: every axis of the diary before and after the routine
 * changed, with the number of entries each figure rests on, adherence and
 * the streak — and a paragraph written over exactly those numbers. An axis
 * with too few entries says so instead of pretending.
 */
export function ProgressPanel() {
  const [data, setData] = useState<{ text: string; progress: Progress } | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    api
      .progressNarrative()
      .then(setData)
      .catch((err: Error) => setError(err.message));
  }, []);

  if (error) return <p className="muted">{error}</p>;
  if (!data) return <Skeleton height={140} />;

  const p = data.progress;
  return (
    <div className="progress">
      <p className="muted">
        {p.since
          ? `С ${fmt(p.since)} — ${p.since_what ?? "текущий план"}, ${p.days} дн., записей: ${p.entries}`
          : `Последние ${p.days} дней, записей: ${p.entries}`}
      </p>

      <ul className="progress-axes">
        {p.axes.map((a) => (
          <li key={a.axis} className={`progress-axis is-${a.direction}`}>
            <span className="progress-label">{a.label}</span>
            <span className="progress-values tabular">
              {a.before_n > 0 ? a.before.toFixed(1) : "—"} → {a.after_n > 0 ? a.after.toFixed(1) : "—"}
            </span>
            <span className="progress-verdict">
              {a.direction === "improved"
                ? "лучше"
                : a.direction === "worsened"
                  ? "хуже"
                  : a.direction === "same"
                    ? "без изменений"
                    : `мало записей (${a.before_n}/${a.after_n})`}
            </span>
          </li>
        ))}
      </ul>

      <div className="progress-stats">
        <span>
          Выполнено шагов: <strong className="tabular">{p.check_slots > 0 ? `${Math.round(p.adherence * 100)}%` : "—"}</strong>
        </span>
        <span>
          Серия: <strong className="tabular">{p.streak}</strong> дн.
        </span>
        <span>
          Средств в плане: <strong className="tabular">{p.products_in_routine}</strong>
        </span>
        {p.products_finished > 0 && (
          <span>
            Закончилось: <strong className="tabular">{p.products_finished}</strong>
          </span>
        )}
      </div>

      {data.text ? (
        <p className="progress-text">{data.text}</p>
      ) : (
        <p className="muted">
          {p.entries === 0
            ? "Записей за период нет — отметьте, как кожа сегодня, и итог появится."
            : "Итог словами появится, когда записей станет больше."}
        </p>
      )}
    </div>
  );
}

function fmt(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleDateString("ru-RU", { day: "numeric", month: "long" });
}
