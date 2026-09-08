"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Digest, DigestRange, DecisionRow } from "@/lib/types";
import { compact, dateTime, money, num, numDate, shortDate } from "@/lib/format";
import { EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { BarChart, ChartCard, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { useSeries } from "@/components/charts/useSeries";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";
import { DownloadIcon, ReportIcon, SyncIcon } from "@/components/icons";

/**
 * The daily report, on screen, on paper and in a spreadsheet.
 *
 * One toolbar decides what is shown: a day, or a span of days. The report
 * itself is a document — a heading, a paragraph the agent wrote, the figures
 * behind it, and the tables — so it reads the same on the screen, in print
 * and in the workbook the export builds from the same facts. "PDF" is the
 * browser's own print: one layout, one set of numbers.
 */
export default function Reports() {
  const [digests, setDigests] = useState<Digest[]>([]);
  const [current, setCurrent] = useState<Digest | null>(null);
  const [decisions, setDecisions] = useState<DecisionRow[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [building, setBuilding] = useState(false);
  const { series } = useSeries(90);

  const [mode, setMode] = useState<"day" | "range">("day");
  const [range, setRange] = useState<DigestRange | null>(null);
  const [from, setFrom] = useState(() => iso(addDays(new Date(), -29)));
  const [to, setTo] = useState(() => iso(addDays(new Date(), -1)));

  const [kindFilter, setKindFilter] = useState<string>("all");
  const [shown, setShown] = useState(30);

  useEffect(() => {
    Promise.all([api.digests(), api.decisions(200)])
      .then(([d, dec]) => {
        setDigests(d.digests);
        setCurrent(d.digests[0] ?? null);
        setDecisions(dec.decisions);
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setLoading(false));
  }, []);

  const buildYesterday = () => openDay(iso(addDays(new Date(), -1)));

  const openDay = async (date: string) => {
    if (!date) return;
    const known = digests.find((d) => d.date === date);
    if (known) {
      setMode("day");
      setCurrent(known);
      return;
    }
    setBuilding(true);
    setError("");
    try {
      const built = await api.digest(date);
      setMode("day");
      setCurrent(built);
      setDigests((prev) => [built, ...prev.filter((x) => x.date !== built.date)].sort((a, b) => b.date.localeCompare(a.date)));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBuilding(false);
    }
  };

  const openRange = async (a: string, b: string) => {
    setBuilding(true);
    setError("");
    try {
      const got = await api.digestRange(a, b);
      setRange(got);
      setMode("range");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBuilding(false);
    }
  };

  const preset = (days: number) => {
    const b = iso(addDays(new Date(), -1));
    const a = iso(addDays(new Date(), -days));
    setFrom(a);
    setTo(b);
    void openRange(a, b);
  };

  const thisMonth = () => {
    const now = new Date();
    const a = iso(new Date(now.getFullYear(), now.getMonth(), 1));
    const b = iso(now);
    setFrom(a);
    setTo(b);
    void openRange(a, b);
  };

  const fmt = (v: unknown) => (typeof v === "number" ? money(v) : "—");
  const f = (current?.facts ?? {}) as Record<string, any>;
  const currency = (f.currency as string | undefined) ?? series?.currency ?? "";

  const kinds = useMemo(() => {
    const set = new Map<string, number>();
    for (const d of decisions) set.set(d.kind, (set.get(d.kind) ?? 0) + 1);
    return [...set.entries()].sort((a, b) => b[1] - a[1]);
  }, [decisions]);
  const journal = decisions.filter((d) => kindFilter === "all" || d.kind === kindFilter);

  const exportMeta = (): WorkbookMeta => ({
    title: mode === "range" && range ? "Отчёт за период" : `Отчёт за ${current ? numDate(current.date) : "день"}`,
    subtitle: "утренний отчёт закупочного автопилота",
    period: mode === "range" && range ? `${numDate(range.from)} — ${numDate(range.to)}` : current ? numDate(current.date) : undefined,
    facts:
      mode === "range" && range
        ? [
            { label: `Заказано, ${currency}`, value: range.summary.orders.total, format: "money" },
            { label: "Заявок", value: range.summary.orders.count, format: "int" },
            { label: "Позиций", value: range.summary.orders.lines, format: "int" },
            { label: "Ожидаемая прибыль", value: range.summary.orders.expected_profit, format: "money" },
            { label: "Дней с отчётом", value: range.summary.days_in_span - range.summary.days_missing, format: "int" },
          ]
        : current
          ? [
              { label: `Заказано, ${currency}`, value: Number(f.orders?.total ?? 0), format: "money" },
              { label: "Заявок", value: Number(f.orders?.count ?? 0), format: "int" },
              { label: "Позиций", value: Number(f.orders?.lines ?? 0), format: "int" },
              { label: "Ожидаемая прибыль", value: Number(f.orders?.expected_profit ?? 0), format: "money" },
              { label: "Бюджет свободно", value: Number(f.budget?.remaining ?? 0), format: "money" },
              { label: "Бюджет всего", value: Number(f.budget?.total ?? 0), format: "money" },
              { label: "Горит по сроку, позиций", value: ((f.expiring as any[]) ?? []).length, format: "int" },
            ]
          : [],
    notes: [
      ...(f.mode === "shadow" ? ["Теневой режим: решения на бумаге, поставщикам ничего не ушло."] : []),
      ...(current?.narrative && mode === "day" ? [current.narrative] : []),
    ],
  });

  const exportSheets = (): Sheet[] => {
    const sheets: Sheet[] = [];
    if (mode === "range" && range) {
      const s = range.summary;
      sheets.push({
        name: "По дням",
        note: "заявки по каждому дню периода",
        columns: [
          { key: "date", header: "День", format: "date" },
          { key: "count", header: "Заявок", format: "int" },
          { key: "lines", header: "Позиций", format: "int" },
          { key: "total", header: `Сумма, ${currency}`, format: "money" },
          { key: "expected_profit", header: "Ожидаемая прибыль", format: "money" },
          { key: "narrative", header: "Коротко" },
        ],
        rows: range.days.map((d) => {
          const o = (d.facts?.orders ?? {}) as Record<string, number>;
          return { date: d.date, count: o.count ?? 0, lines: o.lines ?? 0, total: o.total ?? 0, expected_profit: o.expected_profit ?? 0, narrative: d.narrative };
        }),
        totals: ["count", "lines", "total", "expected_profit"],
      });
      sheets.push({
        name: "По поставщикам",
        columns: [
          { key: "name", header: "Поставщик" },
          { key: "total", header: `Сумма, ${currency}`, format: "money" },
          { key: "lines", header: "Позиций", format: "int" },
        ],
        rows: s.orders.by_supplier,
        totals: ["total", "lines"],
      });
      sheets.push({
        name: "Не заказано",
        note: "позиции, остановленные правилом, за весь период",
        columns: [
          { key: "reason", header: "Причина" },
          { key: "rule", header: "Правило" },
          { key: "count", header: "Раз", format: "int" },
        ],
        rows: s.held.map((h) => ({ reason: heldLabel(h.rule, h.human), rule: h.rule, count: h.count })),
        totals: ["count"],
      });
    } else if (current) {
      sheets.push({
        name: "По поставщикам",
        columns: [
          { key: "name", header: "Поставщик" },
          { key: "total", header: `Сумма, ${currency}`, format: "money" },
          { key: "lines", header: "Позиций", format: "int" },
        ],
        rows: ((f.orders?.by_supplier as any[]) ?? []).map((s) => ({ name: s.name, total: Number(s.total ?? 0), lines: Number(s.lines ?? 0) })),
        totals: ["total", "lines"],
      });
      sheets.push({
        name: "Не заказано",
        note: "что остановило правило и сколько раз",
        columns: [
          { key: "reason", header: "Причина" },
          { key: "rule", header: "Правило" },
          { key: "count", header: "Позиций", format: "int" },
        ],
        rows: ((f.held as any[]) ?? []).map((h) => ({ reason: heldLabel(h.rule, h.human), rule: h.rule, count: Number(h.count ?? 0) })),
        totals: ["count"],
      });
      sheets.push({
        name: "Горит по сроку",
        columns: [
          { key: "product", header: "Товар" },
          { key: "qty", header: "Шт", format: "int" },
          { key: "days", header: "Дней до срока", format: "int" },
          { key: "value", header: `Сумма, ${currency}`, format: "money" },
        ],
        rows: ((f.expiring as any[]) ?? []).map((e) => ({ product: e.product, qty: e.qty, days: e.days, value: e.value })),
        totals: ["qty", "value"],
      });
      sheets.push({
        name: "Бюджет",
        columns: [
          { key: "k", header: "Показатель" },
          { key: "v", header: `Значение, ${currency}`, format: "money" },
        ],
        rows: [
          { k: "Всего на месяц", v: Number(f.budget?.total ?? 0) },
          { k: "Использовано", v: Number(f.budget?.committed ?? Number(f.budget?.total ?? 0) - Number(f.budget?.remaining ?? 0)) },
          { k: "Свободно", v: Number(f.budget?.remaining ?? 0) },
        ],
      });
      sheets.push({
        name: "Предложения",
        columns: [
          { key: "title", header: "Предложение" },
          { key: "detail", header: "Подробности" },
        ],
        rows: current.ideas ?? [],
      });
    }
    sheets.push({
      name: "Журнал решений",
      note: kindFilter === "all" ? "все записи" : `только «${KIND[kindFilter] ?? kindFilter}»`,
      columns: [
        { key: "at", header: "Когда", format: "datetime" },
        { key: "kind", header: "Что" },
        { key: "actor", header: "Кто" },
        { key: "rule", header: "Правило" },
        { key: "summary", header: "Подробности" },
      ],
      rows: journal.map((d) => ({ at: d.at, kind: KIND[d.kind] ?? d.kind, actor: d.actor === "autopilot" ? "агент" : d.actor, rule: d.rule ?? "", summary: d.summary })),
    });
    if (series) {
      sheets.push({
        name: "Заявки за 90 дней",
        columns: [
          { key: "date", header: "Дата", format: "date" },
          { key: "count", header: "Заявок", format: "int" },
          { key: "total", header: `Сумма, ${series.currency}`, format: "money" },
        ],
        rows: series.orders_by_day,
        totals: ["count", "total"],
      });
    }
    return sheets;
  };

  return (
    <div className="an an-print page-in">
      <header className="admin-head no-print">
        <div>
          <h1>Отчёты</h1>
          <p>Утренний отчёт автопилота: что заказано, что удержано и почему. За день или за период.</p>
        </div>
        <div className="admin-head-actions">
          <button type="button" className="btn btn-secondary btn-sm" onClick={buildYesterday} disabled={building}>
            <SyncIcon />
            {building ? "Собираю…" : "Собрать за вчера"}
          </button>
          <ExportButton name="отчёт" sheets={exportSheets} meta={exportMeta} disabled={!current && !range} />
          <button type="button" className="btn btn-primary btn-sm" onClick={() => window.print()}>
            <DownloadIcon />
            Печать / PDF
          </button>
        </div>
      </header>

      <section className="rep-toolbar no-print" aria-label="За какой период">
        <div className="segmented rep-mode" role="tablist" aria-label="Режим">
          <button type="button" role="tab" aria-selected={mode === "day"} aria-pressed={mode === "day"} onClick={() => setMode("day")}>
            День
          </button>
          <button type="button" role="tab" aria-selected={mode === "range"} aria-pressed={mode === "range"} onClick={() => setMode("range")}>
            Период
          </button>
        </div>

        {mode === "day" ? (
          <div className="rep-days">
            <div className="rep-strip" role="listbox" aria-label="Готовые отчёты">
              {digests.slice(0, 14).map((d) => (
                <button
                  key={d.date}
                  type="button"
                  role="option"
                  aria-selected={current?.date === d.date}
                  className={current?.date === d.date ? "rep-day active" : "rep-day"}
                  onClick={() => {
                    setMode("day");
                    setCurrent(d);
                  }}
                >
                  <span className="rep-day-wd">{weekday(d.date)}</span>
                  <span className="rep-day-num">{new Date(`${d.date}T12:00:00`).getDate()}</span>
                  <span className="rep-day-mon">{monthShort(d.date)}</span>
                </button>
              ))}
            </div>
            <label className="an-field">
              <span className="label">Другой день</span>
              <input
                type="date"
                className="an-date"
                max={iso(new Date())}
                onChange={(e) => void openDay(e.target.value)}
                disabled={building}
                aria-label="Показать отчёт за выбранный день"
              />
            </label>
          </div>
        ) : (
          <div className="rep-range">
            <div className="an-filters">
              <button type="button" className="an-chip" disabled={building} onClick={() => preset(7)}>
                7 дней
              </button>
              <button type="button" className="an-chip" disabled={building} onClick={() => preset(30)}>
                30 дней
              </button>
              <button type="button" className="an-chip" disabled={building} onClick={thisMonth}>
                Этот месяц
              </button>
            </div>
            <label className="an-field">
              <span className="label">С</span>
              <input type="date" className="an-date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} disabled={building} />
            </label>
            <label className="an-field">
              <span className="label">По</span>
              <input type="date" className="an-date" value={to} min={from} max={iso(new Date())} onChange={(e) => setTo(e.target.value)} disabled={building} />
            </label>
            <button type="button" className="btn btn-primary" disabled={building || !from || !to} onClick={() => void openRange(from, to)}>
              {building ? "Считаю…" : "Показать"}
            </button>
          </div>
        )}
      </section>

      {error && <EmptyState title="Не удалось загрузить" description={error} />}

      {loading ? (
        <>
          <SkeletonTiles />
          <SkeletonChart />
        </>
      ) : mode === "range" ? (
        range ? (
          <PeriodReport range={range} onOpenDay={openDay} />
        ) : (
          <EmptyState title="Выберите период" description="Нажмите один из пресетов или задайте даты и «Показать»." />
        )
      ) : !current ? (
        <EmptyState
          title="Отчётов пока нет"
          description="Первый соберётся утром. Или нажмите «Собрать за вчера» — он посчитается сразу."
          action={
            <button type="button" className="btn btn-primary" onClick={buildYesterday} disabled={building}>
              Собрать за вчера
            </button>
          }
        />
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Заказано" value={compact(Number(f.orders?.total ?? 0))} unit={currency} hint={`${num(f.orders?.count ?? 0)} заявок, ${num(f.orders?.lines ?? 0)} позиций`} />
            <Kpi label="Ожидаемая прибыль" value={compact(Number(f.orders?.expected_profit ?? 0))} unit={currency} hint="розница минус закупка" />
            <Kpi
              label="Бюджет свободно"
              value={compact(Number(f.budget?.remaining ?? 0))}
              unit={currency}
              hint={`из ${money(Number(f.budget?.total ?? 0))} · использовано ${typeof f.budget?.pct_used === "number" ? f.budget.pct_used.toFixed(0) : 0}%`}
            />
            <Kpi label="Горит по сроку" value={num(((f.expiring as any[]) ?? []).length)} hint="позиций в отчёте" />
          </section>

          <article className="an-report">
            <header className="an-report-head">
              <span className="rep-kicker">
                <ReportIcon /> Утренний отчёт
              </span>
              <h2>{new Date(`${current.date}T12:00:00`).toLocaleDateString("ru-RU", { weekday: "long", day: "numeric", month: "long", year: "numeric" })}</h2>
              {f.mode === "shadow" && <p className="an-note">Теневой режим: всё ниже — решения на бумаге, поставщикам ничего не ушло.</p>}
            </header>

            {current.narrative && <p className="an-narrative">{current.narrative}</p>}

            <div className="chart-grid-2">
              {((f.orders?.by_supplier as any[]) ?? []).length > 0 && (
                <ChartCard title="Заявки по поставщикам" hint={currency}>
                  <RankedBars rows={(f.orders.by_supplier as any[]).map((s) => ({ label: s.name, value: Number(s.total ?? 0), hint: `${s.lines} поз.` }))} format={compact} />
                </ChartCard>
              )}
              {((f.held as any[]) ?? []).length > 0 && (
                <ChartCard title="Что не заказано и почему" hint="позиций, остановленных правилом">
                  <RankedBars rows={(f.held as any[]).map((h) => ({ label: heldLabel(h.rule, h.human), value: Number(h.count ?? 0) }))} format={num} />
                </ChartCard>
              )}
            </div>

            {((f.expiring as any[]) ?? []).length > 0 && (
              <section>
                <h3 className="label">Горит по сроку</h3>
                <div className="an-table-wrap">
                  <table className="an-table an-table--compact">
                    <thead>
                      <tr>
                        <th>Товар</th>
                        <th className="num">Шт</th>
                        <th className="num">Дней</th>
                        <th className="num">Сумма</th>
                      </tr>
                    </thead>
                    <tbody>
                      {(f.expiring as any[]).map((e) => (
                        <tr key={e.product}>
                          <td>{e.product}</td>
                          <td className="num tabular">{e.qty}</td>
                          <td className="num tabular">{e.days}</td>
                          <td className="num tabular">{fmt(e.value)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            )}

            {current.ideas?.length > 0 && (
              <section>
                <h3 className="label">Предложения</h3>
                <div className="rep-ideas">
                  {current.ideas.map((i) => (
                    <article key={i.title} className="an-idea">
                      <h4>{i.title}</h4>
                      <p>{i.detail}</p>
                    </article>
                  ))}
                </div>
              </section>
            )}
          </article>
        </>
      )}

      {series && (
        <ChartCard title="Заявки за 90 дней" hint={`сумма по дням, ${series.currency}`} className="no-print">
          <BarChart bars={series.orders_by_day.map((d) => ({ label: shortDate(d.date), value: d.total, hint: `${num(d.count)} заявок` }))} format={compact} label={series.currency} height={160} />
        </ChartCard>
      )}

      {loading ? (
        <SkeletonTable rows={5} cols={4} />
      ) : (
        decisions.length > 0 && (
          <section className="an-journal">
            <div className="an-section-head">
              <h2 className="an-h2">Журнал решений</h2>
              <span className="an-muted">каждое автономное действие, только запись — без правки</span>
            </div>
            <Explain title="Что здесь записано">
              Каждое автономное действие агента — заявка, удержание, остановка, пересчёт прогноза —
              попадает сюда в момент, когда происходит. Записи не редактируются.
            </Explain>
            <div className="an-filters no-print">
              <button type="button" className={kindFilter === "all" ? "an-chip active" : "an-chip"} onClick={() => setKindFilter("all")}>
                Все · {decisions.length}
              </button>
              {kinds.map(([k, n]) => (
                <button key={k} type="button" className={kindFilter === k ? "an-chip active" : "an-chip"} onClick={() => setKindFilter(k)}>
                  {KIND[k] ?? k} · {n}
                </button>
              ))}
            </div>
            <div className="an-table-wrap">
              <table className="an-table an-table--compact">
                <thead>
                  <tr>
                    <th>Когда</th>
                    <th>Что</th>
                    <th>Кто</th>
                    <th>Подробности</th>
                  </tr>
                </thead>
                <tbody>
                  {journal.slice(0, shown).map((d, i) => (
                    <tr key={`${d.at}-${i}`}>
                      <td className="an-muted tabular rep-when">{dateTime(d.at)}</td>
                      <td>
                        <span className={`rep-kind rep-kind--${d.kind}`}>{KIND[d.kind] ?? d.kind}</span>
                      </td>
                      <td className="an-muted">{d.actor === "autopilot" ? "агент" : d.actor}</td>
                      <td>{d.summary}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {journal.length > shown && (
              <div className="row no-print">
                <button type="button" className="an-chip" onClick={() => setShown((n) => n + 30)}>
                  Показать ещё · осталось {journal.length - shown}
                </button>
              </div>
            )}
          </section>
        )
      )}
    </div>
  );
}

const HELD: Record<string, string> = {
  hold: "удержано, причина не записана",
  shadow_mode: "теневой режим — заявки готовились, но не уходили",
  supplier_min_order: "не набрали минимальный заказ поставщика",
  monthly_budget: "упёрлись в месячный бюджет",
  max_order_amount: "заявка больше потолка на один заказ",
  min_margin: "маржа ниже порога — заказывать невыгодно",
  max_cover: "запаса и так хватает надолго",
  min_history: "мало истории продаж, прогнозу пока нельзя доверять",
  min_shelf_life: "остаточный срок годности слишком мал",
  no_supplier: "нет поставщика с закупочной ценой",
  stoplist_type: "категория в стоп-листе",
  stoplist_brand: "бренд в стоп-листе",
  not_needed: "запаса достаточно",
};

function heldLabel(rule: string, human?: string): string {
  return HELD[rule] ?? (human && human !== rule ? human : rule);
}

const KIND: Record<string, string> = {
  send: "заявка",
  hold: "удержано",
  brake: "остановка",
  forecast: "прогноз",
  policy_change: "изменена политика",
  alert: "уведомление",
  markdown: "уценка",
};

function iso(d: Date): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function addDays(d: Date, days: number): Date {
  const out = new Date(d);
  out.setDate(out.getDate() + days);
  return out;
}

function weekday(date: string): string {
  return new Date(`${date}T12:00:00`).toLocaleDateString("ru-RU", { weekday: "short" });
}

function monthShort(date: string): string {
  return new Date(`${date}T12:00:00`).toLocaleDateString("ru-RU", { month: "short" }).replace(".", "");
}

/**
 * A span of days, summarised. Flows are summed, levels are read off the last
 * day covered, and the heading says which day.
 */
function PeriodReport({ range, onOpenDay }: { range: DigestRange; onOpenDay: (date: string) => void }) {
  const s = range.summary;
  const covered = s.days_in_span - s.days_missing;
  const currency = (s.currency as string | undefined) ?? "";

  return (
    <article className="an-report page-in">
      <header className="an-report-head">
        <span className="rep-kicker">
          <ReportIcon /> Отчёт за период
        </span>
        <h2>
          {shortDate(range.from)} — {shortDate(range.to)}
        </h2>
        <p className="an-muted">
          {covered} из {s.days_in_span} дней с отчётом
          {s.days_missing > 0 && <> · за {s.days_missing} дн. отчёта нет, в суммы они не вошли</>}
        </p>
      </header>

      {covered === 0 ? (
        <EmptyState title="За этот период отчётов нет" description="Отчёты собираются по дням. Выберите день — он посчитается сразу." />
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Заказано за период" value={compact(s.orders.total)} unit={currency} hint={`${num(s.orders.count)} заявок, ${num(s.orders.lines)} позиций`} />
            <Kpi label="Ожидаемая прибыль" value={compact(s.orders.expected_profit)} unit={currency} hint="сумма по дням" />
            <Kpi
              label={`Бюджет на ${s.level_as_of ? shortDate(s.level_as_of) : "конец периода"}`}
              value={compact(Number(s.budget?.remaining ?? 0))}
              unit={currency}
              hint={`свободно из ${money(Number(s.budget?.total ?? 0))} — остаток на день, не сумма`}
            />
          </section>

          <div className="chart-grid-2">
            <ChartCard title="Заявки по дням" hint={currency}>
              <BarChart
                bars={[...range.days].reverse().map((d) => {
                  const o = (d.facts?.orders ?? {}) as Record<string, number>;
                  return { label: shortDate(d.date), value: o.total ?? 0, hint: `${o.count ?? 0} заявок` };
                })}
                format={compact}
                label={currency}
                height={200}
              />
            </ChartCard>
            {s.orders.by_supplier.length > 0 && (
              <ChartCard title="По поставщикам" hint={currency}>
                <RankedBars rows={s.orders.by_supplier.map((sup) => ({ label: sup.name, value: sup.total, hint: `${sup.lines} поз.` }))} format={compact} />
              </ChartCard>
            )}
          </div>

          {s.held.length > 0 && (
            <ChartCard title="Что не заказано и почему — за весь период" hint="позиций">
              <RankedBars rows={s.held.map((h) => ({ label: heldLabel(h.rule, h.human), value: h.count }))} format={num} />
            </ChartCard>
          )}

          <section>
            <h3 className="label">По дням</h3>
            <div className="an-table-wrap">
              <table className="an-table an-table--compact an-table--rows">
                <thead>
                  <tr>
                    <th>День</th>
                    <th className="num">Заявок</th>
                    <th className="num">Позиций</th>
                    <th className="num">Сумма</th>
                    <th>Коротко</th>
                  </tr>
                </thead>
                <tbody>
                  {range.days.map((d) => {
                    const o = (d.facts?.orders ?? {}) as Record<string, number>;
                    return (
                      <tr key={d.date} onClick={() => onOpenDay(d.date)} title="Открыть отчёт за этот день">
                        <td className="tabular">{numDate(d.date)}</td>
                        <td className="num tabular">{o.count ?? 0}</td>
                        <td className="num tabular">{o.lines ?? 0}</td>
                        <td className="num tabular">{money(o.total ?? 0)}</td>
                        <td className="an-muted">{d.narrative}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}
    </article>
  );
}
