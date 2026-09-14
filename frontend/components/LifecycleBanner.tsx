"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import type { LifecycleDue } from "@/lib/types";
import { Button } from "@/components/ui";
import { Thumb } from "@/components/Thumb";

/**
 * «Похоже, закончился» — the one place the app speaks first about a product.
 *
 * Each line is a purchase the lifecycle table thinks is running out or has
 * gone off, with three honest answers. «Да, закончился» puts the same
 * product in the basket of the «Закончилось» chat and says so with a link;
 * the other two teach the estimate. Nothing is added without the answer.
 */
export function LifecycleBanner({ compact = false }: { compact?: boolean }) {
  const [items, setItems] = useState<LifecycleDue[] | null>(null);
  const [busy, setBusy] = useState<number | null>(null);
  const [said, setSaid] = useState<Record<number, { text: string; href?: string }>>({});

  useEffect(() => {
    let alive = true;
    api
      .lifecycle()
      .then((rows) => {
        if (alive) setItems(rows);
      })
      .catch(() => {
        if (alive) setItems([]);
      });
    return () => {
      alive = false;
    };
  }, []);

  if (!items || items.length === 0) return null;

  const answer = async (row: LifecycleDue, kind: "ended" | "still" | "never") => {
    setBusy(row.id);
    try {
      const res = await api.answerLifecycle(row.id, kind);
      setSaid((s) => ({
        ...s,
        [row.id]: {
          text: res.message,
          href: res.session_id ? `/app?session=${res.session_id}` : undefined,
        },
      }));
    } catch (err) {
      setSaid((s) => ({ ...s, [row.id]: { text: (err as Error).message } }));
    } finally {
      setBusy(null);
    }
  };

  const shown = compact ? items.slice(0, 2) : items;

  return (
    <section className="lifecycle" aria-label="Что заканчивается">
      <div className="lifecycle-head">
        <h2>{items.some((i) => i.status === "expired") ? "Пора заменить" : "Похоже, заканчивается"}</h2>
        <span className="lifecycle-hint">по вашим покупкам и срокам средств</span>
      </div>
      <ul className="lifecycle-list">
        {shown.map((row) => {
          const done = said[row.id];
          return (
            <li className="lifecycle-item" key={row.id}>
              <Thumb src={row.image_url} seed={row.product_id} size={44} />
              <div className="lifecycle-text">
                <span className="lifecycle-name">{row.name}</span>
                <span className="lifecycle-sub">
                  {row.status === "expired"
                    ? `куплен ${fmtDate(row.bought_at)}, срок годности вышел ${fmtDate(row.expires_on)}`
                    : row.days_left <= 0
                      ? `по нашим оценкам, закончился около ${fmtDate(row.ends_on)}`
                      : `хватит примерно до ${fmtDate(row.ends_on)}`}
                  {row.basis === "personal" ? " · по вашим покупкам" : ""}
                  {!row.in_stock ? " · сейчас нет в наличии" : ""}
                </span>
                {done && (
                  <span className="lifecycle-said">
                    {done.text}
                    {done.href && (
                      <>
                        {" "}
                        <Link href={done.href}>Открыть корзину</Link>
                      </>
                    )}
                  </span>
                )}
              </div>
              {!done && (
                <div className="lifecycle-actions">
                  <Button size="sm" variant="primary" disabled={busy === row.id} onClick={() => void answer(row, "ended")}>
                    {row.status === "expired" ? "Да, заменить" : "Да, закончился"}
                  </Button>
                  <Button size="sm" variant="ghost" disabled={busy === row.id} onClick={() => void answer(row, "still")}>
                    Ещё есть
                  </Button>
                  <Button size="sm" variant="ghost" disabled={busy === row.id} onClick={() => void answer(row, "never")}>
                    Не нужно
                  </Button>
                </div>
              )}
            </li>
          );
        })}
      </ul>
      {compact && items.length > shown.length && (
        <p className="lifecycle-more">
          <Link href="/app/diary?tab=products">и ещё {items.length - shown.length} — в «Моих средствах»</Link>
        </p>
      )}
    </section>
  );
}

function fmtDate(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleDateString("ru-RU", { day: "numeric", month: "long" });
}
