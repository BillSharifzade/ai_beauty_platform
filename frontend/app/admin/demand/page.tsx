"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Demand } from "@/lib/types";
import { num, numDate, shortDate } from "@/lib/format";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { BarChart, ChartCard, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { useSeries } from "@/components/charts/useSeries";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";

const PERIODS = [
  { days: 7, label: "7 дней" },
  { days: 30, label: "30 дней" },
  { days: 0, label: "за всё время" },
];

/**
 * Что спрашивают, а у нас нет. Evidence, sorted; the person decides.
 */
export default function DemandPage() {
  const [days, setDays] = useState(30);
  const [data, setData] = useState<Demand | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const { series } = useSeries(90);

  useEffect(() => {
    setLoading(true);
    setError("");
    api
      .demand(days)
      .then(setData)
      .catch((err: Error) => setError(err.message))
      .finally(() => setLoading(false));
  }, [days]);

  const rows = data?.rows ?? [];
  const requests = rows.reduce((sum, row) => sum + row.hits, 0);
  const withWishes = rows.filter((row) => row.attributes.length > 0 || row.examples.length > 0).length;
  const shops = new Set(rows.map((row) => row.shop).filter(Boolean));
  const showShop = shops.size > 1;

  const exportMeta = (): WorkbookMeta => ({
    title: "Неудовлетворённый спрос",
    subtitle: "заявка на следующую поставку, написанная покупателями",
    facts: [
      { label: "Запросов без ответа", value: rows.length, format: "int" },
      { label: "Всего обращений", value: rows.reduce((s, r) => s + r.hits, 0), format: "int" },
    ],
  });
  const exportSheets = (): Sheet[] => [
    {
      name: "Спрос",
      note: "что искали и не нашли — по нормализованному запросу",
      columns: [
        { key: "term", header: "Запрос" },
        { key: "shop", header: "Магазин" },
        { key: "attributes", header: "Условия" },
        { key: "hits", header: "Сколько раз", format: "int" },
        { key: "first_seen_at", header: "Впервые", format: "datetime" },
        { key: "last_seen_at", header: "Последний раз", format: "datetime" },
        { key: "examples", header: "Как спрашивали" },
      ],
      rows: rows.map((r) => ({ ...r, shop: r.shop ?? "", attributes: r.attributes.join(", "), examples: r.examples.join(" | ") })),
      totals: ["hits"],
    },
  ];

  return (
    <div className="an page-in">
      <header className="an-head">
        <h1 className="admin-title">Неудовлетворённый спрос</h1>
        <div className="an-head-actions">
          <ExportButton name="спрос" sheets={exportSheets} meta={exportMeta} disabled={rows.length === 0} />
        </div>
      </header>

      <Explain title="Откуда эти строки">
        Здесь то, что покупатели искали, а помощник не нашёл на полке: и явные отказы «сейчас не
        вижу», и запросы с условиями, под которые ничего не подошло. «Сколько раз» — за всё время
        наблюдений; период решает только, какие запросы показать.
      </Explain>

      <div className="an-filters" role="group" aria-label="За какой период">
        {PERIODS.map((period) => (
          <button
            key={period.days}
            type="button"
            className={days === period.days ? "an-chip active" : "an-chip"}
            onClick={() => setDays(period.days)}
            disabled={loading}
          >
            {period.label}
          </button>
        ))}
      </div>

      {error ? (
        <EmptyState title="Не удалось загрузить" description={error} />
      ) : loading && !data ? (
        <SkeletonTiles count={3} />
      ) : (
        <section className="an-tiles stagger">
          <Kpi label="Разных запросов" value={num(rows.length)} hint="сгруппировано по тому, что искали" />
          <Kpi label="Обращений всего" value={num(requests)} hint="за всё время, по показанным запросам" />
          <Kpi label="С пожеланиями" value={num(withWishes)} hint="покупатель назвал условие: тип кожи, аромат, цену" />
        </section>
      )}

      <div className="chart-grid-2">
        {rows.length > 0 ? (
          <ChartCard title="Чего просили чаще всего" hint="обращений за всё время">
            <RankedBars
              rows={rows.slice(0, 10).map((r) => ({
                label: r.term,
                value: r.hits,
                hint: r.attributes.length ? r.attributes.join(", ") : undefined,
              }))}
              format={num}
            />
          </ChartCard>
        ) : loading ? (
          <SkeletonChart height={220} />
        ) : null}

        {series ? (
          <ChartCard title="Запросы мимо полки по неделям" hint="по дате последнего обращения — приблизительно">
            <BarChart
              bars={series.demand_by_week.map((w) => ({
                label: shortDate(w.week),
                value: w.requests,
                hint: `${num(w.terms)} разных запросов`,
              }))}
              format={num}
              label="обращений"
              height={220}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={220} />
        )}
      </div>

      <section>
        <div className="an-section-head">
          <h2 className="an-h2">Чего просили</h2>
          <span className="an-muted">
            {days > 0 ? `запросы, звучавшие за последние ${days} дней` : "все запросы"}
          </span>
        </div>

        {loading && !data ? (
          <SkeletonTable rows={6} cols={4} />
        ) : rows.length === 0 ? (
          <EmptyState
            title="Пока ничего не спрашивали мимо полки"
            description={
              days > 0
                ? "За этот период помощник находил всё, о чём спрашивали. Посмотрите за больший срок."
                : "Записи появляются сами, когда покупатель спрашивает то, чего нет."
            }
          />
        ) : (
          <div className="an-table-wrap">
            <table className="an-table">
              <thead>
                <tr>
                  <th>Запрос</th>
                  {showShop && <th>Магазин</th>}
                  <th className="num">Сколько раз</th>
                  <th className="num">Последний раз</th>
                  <th>Как спрашивали</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={`${row.shop}-${row.term}`}>
                    <td>
                      {row.term}
                      {row.attributes.length > 0 && (
                        <span className="an-muted"> · {row.attributes.join(", ")}</span>
                      )}
                    </td>
                    {showShop && <td className="an-muted">{row.shop}</td>}
                    <td className="num tabular">{num(row.hits)}</td>
                    <td className="num tabular an-muted">{numDate(row.last_seen_at)}</td>
                    <td className="an-muted">
                      {row.examples.length === 0
                        ? "—"
                        : row.examples.map((example) => <div key={example}>«{example}»</div>)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
