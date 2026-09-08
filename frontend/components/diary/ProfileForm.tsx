"use client";

import { useState } from "react";
import { RequestError } from "@/lib/api";
import type { SkinProfile } from "@/lib/types";
import { Button, Field, TextInput } from "@/components/ui";
import { CloseIcon } from "@/components/icons";

/** The shop's own codes (skin_types), with the words a person would use. */
const SKIN_TYPES: { code: string; label: string }[] = [
  { code: "dry", label: "Сухая" },
  { code: "normal", label: "Нормальная" },
  { code: "combination", label: "Комбинированная" },
  { code: "oily", label: "Жирная" },
  { code: "sensitive", label: "Чувствительная" },
];

/** The shop's own codes (skin_concerns). */
const CONCERNS: { code: string; label: string }[] = [
  { code: "dehydration", label: "Обезвоженность" },
  { code: "acne", label: "Высыпания" },
  { code: "redness", label: "Покраснения" },
  { code: "pores", label: "Поры" },
  { code: "pigmentation", label: "Пигментация" },
  { code: "dullness", label: "Тусклость" },
  { code: "aging", label: "Возрастные изменения" },
  { code: "barrier", label: "Ослабленный барьер" },
];

/**
 * What the person told us about their skin.
 *
 * Their statements, in their words, and the only input the routine is built
 * from. The avoid list is binding: an INCI name here never appears in a plan.
 */
export function ProfileForm({
  profile,
  onSave,
}: {
  profile: SkinProfile;
  onSave: (next: Omit<SkinProfile, "user_id">) => Promise<void>;
}) {
  const [skinType, setSkinType] = useState(profile.skin_type ?? "");
  const [concerns, setConcerns] = useState<Set<string>>(new Set(profile.concerns));
  const [avoid, setAvoid] = useState<string[]>(profile.avoid_inci);
  const [avoidDraft, setAvoidDraft] = useState("");
  const [budget, setBudget] = useState(profile.budget ? String(profile.budget) : "");

  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");

  const addAvoid = () => {
    const value = avoidDraft.trim();
    if (!value) return;
    if (!avoid.some((v) => v.toLowerCase() === value.toLowerCase())) {
      setAvoid([...avoid, value]);
    }
    setAvoidDraft("");
  };

  const save = async () => {
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      await onSave({
        skin_type: skinType || undefined,
        concerns: Array.from(concerns),
        avoid_inci: avoid,
        budget: budget ? Number(budget) : undefined,
      });
      setSaved(true);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card diary-profile">
      <div className="diary-profile-row">
        <span className="label">Тип кожи</span>
        <div className="diary-context" role="radiogroup" aria-label="Тип кожи">
          {SKIN_TYPES.map((item) => (
            <button
              key={item.code}
              type="button"
              role="radio"
              className="chip"
              aria-checked={skinType === item.code}
              aria-pressed={skinType === item.code}
              onClick={() => setSkinType(skinType === item.code ? "" : item.code)}
            >
              {item.label}
            </button>
          ))}
        </div>
      </div>

      <div className="diary-profile-row">
        <span className="label">Что беспокоит</span>
        <div className="diary-context">
          {CONCERNS.map((item) => (
            <button
              key={item.code}
              type="button"
              className="chip"
              aria-pressed={concerns.has(item.code)}
              onClick={() =>
                setConcerns((set) => {
                  const next = new Set(set);
                  if (next.has(item.code)) next.delete(item.code);
                  else next.add(item.code);
                  return next;
                })
              }
            >
              {item.label}
            </button>
          ))}
        </div>
      </div>

      <div className="diary-profile-row">
        <Field
          label="Не использовать"
          hint="Ингредиенты по INCI, которые план обойдёт стороной — например, Retinol или Parfum"
        >
          {(id) => (
            <div className="row">
              <TextInput
                id={id}
                value={avoidDraft}
                placeholder="Retinol"
                onChange={(event) => setAvoidDraft(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    event.preventDefault();
                    addAvoid();
                  }
                }}
              />
              <Button variant="secondary" onClick={addAvoid} disabled={!avoidDraft.trim()}>
                Добавить
              </Button>
            </div>
          )}
        </Field>
        {avoid.length > 0 && (
          <div className="diary-inci">
            {avoid.map((name) => (
              <span className="grant" key={name}>
                {name}
                <button
                  type="button"
                  aria-label={`Убрать ${name}`}
                  onClick={() => setAvoid(avoid.filter((v) => v !== name))}
                >
                  <CloseIcon size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
      </div>

      <div className="diary-profile-row">
        <Field
          label="Ориентир по бюджету"
          hint="На весь набор, в сомони. Пусто — без ограничения"
        >
          {(id) => (
            <TextInput
              id={id}
              type="number"
              inputMode="numeric"
              min={0}
              step={10}
              value={budget}
              placeholder="500"
              onChange={(event) => setBudget(event.target.value)}
              style={{ maxWidth: "12rem" }}
            />
          )}
        </Field>
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="diary-actions">
        <span className="muted text-sm">
          После сохранения план соберётся заново сам.
        </span>
        <div className="row">
          {saved && <span className="diary-saved">Сохранено</span>}
          <Button variant="primary" busy={busy} onClick={() => void save()}>
            Сохранить
          </Button>
        </div>
      </div>
    </div>
  );
}
