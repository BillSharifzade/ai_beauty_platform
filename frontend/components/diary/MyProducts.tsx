"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { RepeatNudge, Routine } from "@/lib/types";
import { Thumb } from "@/components/Thumb";
import { Skeleton } from "@/components/ui/Skeleton";

/**
 * The buyer's shelf: what the plan uses, and what the receipts say is about
 * to run out.
 *
 * Two lists from two sources that never met before. The plan is the diary's
 * (a product per step, morning and evening); the "running out" list is the
 * repeat-purchase model's, read at the confidence the assistant itself uses
 * before it speaks. Putting them on one screen is the bridge between the
 * diary and the shop: the jar you use every morning is the jar you will need
 * again.
 */
export function MyProducts() {
  const [routines, setRoutines] = useState<Routine[] | null>(null);
  const [due, setDue] = useState<RepeatNudge[] | null>(null);

  useEffect(() => {
    Promise.all([api.routine("morning"), api.routine("evening")])
      .then(setRoutines)
      .catch(() => setRoutines([]));
    api
      .repeatMine()
      .then(setDue)
      .catch(() => setDue([]));
  }, []);

  const shelf = dedupe(routines ?? []);

  return (
    <div className="mine">
      <div className="card mine-block">
        <h3 className="mine-title">Заканчивается по чекам</h3>
        {due === null ? (
          <div className="mine-list" aria-busy="true">
            {[0, 1].map((i) => (
              <div className="mine-row" key={i}>
                <Skeleton width="60%" height="1rem" />
                <Skeleton width="5rem" height="1.5rem" radius="999px" />
              </div>
            ))}
          </div>
        ) : due.length === 0 ? (
          <p className="muted text-sm">
            По чекам пока нечего предсказать: нужны хотя бы две покупки одного средства. Как только
            появятся, здесь будет видно, когда оно закончится.
          </p>
        ) : (
          <ul className="mine-list">
            {due.map((it) => (
              <li className="mine-row" key={it.product_id}>
                <span className="mine-row-text">
                  <span className="mine-name">{it.brand && !it.product.toLowerCase().includes(it.brand.toLowerCase()) ? `${it.brand} ${it.product}` : it.product}</span>
                  <span className="muted text-xs">
                    брали {it.purchases} раз, обычно раз в {weeks(it.interval_days)}
                  </span>
                </span>
                <span className={it.days_overdue > 0 ? "mine-chip mine-chip--now" : "mine-chip"}>
                  {dueLabel(it)}
                </span>
                <Link className="btn btn-secondary btn-sm" href={`/app?product=${it.product_id}`}>
                  Заказать снова
                </Link>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="card mine-block">
        <h3 className="mine-title">В плане ухода</h3>
        {routines === null ? (
          <div className="mine-grid" aria-busy="true">
            {[0, 1, 2].map((i) => (
              <div className="mine-item" key={i}>
                <Skeleton width="3.5rem" height="3.5rem" radius="10px" />
                <Skeleton width="80%" height="0.9rem" />
              </div>
            ))}
          </div>
        ) : shelf.length === 0 ? (
          <p className="muted text-sm">План ещё не собран: откройте «Сегодня», он соберётся из того, что есть на полке.</p>
        ) : (
          <ul className="mine-grid">
            {shelf.map((p) => (
              <li className="mine-item" key={p.id}>
                <Thumb src={p.image_url} seed={p.id} size={64} eager />
                <span className="mine-item-text">
                  <span className="mine-name">{p.name}</span>
                  <span className="muted text-xs">{describeKinds(p.kinds)}</span>
                  {p.days_supply > 0 && <span className="muted text-xs">хватит ещё примерно на {p.days_supply} дн.</span>}
                  {p.price > 0 && <span className="tabular text-sm">{p.price.toFixed(2).replace(".", ",")} с.</span>}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

/** «очищение: утром и вечером», «актив: утром» — one phrase per step, not one per half. */
function describeKinds(kinds: string[]): string {
  const byKind = new Map<string, string[]>();
  for (const k of kinds) {
    const [kind, ...rest] = k.split(" ");
    const when = rest.join(" ");
    const list = byKind.get(kind ?? k) ?? [];
    if (when && !list.includes(when)) list.push(when);
    byKind.set(kind ?? k, list);
  }
  return [...byKind.entries()]
    .map(([kind, whens]) => (whens.length ? `${kind}: ${whens.join(" и ")}` : kind))
    .join(" · ");
}

type ShelfProduct = {
  id: number;
  name: string;
  image_url?: string;
  price: number;
  kinds: string[];
  days_supply: number;
};

/** One line per jar, whichever halves of the day use it. */
function dedupe(routines: Routine[]): ShelfProduct[] {
  const byId = new Map<number, ShelfProduct>();
  const half = (r: Routine) => (r.time_of_day === "morning" ? "утром" : r.time_of_day === "evening" ? "вечером" : "");
  for (const r of routines) {
    for (const s of r.steps) {
      if (!s.product_id || !s.name) continue;
      const kind = `${s.kind} ${half(r)}`.trim();
      const known = byId.get(s.product_id);
      if (known) {
        if (!known.kinds.includes(kind)) known.kinds.push(kind);
        continue;
      }
      byId.set(s.product_id, {
        id: s.product_id,
        name: s.name,
        image_url: s.image_url,
        price: s.price ?? 0,
        kinds: [kind],
        days_supply: s.days_supply ?? 0,
      });
    }
  }
  return [...byId.values()];
}

function dueLabel(it: RepeatNudge): string {
  if (it.days_overdue > 0) return "пора";
  const left = Math.ceil((new Date(it.expected_on).getTime() - Date.now()) / 86_400_000);
  if (left <= 0) return "пора";
  if (left === 1) return "завтра";
  return `через ${left} дн.`;
}

function weeks(days: number): string {
  if (days < 14) return `${days} дн.`;
  const w = Math.round(days / 7);
  return `${w} нед.`;
}
