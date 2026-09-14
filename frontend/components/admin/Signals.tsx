"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Anomaly } from "@/lib/types";
import { SkeletonTable } from "@/components/ui";

interface Vital {
  metric: string;
  screen: string;
  p75: number;
  n: number;
}

const VITAL_LABEL: Record<string, string> = { lcp: "LCP, мс", fcp: "FCP, мс", cls: "CLS", inp: "INP, мс" };
const GOOD: Record<string, number> = { lcp: 2500, fcp: 1800, cls: 0.1, inp: 200 };

/**
 * Two things the dashboard did not say before: what jumped or fell
 * yesterday, and how fast the app is for real people.
 */
export function Signals() {
  const [anoms, setAnoms] = useState<{ day: string; items: Anomaly[] } | null>(null);
  const [vitals, setVitals] = useState<Vital[] | null>(null);
  useEffect(() => {
    api.anomalies().then(setAnoms).catch(() => setAnoms({ day: "", items: [] }));
    fetch("/api/analytics/vitals", { credentials: "same-origin" })
      .then((r) => r.json())
      .then((d: { items: Vital[] }) => setVitals(d.items ?? []))
      .catch(() => setVitals([]));
  }, []);
  return (
    <div className="prompts-grid">
      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Необычно вчера</h3>
          <span className="panel-hint">{anoms?.day ? `за ${new Date(anoms.day).toLocaleDateString("ru-RU")} · против того же дня недели за 4 недели` : ""}</span>
        </div>
        {anoms === null ? (
          <SkeletonTable rows={3} />
        ) : anoms.items.length === 0 ? (
          <p className="an-muted">Скачков и провалов по видам не было. Утренний Telegram тоже об этом молчит.</p>
        ) : (
          <ol className="prompt-list">
            {anoms.items.map((a) => (
              <li className="prompt-row" key={a.kind}>
                <span className="prompt-rank">{a.direction === "spike" ? "↑" : "↓"}</span>
                <span className="prompt-text">
                  <span>{a.kind}</span>
                  <span className="an-muted text-xs">{a.direction === "spike" ? "скачок" : "провал"} · z = {a.z}</span>
                </span>
                <span className="prompt-num">
                  {a.units}
                  <small>обычно {a.expected}</small>
                </span>
              </li>
            ))}
          </ol>
        )}
      </section>
      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Скорость для людей</h3>
          <span className="panel-hint">Web Vitals, 75-й перцентиль за 7 дней</span>
        </div>
        {vitals === null ? (
          <SkeletonTable rows={3} />
        ) : vitals.length === 0 ? (
          <p className="an-muted">Замеров ещё нет — они приходят с каждым открытием чата и трекера.</p>
        ) : (
          <table className="users-table">
            <thead>
              <tr>
                <th>Метрика</th>
                <th>Экран</th>
                <th className="num">p75</th>
                <th className="num">замеров</th>
              </tr>
            </thead>
            <tbody>
              {vitals.map((v) => {
                const good = GOOD[v.metric] !== undefined && v.p75 <= (GOOD[v.metric] ?? 0);
                return (
                  <tr key={v.metric + v.screen}>
                    <td>{VITAL_LABEL[v.metric] ?? v.metric}</td>
                    <td className="an-muted">{v.screen}</td>
                    <td className="num tabular" style={{ color: good ? "var(--ok)" : "var(--warn)" }}>{v.metric === "cls" ? v.p75.toFixed(3) : Math.round(v.p75)}</td>
                    <td className="num tabular an-muted">{v.n}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}
