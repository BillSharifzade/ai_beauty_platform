"use client";

import { useState } from "react";
import { api } from "@/lib/api";
import type { SkinContext } from "@/lib/types";
import { DAY_FLAGS } from "@/lib/dayFlags";

/**
 * The rhythm of the day: chips for what happened that has nothing to do
 * with a jar — a workout, a day in the sun, a short night, a trip.
 *
 * Toggling one writes it onto today's diary entry and brings the refreshed
 * context back in the same round trip, so the advice beside the routine
 * changes as the chip lights up. The plan does not change. The entry form
 * lower down shows the same chips, because it is the same fact.
 */
export function DayRhythm({
  context,
  onContext,
}: {
  context: SkinContext | null;
  onContext: (next: SkinContext) => void;
}) {
  const [pending, setPending] = useState<string | null>(null);
  const on = new Set(context?.rhythm?.today ?? []);
  const yesterday = new Set(context?.rhythm?.yesterday ?? []);

  const toggle = async (key: string) => {
    if (!context || pending) return;
    setPending(key);
    try {
      onContext(await api.setDayFlag(key, !on.has(key)));
    } catch {
      // The chip stays as it was; the next tap tries again.
    } finally {
      setPending(null);
    }
  };

  return (
    <div className="rhythm">
      <div className="rhythm-head">
        <span className="label">Ритм дня</span>
        <span className="muted text-xs">меняет советы, не план</span>
      </div>
      <div className="rhythm-chips" role="group" aria-label="Что было сегодня">
        {DAY_FLAGS.map((f) => {
          const active = on.has(f.key);
          const wasYesterday = !active && f.key === "sun" && yesterday.has(f.key);
          return (
            <button
              key={f.key}
              type="button"
              className="chip"
              aria-pressed={active}
              aria-busy={pending === f.key}
              disabled={!context || pending === f.key}
              onClick={() => void toggle(f.key)}
            >
              {f.label}
              {wasYesterday && <span className="rhythm-yesterday">вчера</span>}
            </button>
          );
        })}
      </div>
    </div>
  );
}
