"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { ProductHit, Routine, RoutineDraftStep, RoutineTime } from "@/lib/types";
import { Button } from "@/components/ui";
import { Thumb } from "@/components/Thumb";

const DAY_LETTERS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];
const KINDS = ["очищение", "тонизирование", "актив", "увлажнение", "защита", "маска", "глаза", "губы", "пилинг"];

/**
 * The routine by hand: add, remove and reorder steps, put a product from
 * the shelf on each, choose the days. Saving closes the current plan today
 * and opens this one, so the diary keeps the date the care changed.
 */
export function RoutineEditor({
  routine,
  time,
  onSaved,
  onCancel,
}: {
  routine: Routine | null;
  time: RoutineTime;
  onSaved: (r: Routine) => void;
  onCancel: () => void;
}) {
  const [steps, setSteps] = useState<RoutineDraftStep[]>(
    (routine?.steps ?? []).map((s) => ({
      kind: s.kind,
      product_id: s.product_id,
      days_of_week: s.days_of_week?.length ? s.days_of_week : [1, 2, 3, 4, 5, 6, 7],
      note: s.note,
      name: s.name,
      price: s.price,
      image_url: s.image_url,
    })),
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const update = (i: number, patch: Partial<RoutineDraftStep>) =>
    setSteps((s) => s.map((st, k) => (k === i ? { ...st, ...patch } : st)));
  const remove = (i: number) => setSteps((s) => s.filter((_, k) => k !== i));
  const move = (i: number, dir: -1 | 1) =>
    setSteps((s) => {
      const j = i + dir;
      if (j < 0 || j >= s.length) return s;
      const copy = [...s];
      const a = copy[i];
      const b = copy[j];
      if (!a || !b) return s;
      copy[i] = b;
      copy[j] = a;
      return copy;
    });

  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const saved = await api.saveRoutine(time, steps);
      onSaved(saved);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card diary-editor">
      <div className="diary-editor-head">
        <strong>{time === "morning" ? "Утренний уход" : "Вечерний уход"} — редактирование</strong>
        <span className="muted">шаги, средства с полки, дни недели</span>
      </div>

      <ol className="diary-editor-steps">
        {steps.map((st, i) => (
          <li className="diary-editor-step" key={i}>
            <div className="diary-editor-row">
              <span className="diary-step-no">{i + 1}</span>
              <input
                className="field-input"
                list="routine-kinds"
                value={st.kind}
                onChange={(e) => update(i, { kind: e.target.value })}
                placeholder="шаг: очищение, тонизирование…"
                aria-label="Шаг"
              />
              <div className="diary-editor-tools">
                <Button size="sm" variant="ghost" onClick={() => move(i, -1)} disabled={i === 0} aria-label="Выше">
                  ↑
                </Button>
                <Button size="sm" variant="ghost" onClick={() => move(i, 1)} disabled={i === steps.length - 1} aria-label="Ниже">
                  ↓
                </Button>
                <Button size="sm" variant="ghost" onClick={() => remove(i)} aria-label="Убрать шаг">
                  ✕
                </Button>
              </div>
            </div>
            <ProductPicker
              value={st.product_id ? { id: st.product_id, name: st.name ?? "", price: st.price ?? 0, image_url: st.image_url, in_stock: true } : null}
              onPick={(p) => update(i, { product_id: p?.id, name: p?.name, price: p?.price, image_url: p?.image_url })}
            />
            <div className="diary-editor-days" role="group" aria-label="Дни недели">
              {DAY_LETTERS.map((d, k) => {
                const day = k + 1;
                const on = st.days_of_week.includes(day);
                return (
                  <button
                    type="button"
                    key={d}
                    className={on ? "day-toggle is-on" : "day-toggle"}
                    aria-pressed={on}
                    onClick={() =>
                      update(i, {
                        days_of_week: on ? st.days_of_week.filter((x) => x !== day) : [...st.days_of_week, day].sort(),
                      })
                    }
                  >
                    {d}
                  </button>
                );
              })}
            </div>
            <input
              className="field-input"
              value={st.note ?? ""}
              onChange={(e) => update(i, { note: e.target.value })}
              placeholder="заметка к шагу, например: только на сухую кожу"
              aria-label="Заметка"
              maxLength={160}
            />
          </li>
        ))}
      </ol>
      <datalist id="routine-kinds">
        {KINDS.map((k) => (
          <option key={k} value={k} />
        ))}
      </datalist>

      <div className="diary-editor-foot">
        <Button
          size="sm"
          variant="secondary"
          onClick={() => setSteps((s) => [...s, { kind: "", days_of_week: [1, 2, 3, 4, 5, 6, 7] }])}
          disabled={steps.length >= 12}
        >
          + Шаг
        </Button>
        <span className="diary-editor-spacer" />
        <Button size="sm" variant="ghost" onClick={onCancel} disabled={busy}>
          Отмена
        </Button>
        <Button size="sm" variant="primary" onClick={() => void save()} disabled={busy || steps.length === 0 || steps.some((s) => !s.kind.trim())}>
          Сохранить план
        </Button>
      </div>
      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}

/** A product from the shelf, found by a few typed letters; stocked first. */
function ProductPicker({ value, onPick }: { value: ProductHit | null; onPick: (p: ProductHit | null) => void }) {
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<ProductHit[]>([]);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    if (q.trim().length < 2) {
      setHits([]);
      return;
    }
    const t = setTimeout(() => {
      api
        .searchProducts(q.trim())
        .then((h) => {
          setHits(h);
          setOpen(true);
        })
        .catch(() => setHits([]));
    }, 250);
    return () => clearTimeout(t);
  }, [q]);

  if (value) {
    return (
      <div className="picker-value">
        <Thumb src={value.image_url} seed={value.id} size={32} />
        <span className="picker-name">{value.name}</span>
        <Button size="sm" variant="ghost" onClick={() => onPick(null)}>
          Заменить
        </Button>
      </div>
    );
  }
  return (
    <div className="picker">
      <input
        className="field-input"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        onFocus={() => hits.length > 0 && setOpen(true)}
        placeholder="средство с полки: начните вводить название"
        aria-label="Средство"
      />
      {open && hits.length > 0 && (
        <ul className="picker-list" role="listbox">
          {hits.slice(0, 8).map((h) => (
            <li key={h.id}>
              <button
                type="button"
                className="picker-hit"
                onClick={() => {
                  onPick(h);
                  setOpen(false);
                  setQ("");
                }}
              >
                <Thumb src={h.image_url} seed={h.id} size={28} />
                <span className="picker-name">{h.name}</span>
                <span className="muted tabular">{h.price} с.</span>
                {!h.in_stock && <span className="faint">нет</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
