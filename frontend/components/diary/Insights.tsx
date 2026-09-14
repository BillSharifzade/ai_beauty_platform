"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Challenge, Correlation, GlossaryItem, RoutineCost, TimelineItem } from "@/lib/types";
import { Button, Skeleton } from "@/components/ui";
import { Thumb } from "@/components/Thumb";
import { plural } from "@/lib/format";

/* ---- Correlations: «после тренировки краснеет?» --------------------------- */

export function CorrelationsPanel() {
  const [items, setItems] = useState<Correlation[] | null>(null);
  useEffect(() => {
    api.correlations().then(setItems).catch(() => setItems([]));
  }, []);
  if (items === null) return <div className="card ins"><Skeleton height="6rem" /></div>;
  const shown = items.filter((c) => c.n_with >= 2).slice(0, 8);
  return (
    <div className="card ins">
      <p className="muted text-sm">
        День с отметкой против дня без неё — что кожа показала назавтра. Это ваши записи, не вывод врача; чем меньше замеров, тем честнее оговорка.
      </p>
      {shown.length === 0 ? (
        <p className="faint text-sm">Пока мало дней с отметками «что было» — отмечайте тренировку, солнце, сон, и связи появятся.</p>
      ) : (
        <ul className="ins-list">
          {shown.map((c) => (
            <li className="ins-row" key={c.flag + c.axis}>
              <span className="ins-row-main">
                <strong>{c.label}</strong>
                <span className="muted text-sm"> → {c.axis_ru} назавтра</span>
              </span>
              <span className={`ins-delta ${c.n_with >= 5 && Math.abs(c.delta) >= 0.5 ? (c.delta > 0 ? "ins-delta--up" : "ins-delta--down") : ""}`}>
                {c.delta > 0 ? "+" : ""}
                {c.delta.toFixed(1)}
              </span>
              <span className="faint text-xs ins-row-note">
                {c.with.toFixed(1)} против {c.without.toFixed(1)} · {c.honest}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/* ---- Cost of the routine a month ---------------------------------------- */

export function CostPanel() {
  const [cost, setCost] = useState<RoutineCost | null>(null);
  useEffect(() => {
    api.routineCost().then(setCost).catch(() => setCost({ steps: [], monthly: 0, possible_saving: 0 }));
  }, []);
  if (cost === null) return <div className="card ins"><Skeleton height="6rem" /></div>;
  return (
    <div className="card ins">
      <div className="ins-head">
        <span className="ins-big">{Math.round(cost.monthly)} <small>с. в месяц</small></span>
        {cost.possible_saving > 0 && <span className="ins-save">можно дешевле на {Math.round(cost.possible_saving)} с.</span>}
      </div>
      {cost.steps.length === 0 ? (
        <p className="faint text-sm">В плане пока нет средств с полки.</p>
      ) : (
        <ul className="ins-list">
          {cost.steps.map((s) => (
            <li className="ins-row ins-row--cost" key={`${s.time_of_day}-${s.step_no}`}>
              <span className="ins-row-main">
                <strong>{s.name}</strong>
                <span className="muted text-sm"> · {s.kind}, {s.time_of_day === "morning" ? "утро" : "вечер"}</span>
              </span>
              <span className="ins-num">
                {Math.round(s.monthly)} с./мес
                <small className="faint">
                  {s.price} с. на {s.days_supply > 0 ? `${s.days_supply} дн.` : "≈60 дн. (оценка)"}
                </small>
              </span>
              {s.cheaper && (
                <span className="ins-cheaper">
                  дешевле в этом шаге: <strong>{s.cheaper.name}</strong> — {Math.round(s.cheaper.monthly)} с./мес
                  <span className="faint text-xs"> · {s.cheaper.note}</span>
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/* ---- Glossary: the actives in your words -------------------------------- */

export function GlossaryPanel() {
  const [items, setItems] = useState<GlossaryItem[] | null>(null);
  useEffect(() => {
    api.glossary().then(setItems).catch(() => setItems([]));
  }, []);
  if (items === null) return <div className="card ins"><Skeleton height="6rem" /></div>;
  if (items.length === 0) return <div className="card ins"><p className="faint text-sm">У средств в плане активы пока не записаны.</p></div>;
  return (
    <div className="card ins">
      <ul className="ins-list">
        {items.map((g) => (
          <li className="ins-row ins-row--gloss" key={g.inci}>
            <span className="ins-row-main">
              <strong>{g.name}</strong>
              {g.strong && <span className="badge badge-warn" style={{ marginLeft: 6 }}>сильный</span>}
              <span className="faint text-xs"> · {g.inci}</span>
            </span>
            <span className="text-sm">{g.why}</span>
            {g.how && <span className="muted text-xs">{g.how}</span>}
            {g.conflicts && g.conflicts.length > 0 && <span className="faint text-xs">не в один приём с: {g.conflicts.join(", ")}</span>}
            <span className="faint text-xs">в вашем плане: {g.in.join(", ")}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/* ---- Timeline: every jar and when it turns ------------------------------ */

export function TimelinePanel() {
  const [items, setItems] = useState<TimelineItem[] | null>(null);
  useEffect(() => {
    api.timeline().then(setItems).catch(() => setItems([]));
  }, []);
  if (items === null) return <div className="card ins"><Skeleton height="6rem" /></div>;
  if (items.length === 0) return <div className="card ins"><p className="faint text-sm">По чекам пока нечего отслеживать — сроки появятся после покупок.</p></div>;
  const span = Math.max(30, ...items.map((i) => Math.max(0, i.days_left)));
  return (
    <div className="card ins">
      <p className="muted text-sm">Когда по расчёту закончится или испортится каждое средство. Полоса — сколько осталось из {span} дней.</p>
      <ul className="tl">
        {items.map((it) => {
          const left = Math.max(0, Math.min(1, it.days_left / span));
          const tone = it.days_left < 0 ? "tl-bar--over" : it.days_left <= 7 ? "tl-bar--soon" : "";
          return (
            <li className="tl-row" key={it.id}>
              <Thumb src={it.image_url} seed={it.product_id} size={36} />
              <span className="tl-text">
                <strong>{it.name}</strong>
                <span className="faint text-xs">
                  куплено {new Date(it.bought_at).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })} · закончится {new Date(it.ends_on).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })} · хранится до {new Date(it.expires_on).toLocaleDateString("ru-RU", { day: "numeric", month: "short", year: "2-digit" })}
                </span>
                <span className={`tl-bar ${tone}`}><i style={{ width: `${left * 100}%` }} /></span>
              </span>
              <span className={`tl-days ${tone}`}>{it.days_left < 0 ? "вышел" : `${it.days_left} дн.`}</span>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/* ---- Challenges: a streak for points ------------------------------------ */

export function ChallengesPanel() {
  const [items, setItems] = useState<Challenge[] | null>(null);
  useEffect(() => {
    api.challenges().then(setItems).catch(() => setItems([]));
  }, []);
  if (items === null) return <div className="card ins"><Skeleton height="6rem" /></div>;
  if (items.length === 0) return <div className="card ins"><p className="faint text-sm">Открытых челленджей сейчас нет.</p></div>;
  return (
    <div className="ch-grid">
      {items.map((c) => {
        const pct = Math.min(100, Math.round((c.progress / c.target) * 100));
        return (
          <div className={`card ch ${c.completed ? "ch--done" : ""}`} key={c.id}>
            <div className="ch-head">
              <strong>{c.title}</strong>
              <span className="ch-points">+{c.points} {plural(c.points, "балл", "балла", "баллов")}</span>
            </div>
            <p className="muted text-sm">{c.text}</p>
            {c.joined ? (
              <>
                <span className="ch-track"><i style={{ width: `${pct}%` }} /></span>
                <span className="faint text-xs">
                  {c.completed ? (c.awarded ? "готово — баллы начислены" : "готово") : `${c.progress} из ${c.target} · до ${new Date(c.ends_on).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })}`}
                </span>
              </>
            ) : (
              <Button size="sm" variant="secondary" onClick={() => void api.joinChallenge(c.id).then(setItems)}>
                Участвую
              </Button>
            )}
          </div>
        );
      })}
    </div>
  );
}
