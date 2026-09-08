"use client";

import { useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SkinEntry } from "@/lib/types";
import { ArrowRightIcon } from "@/components/icons";

/**
 * One tap for the diary.
 *
 * The full entry is five scales and a note, and on most days nobody fills
 * it in. This is the one scale that matters — «в целом» — as five buttons
 * on the day's screen. A tap writes the day (keeping whatever else was
 * already on it); the other four scales wait in the diary for the days a
 * person wants to say more.
 */
export function QuickCheck({
  date,
  entry,
  onSaved,
  onOpenDiary,
}: {
  date: string;
  entry?: SkinEntry;
  onSaved: () => Promise<void>;
  onOpenDiary: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const current = entry?.overall;

  const pick = async (n: number) => {
    setBusy(true);
    setError("");
    try {
      await api.saveSkinEntry({
        date,
        hydration: entry?.hydration,
        oiliness: entry?.oiliness,
        irritation: entry?.irritation,
        breakouts: entry?.breakouts,
        overall: current === n ? undefined : n,
        context: entry?.context,
        note: entry?.note,
      });
      await onSaved();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось записать");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card qc">
      <div className="qc-head">
        <strong>Как кожа сегодня?</strong>
        <span className="muted text-xs">в целом, от 1 до 5</span>
      </div>
      <div className="qc-scale" role="radiogroup" aria-label="В целом">
        {[1, 2, 3, 4, 5].map((n) => (
          <button
            key={n}
            type="button"
            role="radio"
            aria-checked={current === n}
            aria-pressed={current === n}
            disabled={busy}
            onClick={() => void pick(n)}
          >
            {n}
          </button>
        ))}
      </div>
      <div className="qc-ends" aria-hidden="true">
        <span>плохо</span>
        <span>отлично</span>
      </div>
      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}
      <button type="button" className="qc-more" onClick={onOpenDiary}>
        {current ? "Записано · подробнее в дневнике" : "Подробнее — в дневнике"} <ArrowRightIcon />
      </button>
    </div>
  );
}
