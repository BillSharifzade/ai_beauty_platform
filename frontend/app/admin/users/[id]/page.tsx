"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { api } from "@/lib/api";
import type { Client360 } from "@/lib/types";
import { Button, EmptyState, SkeletonTable } from "@/components/ui";
import { Money } from "@/components/ui";

/**
 * Клиент 360: everything the shop holds about one person on one screen —
 * the card the assistant reads, purchases, chats, what runs out, notes
 * (with the shop's own line to add). For the owner role only.
 */
export default function ClientPage() {
  const params = useParams<{ id: string }>();
  const id = Number(params.id);
  const [data, setData] = useState<Client360 | null>(null);
  const [error, setError] = useState("");
  const [draft, setDraft] = useState("");

  const load = () =>
    api
      .adminProfile360(id)
      .then(setData)
      .catch((err: Error) => setError(err.message));

  useEffect(() => {
    if (Number.isFinite(id)) void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;
  if (!data) return <SkeletonTable rows={8} />;

  const c = data.card;

  return (
    <div>
      <p>
        <Link href="/admin/users" className="src-back">
          ← Пользователи
        </Link>
      </p>
      <div className="an-section-head">
        <h2 className="an-h2">{data.name || "Без имени"}</h2>
        <span className="an-muted tabular">
          {data.phone}
          {data.customer_ref ? ` · ${data.customer_ref}` : ""} · с {new Date(data.created_at).toLocaleDateString("ru-RU")}
        </span>
      </div>

      <section className="an-tiles">
        <Tile label="Покупок по чекам" value={String(c.purchases)} hint={c.since ? `с ${c.since}` : ""} />
        <Tile label="Разговоров" value={String(c.chats)} />
        <Tile label="Чек-инов за 30 дней" value={String(data.checks_30d)} />
        <Tile label="Баллы Refresh" value={String(Math.round(data.points))} />
      </section>

      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Карточка, которую читает ассистент</h3>
          <span className="panel-hint">{c.memory_enabled ? "память включена" : "память выключена клиентом"}</span>
        </div>
        <p>{data.card_text || <span className="an-muted">пока пусто</span>}</p>
      </section>

      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Заметки</h3>
          <span className="panel-hint">из чатов, от клиента и от магазина; клиент видит все</span>
        </div>
        {data.notes.length === 0 ? (
          <p className="an-muted">Пока ничего.</p>
        ) : (
          <ul className="memory-notes">
            {data.notes.map((n) => (
              <li key={n.id}>
                <span>{n.note}</span>
                <span className="faint">
                  {n.source} · {new Date(n.created_at).toLocaleDateString("ru-RU")}
                </span>
                <span />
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
              .adminAddNote(id, draft.trim())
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
            placeholder="Заметка магазина, например: «постоянный клиент, любит корейские марки»"
            maxLength={160}
          />
          <Button size="sm" variant="secondary" type="submit" disabled={!draft.trim()}>
            Записать
          </Button>
        </form>
      </section>

      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Заканчивается</h3>
          <span className="panel-hint">по чекам и срокам средств</span>
        </div>
        {data.lifecycle.length === 0 ? (
          <p className="an-muted">Ничего не заканчивается.</p>
        ) : (
          <table className="users-table">
            <thead>
              <tr>
                <th>Товар</th>
                <th>Куплен</th>
                <th>Конец</th>
                <th>Основание</th>
              </tr>
            </thead>
            <tbody>
              {data.lifecycle.map((l) => (
                <tr key={l.id}>
                  <td>{l.name}</td>
                  <td className="tabular">{new Date(l.bought_at).toLocaleDateString("ru-RU")}</td>
                  <td className="tabular">{l.ends_on}</td>
                  <td className="an-muted">{l.basis}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Покупки</h3>
          <span className="panel-hint">последние 60 строк чеков</span>
        </div>
        {data.purchases.length === 0 ? (
          <p className="an-muted">Чеков нет: аккаунт не привязан к покупателю.</p>
        ) : (
          <table className="users-table">
            <thead>
              <tr>
                <th>Товар</th>
                <th className="num">Цена</th>
                <th className="num">Шт</th>
                <th>Когда</th>
              </tr>
            </thead>
            <tbody>
              {data.purchases.map((p, i) => (
                <tr key={`${p.product_id}-${i}`}>
                  <td>{p.name}</td>
                  <td className="num">
                    <Money value={p.price} />
                  </td>
                  <td className="num tabular">{p.qty}</td>
                  <td className="tabular">{new Date(p.sold_at).toLocaleDateString("ru-RU")}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="panel">
        <div className="panel-head">
          <h3 className="panel-title">Разговоры</h3>
          <span className="panel-hint">последние 30</span>
        </div>
        {data.sessions.length === 0 ? (
          <p className="an-muted">Ещё не было.</p>
        ) : (
          <table className="users-table">
            <thead>
              <tr>
                <th>Тема</th>
                <th>Стадия</th>
                <th className="num">Сообщений</th>
                <th>Когда</th>
              </tr>
            </thead>
            <tbody>
              {data.sessions.map((s) => (
                <tr key={s.id}>
                  <td>{s.title || `#${s.id}`}</td>
                  <td className="an-muted">{s.stage}</td>
                  <td className="num tabular">{s.messages}</td>
                  <td className="tabular">{new Date(s.updated_at).toLocaleDateString("ru-RU")}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}

function Tile({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="an-tile">
      <span className="an-tile-label">{label}</span>
      <span className="an-tile-value tabular">{value}</span>
      {hint && <span className="an-muted">{hint}</span>}
    </div>
  );
}
