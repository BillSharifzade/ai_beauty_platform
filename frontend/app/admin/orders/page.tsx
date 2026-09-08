"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { OrderRow, OrderDetail } from "@/lib/types";
import { compact, dateTime, money, num, shortDate } from "@/lib/format";
import { EmptyState, SkeletonChart, SkeletonTable } from "@/components/ui";
import { BarChart, ChartCard, Donut } from "@/components/charts";
import { useSeries } from "@/components/charts/useSeries";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";

/**
 * The order queue, and the reasoning behind any line of it.
 *
 * The list alone would be a ledger. What makes it supervision is the second
 * pane: every quantity opens into the passport it was computed from.
 */

const FILTERS = [
  { value: "", label: "Все" },
  { value: "shadow", label: "В тени" },
  { value: "held", label: "Удержаны" },
  { value: "approved", label: "Готовы" },
  { value: "sent", label: "Отправлены" },
];

export default function Orders() {
  const [orders, setOrders] = useState<OrderRow[]>([]);
  const [filter, setFilter] = useState("");
  const [openId, setOpenId] = useState<number | null>(null);
  const [detail, setDetail] = useState<OrderDetail | null>(null);
  const [shown, setShown] = useState(25);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const { series } = useSeries(90);

  useEffect(() => {
    setLoading(true);
    api
      .orders(filter || undefined)
      .then((r) => setOrders(r.orders))
      .catch((e: Error) => setError(e.message))
      .finally(() => setLoading(false));
  }, [filter]);

  useEffect(() => {
    if (openId === null) {
      setDetail(null);
      return;
    }
    setShown(25);
    api.order(openId).then(setDetail).catch((e: Error) => setError(e.message));
  }, [openId]);

  const currency = series?.currency ?? "";

  const exportMeta = (): WorkbookMeta => ({
    title: "Заявки поставщикам",
    subtitle: "очередь закупочного автопилота",
    facts: [
      { label: "Заявок в списке", value: orders.length, format: "int" },
      { label: "На сумму", value: orders.reduce((s, o) => s + o.total, 0), format: "money" },
      { label: "Ожидаемая прибыль", value: orders.reduce((s, o) => s + o.profit, 0), format: "money" },
      { label: "Позиций", value: orders.reduce((s, o) => s + o.lines, 0), format: "int" },
    ],
  });
  const exportSheets = (): Sheet[] => [
    {
      name: "Заявки",
      note: "все заявки в текущем списке, с причиной удержания и ожидаемой прибылью",
      columns: [
        { key: "id", header: "№", format: "int" },
        { key: "supplier", header: "Поставщик" },
        { key: "status_text", header: "Статус" },
        { key: "held_reason", header: "Причина удержания" },
        { key: "lines", header: "Позиций", format: "int" },
        { key: "total", header: "Сумма", format: "money" },
        { key: "profit", header: "Ожидаемая прибыль", format: "money" },
        { key: "margin", header: "Маржа, %", format: "pct" },
        { key: "created_at", header: "Создана", format: "datetime" },
        { key: "sent_at", header: "Отправлена", format: "datetime" },
      ],
      rows: orders.map((o) => ({ ...o, held_reason: o.held_reason ?? "", sent_at: o.sent_at ?? "", margin: o.total ? (o.profit / o.total) * 100 : 0 })),
      totals: ["lines", "total", "profit"],
    },
    ...(detail
      ? [
          {
            name: `Заявка ${detail.order.id}`,
            note: `${detail.order.supplier} · ${detail.order.status_text}`,
            columns: [
              { key: "product", header: "Товар" },
              { key: "brand", header: "Марка" },
              { key: "qty", header: "Количество", format: "int" as const },
              { key: "unit_cost", header: "Цена закупки", format: "money" as const },
              { key: "retail", header: "Розница", format: "money" as const },
              { key: "line_total", header: "Сумма", format: "money" as const },
              { key: "margin", header: "Маржа, %", format: "pct" as const },
              { key: "method_text", header: "Как посчитано" },
            ],
            rows: detail.lines.map((l) => ({ ...l, brand: l.brand ?? "", method_text: l.method_text ?? "", margin: l.retail ? ((l.retail - l.unit_cost) / l.retail) * 100 : 0 })),
            totals: ["qty", "line_total"],
          },
        ]
      : []),
  ];

  return (
    <div className="an page-in">
      <header className="an-head">
        <h1 className="admin-title">Заявки поставщикам</h1>
        <div className="an-head-actions">
          <ExportButton name="заявки" sheets={exportSheets} meta={exportMeta} disabled={orders.length === 0} />
        </div>
      </header>

      <div className="chart-grid-2">
        {series ? (
          <ChartCard title="Собрано по дням" hint={`сумма заявок, ${currency}, последние 90 дней`}>
            <BarChart
              bars={series.orders_by_day
                .filter((_, i, all) => i >= all.length - 45)
                .map((d) => ({ label: shortDate(d.date), value: d.total, hint: `${num(d.count)} заявок` }))}
              format={compact}
              label={currency}
              height={180}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={180} />
        )}
        {series ? (
          <ChartCard title="По статусам" hint="количество заявок">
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
                size={150}
                thickness={16}
              />
            )}
          </ChartCard>
        ) : (
          <SkeletonChart height={180} />
        )}
      </div>

      <div className="an-filters" role="group" aria-label="Фильтр по статусу">
        {FILTERS.map((f) => (
          <button
            key={f.value}
            type="button"
            className={filter === f.value ? "an-chip active" : "an-chip"}
            onClick={() => setFilter(f.value)}
          >
            {f.label}
          </button>
        ))}
      </div>

      {error && <EmptyState title="Не удалось загрузить" description={error} />}

      {loading ? (
        <SkeletonTable rows={4} cols={6} />
      ) : orders.length === 0 ? (
        <EmptyState
          title="Заявок нет"
          description="Агент ничего не собрал по этому фильтру. Если это неожиданно — посмотрите обзор: возможно, он на паузе."
        />
      ) : (
        <div className="an-table-wrap">
          <table className="an-table an-table--rows">
            <thead>
              <tr>
                <th>Поставщик</th>
                <th className="num">Позиций</th>
                <th className="num">Сумма</th>
                <th className="num">Прибыль</th>
                <th>Статус</th>
                <th>Создана</th>
              </tr>
            </thead>
            <tbody>
              {orders.map((o) => (
                <tr
                  key={o.id}
                  onClick={() => setOpenId(o.id === openId ? null : o.id)}
                  className={o.id === openId ? "open" : undefined}
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      setOpenId(o.id === openId ? null : o.id);
                    }
                  }}
                >
                  <td>{o.supplier}</td>
                  <td className="num tabular">{o.lines}</td>
                  <td className="num tabular">{money(o.total)}</td>
                  <td className="num tabular">{money(o.profit)}</td>
                  <td>
                    <span className={`an-status an-status--${o.status}`}>
                      <span className="an-status-dot" aria-hidden="true" />
                      {o.status_text}
                    </span>
                    {o.held_reason && <div className="an-held">{o.held_reason}</div>}
                  </td>
                  <td className="an-muted">{dateTime(o.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {detail && (
        <section className="an-detail page-in">
          <div className="an-section-head">
            <h2 className="an-h2">Почему именно так</h2>
            <span className="an-muted">
              {detail.order.supplier} · срок поставки {detail.supplier.lead_time_days} дн. · надёжность{" "}
              {Math.round(detail.supplier.reliability * 100)}%
            </span>
            <button type="button" className="an-chip" onClick={() => setOpenId(null)} style={{ marginLeft: "auto" }}>
              Закрыть
            </button>
          </div>

          <Explain title="Как читать паспорт позиции">
            Каждая строка — одна позиция заявки. «На полке» и «точка заказа» решают, нужно ли
            заказывать; «до уровня» и прогноз на 21 день — сколько; «маржа» и «запаса после
            поставки» — стоит ли. Таблица под паспортом показывает, какие поставщики
            рассматривались и почему выбран этот.
          </Explain>

          <div className="stagger">
            {detail.lines.slice(0, shown).map((l) => {
              const r = l.reason as Record<string, unknown>;
              const compared = (r.suppliers_compared as Record<string, unknown>[] | undefined) ?? [];
              return (
                <article key={`${l.product}-${l.qty}`} className="an-line">
                  <header>
                    <h3>{l.product}</h3>
                    <span className="tabular">
                      {l.qty} шт × {l.unit_cost} = {money(l.line_total)}
                    </span>
                  </header>

                  <dl className="an-passport">
                    <Row k="на полке" v={r.available_now} />
                    <Row k="точка заказа" v={fmt(r.reorder_point)} />
                    <Row k="до уровня" v={fmt(r.order_up_to)} />
                    <Row k="прогноз на 21 день" v={`${fmt(r.forecast_mean_21d)} шт`} />
                    <Row k="метод" v={l.method_text ?? r.forecast_method} />
                    <Row k="сезонный коэффициент" v={fmt(r.seasonal_factor)} />
                    <Row k="маржа" v={`${fmt(r.margin_pct)} %`} />
                    <Row k="запаса после поставки" v={`${fmt(r.cover_days_after)} дн.`} />
                    <Row k="кратность упаковки" v={r.pack_size} />
                  </dl>

                  {typeof r.supplier_choice === "string" && r.supplier_choice && (
                    <p className="an-choice">{r.supplier_choice}</p>
                  )}

                  {compared.length > 1 && (
                    <div className="an-table-wrap">
                      <table className="an-table an-table--compact">
                        <thead>
                          <tr>
                            <th>Рассмотрен</th>
                            <th className="num">Прайс</th>
                            <th className="num">Итого за шт</th>
                            <th className="num">Дней</th>
                            <th className="num">Надёжность</th>
                          </tr>
                        </thead>
                        <tbody>
                          {compared.map((c, i) => (
                            <tr key={i}>
                              <td>{String(c.name ?? "")}</td>
                              <td className="num tabular">{c.rejected ? "—" : String(c.unit_price ?? "")}</td>
                              <td className="num tabular">
                                {c.rejected ? String(c.rejected) : String(c.effective_unit_cost ?? "")}
                              </td>
                              <td className="num tabular">{c.rejected ? "—" : String(c.lead_days ?? "")}</td>
                              <td className="num tabular">
                                {c.rejected ? "—" : `${Math.round(Number(c.reliability ?? 0) * 100)}%`}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </article>
              );
            })}
          </div>
          {detail.lines.length > shown && (
            <button type="button" className="an-chip" onClick={() => setShown((n) => n + 50)}>
              Показать ещё 50 · всего {detail.lines.length} позиций
            </button>
          )}
        </section>
      )}
    </div>
  );
}

function Row({ k, v }: { k: string; v: unknown }) {
  if (v === undefined || v === null || v === "") return null;
  return (
    <div className="an-passport-row">
      <dt>{k}</dt>
      <dd className="tabular">{String(v)}</dd>
    </div>
  );
}

function fmt(v: unknown): string {
  if (typeof v !== "number") return String(v ?? "—");
  return Number.isInteger(v) ? String(v) : v.toFixed(1);
}
