"use client";

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import type { Overview, ExpiringRow } from "@/lib/types";
import { compact, money, num, numDate, plural, shortDate } from "@/lib/format";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { WarnIcon, CheckIcon } from "@/components/icons";
import {
  AreaChart,
  BarChart,
  ChartCard,
  Donut,
  RankedBars,
  Ring,
} from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { useSeries } from "@/components/charts/useSeries";
import { expiringHint } from "@/components/charts/expiring";
import { ExportButton } from "@/components/ExportButton";
import { Signals } from "@/components/admin/Signals";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";

const PERIODS = [
  { days: 30, label: "30 дней" },
  { days: 90, label: "90 дней" },
  { days: 180, label: "полгода" },
];

/**
 * The overview: what the shop sold, what the autopilot did, what needs a
 * person. Numbers first, then their shape over time, then the two lists a
 * person acts on this morning.
 */
export default function Dashboard() {
  const [data, setData] = useState<Overview | null>(null);
  const [expiring, setExpiring] = useState<ExpiringRow[]>([]);
  const [error, setError] = useState("");
  const [days, setDays] = useState(90);
  const { series, loading: seriesLoading, error: seriesError } = useSeries(days);

  useEffect(() => {
    Promise.all([api.overview(), api.expiring()])
      .then(([o, e]) => {
        setData(o);
        setExpiring(e.expiring.slice(0, 8));
      })
      .catch((err: Error) => setError(err.message));
  }, []);

  const currency = data?.currency ?? series?.currency ?? "";
  const fmtMoney = (v: number) => money(v);

  // Today is a partial day: it belongs in the totals but not on the line,
  // where it reads as a collapse. Names that share the chain's prefix lose it.
  const salesLine = useMemo(() => {
    if (!series) return [];
    const line = series.sales.filter((d) => d.date !== series.to);
    // Days the till has not reported yet are not zero-sale days; the line
    // ends where the data does rather than falling off a cliff.
    let end = line.length;
    while (end > 1 && line[end - 1]!.receipts === 0) end--;
    return line.slice(0, end);
  }, [series]);
  const shopName = (name: string) =>
    series && series.by_shop.length > 1 && series.by_shop.every((s) => s.shop.includes(" — "))
      ? name.slice(name.indexOf(" — ") + 3)
      : name;

  // Sums over the window and the one before it, for the tiles.
  const totals = useMemo(() => {
    if (!series) return null;
    const revenue = series.sales.reduce((s, d) => s + d.revenue, 0);
    const units = series.sales.reduce((s, d) => s + d.units, 0);
    const receipts = series.sales.reduce((s, d) => s + d.receipts, 0);
    const prev = series.sales_prev_total;
    return {
      revenue,
      units,
      receipts,
      avg: receipts ? revenue / receipts : 0,
      prevAvg: prev.receipts ? prev.revenue / prev.receipts : 0,
      prev,
      sparkRevenue: salesLine.slice(-30).map((d) => d.revenue),
      sparkUnits: salesLine.slice(-30).map((d) => d.units),
      sparkReceipts: salesLine.slice(-30).map((d) => d.receipts),
    };
  }, [series, salesLine]);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  // Attention is spent on what is actionable. A count of zero is not a problem
  // and does not earn a row; a panel of green ticks trains people to skim.
  const alerts = data
    ? ([
        data.catalogue.no_supplier > 0 && {
          level: "serious" as const,
          title: `${num(data.catalogue.no_supplier)} позиций нельзя заказать`,
          detail: "Нет закупочной цены ни у одного поставщика — пока цены нет, товар просто кончится.",
          href: "/admin/catalogue",
          cta: "Открыть каталог",
        },
        data.expiring.positions > 0 && {
          level: "warning" as const,
          title: `${num(data.expiring.positions)} позиций не успеют продаться`,
          detail: `${num(data.expiring.units)} шт на ${money(data.expiring.value, data.currency)} по прогнозу не разойдутся до конца срока.`,
          href: "/admin/markdowns",
          cta: "Что уценил автопилот",
        },
        data.orders.held > 0 && {
          level: "warning" as const,
          title: `${num(data.orders.held)} ${plural(data.orders.held, "заявка ждёт", "заявки ждут", "заявок ждут")} решения`,
          detail: "Агент упёрся в границу рамки и остановился.",
          href: "/admin/orders?status=held",
          cta: "Посмотреть",
        },
        data.catalogue.out_of_stock > 0 && {
          level: "warning" as const,
          title: `${num(data.catalogue.out_of_stock)} позиций закончились`,
          detail: "Пустая полка прячет спрос: прогноз видит ноль там, где просто нечего было купить.",
          href: "/admin/catalogue",
          cta: "Каталог",
        },
      ].filter(Boolean) as {
        level: "serious" | "warning";
        title: string;
        detail: string;
        href?: string;
        cta?: string;
      }[])
    : [];

  const exportMeta = (): WorkbookMeta => ({
    title: "Обзор магазина",
    subtitle: data ? `${data.tenant} · режим автопилота: ${data.mode_text}` : undefined,
    period: series ? `${numDate(series.from)} — ${numDate(series.to)}` : undefined,
    facts: [
      ...(totals
        ? [
            { label: `Выручка за период, ${series?.currency ?? ""}`, value: Math.round(totals.revenue), format: "money" as const },
            { label: "Чеков", value: totals.receipts, format: "int" as const },
            { label: "Продано, шт", value: totals.units, format: "int" as const },
            { label: "Средний чек", value: Math.round(totals.avg), format: "money" as const },
          ]
        : []),
      ...(data
        ? [
            { label: "Бюджет закупок", value: data.budget.total, format: "money" as const },
            { label: "Использовано бюджета", value: data.budget.committed, format: "money" as const },
            { label: "Товаров ниже точки заказа", value: data.catalogue.below_reorder, format: "int" as const },
            { label: "Нет на складе", value: data.catalogue.out_of_stock, format: "int" as const },
            { label: "Горит по сроку, позиций", value: data.expiring.positions, format: "int" as const },
          ]
        : []),
    ],
  });
  const exportSheets = (): Sheet[] => {
    const cur = series?.currency ?? "";
    return [
      {
        name: "Продажи по дням",
        note: "выручка, чеки и штуки по каждому дню периода",
        columns: [
          { key: "date", header: "Дата", format: "date" },
          { key: "revenue", header: `Выручка, ${cur}`, format: "money" },
          { key: "receipts", header: "Чеков", format: "int" },
          { key: "units", header: "Продано, шт", format: "int" },
          { key: "avg", header: `Средний чек, ${cur}`, format: "money" },
        ],
        rows: (series?.sales ?? []).map((d) => ({ ...d, avg: d.receipts ? d.revenue / d.receipts : 0 })),
        totals: ["revenue", "receipts", "units"],
      },
      {
        name: "По неделям",
        note: "факт против прогноза, неделя за неделей",
        columns: [
          { key: "week", header: "Неделя с", format: "date" },
          { key: "actual_units", header: "Продано, шт", format: "int" },
          { key: "actual_revenue", header: `Выручка, ${cur}`, format: "money" },
          { key: "forecast_units", header: "Прогноз, шт", format: "int" },
          { key: "deviation", header: "Отклонение, %", format: "pct" },
        ],
        rows: (series?.weekly ?? []).map((w) => ({
          ...w,
          deviation: w.forecast_units ? ((w.actual_units - w.forecast_units) / w.forecast_units) * 100 : 0,
        })),
        totals: ["actual_units", "actual_revenue", "forecast_units"],
      },
      {
        name: "Прогноз",
        note: "ожидаемые продажи на ближайшие недели: среднее и верхняя граница",
        columns: [
          { key: "week", header: "Неделя с", format: "date" },
          { key: "forecast_units", header: "Прогноз, шт", format: "int" },
          { key: "p90_units", header: "Верхняя граница (p90), шт", format: "int" },
        ],
        rows: series?.forecast_weeks ?? [],
      },
      {
        name: "По магазинам",
        columns: [
          { key: "shop", header: "Магазин" },
          { key: "revenue", header: `Выручка, ${cur}`, format: "money" },
          { key: "units", header: "Продано, шт", format: "int" },
        ],
        rows: series?.by_shop ?? [],
        totals: ["revenue", "units"],
      },
      {
        name: "Бренды",
        note: "лучшие бренды периода по выручке",
        columns: [
          { key: "name", header: "Бренд" },
          { key: "revenue", header: `Выручка, ${cur}`, format: "money" },
          { key: "units", header: "Продано, шт", format: "int" },
        ],
        rows: series?.top_brands ?? [],
      },
      {
        name: "Виды товаров",
        columns: [
          { key: "name", header: "Вид" },
          { key: "revenue", header: `Выручка, ${cur}`, format: "money" },
          { key: "units", header: "Продано, шт", format: "int" },
        ],
        rows: series?.top_types ?? [],
      },
      {
        name: "Заявки по дням",
        columns: [
          { key: "date", header: "Дата", format: "date" },
          { key: "count", header: "Заявок", format: "int" },
          { key: "total", header: `Сумма, ${cur}`, format: "money" },
        ],
        rows: series?.orders_by_day ?? [],
        totals: ["count", "total"],
      },
      {
        name: "Заявки по статусам",
        columns: [
          { key: "status_text", header: "Статус" },
          { key: "count", header: "Заявок", format: "int" },
          { key: "total", header: `Сумма, ${cur}`, format: "money" },
        ],
        rows: series?.orders_by_status ?? [],
        totals: ["count", "total"],
      },
      {
        name: "Остатки",
        note: "состояние склада на момент выгрузки",
        columns: [
          { key: "products", header: "Товаров", format: "int" },
          { key: "in_stock", header: "В наличии", format: "int" },
          { key: "low", header: "Мало", format: "int" },
          { key: "out", header: "Нет на складе", format: "int" },
          { key: "no_supplier", header: "Без поставщика", format: "int" },
        ],
        rows: series ? [series.stock_health] : [],
      },
      {
        name: "Горит по сроку",
        note: "партии, которые не успеют продаться до срока годности",
        columns: [
          { key: "product", header: "Товар" },
          { key: "shop", header: "Магазин" },
          { key: "qty", header: "На складе, шт", format: "int" },
          { key: "expires_on", header: "Срок годности", format: "date" },
          { key: "days_left", header: "Дней до срока", format: "int" },
          { key: "forecast_21d", header: "Прогноз на 21 день, шт", format: "int" },
          { key: "will_sell", header: "Продастся, шт", format: "int" },
          { key: "value", header: `Под списанием, ${cur}`, format: "money" },
        ],
        rows: expiring,
        totals: ["qty", "value"],
      },
      {
        name: "Сроки по неделям",
        columns: [
          { key: "week", header: "Неделя с", format: "date" },
          { key: "units", header: "Единиц", format: "int" },
          { key: "batches", header: "Партий", format: "int" },
          { key: "value", header: `Себестоимость, ${cur}`, format: "money" },
        ],
        rows: series?.expiring_by_week ?? [],
        totals: ["units", "batches", "value"],
      },
      {
        name: "Бюджет",
        note: "накопленный расход бюджета закупок по дням",
        columns: [
          { key: "date", header: "Дата", format: "date" },
          { key: "committed", header: `Использовано, ${cur}`, format: "money" },
        ],
        rows: series?.budget_burn ?? [],
      },
    ];
  };

  return (
    <div className="an page-in">
      <header className="an-head">
        <div>
          <h1 className="admin-title">{data?.tenant ?? "Обзор"}</h1>
          {data && (
            <span className={`an-mode an-mode--${data.mode}`} style={{ marginTop: 8 }}>
              <span className="an-mode-dot" aria-hidden="true" />
              {data.mode_text}
            </span>
          )}
        </div>
        <div className="an-head-actions">
          <div className="an-filters" role="group" aria-label="Период">
            {PERIODS.map((p) => (
              <button
                key={p.days}
                type="button"
                className={days === p.days ? "an-chip active" : "an-chip"}
                onClick={() => setDays(p.days)}
              >
                {p.label}
              </button>
            ))}
          </div>
          <ExportButton name="обзор" sheets={exportSheets} meta={exportMeta} disabled={!series} />
        </div>
      </header>

      {/* ---- The numbers ---- */}
      {totals ? (
        <section className="an-tiles stagger">
          <Kpi
            label="Выручка"
            value={num(Math.round(totals.revenue))}
            unit={currency}
            now={totals.revenue}
            before={totals.prev.revenue}
            format={fmtMoney}
            spark={totals.sparkRevenue}
            hint={`за ${days} дней · до этого ${compact(totals.prev.revenue)}`}
          />
          <Kpi
            label="Чеков"
            value={num(totals.receipts)}
            now={totals.receipts}
            before={totals.prev.receipts}
            spark={totals.sparkReceipts}
            hint="покупок за период"
          />
          <Kpi
            label="Продано"
            value={num(totals.units)}
            unit="шт"
            now={totals.units}
            before={totals.prev.units}
            spark={totals.sparkUnits}
            hint="единиц товара"
          />
          <Kpi
            label="Средний чек"
            value={num(Math.round(totals.avg))}
            unit={currency}
            now={totals.avg}
            before={totals.prevAvg}
            format={fmtMoney}
            hint="выручка на один чек"
          />
        </section>
      ) : seriesError ? (
        <p className="notice notice-danger">{seriesError}</p>
      ) : (
        <SkeletonTiles />
      )}

      {/* ---- Sales over time ---- */}
      {series ? (
        <ChartCard
          title="Выручка по дням"
          hint={`${shortDate(series.from)} — ${shortDate(series.to)}, ${currency}`}
        >
          <AreaChart
            series={salesLine.map((d) => ({ date: d.date, value: d.revenue }))}
            format={compact}
            label="выручка"
            height={240}
          />
        </ChartCard>
      ) : (
        <SkeletonChart height={240} />
      )}

      <div className="chart-grid-2">
        {series ? (
          <ChartCard
            title="Продано по неделям и прогноз"
            hint="столбцы — факт, пунктир — прогноз автопилота на ближайшие недели"
          >
            <BarChart
              bars={[
                ...series.weekly.map((w) => ({
                  label: shortDate(w.week),
                  value: w.actual_units,
                })),
                ...series.forecast_weeks.map((w) => ({
                  label: shortDate(w.week),
                  value: w.forecast_units,
                  ghost: true,
                  hint: `до ${num(Math.round(w.p90_units))} шт в худшем случае`,
                })),
              ]}
              format={num}
              label="шт"
              height={220}
            />
          </ChartCard>
        ) : (
          <SkeletonChart />
        )}

        {series ? (
          <ChartCard
            title="Состояние полки"
            hint={`${num(series.stock_health.products)} позиций в живых магазинах`}
          >
            <Donut
              slices={[
                { label: "в наличии", value: series.stock_health.in_stock - series.stock_health.low, tone: "brand" },
                { label: "ниже точки заказа", value: series.stock_health.low, tone: "warn" },
                { label: "закончились", value: series.stock_health.out, tone: "ink" },
              ]}
              centerLabel="позиций"
              format={num}
            />
          </ChartCard>
        ) : (
          <SkeletonChart />
        )}
      </div>

      <div className="chart-grid-3">
        {series && data ? (
          <ChartCard
            title="Бюджет закупок"
            hint={`${data.budget.month} · ${money(data.budget.committed, currency)} из ${money(data.budget.total, currency)}`}
          >
            <div className="row" style={{ gap: "var(--space-5)", flexWrap: "wrap" }}>
              <Ring
                pct={data.budget.pct_used}
                label="использовано"
                tone={data.budget.pct_used > 85 ? "warn" : "brand"}
              />
              <div className="stack stack-sm" style={{ flex: 1, minWidth: "8rem" }}>
                <span className="muted text-sm">Свободно</span>
                <strong className="display" style={{ fontSize: "var(--text-xl)" }}>
                  {money(data.budget.remaining, currency)}
                </strong>
                <span className="faint text-xs">
                  {series.budget_burn.length > 1
                    ? `расход по дням: ${compact(series.budget_burn[series.budget_burn.length - 1]?.committed ?? 0)} к сегодняшнему дню`
                    : "в этом месяце ещё ничего не потрачено"}
                </span>
              </div>
            </div>
          </ChartCard>
        ) : (
          <SkeletonChart height={140} />
        )}

        {series ? (
          <ChartCard title="Заявки по статусам" hint="всё, что агент когда-либо собрал">
            {series.orders_by_status.length === 0 ? (
              <p className="muted text-sm">Заявок пока нет.</p>
            ) : (
              <Donut
                slices={series.orders_by_status.map((s, i) => ({
                  label: s.status_text || s.status,
                  value: s.count,
                  tone: (["brand", "ink", "muted", "warn", "ok"] as const)[i % 5],
                }))}
                centerLabel="заявок"
                format={num}
                size={140}
                thickness={14}
              />
            )}
          </ChartCard>
        ) : (
          <SkeletonChart height={140} />
        )}

        {series ? (
          <ChartCard
            title="Сроки годности по неделям"
            hint={expiringHint(series.expiring_by_week, currency)}
          >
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
              label={currency}
              height={150}
              labelEvery={3}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={150} />
        )}
      </div>

      <div className="chart-grid-3">
        {series ? (
          <ChartCard title="По магазинам" hint="выручка за 30 дней">
            <RankedBars
              rows={series.by_shop.map((s) => ({ label: shopName(s.shop), value: s.revenue, hint: `${num(s.units)} шт` }))}
              format={compact}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={180} />
        )}
        {series ? (
          <ChartCard title="Марки" hint="выручка за 30 дней">
            <RankedBars
              rows={series.top_brands.map((s) => ({ label: s.name, value: s.revenue, hint: `${num(s.units)} шт` }))}
              format={compact}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={180} />
        )}
        {series ? (
          <ChartCard title="Виды товаров" hint="выручка за 30 дней">
            <RankedBars
              rows={series.top_types.map((s) => ({ label: s.name, value: s.revenue, hint: `${num(s.units)} шт` }))}
              format={compact}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={180} />
        )}
      </div>

      {/* ---- What needs a person ---- */}
      {data ? (
        alerts.length > 0 ? (
          <section className="an-alerts stagger">
            <h2 className="an-h2">Требует внимания</h2>
            {alerts.map((a) => (
              <article key={a.title} className={`an-alert an-alert--${a.level}`}>
                <span className="an-alert-icon" aria-hidden="true">
                  <WarnIcon />
                </span>
                <div>
                  <h3>{a.title}</h3>
                  <p>{a.detail}</p>
                  {a.href && (
                    <Link href={a.href} className="an-link">
                      {a.cta} →
                    </Link>
                  )}
                </div>
              </article>
            ))}
          </section>
        ) : (
          <section className="an-alerts">
            <article className="an-alert an-alert--ok">
              <span className="an-alert-icon" aria-hidden="true">
                <CheckIcon />
              </span>
              <div>
                <h3>Ничего не требует решения</h3>
                <p>Все позиции обеспечены, сроки в порядке, очередь заявок пуста.</p>
              </div>
            </article>
          </section>
        )
      ) : null}

      {data === null ? (
        <SkeletonTable rows={5} cols={6} />
      ) : (
        expiring.length > 0 && (
          <section>
            <div className="an-section-head">
              <h2 className="an-h2">Горит по сроку</h2>
              <span className="an-muted">против прогноза продаж, не просто «скоро истекает»</span>
            </div>

            <div className="an-table-wrap">
              <table className="an-table">
                <thead>
                  <tr>
                    <th>Товар</th>
                    <th>Магазин</th>
                    <th className="num">На складе</th>
                    <th className="num">Продастся</th>
                    <th className="num">Дней</th>
                    <th className="num">Сумма</th>
                  </tr>
                </thead>
                <tbody>
                  {expiring.map((e) => (
                    <tr key={`${e.product}-${e.shop}`}>
                      <td>{e.product}</td>
                      <td className="an-muted">{e.shop}</td>
                      <td className="num tabular">{e.qty}</td>
                      <td className="num tabular an-muted">{e.will_sell}</td>
                      <td className="num tabular">{e.days_left}</td>
                      <td className="num tabular">{num(e.value)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        )
      )}

      <Signals />

      {data && (
        <p className="an-foot">
          Прогноз пересчитан{" "}
          {data.forecast.computed_at ? new Date(data.forecast.computed_at).toLocaleString("ru-RU") : "—"}
          {seriesLoading ? " · графики обновляются…" : ""}
        </p>
      )}
    </div>
  );
}
