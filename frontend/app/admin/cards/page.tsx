"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { CardRow } from "@/lib/types";
import { Button, EmptyState, SkeletonTable } from "@/components/ui";
import { Explain } from "@/components/Explain";
import { Thumb } from "@/components/Thumb";

const STEPS = ["cleanse", "tone", "serum", "moisturize", "spf", "exfoliate", "mask", "eyes", "lips", "body_wash", "body_care", "hands", "feet", "hair_wash", "hair_condition", "hair_mask", "hair_treat", "hair_style", "none"];
const SKIN = ["dry", "normal", "combination", "oily", "sensitive"];

/** Очередь карточек: непроверенные, с низкой уверенностью, «магазин vs модель» — правка одной кнопкой. */
export default function CardsPage() {
  const [items, setItems] = useState<CardRow[] | null>(null);
  const [edit, setEdit] = useState<Record<string, Partial<CardRow>>>({});
  const load = () => api.cardQueue().then(setItems).catch(() => setItems([]));
  useEffect(() => {
    void load();
  }, []);
  const save = async (c: CardRow) => {
    const e = { ...c, ...edit[c.ext_id] };
    await api.saveCard(c.ext_id, { step: e.step, kind: e.kind, skin_types: e.skin_types, is_decorative: e.is_decorative });
    setItems((list) => (list ?? []).filter((x) => x.ext_id !== c.ext_id));
  };
  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Качество карточек</h2>
        <span className="an-muted">{items ? `${items.length} в очереди` : ""} — проверьте шаг, тип кожи и «декоративное», нажмите «Верно»</span>
      </div>
      <Explain title="Кто сюда попадает">Карточки, которые ассистент читает при подборе: непроверенные, с уверенностью ниже 0,6, и те, где магазин говорит «крем/сыворотка», а карточка — «не шаг ухода». После «Верно» карточка помечена проверенной, и правила её больше не переписывают.</Explain>
      {items === null ? <SkeletonTable rows={8} /> : items.length === 0 ? (
        <EmptyState title="Очередь пуста" description="Все карточки проверены." />
      ) : (
        <section className="panel">
          <table className="users-table">
            <thead><tr><th>Товар</th><th>Почему здесь</th><th>Шаг</th><th>Тип кожи</th><th>Декор.</th><th></th></tr></thead>
            <tbody>
              {items.map((c) => {
                const e = { ...c, ...edit[c.ext_id] };
                return (
                  <tr key={c.ext_id}>
                    <td>
                      <span className="row">
                        <Thumb src={c.image_url} seed={Number(c.ext_id) || 1} size={36} />
                        <span>
                          {c.name}<br />
                          <span className="an-muted text-xs">{[c.brand, c.shop_type].filter(Boolean).join(" · ")} · {c.summary.slice(0, 90)}</span>
                        </span>
                      </span>
                    </td>
                    <td className="an-muted text-xs">{c.reason}</td>
                    <td>
                      <select className="field-input" value={e.step} onChange={(ev) => setEdit({ ...edit, [c.ext_id]: { ...edit[c.ext_id], step: ev.target.value } })}>
                        {STEPS.map((s) => <option key={s} value={s}>{s}</option>)}
                      </select>
                    </td>
                    <td>
                      <span className="row row-wrap" style={{ gap: 4 }}>
                        {SKIN.map((t) => {
                          const on = e.skin_types.includes(t);
                          return (
                            <button key={t} type="button" className="chip" style={{ minHeight: "1.6rem", padding: "0 8px", fontSize: "0.7rem" }} aria-pressed={on}
                              onClick={() => setEdit({ ...edit, [c.ext_id]: { ...edit[c.ext_id], skin_types: on ? e.skin_types.filter((x) => x !== t) : [...e.skin_types, t] } })}>
                              {t}
                            </button>
                          );
                        })}
                      </span>
                    </td>
                    <td><input type="checkbox" checked={e.is_decorative} onChange={(ev) => setEdit({ ...edit, [c.ext_id]: { ...edit[c.ext_id], is_decorative: ev.target.checked } })} /></td>
                    <td><Button size="sm" variant="primary" onClick={() => void save(c)}>Верно</Button></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </section>
      )}
    </div>
  );
}
