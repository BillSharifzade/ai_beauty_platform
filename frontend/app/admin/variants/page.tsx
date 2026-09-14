"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { VariantFamily } from "@/lib/types";
import { EmptyState, SkeletonTable, SkeletonTiles, TextInput } from "@/components/ui";
import { ExportButton } from "@/components/ExportButton";
import { Kpi } from "@/components/charts/Kpi";
import { num, plural } from "@/lib/format";

/** Варианты: объёмы и оттенки одного товара одной строкой. */
export default function VariantsPage() {
  const [q, setQ] = useState("");
  const [items, setItems] = useState<VariantFamily[] | null>(null);
  useEffect(() => {
    const id = setTimeout(() => {
      setItems(null);
      api.variants(q).then(setItems).catch(() => setItems([]));
    }, 300);
    return () => clearTimeout(id);
  }, [q]);

  const stats = useMemo(() => {
    if (!items) return null;
    const variants = items.reduce((s, f) => s + f.items.length, 0);
    const stock = items.reduce((s, f) => s + f.stock, 0);
    const out = items.reduce((s, f) => s + f.items.filter((v) => v.stock === 0).length, 0);
    return { families: items.length, variants, stock, out };
  }, [items]);

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Варианты</h2>
        <span className="an-muted">объёмы и оттенки одного товара сложены в одну строку — по названию без размера</span>
      </div>

      {stats === null ? <SkeletonTiles /> : (
        <section className="an-tiles stagger">
          <Kpi label="Семейств" value={num(stats.families)} hint="товаров в нескольких объёмах или оттенках" />
          <Kpi label="Вариантов" value={num(stats.variants)} hint={`в среднем ${stats.families ? (stats.variants / stats.families).toFixed(1) : "—"} на семейство`} />
          <Kpi label="На полке" value={num(stats.stock)} unit="шт" hint="остаток по всем вариантам" />
          <Kpi label="Нет в наличии" value={num(stats.out)} unit={plural(stats.out, "вариант", "варианта", "вариантов")} hint="пустые оттенки и объёмы" />
        </section>
      )}

      <div className="an-toolbar">
        <TextInput value={q} placeholder="Марка или название…" aria-label="Найти" onChange={(e) => setQ(e.target.value)} />
        <span className="an-toolbar-spacer" />
        <ExportButton name="варианты" disabled={!items || items.length === 0} sheets={() => [{ name: "Варианты", columns: [
          { key: "family", title: "Семейство", format: "text" }, { key: "brand", title: "Марка", format: "text" }, { key: "name", title: "Вариант", format: "text" },
          { key: "volume_ml", title: "Объём, мл", format: "int" }, { key: "shade", title: "Оттенок", format: "text" }, { key: "price", title: "Цена", format: "money" }, { key: "stock", title: "Остаток", format: "int" },
        ], rows: (items ?? []).flatMap((f) => f.items.map((v) => ({ family: f.family, brand: f.brand ?? "", ...v }))) }]} />
      </div>

      {items === null ? <SkeletonTable rows={8} /> : items.length === 0 ? (
        <EmptyState title="Семейств не нашлось" description="Ни один товар не встречается в нескольких объёмах или оттенках." />
      ) : (
        <section className="panel panel--table">
          <table className="table">
            <thead><tr><th>Семейство</th><th className="num">Вариантов</th><th className="num">Цена</th><th className="num">Остаток</th><th>Объёмы и оттенки</th></tr></thead>
            <tbody>
              {items.map((f) => (
                <tr key={f.family}>
                  <td><span className="an-name"><span>{f.family}</span>{f.brand && <small>{f.brand}</small>}</span></td>
                  <td className="num tabular">{f.items.length}</td>
                  <td className="num tabular">{f.price_min === f.price_max ? num(f.price_min) : `${num(f.price_min)}–${num(f.price_max)}`}</td>
                  <td className="num tabular">{f.stock}</td>
                  <td>
                    <span className="an-chips">
                      {f.items.map((v) => (
                        <span key={v.ext_id} className={`an-chip ${v.stock === 0 ? "an-chip--out" : ""}`} title={`${v.name} · ${num(v.price)}`}>
                          {v.volume_ml ? `${v.volume_ml} мл` : v.shade || v.name.slice(-14)}
                          <small>{v.stock}</small>
                        </span>
                      ))}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="panel-foot">
            <span>{num(items.length)} {plural(items.length, "семейство", "семейства", "семейств")}</span>
            <span>число в чипе — остаток; пунктир — нет в наличии</span>
          </div>
        </section>
      )}
    </div>
  );
}
