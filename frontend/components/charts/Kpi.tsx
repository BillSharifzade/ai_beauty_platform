"use client";

import type { ReactNode } from "react";
import { Delta, Sparkline } from "./index";

/**
 * A number, what it counts, how it moved, and its last few weeks as a line.
 */
export function Kpi({
  label,
  value,
  unit,
  hint,
  spark,
  now,
  before,
  invert,
  format,
  action,
}: {
  label: string;
  value: string;
  unit?: string;
  hint?: string;
  spark?: number[];
  now?: number;
  before?: number;
  invert?: boolean;
  format?: (v: number) => string;
  action?: ReactNode;
}) {
  return (
    <article className="kpi">
      <div className="kpi-head">
        <span className="kpi-label">{label}</span>
        {action}
        {now !== undefined && before !== undefined && (
          <Delta now={now} before={before} invert={invert} format={format} />
        )}
      </div>
      <div className="kpi-row">
        <span className="kpi-value">
          {value}
          {unit && <span className="kpi-unit">{unit}</span>}
        </span>
        {spark && spark.length > 1 && <Sparkline values={spark} width={88} height={30} />}
      </div>
      {hint && <span className="kpi-hint">{hint}</span>}
    </article>
  );
}
