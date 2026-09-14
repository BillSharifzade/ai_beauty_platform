"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { DeadStock } from "@/lib/types";
import { Badge, EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles, TextInput } from "@/components/ui";
import { Select } from "@/components/ui";
import { Explain } from "@/components/Explain";
import { ExportButton } from "@/components/ExportButton";
import { ChartCard, Donut, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { num, plural } from "@/lib/format";

const MODE_RU: Record<string, string> = { active: "боевой", shadow: "теневой", off: "выключен" };

/**
 * Мёртвый остаток: what has not sold in weeks, what it is worth at cost, and
 * what the auto-markdown would bring back if it were switched on today.
 * Numbers first, then the two lists that say where the money is stuck, then
 * the rows a person can act on.
 */
export default function DeadStockPage() {
  const [data, setData] = useState<DeadStock | null>(null);
  const [error, setError] = useState("");
  const [q, setQ] = useState("");
  const [kind, setKind] = useState("");
  useEffect(() => {
    api.deadStock().then(setData).catch((e: Error) => setError(e.message));
  }, []);

  const rows = useMemo(() => {
    const all = data?.rows ?? [];
    const needle = q.trim().toLowerCase();
    return all
      .filter((r) => !kind || (r.kind ?? "") === kind)
      .filter((r) => !needle || r.name.toLowerCase().includes(needle) || (r.brand ?? "").toLowerCase().includes(needle))
      .sort((a, b) => b.at_risk - a.at_risk);
  }, [data, q, kind]);

  const kinds = useMemo(() => {
    const seen = new Map<string, number>();
    for (const r of data?.rows ?? []) seen.set(r.kind ?? "", (seen.get(r.kind ?? "") ?? 0) + 1);
    return [{ value: "", label: "все виды" }, ...[...seen.entries()].sort((a, b) => b[1] - a[1]).map(([k, n]) => ({ value: k, label: `${k || "без вида"} · ${n}` }))];
  }, [data]);

  const byKind = useMemo(() => top(data?.rows ?? [], (r) => r.kind || "без вида", (r) => r.at_risk), [data]);
  const byBrand = useMemo(() => top(data?.rows ?? [], (r) => r.brand || "без марки", (r) => r.at_risk), [data]);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  const share = data && data.value_at_cost > 0 ? Math.round((data.recovered_if_on / data.value_at_cost) * 100) : 0;

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Мёртвый остаток</h2>
        <span className="an-muted">залежавшийся товар и симуляция: сколько вернём, если включить автоуценку сегодня</span>
      </div>

      {data === null ? (
        <>
          <SkeletonTiles />
          <div className="chart-grid-2"><SkeletonChart height={240} /><SkeletonChart height={240} /></div>
          <SkeletonTable rows={8} />
        </>
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Залежалось" value={num(data.positions)} unit={plural(data.positions, "позиция", "позиции", "позиций")} hint={`${num(data.units)} шт на полке`} />
            <Kpi label="По себестоимости" value={num(data.value_at_cost)} unit="TJS" hint="что рискуем списать" />
            <Kpi label="Вернём за 30 дней" value={num(data.recovered_if_on)} unit="TJS" hint={`режим сейчас: ${MODE_RU[data.mode] ?? data.mode}`} />
            <Kpi label="Спасает уценка" value={data.value_at_cost > 0 ? `${share}%` : "—"} hint="доля себестоимости, которая вернётся" />
          </section>

          <div className="chart-grid-2">
            <ChartCard title="Где застряли деньги" hint="под риском по видам, TJS">
              {byKind.length === 0 ? <p className="an-muted">Нечего показать.</p> : <RankedBars rows={byKind} format={num} />}
            </ChartCard>
            <ChartCard title="Марки с залежавшимся" hint="под риском по маркам, TJS">
              {byBrand.length === 0 ? <p className="an-muted">Нечего показать.</p> : <RankedBars rows={byBrand} format={num} />}
            </ChartCard>
          </div>

          <div className="chart-grid-3">
            <ChartCard title="Себестоимость" hint="что вернёт уценка и что останется под риском">
              <Donut
                slices={[
                  { label: "вернём", value: Math.max(0, data.recovered_if_on), tone: "brand" },
                  { label: "под риском", value: Math.max(0, data.value_at_cost - data.recovered_if_on), tone: "muted" },
                ]}
                format={num}
                centerLabel="вернём"
                centerValue={data.value_at_cost > 0 ? `${share}%` : "—"}
              />
            </ChartCard>
            <div className="chart-card chart-card--wide" style={{ gridColumn: "span 2" }}>
              <Explain title="Как считается">{data.method}. Уценка сама по себе ничего не гарантирует — это оценка по темпу вида, а не обещание.</Explain>
              <p className="an-muted">
                Скидка в таблице — та, что назначило бы правило автоуценки. «Уйдёт за 30 дн» — по темпу продаж вида после похожих уценок; «Вернём» — деньги с этих штук, «Под риском» — себестоимость того, что не разойдётся.
              </p>
            </div>
          </div>

          <div className="an-toolbar">
            <TextInput value={q} placeholder="Товар или марка…" aria-label="Найти" onChange={(e) => setQ(e.target.value)} />
            <Select value={kind} options={kinds} onChange={setKind} aria-label="Вид" />
            <span className="an-toolbar-spacer" />
            <ExportButton name="мёртвый-остаток" disabled={rows.length === 0} sheets={() => [{ name: "Остаток", columns: [
              { key: "name", title: "Товар", format: "text" }, { key: "brand", title: "Марка", format: "text" }, { key: "kind", title: "Вид", format: "text" },
              { key: "stock", title: "Остаток", format: "int" }, { key: "price", title: "Цена", format: "money" }, { key: "unit_cost", title: "Себестоимость", format: "money" },
              { key: "silent_days", title: "Без продаж, дн", format: "int" }, { key: "discount_pct", title: "Скидка, %", format: "int" },
              { key: "expected_sold_30d", title: "Уйдёт за 30 дн", format: "int" }, { key: "recovered", title: "Вернём", format: "money" }, { key: "at_risk", title: "Под риском", format: "money" },
            ], rows }]} />
          </div>

          {rows.length === 0 ? (
            <EmptyState title={data.rows.length === 0 ? "Ничего не залежалось" : "Ничего не нашлось"} description={data.rows.length === 0 ? "Правило автоуценки не нашло позиций с остатком и без продаж." : "Уберите фильтр или измените запрос."} />
          ) : (
            <section className="panel panel--table">
              <table className="table">
                <thead>
                  <tr>
                    <th>Товар</th>
                    <th>Вид</th>
                    <th className="num">Остаток</th>
                    <th className="num">Цена</th>
                    <th className="num">Без продаж</th>
                    <th className="num">Скидка</th>
                    <th className="num">Уйдёт за 30 дн</th>
                    <th className="num">Вернём</th>
                    <th className="num">Под риском</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.slice(0, 200).map((r) => (
                    <tr key={r.product_id}>
                      <td><span className="an-name"><span>{r.name}</span>{r.brand && <small>{r.brand}</small>}</span></td>
                      <td className="an-muted">{r.kind || "—"}</td>
                      <td className="num tabular">{r.stock}</td>
                      <td className="num tabular">{num(r.price)}</td>
                      <td className="num tabular">{r.silent_days} дн</td>
                      <td className="num"><Badge tone={r.discount_pct >= 30 ? "danger" : r.discount_pct >= 15 ? "warn" : "neutral"}>−{r.discount_pct}%</Badge></td>
                      <td className="num tabular">{r.expected_sold_30d} <span className="an-muted">из {r.stock}</span></td>
                      <td className="num tabular">{num(r.recovered)}</td>
                      <td className="num tabular" style={{ color: "var(--warn)" }}>{num(r.at_risk)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div className="panel-foot">
                <span>{rows.length > 200 ? `показаны 200 из ${num(rows.length)}` : `${num(rows.length)} ${plural(rows.length, "позиция", "позиции", "позиций")}`} · по убыванию риска</span>
                <span>суммы в TJS</span>
              </div>
            </section>
          )}
        </>
      )}
    </div>
  );
}

function top<T>(rows: T[], key: (r: T) => string, value: (r: T) => number, n = 8) {
  const sums = new Map<string, { value: number; count: number }>();
  for (const r of rows) {
    const k = key(r);
    const cur = sums.get(k) ?? { value: 0, count: 0 };
    cur.value += value(r);
    cur.count += 1;
    sums.set(k, cur);
  }
  return [...sums.entries()]
    .sort((a, b) => b[1].value - a[1].value)
    .slice(0, n)
    .map(([label, v]) => ({ label, value: Math.round(v.value), hint: `${v.count} ${plural(v.count, "позиция", "позиции", "позиций")}` }));
}
