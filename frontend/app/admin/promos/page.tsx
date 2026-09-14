"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Promotion } from "@/lib/types";
import { Badge, Button, EmptyState, Field, Select, SkeletonTiles, TextInput } from "@/components/ui";
import { Explain } from "@/components/Explain";
import { Kpi } from "@/components/charts/Kpi";
import { num, numDate, plural } from "@/lib/format";

const STEPS = [
  { value: "", label: "любой шаг" }, { value: "cleanse", label: "очищение" }, { value: "tone", label: "тонизирование" }, { value: "serum", label: "сыворотка" },
  { value: "moisturize", label: "увлажнение" }, { value: "spf", label: "SPF" }, { value: "mask", label: "маска" }, { value: "hair_wash", label: "мытьё волос" }, { value: "body_care", label: "уход за телом" },
];
const SKIN = [
  { value: "", label: "любая кожа" }, { value: "dry", label: "сухая" }, { value: "normal", label: "нормальная" }, { value: "combination", label: "комбинированная" }, { value: "oily", label: "жирная" }, { value: "sensitive", label: "чувствительная" },
];
const KINDS = [{ value: "percent", label: "скидка в процентах" }, { value: "two_for_one", label: "два по цене одного" }];
const STATUS: Record<Promotion["status"], { label: string; tone: "ok" | "neutral" | "warn" }> = {
  active: { label: "идёт", tone: "ok" },
  draft: { label: "черновик", tone: "neutral" },
  ended: { label: "закончилась", tone: "warn" },
};

/** The «кому» half of a promotion, as the form edits it. */
type Segment = { skin_type?: string; days_since_purchase_min?: number; brand_bought?: string };

const blank = (): Partial<Promotion> => ({ title: "", kind: "percent", brand: "", step: "", percent: 20, starts_on: "", ends_on: "", segment: { skin_type: "", days_since_purchase_min: 30, brand_bought: "" } });

