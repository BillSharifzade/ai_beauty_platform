"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { OnlineChannel } from "@/lib/types";
import { compact, dateTime, money, num, pct, shortDate } from "@/lib/format";
import { Badge, EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { BarChart, ChartCard, Donut, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";
import { Thumb } from "@/components/Thumb";

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

const METHOD_LABEL: Record<string, string> = { delivery: "Доставка", pickup: "Самовывоз" };

const OUTCOME_TONE: Record<string, "brand" | "danger" | "muted"> = {
  completed: "brand",
  cancelled: "danger",
  open: "muted",
};

/**
 * The online channel, from the shop's own exports.
 *
 * The only page in the panel whose numbers the simulator did not produce.
 * Cancellations come first — a third of orders never complete, and nothing
 * else in the system knows that — then where and when orders come, who
 * comes back, and what sold, by SKU and by brand, joined to the catalogue.
 */
export default function OnlinePage() {
  const [data, setData] = useState<OnlineChannel | null>(null);
  const [month, setMonth] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    setData(null);
    api
      .online(month || undefined)
      .then(setData)
      .catch((err: Error) => setError(err.message));
  }, [month]);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  const h = data?.head;
  const p = data?.prev;
  const cur = data?.currency ?? "";
  const abc = data?.abc ?? null;

  const exportMeta = (): WorkbookMeta => ({
    title: "Онлайн-канал",
    subtitle: "заказы hbshop.tj по выгрузке магазина",
    period: data ? monthLabel(data.month) : undefined,
    facts: h
      ? [
          { label: "Заказов", value: h.orders, format: "int" },
          { label: `Сумма заказов, ${cur}`, value: h.sum, format: "money" },
          { label: `Выполнено, ${cur}`, value: h.delivered_sum, format: "money" },
          { label: "Отменено, %", value: h.cancel_rate, format: "pct" },
          { label: "Покупателей", value: h.customers, format: "int" },
          { label: "Баллов списано", value: h.points_total, format: "int" },
        ]
      : [],
    notes: data?.loaded_at ? [`Загружено ${dateTime(data.loaded_at)} командой cmd/realsales.`] : [],
  });

  const exportSheets = (): Sheet[] =>
    !data
      ? []
      : [
          {
            name: "По дням",
            columns: [
              { key: "date", header: "День", format: "date" },
              { key: "orders", header: "Заказов", format: "int" },
              { key: "sum", header: `Сумма, ${cur}`, format: "money" },
              { key: "cancelled", header: "Отменено", format: "int" },
              { key: "delivered_sum", header: `Выполнено, ${cur}`, format: "money" },
            ],
            rows: data.by_day,
            totals: ["orders", "sum", "cancelled", "delivered_sum"],
          },
          {
            name: "Способ получения",
            columns: [
              { key: "method", header: "Способ" },
              { key: "orders", header: "Заказов", format: "int" },
              { key: "sum", header: `Сумма, ${cur}`, format: "money" },
              { key: "avg", header: "Средний заказ", format: "money" },
              { key: "cancelled", header: "Отменено", format: "int" },
              { key: "cancel_rate", header: "Отменено, %", format: "pct" },
            ],
            rows: data.by_method.map((m) => ({ ...m, method: METHOD_LABEL[m.method] ?? m.method })),
          },
          {
            name: "Пункты выдачи",
            columns: [
              { key: "point", header: "Пункт" },
              { key: "source_code", header: "Наш магазин" },
              { key: "orders", header: "Заказов", format: "int" },
              { key: "cancelled", header: "Отменено", format: "int" },
              { key: "cancel_rate", header: "Отменено, %", format: "pct" },
            ],
            rows: data.by_pickup,
          },
          {
            name: "Статусы",
            columns: [
              { key: "status", header: "Статус" },
              { key: "outcome", header: "Исход" },
              { key: "orders", header: "Заказов", format: "int" },
              { key: "sum", header: `Сумма, ${cur}`, format: "money" },
            ],
            rows: data.by_status,
            totals: ["orders", "sum"],
          },
          {
            name: "По часам",
            columns: [
              { key: "hour", header: "Час", format: "int" },
              { key: "orders", header: "Заказов", format: "int" },
            ],
            rows: data.by_hour.map((n, i) => ({ hour: i, orders: n })),
          },
          {
            name: "По дням недели",
            columns: [
              { key: "weekday", header: "День" },
              { key: "orders", header: "Заказов", format: "int" },
            ],
            rows: data.by_weekday.map((n, i) => ({ weekday: WEEKDAYS[i], orders: n })),
          },
          {
            name: "Повторные покупки",
            columns: [
              { key: "bucket", header: "Заказов за месяц" },
              { key: "customers", header: "Покупателей", format: "int" },
              { key: "sum", header: `Сумма, ${cur}`, format: "money" },
            ],
            rows: data.repeat,
            totals: ["customers", "sum"],
          },
          ...(abc
            ? [
                {
                  name: "ABC по товарам",
                  note: "все позиции, проданные онлайн за месяц",
                  columns: [
                    { key: "class", header: "Класс" },
                    { key: "brand", header: "Бренд" },
                    { key: "name", header: "Товар" },
                    { key: "units", header: "Продано, шт", format: "int" as const },
                    { key: "revenue", header: `Выручка, ${cur}`, format: "money" as const },
                    { key: "orders", header: "Заказов", format: "int" as const },
                    { key: "ext_id", header: "Код в каталоге" },
                  ],
                  rows: abc.top,
                  totals: ["units", "revenue", "orders"],
                },
                {
                  name: "Бренды",
                  columns: [
                    { key: "brand", header: "Бренд" },
                    { key: "revenue", header: `Выручка, ${cur}`, format: "money" as const },
                    { key: "units", header: "Продано, шт", format: "int" as const },
                    { key: "skus", header: "Позиций", format: "int" as const },
                  ],
                  rows: abc.brands,
                },
              ]
            : []),
        ];

  return (
    <div className="an page-in">
      <header className="admin-head">
        <div>
          <h1>Онлайн-канал</h1>
          <p>Заказы hbshop.tj так, как их выгружает магазин. Единственные цифры в панели, которые не смоделированы.</p>
        </div>
        <div className="admin-head-actions">
          {data && data.months.length > 1 && (
            <div className="segmented src-filter" role="tablist" aria-label="Месяц">
              {data.months.map((m) => (
                <button key={m} type="button" role="tab" aria-selected={data.month === m} aria-pressed={data.month === m} onClick={() => setMonth(m)}>
                  {monthLabel(m)}
                </button>
              ))}
            </div>
          )}
          <ExportButton name="онлайн" sheets={exportSheets} meta={exportMeta} disabled={!data || !h || h.orders === 0} />
        </div>
      </header>

      <Explain title="Откуда эти цифры">
        Из двух выгрузок магазина: отчёта по клиентам (каждый заказ — когда, на сколько, доставка или самовывоз,
        списанные баллы, статус) и месячного ABC-анализа (каждая проданная позиция — штуки и выручка). Загружаются
        командой <code>go run ./cmd/realsales</code> и лежат отдельно от смоделированной истории. Покупатели в
        выгрузке обезличены и нумеруются заново каждый месяц, поэтому удержание между месяцами здесь не считается.
      </Explain>

      {!data ? (
        <>
          <SkeletonTiles />
          <SkeletonChart height={220} />
        </>
      ) : data.months.length === 0 || !h ? (
        <EmptyState
          title="Выгрузки магазина ещё не загружены"
          description="Положите отчёты по клиентам и ABC-анализ в real_docs/ и выполните go run ./cmd/realsales -dir ../real_docs."
        />
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Заказов" value={num(h.orders)} now={h.orders} before={p?.orders} format={num} hint={`${num(h.customers)} покупателей · ${num(h.repeaters)} заказали дважды и больше`} />
            <Kpi label="Выполнено на сумму" value={compact(h.delivered_sum)} unit={cur} now={h.delivered_sum} before={p?.delivered_sum} format={compact} hint={`${num(h.delivered)} доставлено или выдано`} />
            <Kpi label="Отменено" value={pct(h.cancel_rate)} now={h.cancel_rate} before={p?.cancel_rate} invert format={pct} hint={`${num(h.cancelled)} заказов на ${money(h.cancelled_sum)} ${cur}${h.open ? ` · ${num(h.open)} ещё в работе` : ""}`} />
            <Kpi label="Средний заказ" value={money(h.avg_order)} unit={cur} now={h.avg_order} before={p?.avg_order} format={money} hint={`медиана ${money(h.median_order)} · топ-10% покупателей дают ${pct(h.top_tenth_share)}`} />
            <Kpi label="Баллов списано" value={num(h.points_total)} hint={`в ${num(h.points_orders)} заказах · ${num(h.points_users)} покупателей`} />
          </section>

          <div className="chart-grid-2">
            <ChartCard title="Заказы по дням" hint="все и отменённые">
              <BarChart
                bars={data.by_day.map((d) => ({ label: shortDate(d.date), value: d.orders, value2: d.cancelled, hint: `${money(d.delivered_sum)} ${cur} выполнено` }))}
                format={num}
                label="заказов"
                label2="отменено"
                height={200}
                labelEvery={5}
              />
            </ChartCard>
            <ChartCard title="Чем кончился заказ" hint="статусы по выгрузке">
              <Donut
                slices={data.by_status.map((s) => ({ label: s.status.toLowerCase(), value: s.orders, tone: OUTCOME_TONE[s.outcome] ?? "muted" }))}
                centerLabel="заказов"
                format={num}
                size={150}
                thickness={16}
              />
            </ChartCard>
          </div>

          <div className="chart-grid-2">
            <ChartCard title="Когда заказывают" hint="заказов по часам, время Душанбе">
              <BarChart bars={data.by_hour.map((n, i) => ({ label: `${i}`, value: n }))} format={num} label="заказов" height={160} labelEvery={3} />
            </ChartCard>
            <ChartCard title="По дням недели" hint="заказов">
              <BarChart bars={data.by_weekday.map((n, i) => ({ label: WEEKDAYS[i] ?? "", value: n }))} format={num} label="заказов" height={160} labelEvery={1} />
            </ChartCard>
          </div>

          <div className="chart-grid-2">
            <ChartCard title="Доставка и самовывоз" hint="кто отменяет чаще">
              <div className="an-table-wrap">
                <table className="an-table an-table--compact">
                  <thead>
                    <tr>
                      <th>Способ</th>
                      <th className="num">Заказов</th>
                      <th className="num">Средний</th>
                      <th className="num">Отменено</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.by_method.map((m) => (
                      <tr key={m.method}>
                        <td>{METHOD_LABEL[m.method] ?? m.method}</td>
                        <td className="num tabular">{num(m.orders)}</td>
                        <td className="num tabular">{money(m.avg)}</td>
                        <td className="num tabular">
                          <Badge tone={m.cancel_rate >= 45 ? "danger" : m.cancel_rate >= 25 ? "warn" : "ok"}>{pct(m.cancel_rate)}</Badge>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {data.by_pickup.length > 0 && (
                <RankedBars
                  rows={data.by_pickup.map((pp) => ({ label: pp.point, value: pp.orders, hint: `отменено ${pct(pp.cancel_rate)}${pp.source_code ? ` · ${pp.source_code}` : ""}` }))}
                  format={num}
                />
              )}
            </ChartCard>
            <ChartCard title="Кто возвращается в том же месяце" hint="покупатели по числу заказов">
              <div className="an-table-wrap">
                <table className="an-table an-table--compact">
                  <thead>
                    <tr>
                      <th>Заказов</th>
                      <th className="num">Покупателей</th>
                      <th className="num">Доля</th>
                      <th className="num">Сумма</th>
                      <th className="num">Доля суммы</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.repeat.map((r) => (
                      <tr key={r.bucket}>
                        <td>{r.bucket}</td>
                        <td className="num tabular">{num(r.customers)}</td>
                        <td className="num tabular an-muted">{pct((r.customers / Math.max(1, h.customers)) * 100)}</td>
                        <td className="num tabular">{money(r.sum)}</td>
                        <td className="num tabular an-muted">{pct((r.sum / Math.max(1, h.sum)) * 100)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </ChartCard>
          </div>

          {abc ? (
            <>
              <div className="an-section-head">
                <h2 className="an-h2">Что продавалось</h2>
                <span className="an-muted">ABC-анализ магазина за {monthLabel(data.month)}, сопоставлен с каталогом</span>
              </div>
              <section className="an-tiles stagger">
                <Kpi label="Позиций продано" value={num(abc.skus)} hint={`${pct((abc.matched / Math.max(1, abc.skus)) * 100)} найдено в каталоге`} />
                <Kpi label="Штук" value={num(abc.units)} hint={`${num(abc.lines)} строк заказов · ${(abc.units / Math.max(1, abc.lines)).toFixed(2)} шт на строку`} />
                <Kpi label="Выручка по позициям" value={compact(abc.revenue)} unit={cur} hint="сумма строк ABC" />
                <Kpi label="Продано по одной штуке" value={pct((abc.singletons / Math.max(1, abc.skus)) * 100)} hint="длинный хвост ассортимента" />
              </section>
              <div className="chart-grid-2">
                <ChartCard title="Классы ABC" hint="по накопленной выручке: A до 80%, B до 95%">
                  <Donut
                    slices={[
                      { label: `A · ${num(abc.a)}`, value: abc.a, tone: "brand" },
                      { label: `B · ${num(abc.b)}`, value: abc.b, tone: "ink" },
                      { label: `C · ${num(abc.c)}`, value: abc.c, tone: "muted" },
                    ]}
                    centerLabel="позиций"
                    format={num}
                    size={150}
                    thickness={16}
                  />
                </ChartCard>
                <ChartCard title="Бренды" hint={`по выручке, ${cur}`}>
                  <RankedBars rows={abc.brands.map((b) => ({ label: b.brand, value: b.revenue, hint: `${num(b.units)} шт · ${num(b.skus)} поз.` }))} format={compact} />
                </ChartCard>
              </div>
              <section>
                <div className="an-section-head">
                  <h2 className="an-h2">Лучшие позиции</h2>
                  <span className="an-muted">по выручке за месяц</span>
                </div>
                <div className="an-table-wrap">
                  <table className="an-table an-table--compact">
                    <thead>
                      <tr>
                        <th>Товар</th>
                        <th>Бренд</th>
                        <th>Класс</th>
                        <th className="num">Штук</th>
                        <th className="num">Выручка</th>
                        <th className="num">Заказов</th>
                      </tr>
                    </thead>
                    <tbody>
                      {abc.top.slice(0, 30).map((s) => (
                        <tr key={s.name}>
                          <td>
                            <span className="user-cell">
                              <Thumb src={s.image_url} seed={s.product_id ?? s.name.length} size={32} />
                              <span className="user-cell-text">
                                <span>{s.name}</span>
                                {!s.ext_id && <span className="an-muted">нет в каталоге</span>}
                              </span>
                            </span>
                          </td>
                          <td>{s.brand}</td>
                          <td>
                            <Badge tone={s.class === "A" ? "accent" : "neutral"}>{s.class}</Badge>
                          </td>
                          <td className="num tabular">{num(s.units)}</td>
                          <td className="num tabular">{money(s.revenue)}</td>
                          <td className="num tabular an-muted">{num(s.orders)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            </>
          ) : (
            <SkeletonTable rows={0} cols={0} />
          )}
        </>
      )}
    </div>
  );
}

function monthLabel(m: string): string {
  const d = new Date(`${m}-01T12:00:00`);
  return Number.isNaN(d.getTime()) ? m : d.toLocaleDateString("ru-RU", { month: "long", year: "numeric" });
}
