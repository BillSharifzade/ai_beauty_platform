"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Gaps } from "@/lib/types";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { Explain } from "@/components/Explain";
import { ExportButton } from "@/components/ExportButton";
import { ChartCard, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { num, plural } from "@/lib/format";

const SKIN_RU: Record<string, string> = { dry: "сухая", normal: "нормальная", combination: "комбинированная", oily: "жирная", sensitive: "чувствительная" };

/** How a cell reads: nothing, a few, enough. */
function tone(n: number) {
  if (n === 0) return "gaps-cell--hole";
  if (n < 3) return "gaps-cell--thin";
  if (n >= 8) return "gaps-cell--ok";
  return "";
}

/** Дыры ассортимента: шаг × тип кожи, где в наличии ничего или почти ничего. */
export default function GapsPage() {
  const [data, setData] = useState<Gaps | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api.gaps().then(setData).catch((e: Error) => setError(e.message));
  }, []);

  const stats = useMemo(() => {
    if (!data) return null;
    const cells = data.cells;
    const holes = cells.filter((c) => c.in_stock === 0).length;
    const thin = cells.filter((c) => c.in_stock > 0 && c.in_stock < 3).length;
    const covered = cells.length ? Math.round(((cells.length - holes) / cells.length) * 100) : 0;
    const byStep = data.steps
      .map((st) => {
        const own = cells.filter((c) => c.step === st);
        return { label: own[0]?.step_ru ?? st, value: own.filter((c) => c.in_stock === 0).length, hint: `${own.reduce((s, c) => s + c.in_stock, 0)} в наличии` };
      })
      .filter((r) => r.value > 0)
      .sort((a, b) => b.value - a.value);
    const bySkin = data.skin_types
      .map((t) => {
        const own = cells.filter((c) => c.skin_type === t);
        return { label: SKIN_RU[t] ?? t, value: own.reduce((s, c) => s + c.in_stock, 0), hint: `${own.filter((c) => c.in_stock === 0).length} ${plural(own.filter((c) => c.in_stock === 0).length, "дыра", "дыры", "дыр")}` };
      })
      .sort((a, b) => b.value - a.value);
    return { holes, thin, covered, byStep, bySkin, total: cells.reduce((s, c) => s + c.in_stock, 0) };
  }, [data]);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Дыры ассортимента</h2>
        <span className="an-muted">в наличии по шагам ухода и типам кожи — пустая клетка это заявка поставщику</span>
      </div>

      {data === null || stats === null ? (
        <>
          <SkeletonTiles />
          <div className="chart-grid-2"><SkeletonChart height={220} /><SkeletonChart height={220} /></div>
          <SkeletonTable rows={9} />
        </>
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Пустых клеток" value={num(stats.holes)} unit={`из ${data.cells.length}`} hint="шаг × тип кожи без единого товара в наличии" />
            <Kpi label="Тонких" value={num(stats.thin)} hint="одна-две позиции: кончится — станет дырой" />
            <Kpi label="Покрытие" value={`${stats.covered}%`} hint="клеток, где есть что предложить" />
            <Kpi label="В наличии" value={num(stats.total)} unit="карточек" hint="сумма по всем клеткам" />
          </section>

          <div className="chart-grid-2">
            <ChartCard title="Где пусто" hint="шаги ухода по числу пустых клеток">
              {stats.byStep.length === 0 ? <p className="an-muted">Пустых клеток нет.</p> : <RankedBars rows={stats.byStep} format={(v) => `${v}`} />}
            </ChartCard>
            <ChartCard title="Кому есть что предложить" hint="карточек в наличии по типу кожи">
              <RankedBars rows={stats.bySkin} format={num} />
            </ChartCard>
          </div>

          <div className="an-toolbar">
            <Explain title="Как считается">Карточки товаров с шагом и типами кожи; карточка без типа кожи подходит всем. Считаются живые магазины и остаток больше нуля.</Explain>
            <span className="an-toolbar-spacer" />
            <ExportButton name="дыры-ассортимента" disabled={data.cells.length === 0} sheets={() => [{ name: "Клетки", columns: [
              { key: "step_ru", title: "Шаг", format: "text" }, { key: "skin_type", title: "Тип кожи", format: "text" },
              { key: "in_stock", title: "В наличии", format: "int" }, { key: "total", title: "Всего карточек", format: "int" },
            ], rows: data.cells.map((c) => ({ ...c, skin_type: SKIN_RU[c.skin_type] ?? c.skin_type })) }]} />
          </div>

          {data.holes.length > 0 && (
            <div className="notice notice-warning">
              Пусто: {data.holes.map((h) => `${h.step_ru} для ${SKIN_RU[h.skin_type] ?? h.skin_type}`).join("; ")}.
            </div>
          )}

          <section className="panel panel--table">
            <div className="gaps-wrap">
              <table className="table gaps-table">
                <thead>
                  <tr>
                    <th>Шаг</th>
                    {data.skin_types.map((t) => <th key={t} className="num" style={{ textAlign: "center" }}>{SKIN_RU[t] ?? t}</th>)}
                    <th className="num">Всего</th>
                  </tr>
                </thead>
                <tbody>
                  {data.steps.map((st) => {
                    const own = data.cells.filter((c) => c.step === st);
                    return (
                      <tr key={st}>
                        <td>{own[0]?.step_ru ?? st}</td>
                        {data.skin_types.map((t) => {
                          const c = own.find((x) => x.skin_type === t);
                          const n = c?.in_stock ?? 0;
                          return (
                            <td key={t} className={`gaps-cell ${tone(n)}`} title={c ? `${c.in_stock} в наличии из ${c.total} карточек` : ""}>
                              {n}
                              {c && c.total > 0 && <small>из {c.total}</small>}
                            </td>
                          );
                        })}
                        <td className="num tabular">{own.reduce((s, c) => s + c.in_stock, 0)}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            <div className="panel-foot">
              <span className="gaps-legend">
                <span><i style={{ background: "var(--danger-soft)" }} />пусто</span>
                <span><i style={{ background: "var(--warn-soft)" }} />одна-две</span>
                <span><i style={{ background: "var(--surface-2)" }} />есть</span>
                <span><i style={{ background: "color-mix(in srgb, var(--ok) 12%, transparent)" }} />восемь и больше</span>
              </span>
              <span>число — в наличии; мелким — карточек всего</span>
            </div>
          </section>
        </>
      )}
    </div>
  );
}