/** Конструктор акций, привязанный к залежалому, и push по сегменту. */
export default function PromosPage() {
  const [items, setItems] = useState<Promotion[] | null>(null);
  const [draft, setDraft] = useState<Partial<Promotion>>(blank());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const load = () => api.promotions().then(setItems).catch(() => setItems([]));
  useEffect(() => {
    void load();
  }, []);

  const seg: Segment = draft.segment ?? {};
  const setSeg = (patch: Segment) => setDraft({ ...draft, segment: { ...seg, ...patch } });

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      await api.savePromotion(draft);
      setDraft(blank());
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  const send = (id: number) => api.sendPromotion(id).then(load).catch((e: Error) => setError(e.message));

  const totals = useMemo(() => {
    const list = items ?? [];
    return {
      all: list.length,
      active: list.filter((p) => p.status === "active").length,
      audience: list.reduce((s, p) => s + (p.audience ?? 0), 0),
      sent: list.reduce((s, p) => s + (p.sent_count ?? 0), 0),
    };
  }, [items]);

  const offer = (p: Partial<Promotion>) => (p.kind === "two_for_one" ? "2 = 1" : `−${p.percent ?? 0}%`);

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Акции</h2>
        <span className="an-muted">«2 по цене 1» по марке или скидка по шагу — и push сегменту: тип кожи, давно не покупали, брали марку</span>
      </div>

      {items === null ? <SkeletonTiles /> : (
        <section className="an-tiles stagger">
          <Kpi label="Акций" value={num(totals.all)} hint={`${totals.active} ${plural(totals.active, "идёт", "идут", "идут")} сейчас`} />
          <Kpi label="Аудитория" value={num(totals.audience)} unit="чел." hint="суммарно по всем сегментам" />
          <Kpi label="Разослано" value={num(totals.sent)} unit="уведомл." hint="в центр уведомлений и push" />
          <Kpi label="Черновиков" value={num(items.filter((p) => !p.sent_at).length)} hint="ждут рассылки" />
        </section>
      )}

      <div className="prompts-grid">
        <section className="panel">
          <div className="panel-head">
            <h3 className="panel-title">Новая акция</h3>
            <span className="panel-hint">марку берите из «Мёртвого остатка»</span>
          </div>
          <div className="stack stack-sm">
            <Field label="Название">
              {(id) => <TextInput id={id} value={draft.title ?? ""} placeholder="Неделя Round Lab" onChange={(e) => setDraft({ ...draft, title: e.target.value })} />}
            </Field>
            <div className="form-grid">
              <Field label="Механика">
                {() => <Select value={draft.kind ?? "percent"} options={KINDS} onChange={(v) => setDraft({ ...draft, kind: v as Promotion["kind"] })} aria-label="Механика" />}
              </Field>
              {draft.kind === "percent" && (
                <Field label="Скидка, %" hint="от 1 до 70">
                  {(id) => <TextInput id={id} type="number" min={1} max={70} value={String(draft.percent ?? 20)} onChange={(e) => setDraft({ ...draft, percent: Number(e.target.value) })} />}
                </Field>
              )}
              <Field label="Марка" hint="пусто — любая">
                {(id) => <TextInput id={id} value={draft.brand ?? ""} placeholder="Round Lab" onChange={(e) => setDraft({ ...draft, brand: e.target.value })} />}
              </Field>
              <Field label="Шаг ухода">
                {() => <Select value={draft.step ?? ""} options={STEPS} onChange={(v) => setDraft({ ...draft, step: v })} aria-label="Шаг" />}
              </Field>
              <Field label="Начало">
                {(id) => <TextInput id={id} type="date" value={draft.starts_on ?? ""} onChange={(e) => setDraft({ ...draft, starts_on: e.target.value })} />}
              </Field>
              <Field label="Конец">
                {(id) => <TextInput id={id} type="date" value={draft.ends_on ?? ""} onChange={(e) => setDraft({ ...draft, ends_on: e.target.value })} />}
              </Field>
            </div>
            <span className="label">Кому</span>
            <div className="form-grid">
              <Field label="Тип кожи">
                {() => <Select value={seg.skin_type ?? ""} options={SKIN} onChange={(v) => setSeg({ skin_type: v })} aria-label="Тип кожи" />}
              </Field>
              <Field label="Дней без покупки" hint="0 — не важно">
                {(id) => <TextInput id={id} type="number" min={0} value={`${seg.days_since_purchase_min ?? 0}`} onChange={(e) => setSeg({ days_since_purchase_min: Number(e.target.value) })} />}
              </Field>
              <Field label="Брали марку" hint="пусто — любую">
                {(id) => <TextInput id={id} value={seg.brand_bought ?? ""} placeholder="COSRX" onChange={(e) => setSeg({ brand_bought: e.target.value })} />}
              </Field>
            </div>
            {error && <p className="notice notice-danger">{error}</p>}
            <div className="row row-between row-wrap">
              <Explain title="Как уходит">Сохранённая акция — черновик. «Разослать» кладёт её в центр уведомлений каждому из сегмента и шлёт push тем, кто его включил; второй раз не уйдёт.</Explain>
              <Button variant="primary" busy={busy} disabled={!(draft.title ?? "").trim()} onClick={() => void save()}>Сохранить черновик</Button>
            </div>
          </div>
        </section>

        <section className="panel">
          <div className="panel-head">
            <h3 className="panel-title">Акции</h3>
            <span className="panel-hint">{items ? `${items.length} ${plural(items.length, "акция", "акции", "акций")}` : ""}</span>
          </div>
          {items === null ? <SkeletonTiles count={3} /> : items.length === 0 ? (
            <EmptyState title="Акций пока нет" description="Соберите первую слева: название, механика, кому." />
          ) : (
            <ul className="promo-list">
              {items.map((p) => (
                <li className={`promo-card ${p.status === "active" ? "promo-card--active" : ""}`} key={p.id}>
                  <div className="promo-title">
                    <span>{p.title}</span>
                    <Badge tone={STATUS[p.status]?.tone ?? "neutral"}>{STATUS[p.status]?.label ?? p.status}</Badge>
                  </div>
                  <div className="promo-side">
                    <span className="promo-offer">{offer(p)}</span>
                  </div>
                  <div className="promo-meta">
                    {p.brand && <span>{p.brand}</span>}
                    {p.step && <span>{STEPS.find((s) => s.value === p.step)?.label ?? p.step}</span>}
                    {(p.starts_on || p.ends_on) && <span>{p.starts_on ? numDate(p.starts_on) : "…"} — {p.ends_on ? numDate(p.ends_on) : "…"}</span>}
                    <span>аудитория {num(p.audience)}</span>
                    {p.sent_at ? <span>разослано {num(p.sent_count)} · {numDate(p.sent_at)}</span> : null}
                  </div>
                  {!p.sent_at && (
                    <div className="promo-meta" style={{ justifyContent: "flex-end" }}>
                      <Button size="sm" variant="secondary" onClick={() => void send(p.id)}>Разослать {p.audience > 0 ? `· ${num(p.audience)}` : ""}</Button>
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}
