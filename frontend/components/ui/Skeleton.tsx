"use client";

import type { CSSProperties } from "react";

/**
 * Shapes where content is about to be.
 *
 * A skeleton tells the person what is coming and where, so the page does not
 * jump when the data lands. It is never a spinner in the middle of nothing:
 * the layout is already there, only the values are missing.
 */
export function Skeleton({
  width = "100%",
  height = "1rem",
  radius,
  className,
  style,
}: {
  width?: string | number;
  height?: string | number;
  radius?: string | number;
  className?: string;
  style?: CSSProperties;
}) {
  return (
    <span
      className={["skeleton", className ?? ""].join(" ").trim()}
      aria-hidden="true"
      style={{ width, height, borderRadius: radius, display: "block", ...style }}
    />
  );
}

/** A paragraph's worth of lines, the last one shorter. */
export function SkeletonText({ lines = 3, size = "0.9rem" }: { lines?: number; size?: string }) {
  return (
    <div className="stack stack-sm" aria-busy="true">
      {Array.from({ length: lines }, (_, i) => (
        <Skeleton key={i} height={size} width={i === lines - 1 ? "62%" : "100%"} />
      ))}
    </div>
  );
}

/** A table: a header row and `rows` rows of `cols` cells. */
export function SkeletonTable({ rows = 6, cols = 5 }: { rows?: number; cols?: number }) {
  return (
    <div className="table-wrap" aria-busy="true">
      <div className="skeleton-table">
        {Array.from({ length: rows + 1 }, (_, r) => (
          <div className="skeleton-row" key={r}>
            {Array.from({ length: cols }, (_, c) => (
              <Skeleton
                key={c}
                height={r === 0 ? "0.7rem" : "0.95rem"}
                width={c === 0 ? "70%" : c === cols - 1 ? "50%" : "60%"}
                style={r === 0 ? { opacity: 0.7 } : undefined}
              />
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}

/** A row of KPI tiles. */
export function SkeletonTiles({ count = 4 }: { count?: number }) {
  return (
    <div className="an-tiles" aria-busy="true">
      {Array.from({ length: count }, (_, i) => (
        <div className="an-tile" key={i}>
          <Skeleton height="2.2rem" width="55%" />
          <Skeleton height="0.9rem" width="70%" />
          <Skeleton height="0.75rem" width="90%" />
        </div>
      ))}
    </div>
  );
}

/** A chart-shaped block with a title line. */
export function SkeletonChart({ height = 220 }: { height?: number }) {
  return (
    <div className="chart-card" aria-busy="true">
      <div className="chart-card-head">
        <Skeleton height="1rem" width="10rem" />
        <Skeleton height="0.75rem" width="6rem" />
      </div>
      <Skeleton height={height} radius="var(--radius-sm)" />
    </div>
  );
}
