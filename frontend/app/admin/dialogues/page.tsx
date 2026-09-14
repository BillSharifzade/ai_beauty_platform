"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Dialogue } from "@/lib/types";
import { Badge, EmptyState, SkeletonTable, SkeletonTiles } from "@/components/ui";
import { ExportButton } from "@/components/ExportButton";
import { Explain } from "@/components/Explain";
import { Kpi } from "@/components/charts/Kpi";
import { num, plural } from "@/lib/format";

type Kind = "refusals" | "dropoffs" | "votes";
const TABS: { key: Kind; label: string; hint: string }[] = [
  { key: "refusals", label: "Отказы", hint: "ассистент ответил «не нашлось»" },
  { key: "dropoffs", label: "Ушли без корзины", hint: "список показан, подтверждения нет" },
  { key: "votes", label: "Оценки", hint: "👍 и 👎 покупателей" },
];

/** Разбор диалогов: где отказал, где ушли, что оценили — и выборка на дообучение. */
export default function DialoguesPage() {
  const [kind, setKind] = useState<Kind>("refusals");
  const [all, setAll] = useState<Record<Kind, Dialogue[]> | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    Promise.all(TABS.map((t) => api.dialogues(t.key).catch(() => [] as Dialogue[])))
      .then(([refusals, dropoffs, votes]) => setAll({ refusals: refusals ?? [], dropoffs: dropoffs ?? [], votes: votes ?? [] }))
      .catch((e: Error) => setError(e.message));
  }, []);

  const items = all?.[kind] ?? null;
  const stats = useMemo(() => {
    if (!all) return null;
    const up = all.votes.filter((v) => v.vote === 1).length;
    const down = all.votes.length - up;
    return { refusals: all.refusals.length, dropoffs: all.dropoffs.length, up, down, share: all.votes.length ? Math.round((up / all.votes.length) * 100) : 0 };
  }, [all]);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Разбор диалогов</h2>
        <span className="an-muted">за 30 дней; выгрузка — это выборка на правку промптов</span>
      </div>

      {stats === null ? <SkeletonTiles /> : (
        <section className="an-tiles stagger">
          <Kpi label="Отказов" value={num(stats.refusals)} hint="честные «не нашлось»: заявки на ассортимент и промахи поиска" />
          <Kpi label="Ушли без корзины" value={num(stats.dropoffs)} hint="план был, список не подтвердили за сутки" />
          <Kpi label="Оценок" value={num(stats.up + stats.down)} hint={`👍 ${stats.up} · 👎 ${stats.down}`} />
          <Kpi label="Довольны" value={stats.up + stats.down ? `${stats.share}%` : "—"} hint="доля 👍 среди оценок" />
        </section>
      )}

      <div className="an-toolbar">
        <div className="segmented" role="tablist">
          {TABS.map((t) => (
            <button key={t.key} type="button" role="tab" aria-selected={kind === t.key} aria-pressed={kind === t.key} onClick={() => setKind(t.key)} title={t.hint}>
              {t.label}{all ? ` · ${all[t.key].length}` : ""}
            </button>
          ))}
        </div>
        <span className="an-toolbar-spacer" />
        <ExportButton name={`диалоги-${kind}`} disabled={!items || items.length === 0} sheets={() => [{ name: "Диалоги", columns: [
          { key: "session_id", title: "Сессия", format: "int" }, { key: "phone", title: "Телефон", format: "text" }, { key: "title", title: "Тема", format: "text" },
          { key: "vote", title: "Оценка", format: "int" }, { key: "note", title: "Комментарий", format: "text" }, { key: "snippet", title: "Фрагмент", format: "text" }, { key: "at", title: "Когда", format: "datetime" },
        ], rows: items ?? [] }]} />
      </div>

      <Explain title="Что здесь">Отказы — честные «не нашлось» (заявки на ассортимент и промахи поиска). «Ушли без корзины» — план был, но список не подтвердили за сутки: место, где ассистент недоубедил. Оценки — что покупатели сами отметили под ответами.</Explain>

      {items === null ? <SkeletonTable rows={8} /> : items.length === 0 ? (
        <EmptyState title="Пусто" description="За период таких диалогов нет." />
      ) : (
        <section className="panel panel--table">
          <table className="table">
            <thead>
              <tr>
                <th>Когда</th>
                <th>Кто</th>
                <th>Тема</th>
                {kind === "votes" && <th>Оценка</th>}
                <th>{kind === "refusals" ? "Что спросили" : kind === "dropoffs" ? "Что предложили" : "Ответ"}</th>
              </tr>
            </thead>
            <tbody>
              {items.map((d) => (
                <tr key={`${d.session_id}-${d.at}`}>
                  <td className="an-muted tabular" style={{ whiteSpace: "nowrap" }}>{d.at ? new Date(d.at).toLocaleString("ru-RU", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : ""}</td>
                  <td><span className="an-who"><i>{initials(d.phone)}</i><span className="tabular">{d.phone}</span></span></td>
                  <td><span className="an-name"><span>{d.title || "Без темы"}</span><small>сессия {d.session_id}</small></span></td>
                  {kind === "votes" && (
                    <td>
                      <Badge tone={d.vote === 1 ? "ok" : "danger"}>{d.vote === 1 ? "👍 полезно" : "👎 не то"}</Badge>
                      {d.note && <span className="an-quote" style={{ marginTop: 4 }}>{d.note}</span>}
                    </td>
                  )}
                  <td><span className="an-quote">{d.snippet}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="panel-foot">
            <span>{num(items.length)} {plural(items.length, "диалог", "диалога", "диалогов")} за 30 дней</span>
            <span>{TABS.find((t) => t.key === kind)?.hint}</span>
          </div>
        </section>
      )}
    </div>
  );
}

function initials(phone: string): string {
  const digits = phone.replace(/\D/g, "");
  return digits.slice(-2) || "··";
}
