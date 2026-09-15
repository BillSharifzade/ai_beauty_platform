"use client";

import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";

/**
 * Charts, drawn by hand.
 *
 * SVG written here rather than a charting library: the four shapes this
 * product needs (a line over time, bars, a ring, a ranked list) are a few
 * hundred lines, they take the design tokens directly, they animate with CSS,
 * and they add nothing to the bundle. A library would draw the same four
 * shapes in its own palette, its own fonts and its own idea of a tooltip.
 *
 * Every chart takes plain arrays and a `format` for the values, measures its
 * own container, and shows a tooltip under the pointer. Colour comes from
 * `--chart-1..5`; the brand colour is always series one.
 */

/* ---- Shared ------------------------------------------------------------ */

function useWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T | null>(null);
  const [width, setWidth] = useState(0);

  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    const observer = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (entry) setWidth(entry.contentRect.width);
    });
    observer.observe(node);
    setWidth(node.getBoundingClientRect().width);
    return () => observer.disconnect();
  }, []);

  return [ref, width];
}

const defaultFormat = (v: number) => v.toLocaleString("ru-RU", { maximumFractionDigits: 0 });

function niceMax(max: number): number {
  if (max <= 0) return 1;
  const pow = 10 ** Math.floor(Math.log10(max));
  const unit = max / pow;
  const step = unit <= 1 ? 1 : unit <= 2 ? 2 : unit <= 2.5 ? 2.5 : unit <= 5 ? 5 : 10;
  return step * pow;
}

function shortDate(iso: string): string {
  const d = new Date(`${iso.slice(0, 10)}T12:00:00`);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleDateString("ru-RU", { day: "numeric", month: "short" });
}

/** The card every chart sits in: a title, a hint, an optional action. */
export function ChartCard({
  title,
  hint,
  action,
  children,
  className,
}: {
  title: string;
  hint?: string;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section className={["chart-card", className ?? ""].join(" ").trim()}>
      <header className="chart-card-head">
        <div>
          <h3 className="chart-card-title">{title}</h3>
          {hint && <p className="chart-card-hint">{hint}</p>}
        </div>
        {action}
      </header>
      {children}
    </section>
  );
}

function Tooltip({ x, y, children }: { x: number; y: number; children: ReactNode }) {
  return (
    <div
      className="chart-tip"
      style={{ left: x, top: y }}
      role="status"
      aria-live="polite"
    >
      {children}
    </div>
  );
}

/* ---- Sparkline ----------------------------------------------------------
 * A trend in a tile. No axes, no labels: the number beside it is the label.
 */
export function Sparkline({
  values,
  width = 120,
  height = 34,
  color = "var(--chart-1)",
}: {
  values: number[];
  width?: number;
  height?: number;
  color?: string;
}) {
  const id = useId();
  if (values.length < 2) return null;

  const max = Math.max(...values, 0);
  const min = Math.min(...values, 0);
  const span = max - min || 1;
  const step = width / (values.length - 1);
  const pad = 2;

  const points = values.map((v, i) => {
    const x = i * step;
    const y = pad + (height - pad * 2) * (1 - (v - min) / span);
    return [x, y] as const;
  });

  const line = points.map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`).join(" ");
  const area = `${line} L${width} ${height} L0 ${height} Z`;
  const last = points[points.length - 1]!;

  return (
    <svg
      className="sparkline"
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      aria-hidden="true"
    >
      <defs>
        <clipPath id={`${id}-clip`}>
          <rect className="chart-reveal" x="0" y="0" width={width} height={height} />
        </clipPath>
      </defs>
      <g clipPath={`url(#${id}-clip)`}>
        <path d={area} fill={color} opacity="0.12" />
        <path d={line} fill="none" stroke={color} strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
      </g>
      <circle cx={last[0]} cy={last[1]} r="2.6" fill={color} />
    </svg>
  );
}

/* ---- Area chart ---------------------------------------------------------
 * A value over days. The brand-coloured line is the series; the grey dashed line is a
 * comparison (last period, or a forecast) when given.
 */
export interface Point {
  date: string;
  value: number;
}

