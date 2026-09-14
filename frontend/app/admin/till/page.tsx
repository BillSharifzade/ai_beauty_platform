"use client";

import { useState } from "react";
import { api } from "@/lib/api";
import type { TillReceipt } from "@/lib/types";
import { Button, TextInput } from "@/components/ui";
import { Explain } from "@/components/Explain";
import { num } from "@/lib/format";

/**
 * Касса: номер чека → покупатель по телефону → «клиенту заканчивается X».
 * The QR on a printed receipt carries its number; typing it works the same.
 */
export default function TillPage() {
  const [receiptId, setReceiptId] = useState("");
  const [phone, setPhone] = useState("");
  const [receipt, setReceipt] = useState<TillReceipt | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const find = async () => {
    setBusy(true);
    setError("");
    try {
      setReceipt(await api.tillReceipt(Number(receiptId)));
    } catch (e) {
      setReceipt(null);
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const link = async () => {
    setBusy(true);
    setError("");
    try {
      setReceipt(await api.tillLink(Number(receiptId), phone));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Касса</h2>
        <span className="an-muted">привязать чек к покупателю и увидеть, что у него заканчивается</span>
      </div>
      <section className="panel">
        <div className="row row-wrap">
          <TextInput value={receiptId} inputMode="numeric" placeholder="Номер чека" aria-label="Номер чека" onChange={(e) => setReceiptId(e.target.value.replace(/\D/g, ""))} onKeyDown={(e) => { if (e.key === "Enter") void find(); }} />
          <Button variant="secondary" busy={busy} disabled={!receiptId} onClick={() => void find()}>Найти</Button>
          <TextInput value={phone} inputMode="tel" placeholder="Телефон покупателя" aria-label="Телефон" onChange={(e) => setPhone(e.target.value)} />
          <Button variant="primary" busy={busy} disabled={!receiptId || phone.replace(/\D/g, "").length < 9} onClick={() => void link()}>Привязать</Button>
        </div>
        <Explain title="Что происходит">Чек получает ссылку на профиль; следующие чеки этого человека привязываются сами. Расчёт «заканчивается» обновляется ночью и по кнопке в каталоге.</Explain>
        {error && <p className="notice notice-danger">{error}</p>}
        {receipt && (
          <div className="prompts-grid" style={{ marginTop: "var(--space-4)" }}>
            <div>
              <h3 className="panel-title">Чек №{receipt.id}</h3>
              <p className="an-muted text-sm">{new Date(receipt.sold_at).toLocaleString("ru-RU")} · {receipt.shop} · {num(receipt.total)}</p>
              <table className="users-table">
                <tbody>
                  {receipt.lines.map((l) => (
                    <tr key={`${l.product_id}-${l.qty}`}><td>{l.name}</td><td className="num tabular">×{l.qty}</td><td className="num tabular">{num(l.unit_price)}</td></tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div>
              <h3 className="panel-title">Покупатель</h3>
              {receipt.customer ? (
                <>
                  <p>{receipt.customer.name || "Без имени"} · <span className="tabular">{receipt.customer.phone}</span></p>
                  {receipt.customer.ending.length === 0 ? (
                    <p className="an-muted text-sm">По расчёту ничего не заканчивается.</p>
                  ) : (
                    <ul className="prompt-list">
                      {receipt.customer.ending.map((e) => (
                        <li className="prompt-row" key={e.name + e.ends_on}>
                          <span className="prompt-rank">{e.status === "expired" ? "!" : "·"}</span>
                          <span className="prompt-text"><span>{e.name}</span><span className="an-muted text-xs">{e.status === "expired" ? "срок вышел" : e.days_left < 0 ? `закончился ${-e.days_left} дн. назад` : `хватит ещё ${e.days_left} дн.`}</span></span>
                          <span />
                        </li>
                      ))}
                    </ul>
                  )}
                </>
              ) : (
                <p className="an-muted text-sm">Чек ни к кому не привязан — введите телефон и нажмите «Привязать».</p>
              )}
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
