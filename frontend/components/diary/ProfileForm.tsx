"use client";

import { useState } from "react";
import { RequestError } from "@/lib/api";
import type { SkinProfile } from "@/lib/types";
import { Button, TextInput } from "@/components/ui";
import { CloseIcon } from "@/components/icons";

/** The shop's own codes (skin_types), each with the feeling that names it. */
const SKIN_TYPES: { code: string; label: string; hint: string }[] = [
  { code: "dry", label: "Сухая", hint: "стягивает после умывания, шелушится" },
  { code: "normal", label: "Нормальная", hint: "ровная, без блеска и стянутости" },
  { code: "combination", label: "Комбинированная", hint: "блестит Т-зона, щёки сухие" },
  { code: "oily", label: "Жирная", hint: "блеск к середине дня, поры" },
  { code: "sensitive", label: "Чувствительная", hint: "краснеет и реагирует на новое" },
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
  const [cycleOn, setCycleOn] = useState(profile.cycle_opt_in ?? false);
  const [cycleLength, setCycleLength] = useState(profile.cycle_length ? String(profile.cycle_length) : "28");
  const [cycleLast, setCycleLast] = useState(profile.cycle_last_on ?? "");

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
        cycle_opt_in: cycleOn,
        cycle_length: cycleOn ? Number(cycleLength) : undefined,
        cycle_last_on: cycleOn && cycleLast ? cycleLast : undefined,
      });
      setSaved(true);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card pf">
      <div className="pf-block">
        <div className="pf-block-head">
          <strong>Тип кожи</strong>
          <span>{skinType ? "выбрано" : "одно из пяти"}</span>
        </div>
        <div className="choice-grid" role="radiogroup" aria-label="Тип кожи">
          {SKIN_TYPES.map((item) => (
            <button
              key={item.code}
              type="button"
              role="radio"
              className="choice"
              aria-checked={skinType === item.code}
              onClick={() => setSkinType(skinType === item.code ? "" : item.code)}
            >
              <strong>{item.label}</strong>
              <span>{item.hint}</span>
            </button>
          ))}
        </div>
      </div>

      <div className="pf-block">
        <div className="pf-block-head">
          <strong>Что беспокоит</strong>
          <span>{concerns.size ? `${concerns.size} из ${CONCERNS.length}` : "можно несколько"}</span>
        </div>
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

      <div className="pf-block">
        <div className="pf-block-head">
          <strong>Не использовать</strong>
          <span>ингредиенты по INCI — план обойдёт их стороной</span>
        </div>
        <div className="row">
          <TextInput
            value={avoidDraft}
            placeholder="Например: Retinol, Parfum"
            aria-label="Ингредиент, которого избегать"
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
        {avoid.length > 0 && (
          <div className="diary-inci">
            {avoid.map((name) => (
              <span className="grant" key={name}>
                {name}
                <button type="button" aria-label={`Убрать ${name}`} onClick={() => setAvoid(avoid.filter((v) => v !== name))}>
                  <CloseIcon size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
      </div>

      <div className="pf-block">
        <div className="pf-block-head">
          <strong>Ориентир по бюджету</strong>
          <span>на весь набор; пусто — без ограничения</span>
        </div>
        <div className="pf-budget">
          <TextInput
            type="number"
            inputMode="numeric"
            min={0}
            step={10}
            value={budget}
            placeholder="500"
            aria-label="Бюджет, сомони"
            onChange={(event) => setBudget(event.target.value)}
          />
          <span className="muted text-sm">сомони</span>
        </div>
      </div>

      <div className="pf-block">
        <div className="pf-block-head">
          <strong>Цикл</strong>
          <span>по желанию; выключите — и данные удалятся</span>
        </div>
        <label className="row">
          <input type="checkbox" checked={cycleOn} onChange={(e) => setCycleOn(e.target.checked)} />
          <span className="text-sm">Учитывать фазу цикла в советах дня (кожа в разные недели ведёт себя по-разному)</span>
        </label>
        {cycleOn && (
          <div className="cycle-fields">
            <TextInput type="number" inputMode="numeric" min={20} max={40} value={cycleLength} aria-label="Длина цикла, дней" onChange={(e) => setCycleLength(e.target.value)} />
            <span className="muted text-sm">дней в цикле</span>
            <TextInput type="date" value={cycleLast} aria-label="Первый день последнего цикла" max={new Date().toISOString().slice(0, 10)} onChange={(e) => setCycleLast(e.target.value)} />
            <span className="muted text-sm">первый день последнего</span>
          </div>
        )}
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="pf-foot">
        <span className="muted text-sm">После сохранения план соберётся заново сам.</span>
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