export function AreaChart({
  series,
  compare,
  height = 220,
  format = defaultFormat,
  label = "",
  compareLabel = "",
  color = "var(--chart-1)",
}: {
  series: Point[];
  compare?: Point[];
  height?: number;
  format?: (v: number) => string;
  label?: string;
  compareLabel?: string;
  color?: string;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const id = useId();
  const [hover, setHover] = useState<number | null>(null);

  const pad = { top: 12, right: 12, bottom: 26, left: 44 };
  const innerW = Math.max(0, width - pad.left - pad.right);
  const innerH = Math.max(0, height - pad.top - pad.bottom);

  const max = useMemo(() => {
    const values = [...series.map((p) => p.value), ...(compare ?? []).map((p) => p.value)];
    return niceMax(Math.max(0, ...values));
  }, [series, compare]);

  const xOf = useCallback(
    (i: number) => (series.length < 2 ? innerW / 2 : (innerW * i) / (series.length - 1)),
    [innerW, series.length],
  );
  const yOf = useCallback((v: number) => innerH * (1 - v / max), [innerH, max]);

  const path = (points: Point[]) =>
    points
      .map((p, i) => `${i === 0 ? "M" : "L"}${xOf(i).toFixed(1)} ${yOf(p.value).toFixed(1)}`)
      .join(" ");

  const line = path(series);
  const area = series.length ? `${line} L${xOf(series.length - 1).toFixed(1)} ${innerH} L0 ${innerH} Z` : "";
  const compareLine = compare && compare.length ? path(compare) : "";

  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => f * max);

  // Date labels: about six, always the first and the last.
  const labelEvery = Math.max(1, Math.ceil(series.length / 6));
  const xLabels = series
    .map((p, i) => ({ i, text: shortDate(p.date) }))
    .filter(({ i }) => i % labelEvery === 0 || i === series.length - 1);

  const onMove = (event: React.MouseEvent<SVGRectElement>) => {
    if (series.length === 0 || innerW === 0) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const x = event.clientX - rect.left;
    const i = Math.round((x / innerW) * (series.length - 1));
    setHover(Math.max(0, Math.min(series.length - 1, i)));
  };

  const hovered = hover !== null ? series[hover] : undefined;
  const hoveredCompare = hover !== null && compare ? compare[hover] : undefined;

  return (
    <div className="chart" ref={ref} style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} className="chart-svg" role="img" aria-label={label}>
          <defs>
            <clipPath id={`${id}-clip`}>
              <rect className="chart-reveal" x="0" y="0" width={innerW} height={innerH + 4} />
            </clipPath>
          </defs>
          <g transform={`translate(${pad.left},${pad.top})`}>
            {ticks.map((t) => (
              <g key={t} transform={`translate(0,${yOf(t)})`}>
                <line x1="0" x2={innerW} y1="0" y2="0" className="chart-grid" />
                <text x="-8" y="4" className="chart-axis" textAnchor="end">
                  {format(t)}
                </text>
              </g>
            ))}

            <g clipPath={`url(#${id}-clip)`}>
              {area && <path d={area} fill={color} opacity="0.1" />}
              {compareLine && (
                <path d={compareLine} fill="none" stroke="var(--chart-4)" strokeWidth="1.5" strokeDasharray="4 4" />
              )}
              {line && (
                <path d={line} fill="none" stroke={color} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
              )}
            </g>

            {xLabels.map(({ i, text }) => (
              <text
                key={i}
                x={xOf(i)}
                y={innerH + 18}
                className="chart-axis"
                textAnchor={i === 0 ? "start" : i === series.length - 1 ? "end" : "middle"}
              >
                {text}
              </text>
            ))}

            {hovered && hover !== null && (
              <g>
                <line x1={xOf(hover)} x2={xOf(hover)} y1="0" y2={innerH} className="chart-cursor" />
                <circle cx={xOf(hover)} cy={yOf(hovered.value)} r="4" fill={color} stroke="var(--surface)" strokeWidth="2" />
              </g>
            )}

            <rect
              x="0"
              y="0"
              width={innerW}
              height={innerH}
              fill="transparent"
              onMouseMove={onMove}
              onMouseLeave={() => setHover(null)}
            />
          </g>
        </svg>
      )}

      {hovered && hover !== null && (
        <Tooltip x={pad.left + xOf(hover)} y={pad.top + yOf(hovered.value)}>
          <span className="chart-tip-date">{shortDate(hovered.date)}</span>
          <strong>{format(hovered.value)}</strong>
          {label && <span className="chart-tip-label">{label}</span>}
          {hoveredCompare && (
            <span className="chart-tip-compare">
              {compareLabel || "сравнение"}: {format(hoveredCompare.value)}
            </span>
          )}
        </Tooltip>
      )}
    </div>
  );
}

