"use client";

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import type { BrandRow } from "@/lib/types";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles, TextInput } from "@/components/ui";
import { ExportButton } from "@/components/ExportButton";
import { ChartCard, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { num, plural } from "@/lib/format";

/** Бренды: наличие, выручка за 30 дней, средняя цена. */
export default function BrandsPage() {
  const [items, setItems] = useState<BrandRow[] | null>(null);
  const [q, setQ] = useState("");
  useEffect(() => {
    api.brands().then(setItems).catch(() => setItems([]));
  }, []);

  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return (items ?? []).filter((b) => !needle || b.brand.toLowerCase().includes(needle)).sort((a, b) => b.revenue_30d - a.revenue_30d);
  }, [items, q]);

  const stats = useMemo(() => {
    if (!items) return null;
    const skus = items.reduce((s, b) => s + b.skus, 0);
    const inStock = items.reduce((s, b) => s + b.in_stock, 0);
    const revenue = items.reduce((s, b) => s + b.revenue_30d, 0);
    const top = items.slice().sort((a, b) => b.revenue_30d - a.revenue_30d).slice(0, 10);
    const topShare = revenue ? Math.round((top.reduce((s, b) => s + b.revenue_30d, 0) / revenue) * 100) : 0;
    return {
      brands: items.length,
      skus,
      inStockShare: skus ? Math.round((inStock / skus) * 100) : 0,
      revenue,
      topShare,
      top: top.map((b) => ({ label: b.brand, value: Math.round(b.revenue_30d), hint: `${num(b.units_30d)} шт` })),
      thin: items
        .filter((b) => b.skus >= 5)
        .map((b) => ({ label: b.brand, value: Math.round((b.in_stock / b.skus) * 100), hint: `${b.in_stock} из ${b.skus}`, tone: "warn" as const }))
        .sort((a, b) => a.value - b.value)
        .slice(0, 8),
    };
  }, [items]);

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Бренды</h2>
        <span className="an-muted">наличие по магазинам и история цен — на странице бренда</span>
      </div>

      {stats === null ? (
        <>
          <SkeletonTiles />
          <div className="chart-grid-2"><SkeletonChart height={260} /><SkeletonChart height={260} /></div>
        </>
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Брендов" value={num(stats.brands)} hint={`${num(stats.skus)} SKU в каталоге`} />
            <Kpi label="В наличии" value={`${stats.inStockShare}%`} hint="SKU с остатком больше нуля" />
            <Kpi label="Выручка за 30 дней" value={num(stats.revenue)} unit="TJS" hint="по всем брендам" />
            <Kpi label="Топ-10 делают" value={`${stats.topShare}%`} hint="выручки за 30 дней" />
          </section>
          <div className="chart-grid-2">
            <ChartCard title="Кто продаёт" hint="выручка за 30 дней, TJS">
              {stats.top.length === 0 ? <p className="an-muted">Продаж за период нет.</p> : <RankedBars rows={stats.top} format={num} />}
            </ChartCard>
            <ChartCard title="Где полка тоньше всего" hint="доля SKU в наличии, бренды от пяти позиций">
              {stats.thin.length === 0 ? <p className="an-muted">Нечего показать.</p> : <RankedBars rows={stats.thin} format={(v) => `${v}%`} max={100} />}
            </ChartCard>
          </div>
        </>
      )}

      <div className="an-toolbar">
        <TextInput value={q} placeholder="Найти бренд…" aria-label="Найти бренд" onChange={(e) => setQ(e.target.value)} />
        <span className="an-toolbar-spacer" />
        <ExportButton name="бренды" disabled={shown.length === 0} sheets={() => [{ name: "Бренды", columns: [
          { key: "brand", title: "Бренд", format: "text" }, { key: "skus", title: "SKU", format: "int" }, { key: "in_stock", title: "В наличии", format: "int" },
          { key: "revenue_30d", title: "Выручка 30 дн", format: "money" }, { key: "units_30d", title: "Штук", format: "int" }, { key: "avg_price", title: "Средняя цена", format: "money" },
        ], rows: shown }]} />
      </div>

      {items === null ? <SkeletonTable rows={10} /> : shown.length === 0 ? (
        <EmptyState title="Ничего не нашлось" />
      ) : (
        <section className="panel panel--table">
          <table className="table">
            <thead><tr><th>Бренд</th><th className="num">SKU</th><th className="num">В наличии</th><th className="num">Выручка 30 дн</th><th className="num">Штук</th><th className="num">Ср. цена</th></tr></thead>
            <tbody>
              {shown.map((b) => {
                const share = b.skus ? b.in_stock / b.skus : 0;
                return (
                  <tr key={b.brand}>
                    <td><Link href={`/admin/brands/${encodeURIComponent(b.brand)}`}>{b.brand}</Link></td>
                    <td className="num tabular">{b.skus}</td>
                    <td className="num">
                      <span className="an-share">
                        <span className="tabular">{b.in_stock}</span>
                        <span className="an-share-track"><span className={`an-share-fill ${share < 0.5 ? "an-share-fill--warn" : ""}`} style={{ width: `${Math.round(share * 100)}%` }} /></span>
                      </span>
                    </td>
                    <td className="num tabular">{num(b.revenue_30d)}</td>
                    <td className="num tabular an-muted">{b.units_30d}</td>
                    <td className="num tabular an-muted">{num(b.avg_price)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          <div className="panel-foot">
            <span>{num(shown.length)} {plural(shown.length, "бренд", "бренда", "брендов")} · по выручке</span>
            <span>полоска — доля SKU в наличии</span>
          </div>
        </section>
      )}
    </div>
  );
}
