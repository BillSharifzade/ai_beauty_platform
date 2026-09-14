"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import type { Recommendation } from "@/lib/types";
import { Money } from "@/components/ui";
import { Thumb } from "@/components/Thumb";

/**
 * «Вам подойдёт» — three kinds of advice, each with its sentence: a gap in
 * the routine the receipts describe, another step of a brand the person
 * keeps buying, what other buyers of the same product took with it. In
 * stock only; a line the shelf cannot back never appears.
 */
export function Recommendations({ limit = 4 }: { limit?: number }) {
  const [items, setItems] = useState<Recommendation[] | null>(null);

  useEffect(() => {
    let alive = true;
    api
      .recommendations()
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

  return (
    <section className="recs" aria-label="Вам подойдёт">
      <div className="lifecycle-head">
        <h2>Вам подойдёт</h2>
        <span className="lifecycle-hint">по вашим покупкам, только то, что есть на полке</span>
      </div>
      <ul className="recs-list">
        {items.slice(0, limit).map((r) => (
          <li className="recs-item" key={r.ext_id}>
            <Thumb src={r.image_url} seed={r.product_id} size={44} />
            <div className="lifecycle-text">
              <span className="lifecycle-name">{r.name}</span>
              <span className="lifecycle-sub">
                {r.step_ru ? `${r.step_ru} · ` : ""}
                {r.reason}
              </span>
              {r.summary && <span className="lifecycle-sub">{r.summary}</span>}
            </div>
            <div className="recs-side">
              <Money value={r.price} />
              <Link className="recs-ask" href={`/app?product=${r.product_id}`}>
                Спросить
              </Link>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}
