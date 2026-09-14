"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Client360 } from "@/lib/types";
import { Button, Skeleton } from "@/components/ui";

/**
 * «Что мы о вас знаем» — the client card the assistant reads, shown to its
 * subject in full, with the notes deletable one by one and the memory
 * switchable off. Nothing here is hidden from the person it describes.
 */
export function ClientMemory() {
  const [data, setData] = useState<Client360 | null>(null);
  const [error, setError] = useState("");
  const [draft, setDraft] = useState("");

  const load = () =>
    api
      .profile360()
      .then(setData)
      .catch((err: Error) => setError(err.message));

  useEffect(() => {
    void load();
  }, []);

  if (error) return <p className="muted">{error}</p>;
  if (!data) return <Skeleton height={120} />;

  const card = data.card;
  const facts: [string, string][] = [];
  if (card.skin_type) facts.push(["Кожа", card.skin_type]);
  if (card.concerns?.length) facts.push(["Беспокоит", card.concerns.join(", ")]);
  if (card.avoid?.length) facts.push(["Избегаете", card.avoid.join(", ")]);
  if (card.brands?.length) facts.push(["Берёте марки", card.brands.join(", ")]);
  if (card.buys?.length) facts.push(["Покупаете", card.buys.join(", ")]);
  if (card.recent_purchases?.length) facts.push(["Последние покупки", card.recent_purchases.join("; ")]);
  if (card.running_out?.length) facts.push(["Заканчивается", card.running_out.join("; ")]);
  facts.push(["Покупок по чекам", String(card.purchases)]);
  facts.push(["Разговоров", String(card.chats)]);

  return (
    <div className="memory">
      <p className="muted">
        Это карточка, которую читает ассистент, когда подбирает вам что-то. Она собрана из вашего профиля,
        чеков, плана ухода и ваших слов в чатах. Любую заметку можно удалить; память можно выключить.
      </p>

      <dl className="memory-facts">
        {facts.map(([k, v]) => (
          <div className="memory-fact" key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>

      <div className="memory-head">
        <h3>Заметки из разговоров</h3>
        <label className="memory-toggle">
          <input
            type="checkbox"
            checked={card.memory_enabled}
            onChange={(e) =>
              void api
                .setMemory(e.target.checked)
                .then(load)
                .catch((err: Error) => setError(err.message))
            }
          />
          <span>{card.memory_enabled ? "память включена" : "память выключена"}</span>
        </label>
      </div>

      {data.notes.length === 0 ? (
        <p className="muted">Пока ничего не записано.</p>
      ) : (
        <ul className="memory-notes">
          {data.notes.map((n) => (
            <li key={n.id}>
              <span>{n.note}</span>
              <span className="faint">
                {n.source === "chat" ? "из чата" : n.source === "admin" ? "магазин" : "вы"} ·{" "}
                {new Date(n.created_at).toLocaleDateString("ru-RU")}
              </span>
              <Button size="sm" variant="ghost" onClick={() => void api.deleteNote(n.id).then(load)}>
                Удалить
              </Button>
            </li>
          ))}
        </ul>
      )}

      <form
        className="memory-add"
        onSubmit={(e) => {
          e.preventDefault();
          if (!draft.trim()) return;
          void api
            .addNote(draft.trim())
            .then(() => {
              setDraft("");
              return load();
            })
            .catch((err: Error) => setError(err.message));
        }}
      >
        <input
          className="field-input"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="Добавить своими словами: например, «не люблю сильные отдушки»"
          maxLength={160}
        />
        <Button size="sm" variant="secondary" type="submit" disabled={!draft.trim()}>
          Записать
        </Button>
      </form>
    </div>
  );
}
