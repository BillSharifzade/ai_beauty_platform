"use client";

import { useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { FamilyMember } from "@/lib/types";
import { Button, Skeleton, TextInput } from "@/components/ui";
import { CloseIcon } from "@/components/icons";

const SKIN: { code: string; label: string }[] = [
  { code: "", label: "не знаю" },
  { code: "dry", label: "сухая" },
  { code: "normal", label: "нормальная" },
  { code: "combination", label: "комбинированная" },
  { code: "oily", label: "жирная" },
  { code: "sensitive", label: "чувствительная" },
];
const CONCERNS: { code: string; label: string }[] = [
  { code: "dehydration", label: "обезвоженность" },
  { code: "acne", label: "высыпания" },
  { code: "redness", label: "покраснения" },
  { code: "pores", label: "поры" },
  { code: "pigmentation", label: "пигментация" },
  { code: "aging", label: "возрастные" },
  { code: "barrier", label: "барьер" },
];

const empty = (): Partial<FamilyMember> => ({ name: "", relation: "", age_group: "", skin_type: "", concerns: [], avoid_inci: [], note: "" });

/**
 * People the buyer buys for — cards the chat reads («для мужа», «дочке 12»).
 * The tracker stays the person's own; these are for the shop's memory.
 */
export function FamilyPanel() {
  const [items, setItems] = useState<FamilyMember[] | null>(null);
  const [draft, setDraft] = useState<Partial<FamilyMember> | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const load = () => api.family().then(setItems).catch(() => setItems([]));
  useEffect(() => {
    void load();
  }, []);

  const save = async () => {
    if (!draft) return;
    setBusy(true);
    setError("");
    try {
      await api.saveFamilyMember(draft);
      setDraft(null);
      await load();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card fam">
      <p className="muted text-sm">
        Кому вы ещё покупаете. Ассистент будет знать, что у мужа сухие руки, а дочке двенадцать — и подбирать для них, не переспрашивая.
      </p>
      {items === null ? (
        <Skeleton height="4rem" />
      ) : items.length === 0 && !draft ? (
        <p className="faint text-sm">Пока никого не добавлено.</p>
      ) : (
        <ul className="fam-list">
          {items.map((m) => (
            <li className="fam-row" key={m.id}>
              <span className="fam-avatar" aria-hidden="true">{m.name.slice(0, 1).toUpperCase()}</span>
              <span className="fam-text">
                <strong>{m.name}</strong>
                <span className="muted text-xs">
                  {[m.relation, m.age_group, SKIN.find((s) => s.code === m.skin_type)?.label && `кожа ${SKIN.find((s) => s.code === m.skin_type)?.label}`, m.concerns.map((c) => CONCERNS.find((x) => x.code === c)?.label ?? c).join(", "), m.note]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </span>
              <Button size="sm" variant="ghost" onClick={() => setDraft({ ...m })}>Изменить</Button>
              <button type="button" className="compat-remove" aria-label={`Убрать ${m.name}`} onClick={() => void api.deleteFamilyMember(m.id).then(load)}>
                <CloseIcon size={12} />
              </button>
            </li>
          ))}
        </ul>
      )}
      {draft ? (
        <div className="fam-form">
          <div className="row row-wrap">
            <TextInput value={draft.name ?? ""} placeholder="Имя" aria-label="Имя" onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
            <TextInput value={draft.relation ?? ""} placeholder="Кто: муж, дочь, мама" aria-label="Кто" onChange={(e) => setDraft({ ...draft, relation: e.target.value })} />
            <TextInput value={draft.age_group ?? ""} placeholder="Возраст: 12 лет, 40+" aria-label="Возраст" onChange={(e) => setDraft({ ...draft, age_group: e.target.value })} />
          </div>
          <div className="diary-context" role="radiogroup" aria-label="Тип кожи">
            {SKIN.map((s) => (
              <button key={s.code} type="button" role="radio" className="chip" aria-checked={(draft.skin_type ?? "") === s.code} aria-pressed={(draft.skin_type ?? "") === s.code} onClick={() => setDraft({ ...draft, skin_type: s.code })}>
                {s.label}
              </button>
            ))}
          </div>
          <div className="diary-context">
            {CONCERNS.map((c) => {
              const on = (draft.concerns ?? []).includes(c.code);
              return (
                <button key={c.code} type="button" className="chip" aria-pressed={on} onClick={() => setDraft({ ...draft, concerns: on ? (draft.concerns ?? []).filter((x) => x !== c.code) : [...(draft.concerns ?? []), c.code] })}>
                  {c.label}
                </button>
              );
            })}
          </div>
          <TextInput value={draft.note ?? ""} placeholder="Заметка: не любит запахи, аллергия на лаванду" aria-label="Заметка" onChange={(e) => setDraft({ ...draft, note: e.target.value })} />
          {error && <p className="notice notice-danger">{error}</p>}
          <div className="row row-between">
            <Button size="sm" variant="ghost" onClick={() => setDraft(null)}>Отмена</Button>
            <Button size="sm" variant="primary" busy={busy} disabled={!(draft.name ?? "").trim()} onClick={() => void save()}>Сохранить</Button>
          </div>
        </div>
      ) : (
        <Button size="sm" variant="secondary" onClick={() => setDraft(empty())}>+ Добавить человека</Button>
      )}
    </div>
  );
}
