"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { MarkdownMode, Markdowns } from "@/lib/types";
import { compact, money, num, numDate, plural, shortDate } from "@/lib/format";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { WarnIcon } from "@/components/icons";
import { BarChart, ChartCard, Ring } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { useSeries } from "@/components/charts/useSeries";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";
import { SlowMoversPanel } from "@/components/admin/SlowMoversPanel";
import { expiringHint } from "@/components/charts/expiring";

const MODES: { value: MarkdownMode; label: string }[] = [
  { value: "off", label: "Выключено" },
  { value: "shadow", label: "Теневой" },
  { value: "active", label: "Боевой" },
];

/**
 * Уценка по срокам. The one admin screen with a control that changes what a
 * shopper is charged, so the mode is the first thing on it.
 */
export default function MarkdownsPage() {
  const [data, setData] = useState<Markdowns | null>(null);
  const [error, setError] = useState("");
  const [switching, setSwitching] = useState(false);
  const [note, setNote] = useState("");
  const { series } = useSeries(90);

  useEffect(() => {
    api
      .markdowns()
      .then(setData)
      .catch((err: Error) => setError(err.message));
  }, []);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  const switchTo = (mode: MarkdownMode) => {
    if (!data || switching || mode === data.mode) return;
    setSwitching(true);
    setNote("");
    api
      .setMarkdownMode(mode)
      .then((change) => {
        setNote(
          change.affected > 0
            ? `${change.mode_text}. Переведено решений: ${change.affected}.`
            : `${change.mode_text}.`,
        );
        return api.markdowns();
      })
      .then(setData)
      .catch((err: Error) => setError(err.message))
      .finally(() => setSwitching(false));
  };

  const uncovered = data ? Math.max(data.totals.at_risk_value - data.totals.value_covered, 0) : 0;
  const currency = data?.currency ?? "";

  const exportMeta = (): WorkbookMeta => ({
    title: "Уценка по срокам годности",
    subtitle: "автопилот уценки: что не успеет продаться и какую скидку предлагает",
    facts: [
      { label: "Позиций под списанием", value: data?.rows.length ?? 0, format: "int" },
      { label: "Под списанием, сумма", value: (data?.rows ?? []).reduce((s, r) => s + r.value_at_risk, 0), format: "money" },
      { label: "Единиц не разойдётся", value: (data?.rows ?? []).reduce((s, r) => s + r.surplus, 0), format: "int" },
    ],
  });
  const exportSheets = (): Sheet[] => [
    {
      name: "Уценка",
      note: "партии под списанием и предложенные скидки",
      columns: [
        { key: "product", header: "Товар" },
        { key: "brand", header: "Марка" },
        { key: "shop", header: "Магазин" },
        { key: "expires_on", header: "Срок годности", format: "date" },
        { key: "days_left", header: "Дней осталось", format: "int" },
        { key: "on_hand", header: "На полке, шт", format: "int" },
        { key: "expected_sales", header: "Успеет уйти, шт", format: "int" },
        { key: "surplus", header: "Не разойдётся, шт", format: "int" },
        { key: "value_at_risk", header: "Под списанием", format: "money" },
        { key: "price", header: "Цена", format: "money" },
        { key: "price_new", header: "Новая цена", format: "money" },
        { key: "discount_pct", header: "Скидка, %", format: "pct" },
        { key: "status_text", header: "Статус" },
        { key: "reason", header: "Что видит покупатель" },
      ],
      rows: (data?.rows ?? []).map((r) => ({ ...r, brand: r.brand ?? "", shop: r.shop ?? "", expected_sales: Math.round(r.expected_sales) })),
      totals: ["on_hand", "surplus", "value_at_risk"],
    },
    {
      name: "Сроки по неделям",
      note: "сколько единиц и партий истекает по неделям",
      columns: [
        { key: "week", header: "Неделя с", format: "date" },
        { key: "units", header: "Единиц", format: "int" },
        { key: "batches", header: "Партий", format: "int" },
        { key: "value", header: "Себестоимость", format: "money" },
      ],
      rows: series?.expiring_by_week ?? [],
      totals: ["units", "batches", "value"],
    },
  ];

  return (
    <div className="an page-in">
      <header className="an-head">
        <div>
          <h1 className="admin-title">Уценка по срокам</h1>
          {data && (
            <span className={`an-mode an-mode--${data.mode}`} style={{ marginTop: 8 }}>
              <span className="an-mode-dot" aria-hidden="true" />
              {data.mode_text}
            </span>
          )}
        </div>
        <div className="an-head-actions">
          <ExportButton name="уценка" sheets={exportSheets} meta={exportMeta} disabled={!data} />
        </div>
      </header>

      <Explain title="Как считается уценка">
        Автопилот сравнивает остаток каждой партии с тем, сколько её успеет разойтись до конца
        срока — по прогнозу спроса и сезону именно тех дней, что остались. Разница и есть то,
        что будет списано. Скидка тем глубже, чем ближе дата: до 30 дней — 30%, до 60 — 20%,
        до 90 — 10%, но не выше {data?.max_pct ?? 30}% и не дороже месячной рамки.
      </Explain>

      {data ? (
        <section className="an-switch">
          <div className="an-switch-head">
            <span className="label">Режим</span>
            <span className="an-muted">переключение сразу переводит все действующие решения</span>
          </div>
          <div className="an-filters" role="group" aria-label="Режим уценки">
            {MODES.map((m) => (
              <button
                key={m.value}
                type="button"
                disabled={switching}
                className={data.mode === m.value ? "an-chip active" : "an-chip"}
                onClick={() => switchTo(m.value)}
              >
                {m.label}
              </button>
            ))}
          </div>
          {note && <p className="an-switch-note">{note}</p>}
          {data.mode === "shadow" && (
            <p className="an-switch-note">
              Теневой режим — автопилот только предлагает. Ценники не тронуты, покупатель видит обычную цену.
            </p>
          )}
          {data.mode === "active" && (
            <p className="an-switch-note">
              Покупатель видит новую цену, старую — зачёркнутой, и рядом причину: «срок годности до …».
            </p>
          )}
        </section>
      ) : (
        <SkeletonChart height={90} />
      )}

      {data ? (
        <section className="an-tiles stagger">
          <Kpi
            label={data.mode === "active" ? "Уценено партий" : "Предложено к уценке"}
            value={num(data.totals.positions)}
            hint={`${num(data.totals.units)} шт на полке`}
          />
          <Kpi
            label="Удержано от списания"
            value={compact(data.totals.value_covered)}
            unit={currency}
            hint="излишек по закупочной цене"
          />
          <Kpi
            label="Стоит скидка"
            value={compact(data.totals.discount_value)}
            unit={currency}
            hint="недополученная выручка, если весь остаток уйдёт со скидкой"
          />
          <Kpi
            label="Горит по срокам"
            value={num(data.totals.at_risk_positions)}
            hint={`${num(data.totals.at_risk_units)} шт на ${money(data.totals.at_risk_value, currency)} — всё, что видит прогноз`}
          />
        </section>
      ) : (
        <SkeletonTiles />
      )}

      <div className="chart-grid-2">
        {data ? (
          <ChartCard
            title="Рамка уценки на месяц"
            hint={`${money(data.totals.budget_used, currency)} из ${money(data.totals.budget, currency)} · считается в недополученной выручке`}
          >
            <div className="row" style={{ gap: "var(--space-5)", flexWrap: "wrap" }}>
              <Ring pct={data.totals.budget_pct} label="использовано" tone={data.totals.budget_pct > 85 ? "warn" : "brand"} />
              <div className="stack stack-sm" style={{ flex: 1, minWidth: "8rem" }}>
                <span className="muted text-sm">Без решения</span>
                <strong className="display" style={{ fontSize: "var(--text-xl)" }}>
                  {money(uncovered, currency)}
                </strong>
                <span className="faint text-xs">то, что рамка оставила на полке</span>
              </div>
            </div>
          </ChartCard>
        ) : (
          <SkeletonChart height={150} />
        )}

        {series ? (
          <ChartCard title="Сроки годности по неделям" hint={expiringHint(series.expiring_by_week, series.currency)}>
            <BarChart
              bars={series.expiring_by_week
                .filter((w) => w.week !== "later")
                .map((w) => ({
                  label: w.week === "expired" ? "истекли" : shortDate(w.week),
                  value: w.value,
                  tone: w.week === "expired" ? "danger" : "brand",
                  hint: `${num(w.units)} шт · ${num(w.batches)} ${plural(w.batches, "партия", "партии", "партий")}`,
                }))}
              format={compact}
              label={series.currency}
              height={160}
              labelEvery={2}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={160} />
        )}
      </div>

      {data?.totals.braked && (
        <section className="an-alerts">
          <article className="an-alert an-alert--serious">
            <span className="an-alert-icon" aria-hidden="true">
              <WarnIcon />
            </span>
            <div>
              <h3>Рамка месяца исчерпана</h3>
              <p>
                Автопилот остановился. Осталось без решения {money(uncovered, currency)} — поднимите
                рамку или уцените вручную: списание не вернёт ничего.
              </p>
            </div>
          </article>
        </section>
      )}

      <section>
        <div className="an-section-head">
          <h2 className="an-h2">Решения</h2>
          <span className="an-muted">сначала то, где на кону больше денег</span>
        </div>

        {!data ? (
          <SkeletonTable rows={6} cols={8} />
        ) : data.rows.length === 0 ? (
          <EmptyState
            title="Уценивать нечего"
            description={
              data.mode === "off"
                ? "Автопилот уценки выключен. Включите теневой режим — он начнёт считать и предлагать, ничего не меняя на ценниках."
                : "Ни одна партия по прогнозу не останется непроданной к концу срока."
            }
          />
        ) : (
          <div className="an-table-wrap">
            <table className="an-table">
              <thead>
                <tr>
                  <th>Товар</th>
                  <th>Магазин</th>
                  <th className="num">Срок</th>
                  <th className="num">Осталось</th>
                  <th className="num">На полке</th>
                  <th className="num">Успеет уйти</th>
                  <th className="num">Не разойдётся</th>
                  <th className="num">Под списанием</th>
                  <th className="num">Цена</th>
                  <th>Что видит покупатель</th>
                </tr>
              </thead>
              <tbody>
                {data.rows.map((row) => (
                  <tr key={row.id}>
                    <td>
                      {row.product}
                      {row.brand && <span className="an-muted"> · {row.brand}</span>}
                    </td>
                    <td className="an-muted">{row.shop}</td>
                    <td className="num tabular an-muted">{numDate(row.expires_on)}</td>
                    <td className="num tabular">
                      {row.days_left} {plural(row.days_left, "день", "дня", "дней")}
                    </td>
                    <td className="num tabular">{num(row.on_hand)}</td>
                    <td className="num tabular an-muted">{Math.round(row.expected_sales)}</td>
                    <td className="num tabular">{num(row.surplus)}</td>
                    <td className="num tabular">{money(row.value_at_risk)}</td>
                    <td className="num tabular">
                      <s className="an-muted">{money(row.price)}</s> {money(row.price_new)}
                      <span className="an-muted"> −{row.discount_pct}%</span>
                    </td>
                    <td className="an-muted">{data.mode === "active" ? row.reason : row.status_text}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <SlowMoversPanel />
    </div>
  );
}