/* ---- Bar chart ----------------------------------------------------------
 * Values by category or by week. A second value draws an outlined bar beside
 * the first — actual against forecast, this period against last.
 */
export interface Bar {
  label: string;
  value: number;
  value2?: number;
  /** Drawn hollow: a forecast, a plan, something that has not happened yet. */
  ghost?: boolean;
  tone?: "brand" | "ink" | "muted" | "warn" | "danger" | "ok";
  hint?: string;
}

const toneColor: Record<NonNullable<Bar["tone"]>, string> = {
  brand: "var(--chart-1)",
  ink: "var(--chart-2)",
  muted: "var(--chart-4)",
  warn: "var(--warn)",
  danger: "var(--danger)",
  ok: "var(--ok)",
};

export function BarChart({
  bars,
  height = 220,
  format = defaultFormat,
  label = "",
  label2 = "",
  color = "var(--chart-1)",
  labelEvery,
}: {
  bars: Bar[];
  height?: number;
  format?: (v: number) => string;
  label?: string;
  label2?: string;
  color?: string;
  /** Show every n-th x label; default picks one that fits. */
  labelEvery?: number;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [hover, setHover] = useState<number | null>(null);

  const pad = { top: 12, right: 8, bottom: 26, left: 44 };
  const innerW = Math.max(0, width - pad.left - pad.right);
  const innerH = Math.max(0, height - pad.top - pad.bottom);

  const max = useMemo(
    () => niceMax(Math.max(0, ...bars.flatMap((b) => [b.value, b.value2 ?? 0]))),
    [bars],
  );
  const yOf = (v: number) => innerH * (1 - v / max);

  const n = Math.max(1, bars.length);
  const slot = innerW / n;
  const twin = bars.some((b) => b.value2 !== undefined);
  const gap = Math.min(10, slot * 0.25);
  const barW = Math.max(2, (slot - gap) / (twin ? 2 : 1));

  const every = labelEvery ?? Math.max(1, Math.ceil(n / Math.max(1, Math.floor(innerW / 64))));
  const ticks = [0, 0.5, 1].map((f) => f * max);

  const hovered = hover !== null ? bars[hover] : undefined;

  return (
    <div className="chart" ref={ref} style={{ height }}>
      {width > 0 && (
        <svg width={width} height={height} className="chart-svg" role="img" aria-label={label}>
          <g transform={`translate(${pad.left},${pad.top})`}>
            {ticks.map((t) => (
              <g key={t} transform={`translate(0,${yOf(t)})`}>
                <line x1="0" x2={innerW} y1="0" y2="0" className="chart-grid" />
                <text x="-8" y="4" className="chart-axis" textAnchor="end">
                  {format(t)}
                </text>
              </g>
            ))}

            {bars.map((b, i) => {
              const x0 = i * slot + gap / 2;
              const fill = b.tone ? toneColor[b.tone] : color;
              const h1 = Math.max(0, innerH - yOf(b.value));
              const h2 = b.value2 !== undefined ? Math.max(0, innerH - yOf(b.value2)) : 0;
              const active = hover === i;
              return (
                <g
                  key={`${b.label}-${i}`}
                  className="chart-bar-group"
                  style={{ animationDelay: `${Math.min(i, 24) * 22}ms` }}
                  onMouseEnter={() => setHover(i)}
                  onMouseLeave={() => setHover(null)}
                >
                  <rect x={x0 - gap / 2} y="0" width={slot} height={innerH} fill="transparent" />
                  <rect
                    x={x0}
                    y={innerH - h1}
                    width={barW}
                    height={h1}
                    rx={Math.min(4, barW / 2)}
                    fill={b.ghost ? "none" : fill}
                    stroke={b.ghost ? fill : "none"}
                    strokeDasharray={b.ghost ? "3 3" : undefined}
                    opacity={hover === null || active ? 1 : 0.45}
                  />
                  {b.value2 !== undefined && (
                    <rect
                      x={x0 + barW}
                      y={innerH - h2}
                      width={barW}
                      height={h2}
                      rx={Math.min(4, barW / 2)}
                      fill="none"
                      stroke="var(--chart-4)"
                      strokeDasharray="3 3"
                      opacity={hover === null || active ? 1 : 0.45}
                    />
                  )}
                  {i % every === 0 && (
                    <text
                      x={x0 + (twin ? barW : barW / 2)}
                      y={innerH + 18}
                      className="chart-axis"
                      textAnchor="middle"
                    >
                      {b.label}
                    </text>
                  )}
                </g>
              );
            })}
          </g>
        </svg>
      )}

      {hovered && hover !== null && (
        <Tooltip x={pad.left + hover * slot + slot / 2} y={pad.top + yOf(Math.max(hovered.value, hovered.value2 ?? 0))}>
          <span className="chart-tip-date">{hovered.label}</span>
          <strong>{format(hovered.value)}</strong>
          {label && <span className="chart-tip-label">{label}</span>}
          {hovered.value2 !== undefined && (
            <span className="chart-tip-compare">
              {label2 || "сравнение"}: {format(hovered.value2)}
            </span>
          )}
          {hovered.hint && <span className="chart-tip-compare">{hovered.hint}</span>}
        </Tooltip>
      )}
    </div>
  );
}

/* ---- Donut --------------------------------------------------------------
 * Shares of a whole. The centre carries the total; the legend carries the
 * numbers, because nobody reads an angle.
 */
export interface Slice {
  label: string;
  value: number;
  tone?: Bar["tone"];
  color?: string;
}

export function Donut({
  slices,
  size = 168,
  thickness = 18,
  format = defaultFormat,
  centerLabel,
  centerValue,
}: {
  slices: Slice[];
  size?: number;
  thickness?: number;
  format?: (v: number) => string;
  centerLabel?: string;
  centerValue?: string;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const total = slices.reduce((s, x) => s + Math.max(0, x.value), 0);
  const r = (size - thickness) / 2;
  const c = 2 * Math.PI * r;
  const palette = ["var(--chart-1)", "var(--chart-2)", "var(--chart-3)", "var(--chart-4)", "var(--chart-5)"];

  let offset = 0;
  const arcs = slices.map((s, i) => {
    const frac = total > 0 ? Math.max(0, s.value) / total : 0;
    const arc = { ...s, frac, offset, color: s.color ?? (s.tone ? toneColor[s.tone] : palette[i % palette.length]!) };
    offset += frac;
    return arc;
  });

  const shown = hover !== null ? arcs[hover] : undefined;

  return (
    <div className="donut">
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={centerLabel}>
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--surface-3)" strokeWidth={thickness} />
        {arcs.map((a, i) => (
          <circle
            key={`${a.label}-${i}`}
            className="donut-arc"
            cx={size / 2}
            cy={size / 2}
            r={r}
            fill="none"
            stroke={a.color}
            strokeWidth={hover === i ? thickness + 4 : thickness}
            strokeDasharray={`${(a.frac * c).toFixed(2)} ${c.toFixed(2)}`}
            strokeDashoffset={(-a.offset * c).toFixed(2)}
            transform={`rotate(-90 ${size / 2} ${size / 2})`}
            opacity={hover === null || hover === i ? 1 : 0.35}
            style={{ animationDelay: `${i * 80}ms` }}
            onMouseEnter={() => setHover(i)}
            onMouseLeave={() => setHover(null)}
          />
        ))}
        <text x="50%" y="50%" dy="-0.2em" textAnchor="middle" className="donut-value">
          {shown ? format(shown.value) : (centerValue ?? format(total))}
        </text>
        <text x="50%" y="50%" dy="1.3em" textAnchor="middle" className="donut-label">
          {shown ? shown.label : (centerLabel ?? "")}
        </text>
      </svg>

      <ul className="donut-legend">
        {arcs.map((a, i) => (
          <li
            key={`${a.label}-${i}`}
            onMouseEnter={() => setHover(i)}
            onMouseLeave={() => setHover(null)}
            className={hover === i ? "active" : undefined}
          >
            <span className="donut-swatch" style={{ background: a.color }} />
            <span className="donut-legend-label">{a.label}</span>
            <span className="donut-legend-value tabular">
              {format(a.value)}
              <span className="faint"> · {Math.round(a.frac * 100)}%</span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/* ---- Ring ---------------------------------------------------------------
 * One proportion, large. A budget, a completeness.
 */
export function Ring({
  pct,
  size = 120,
  thickness = 12,
  label,
  value,
  tone = "brand",
}: {
  pct: number;
  size?: number;
  thickness?: number;
  label?: string;
  value?: string;
  tone?: Bar["tone"];
}) {
  const r = (size - thickness) / 2;
  const c = 2 * Math.PI * r;
  const frac = Math.max(0, Math.min(1, pct / 100));
  return (
    <div className="ring">
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={label}>
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--surface-3)" strokeWidth={thickness} />
        <circle
          className="donut-arc"
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke={toneColor[tone]}
          strokeWidth={thickness}
          strokeLinecap="round"
          strokeDasharray={`${(frac * c).toFixed(2)} ${c.toFixed(2)}`}
          transform={`rotate(-90 ${size / 2} ${size / 2})`}
        />
        <text x="50%" y="50%" dy="0.1em" textAnchor="middle" className="donut-value">
          {value ?? `${Math.round(pct)}%`}
        </text>
        <text x="50%" y="50%" dy="1.5em" textAnchor="middle" className="donut-label">
          {label ?? ""}
        </text>
      </svg>
    </div>
  );
}

/* ---- Ranked bars --------------------------------------------------------
 * The top of something: brands, kinds, shops, requests. A label, a bar, a
 * number — the bar scaled to the largest row.
 */
export interface Rank {
  label: string;
  value: number;
  hint?: string;
  tone?: Bar["tone"];
}

export function RankedBars({
  rows,
  format = defaultFormat,
  max: maxOverride,
}: {
  rows: Rank[];
  format?: (v: number) => string;
  max?: number;
}) {
  const max = maxOverride ?? Math.max(1, ...rows.map((r) => r.value));
  return (
    <ul className="ranked">
      {rows.map((r, i) => (
        <li key={`${r.label}-${i}`} className="ranked-row" style={{ animationDelay: `${i * 40}ms` }}>
          <span className="ranked-label">
            {r.label}
            {r.hint && <span className="ranked-hint">{r.hint}</span>}
          </span>
          <span className="ranked-track">
            <span
              className="ranked-fill"
              style={{
                width: `${Math.max(1.5, (r.value / max) * 100)}%`,
                background: r.tone ? toneColor[r.tone] : "var(--chart-1)",
              }}
            />
          </span>
          <span className="ranked-value tabular">{format(r.value)}</span>
        </li>
      ))}
    </ul>
  );
}

/** A change against a previous value, as a small coloured figure. */
export function Delta({ now, before, format = defaultFormat, invert = false }: {
  now: number;
  before: number;
  format?: (v: number) => string;
  /** When a rise is bad news (stock-outs, overdue), flip the colours. */
  invert?: boolean;
}) {
  if (!before) return <span className="delta delta--flat">без сравнения</span>;
  const pct = ((now - before) / before) * 100;
  const up = pct > 0.5;
  const down = pct < -0.5;
  const good = invert ? down : up;
  const bad = invert ? up : down;
  const cls = good ? "delta delta--up" : bad ? "delta delta--down" : "delta delta--flat";
  return (
    <span className={cls} title={`было ${format(before)}`}>
      {up ? "▲" : down ? "▼" : "•"} {Math.abs(pct).toFixed(0)}%
    </span>
  );
}
