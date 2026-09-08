"use client";

import { useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SkinEntry } from "@/lib/types";
import { Button, TextArea } from "@/components/ui";
import { DAY_FLAGS } from "@/lib/dayFlags";

type AxisKey = "hydration" | "oiliness" | "irritation" | "breakouts" | "overall";

/**
 * The five axes, each with its own ends named.
 *
 * A 5 on «жирность» and a 5 on «общее состояние» point in opposite directions.
 * A scale that only says 1–5 makes the person work that out on every line,
 * and the entries drift as they forget which way was up.
 */
const AXES: { key: AxisKey; label: string; hint: string; low: string; high: string }[] = [
  { key: "hydration", label: "Увлажнённость", hint: "стянутость, шелушение", low: "сухо", high: "комфортно" },
  { key: "oiliness", label: "Жирность", hint: "блеск к середине дня", low: "матово", high: "блестит" },
  { key: "irritation", label: "Раздражение", hint: "покраснение, зуд", low: "спокойно", high: "сильно" },
  { key: "breakouts", label: "Высыпания", hint: "новые за день", low: "нет", high: "много" },
  { key: "overall", label: "В целом", hint: "как ощущается", low: "плохо", high: "отлично" },
];

export function EntryForm({
  date,
  initial,
  onSaved,
}: {
  date: string;
  initial?: SkinEntry;
  onSaved: () => Promise<void>;
}) {
  const [values, setValues] = useState<Partial<Record<AxisKey, number>>>({
    hydration: initial?.hydration,
    oiliness: initial?.oiliness,
    irritation: initial?.irritation,
    breakouts: initial?.breakouts,
    overall: initial?.overall,
  });
  const [context, setContext] = useState<Set<string>>(
    new Set(
      Object.entries(initial?.context ?? {})
        .filter(([, v]) => v === true)
        .map(([k]) => k),
    ),
  );
  const [note, setNote] = useState(initial?.note ?? "");
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");

  const answered = Object.values(values).filter((v) => v !== undefined).length;

  // Not a diagnosis. A calm pointer when the words or the scales say the skin
  // is beyond a diary: a short list of words, and a sentence that names no
  // condition. The diary keeps recording either way.
  const doctor =
    /(бол(ит|ь|ят|ьно)|кров|гно|от[её]к|опух|жж[её]т|темпера|не проходит|сып[ьи] по|волдыр|трещин)/i.test(note) ||
    (values.irritation ?? 0) >= 5 ||
    (values.breakouts ?? 0) >= 5;

  const save = async () => {
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      const ctx: Record<string, unknown> = {};
      for (const key of context) ctx[key] = true;

      await api.saveSkinEntry({
        date,
        ...values,
        context: Object.keys(ctx).length ? ctx : undefined,
        note: note.trim() || undefined,
      });
      setSaved(true);
      await onSaved();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить");
    } finally {
      setBusy(false);
    }
  };

  const day = new Date(`${date}T12:00:00`);
  const title = isToday(day)
    ? "Сегодня"
    : isYesterday(day)
      ? "Вчера"
      : day.toLocaleDateString("ru-RU", { weekday: "long", day: "numeric", month: "long" });

  return (
    <div className="card diary-entry">
      <div className="diary-entry-date">
        <h3>{title}</h3>
        <span className="muted text-sm">
          {day.toLocaleDateString("ru-RU", { day: "numeric", month: "long", year: "numeric" })}
          {initial ? " · запись есть, можно исправить" : ""}
        </span>
      </div>

      <div className="diary-axes">
        {AXES.map((axis) => (
          <div className="diary-axis" key={axis.key}>
            <div className="diary-axis-label">
              <strong>{axis.label}</strong>
              <span>{axis.hint}</span>
            </div>
            <div className="diary-axis-scale">
              <div
                className="segmented"
                role="radiogroup"
                aria-label={axis.label}
              >
                {[1, 2, 3, 4, 5].map((n) => (
                  <button
                    key={n}
                    type="button"
                    role="radio"
                    aria-checked={values[axis.key] === n}
                    onClick={() =>
                      setValues((v) => ({
                        ...v,
                        [axis.key]: v[axis.key] === n ? undefined : n,
                      }))
                    }
                  >
                    {n}
                  </button>
                ))}
              </div>
              <div className="diary-axis-ends" aria-hidden="true">
                <span>{axis.low}</span>
                <span>{axis.high}</span>
              </div>
            </div>
          </div>
        ))}
      </div>

      <div className="stack stack-sm">
        <span className="label">Что было сегодня</span>
        <div className="diary-context">
          {DAY_FLAGS.map((item) => (
            <button
              key={item.key}
              type="button"
              className="chip"
              aria-pressed={context.has(item.key)}
              onClick={() =>
                setContext((set) => {
                  const next = new Set(set);
                  if (next.has(item.key)) next.delete(item.key);
                  else next.add(item.key);
                  return next;
                })
              }
            >
              {item.label}
            </button>
          ))}
        </div>
      </div>

      <div className="field">
        <label className="field-label" htmlFor={`note-${date}`}>
          Заметка
        </label>
        <TextArea
          id={`note-${date}`}
          value={note}
          rows={2}
          placeholder="Например: попробовала новую сыворотку, к вечеру щёки покраснели"
          onChange={(event) => setNote(event.target.value)}
        />
      </div>

      {doctor && (
        <p className="notice notice-warning" role="status">
          Похоже, это стоит показать врачу. Дневник записывает, как кожа себя чувствует, но не ставит
          диагнозов и не лечит.
        </p>
      )}

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="diary-actions">
        <span className="muted text-sm">
          {answered === 0
            ? "Отметьте хотя бы одну шкалу"
            : `${answered} из ${AXES.length} отмечено`}
        </span>
        <div className="row">
          {saved && <span className="diary-saved">Сохранено</span>}
          <Button
            variant="primary"
            busy={busy}
            disabled={answered === 0}
            onClick={() => void save()}
          >
            {initial ? "Сохранить исправления" : "Записать день"}
          </Button>
        </div>
      </div>
    </div>
  );
}

function isToday(d: Date): boolean {
  const now = new Date();
  return (
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  );
}

function isYesterday(d: Date): boolean {
  const y = new Date();
  y.setDate(y.getDate() - 1);
  return (
    d.getFullYear() === y.getFullYear() &&
    d.getMonth() === y.getMonth() &&
    d.getDate() === y.getDate()
  );
}
