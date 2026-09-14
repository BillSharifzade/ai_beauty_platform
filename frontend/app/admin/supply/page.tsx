"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { ElasticityRow, LeadTime } from "@/lib/types";
import { Badge, Button, EmptyState, SkeletonChart, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { Explain } from "@/components/Explain";
import { ExportButton } from "@/components/ExportButton";
import { BarChart, ChartCard, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { num, plural } from "@/lib/format";

type Supply = { lead_times: LeadTime[]; elasticity: ElasticityRow[] };

/** Поставки: сроки по факту приёмок и эластичность цены по истории уценок. */
export default function SupplyPage() {
  const [data, setData] = useState<Supply | null>(null);
  const [error, setError] = useState("");
  const [applied, setApplied] = useState("");
  const [busy, setBusy] = useState(false);
  const load = () => api.supply().then(setData).catch((e: Error) => setError(e.message));
  useEffect(() => {
    void load();
  }, []);

  const stats = useMemo(() => {
    if (!data) return null;
    const learned = data.lead_times.filter((l) => l.n > 0);
    const avg = (xs: number[]) => (xs.length ? xs.reduce((s, x) => s + x, 0) / xs.length : 0);
    const drift = learned.map((l) => l.learned_days - l.current_days);
    return {
      suppliers: data.lead_times.length,
      learned: learned.length,
      avgLearned: avg(learned.map((l) => l.learned_days)),
      avgDrift: avg(drift),
      avgSpread: avg(learned.map((l) => l.stddev_days)),
      markdowns: data.elasticity.reduce((s, e) => s + e.n, 0),
      bars: data.lead_times
        .slice()
        .sort((a, b) => (b.n > 0 ? b.learned_days : b.current_days) - (a.n > 0 ? a.learned_days : a.current_days))
        .slice(0, 12)
        .map((l) => ({ label: shortName(l.name), value: l.current_days, value2: l.n > 0 ? l.learned_days : undefined, hint: l.n > 0 ? `${l.n} ${plural(l.n, "заявка", "заявки", "заявок")}` : "нет приёмок" })),
      elastic: data.elasticity
        .filter((e) => e.n > 0)
        .sort((a, b) => Math.abs(b.elasticity) - Math.abs(a.elasticity))
        .slice(0, 10)
        .map((e) => ({ label: e.kind || "без вида", value: Math.abs(e.elasticity), hint: `${e.n} ${plural(e.n, "уценка", "уценки", "уценок")}`, tone: (e.elasticity <= -1 ? "brand" : e.elasticity < 0 ? "muted" : "warn") as "brand" | "muted" | "warn" })),
    };
  }, [data]);

  const apply = async () => {
    setBusy(true);
    try {
      const r = await api.applyLeadTimes();
      setApplied(`обновлено поставщиков: ${r.updated}`);
      await load();
    } catch (e) {
      setApplied(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Поставки и цена</h2>
        <span className="an-muted">сроки поставщиков по факту приёмок и как спрос отвечает на скидку</span>
      </div>

      {data === null || stats === null ? (
        <>
          <SkeletonTiles />
          <div className="chart-grid-2"><SkeletonChart height={240} /><SkeletonChart height={240} /></div>
          <SkeletonTable rows={5} />
        </>
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Поставщиков" value={num(stats.suppliers)} hint={`${stats.learned} со сроком по факту`} />
            <Kpi label="Срок по факту" value={stats.learned ? stats.avgLearned.toFixed(1) : "—"} unit="дн" hint={stats.learned ? `${stats.avgDrift >= 0 ? "+" : ""}${stats.avgDrift.toFixed(1)} дн к тому, что введено руками` : "приёмок ещё не было"} />
            <Kpi label="Разброс" value={stats.learned ? `±${stats.avgSpread.toFixed(1)}` : "—"} unit="дн" hint="среднее отклонение по поставщикам" />
            <Kpi label="Уценок с историей" value={num(stats.markdowns)} hint="по ним считается эластичность" />
          </section>

          <div className="chart-grid-2">
            <ChartCard
              title="Сроки поставки"
              hint="дней: введено руками против выученного по приёмкам"
              action={<Button size="sm" variant="secondary" busy={busy} onClick={() => void apply()}>Применить выученные</Button>}
            >
              {stats.bars.length === 0 ? <p className="an-muted">Поставщиков нет.</p> : <BarChart bars={stats.bars} height={230} label="сейчас" label2="по факту" format={(v) => `${v} дн`} />}
              {applied && <p className="an-muted text-sm">{applied}</p>}
            </ChartCard>
            <ChartCard title="Кого двигает скидка" hint="эластичность по видам, по модулю; розовое — скидка работает">
              {stats.elastic.length === 0 ? <p className="an-muted">Уценок с историей продаж пока нет.</p> : <RankedBars rows={stats.elastic} format={(v) => v.toFixed(1)} />}
            </ChartCard>
          </div>

          <div className="chart-grid-2">
            <section className="panel panel--table">
              <table className="table">
                <thead><tr><th>Поставщик</th><th className="num">Сейчас</th><th className="num">По факту</th><th className="num">± дн</th><th className="num">Заявок</th></tr></thead>
                <tbody>
                  {data.lead_times.map((l) => {
                    const drift = l.n > 0 ? l.learned_days - l.current_days : 0;
                    return (
                      <tr key={l.supplier_id}>
                        <td><span className="an-name"><span>{l.name}</span>{l.n >= 3 && <small>срок учится сам</small>}</span></td>
                        <td className="num tabular">{l.current_days} дн</td>
                        <td className="num tabular">{l.n > 0 ? (
                          <>{l.learned_days} дн {Math.abs(drift) >= 2 && <Badge tone={drift > 0 ? "warn" : "ok"}>{drift > 0 ? "+" : ""}{drift}</Badge>}</>
                        ) : <span className="an-muted">—</span>}</td>
                        <td className="num tabular an-muted">{l.n > 0 ? `±${l.stddev_days}` : "—"}</td>
                        <td className="num tabular an-muted">{l.n}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
              <div className="panel-foot">
                <Explain title="Что делает «Применить»">Записывает выученный срок поставщикам с тремя и более принятыми заявками; остальные остаются как введены руками.</Explain>
                <ExportButton name="сроки-поставки" disabled={data.lead_times.length === 0} sheets={() => [{ name: "Сроки", columns: [
                  { key: "name", title: "Поставщик", format: "text" }, { key: "current_days", title: "Сейчас, дн", format: "int" }, { key: "learned_days", title: "По факту, дн", format: "int" },
                  { key: "stddev_days", title: "Разброс, дн", format: "int" }, { key: "n", title: "Заявок", format: "int" },
                ], rows: data.lead_times }]} />
              </div>
            </section>

            <section className="panel panel--table">
              <table className="table">
                <thead><tr><th>Вид</th><th className="num">Уценок</th><th className="num">До, шт/дн</th><th className="num">После</th><th className="num">Эласт.</th></tr></thead>
                <tbody>
                  {data.elasticity.length === 0 ? (
                    <tr><td colSpan={5} className="an-muted">Уценок с историей продаж пока нет.</td></tr>
                  ) : data.elasticity.map((e) => (
                    <tr key={e.kind}>
                      <td><span className="an-name"><span>{e.kind || "без вида"}</span>{e.note && <small>{e.note}</small>}</span></td>
                      <td className="num tabular an-muted">{e.n}</td>
                      <td className="num tabular">{e.units_before_per_day}</td>
                      <td className="num tabular">{e.units_after_per_day}</td>
                      <td className="num tabular">{e.elasticity ? <Badge tone={e.elasticity <= -1 ? "ok" : e.elasticity < 0 ? "neutral" : "warn"}>{e.elasticity}</Badge> : "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div className="panel-foot">
                <Explain title="Как читать">Эластичность −2 значит: скидка 10 % дала +20 % штук. Около нуля — скидка почти не двигает спрос, и её лучше не давать.</Explain>
                <span>14 дней до уценки против 14 после</span>
              </div>
            </section>
          </div>
        </>
      )}
    </div>
  );
}

function shortName(name: string): string {
  const s = name.replace(/^(ООО|ИП|ТОО|ЗАО|ОАО)\s+/i, "").replace(/[«»"]/g, "");
  return s.length > 14 ? s.slice(0, 13) + "…" : s;
}
