"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { api } from "@/lib/api";
import type { BrandDetail } from "@/lib/types";
import { EmptyState, SkeletonTable } from "@/components/ui";
import { Sparkline } from "@/components/charts";
import { Thumb } from "@/components/Thumb";
import { num } from "@/lib/format";

/** Страница бренда: каждый товар, остаток по магазинам, цена и её история. */
export default function BrandPage() {
  const params = useParams<{ brand: string }>();
  const brand = decodeURIComponent(params.brand);
  const [data, setData] = useState<BrandDetail | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api.brand(brand).then(setData).catch((e: Error) => setError(e.message));
  }, [brand]);
  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;
  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">{brand}</h2>
        <span className="an-muted"><Link href="/admin/brands">все бренды</Link> · остаток по магазинам, история цены за 180 дней</span>
      </div>
      {data === null ? <SkeletonTable rows={10} /> : (
        <section className="panel">
          <table className="users-table">
            <thead>
              <tr>
                <th>Товар</th>
                {data.shops.map((s) => <th key={s} className="num">{s.replace(/^hb-/, "")}</th>)}
                <th className="num">Цена</th>
                <th>История</th>
              </tr>
            </thead>
            <tbody>
              {data.products.map((p) => (
                <tr key={p.ext_id}>
                  <td><span className="row"><Thumb src={p.image_url} seed={Number(p.ext_id) || 1} size={32} /><span>{p.name}</span></span></td>
                  {data.shops.map((s) => <td key={s} className="num tabular" style={{ color: (p.stock_by_shop[s] ?? 0) > 0 ? undefined : "var(--text-faint)" }}>{p.stock_by_shop[s] ?? "—"}</td>)}
                  <td className="num tabular">{num(p.price)}{p.old_price && p.old_price > p.price ? <span className="an-muted text-xs"> было {num(p.old_price)}</span> : null}</td>
                  <td>{p.history.length > 1 ? <Sparkline values={p.history.map((h) => h.price)} width={96} height={24} /> : <span className="an-muted text-xs">без изменений</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </div>
  );
}
