"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { SlowMovers } from "@/lib/types";
import { Badge, Button, Money, SkeletonTable } from "@/components/ui";
import { num } from "@/lib/format";
import { Explain } from "@/components/Explain";

const MODES: { key: string; label: string }[] = [
  { key: "off", label: "Выключено" },
  { key: "shadow", label: "Теневой" },
  { key: "active", label: "Боевой" },
];

/**
 * Залежалось: the second reason a product is marked down. Stock, no sales
 * for the window, not a novelty, not stop-listed — 10 %, then 20 %, then
 * 30 % a month apart, never under the margin floor. Shadow shows what it
 * would do; active shows it to the buyer.
 */
export function SlowMoversPanel() {
  const [data, setData] = useState<SlowMovers | null>(null);
  const [days, setDays] = useState(45);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .slowMovers()
      .then((d) => {
        setData(d);
        setDays(d.days);
      })
      .catch((err: Error) => setError(err.message));
  }, []);

  const set = async (mode: string) => {
    setBusy(true);
    try {
      const d = await api.setSlowMode(mode, days);
      setData(d);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="panel">
      <div className="panel-head">
        <h3 className="panel-title">Залежалось</h3>
        <span className="panel-hint">товар с остатком и без продаж — уценяется сам, лестницей</span>
      </div>
      <Explain title="Как считается">
        Окно молчания — {days} дней (макияж 60, парфюм 90, инструменты и дом 120). Дальше 10 %, через
        месяц 20 %, ещё через месяц 30 %, но не ниже маржи из политики закупок и не на новинки
        первых 30 дней. Продался — скидка снимается. Стоп-листы брендов и видов действуют.
      </Explain>
      {error && <p className="an-muted">{error}</p>}
      {data === null ? (
        <SkeletonTable rows={5} />
      ) : (
        <>
          <div className="an-switch-row">
            {MODES.map((m) => (
              <Button
                key={m.key}
                size="sm"
                variant={data.mode === m.key ? "primary" : "ghost"}
                disabled={busy}
                onClick={() => void set(m.key)}
              >
                {m.label}
              </Button>
            ))}
            <label className="an-muted">
              окно, дней{" "}
              <input
                className="field-input lc-input"
                type="number"
                min={7}
                max={365}
                value={days}
                onChange={(e) => setDays(Number(e.target.value))}
                onBlur={() => void set(data.mode)}
              />
            </label>
          </div>
          {data.rows.length === 0 ? (
            <p className="an-muted">Сейчас ничего не залежалось.</p>
          ) : (
            <table className="users-table">
              <thead>
                <tr>
                  <th>Товар</th>
                  <th className="num">Без продаж, дн</th>
                  <th className="num">Остаток</th>
                  <th className="num">Цена</th>
                  <th className="num">Скидка</th>
                  <th>Статус</th>
                </tr>
              </thead>
              <tbody>
                {data.rows.map((r) => (
                  <tr key={r.product_id}>
                    <td>
                      {r.name}
                      {r.kind && <span className="faint"> · {r.kind}</span>}
                    </td>
                    <td className="num tabular">{num(r.silent_days)}</td>
                    <td className="num tabular">{num(r.stock)}</td>
                    <td className="num">
                      <Money value={r.price} />
                    </td>
                    <td className="num tabular">{r.discount_pct ? `${r.discount_pct}%` : "—"}</td>
                    <td>
                      {r.status === "active" ? (
                        <Badge tone="accent">на ценнике</Badge>
                      ) : r.status === "held" ? (
                        <Badge tone="warn">удержано: {r.held}</Badge>
                      ) : (
                        <Badge tone="neutral">тень</Badge>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </>
      )}
    </section>
  );
}
