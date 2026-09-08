"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Retention } from "@/lib/types";
import { num, numDate, plural } from "@/lib/format";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { BarChart, ChartCard, Donut } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { useSeries } from "@/components/charts/useSeries";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";

/**
 * Кто созрел, и кого мы теряем. Nothing here says «ушёл»: a person can be
 * late for many reasons, and the confidence column keeps a weak row visible
 * as weak.
 */
export default function RetentionPage() {
  const [data, setData] = useState<Retention | null>(null);
  const [error, setError] = useState("");
  const { series } = useSeries(90);

  useEffect(() => {
    api
      .retention()
      .then(setData)
      .catch((err: Error) => setError(err.message));
  }, []);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  const exportMeta = (): WorkbookMeta => ({
    title: "Возвраты покупателей",
    subtitle: "предсказание повторной покупки по чекам",
    facts: data
      ? [
          { label: "Созреют на этой неделе", value: data.due_this_week, format: "int" },
          { label: "Просрочено больше недели", value: data.overdue, format: "int" },
          { label: "Покупателей под вопросом", value: data.at_risk_customers, format: "int" },
          { label: "Надёжных оценок", value: data.confident, format: "int" },
          { label: "Всего оценок", value: data.total, format: "int" },
        ]
      : [],
    notes: data?.computed_at ? [`Оценки пересчитаны ${new Date(data.computed_at).toLocaleString("ru-RU")}`] : [],
  });
  const exportSheets = (): Sheet[] => [
    {
      name: "Возвраты",
      note: "ожидаемые повторные покупки: только надёжные оценки",
      columns: [
        { key: "customer_ref", header: "Покупатель" },
        { key: "product", header: "Товар" },
        { key: "last_bought", header: "Брали", format: "date" },
        { key: "interval_days", header: "Обычно раз в, дней", format: "int" },
        { key: "purchases", header: "Покупок", format: "int" },
        { key: "expected_on", header: "Ждали к", format: "date" },
        { key: "days_overdue", header: "Просрочено, дней", format: "int" },
        { key: "confidence", header: "Уверенность, %", format: "pct" },
      ],
      rows: (data?.rows ?? []).map((r) => ({ ...r, confidence: Math.round(r.confidence * 100) })),
    },
    {
      name: "По срокам",
      note: "сколько ожидаемых покупок приходится на каждый срок",
      columns: [
        { key: "label", header: "Срок" },
        { key: "count", header: "Оценок", format: "int" },
      ],
      rows: series?.retention.buckets ?? [],
      totals: ["count"],
    },
  ];

  return (
    <div className="an page-in">
      <header className="an-head">
        <h1 className="admin-title">Возвраты покупателей</h1>
        <div className="an-head-actions">
          <ExportButton name="возвраты" sheets={exportSheets} meta={exportMeta} disabled={!data} />
        </div>
      </header>

      <Explain title="Как считается ожидаемая дата">
        По чекам: сколько дней проходит между покупками одного товара одним человеком. Середина
        этих промежутков — и есть ожидаемая дата. Модель здесь ничего не решает, она только
        подбирает слова, когда помощник сам заговаривает с покупателем.
      </Explain>

      {data ? (
        <section className="an-tiles stagger">
          <Kpi label="Созреют на этой неделе" value={num(data.due_this_week)} hint="с ними стоит заговорить" />
          <Kpi label="Просрочено больше недели" value={num(data.overdue)} hint="человек мог купить в другом месте" />
          <Kpi label="Покупателей под вопросом" value={num(data.at_risk_customers)} hint="людей, а не товаров" />
          <Kpi
            label="Надёжных оценок"
            value={num(data.confident)}
            unit={`из ${num(data.total)}`}
            hint="остальные — на слишком коротких или разных промежутках"
          />
        </section>
      ) : (
        <SkeletonTiles />
      )}

      <div className="chart-grid-2">
        {series ? (
          <ChartCard title="Где стоят ожидаемые покупки" hint="надёжные оценки, по срокам">
            <BarChart
              bars={series.retention.buckets.map((b, i) => ({
                label: b.label,
                value: b.count,
                tone: i === 0 ? "brand" : i === 1 ? "warn" : i === 2 ? "danger" : "muted",
              }))}
              format={num}
              label="оценок"
              height={200}
              labelEvery={1}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={200} />
        )}

        {series ? (
          <ChartCard title="Кто впереди, кто позади" hint="ожидаемые покупки">
            <Donut
              slices={[
                { label: "на этой неделе", value: series.retention.due_week, tone: "brand" },
                { label: "в ближайший месяц", value: series.retention.upcoming, tone: "muted" },
                { label: "просрочены", value: series.retention.overdue, tone: "ink" },
              ]}
              centerLabel="оценок"
              format={num}
              size={150}
              thickness={16}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={200} />
        )}
      </div>

      <section>
        <div className="an-section-head">
          <h2 className="an-h2">Кого теряем</h2>
          <span className="an-muted">сначала самые просроченные; только надёжные оценки</span>
        </div>

        {!data ? (
          <SkeletonTable rows={6} cols={8} />
        ) : data.rows.length === 0 ? (
          <EmptyState
            title="Пока некого показать"
            description="Ни одной надёжной оценки со сроком в ближайшие две недели. Оценки пересчитываются ночью."
          />
        ) : (
          <div className="an-table-wrap">
            <table className="an-table">
              <thead>
                <tr>
                  <th>Покупатель</th>
                  <th>Товар</th>
                  <th className="num">Брали</th>
                  <th className="num">Обычно раз в</th>
                  <th className="num">Покупок</th>
                  <th className="num">Ждали к</th>
                  <th className="num">Просрочено</th>
                  <th className="num">Уверенность</th>
                </tr>
              </thead>
              <tbody>
                {data.rows.map((row) => (
                  <tr key={`${row.customer_ref}-${row.product}-${row.expected_on}`}>
                    <td className="tabular">{row.customer_ref}</td>
                    <td>{row.product}</td>
                    <td className="num tabular an-muted">{numDate(row.last_bought)}</td>
                    <td className="num tabular">{days(row.interval_days)}</td>
                    <td className="num tabular an-muted">{row.purchases}</td>
                    <td className="num tabular an-muted">{numDate(row.expected_on)}</td>
                    <td className="num tabular">{row.days_overdue > 0 ? days(row.days_overdue) : "—"}</td>
                    <td className="num tabular an-muted">{Math.round(row.confidence * 100)}%</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {data && (
        <p className="an-foot">
          Оценки пересчитаны {data.computed_at ? new Date(data.computed_at).toLocaleString("ru-RU") : "—"}
        </p>
      )}
    </div>
  );
}

// Дни превращаются в недели там, где неделями и думают.
function days(value: number): string {
  if (value < 14) return `${value} ${plural(value, "день", "дня", "дней")}`;
  const weeks = Math.round(value / 7);
  return `${weeks} ${plural(weeks, "неделю", "недели", "недель")}`;
}
