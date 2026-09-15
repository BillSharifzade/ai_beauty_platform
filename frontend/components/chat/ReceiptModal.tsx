"use client";

import type { Cart } from "@/lib/types";
import { Button, Dialog, Money } from "@/components/ui";
import { POINTS } from "@/lib/brand";

/**
 * The confirmed list, grouped the way it will be used: one section per shop,
 * because the buyer walks into them one at a time.
 */
export function ReceiptModal({
  cart,
  onClose,
}: {
  cart: Cart;
  onClose: () => void;
}) {
  const bySource = new Map<string, { name: string; lines: Line[] }>();

  for (const goal of cart.goals) {
    for (const item of goal.items) {
      if (item.excluded) continue;

      for (const option of item.options) {
        if (!option.chosen || option.issue) continue;

        const group = bySource.get(item.source) ?? {
          name: item.source_name || item.source,
          lines: [],
        };
        group.lines.push({
          key: `${item.id}-${option.product_id}`,
          name: option.name,
          goal: goal.goal,
          qty: option.qty ?? 1,
          total: option.line_total ?? option.price,
        });
        bySource.set(item.source, group);
      }
    }
  }

  const shops = [...bySource.entries()];

  return (
    <Dialog
      title="Ваш заказ"
      onClose={onClose}
      footer={
        <Button variant="primary" onClick={onClose}>
          Готово
        </Button>
      }
    >
      {cart.confirmed_at && (
        <p className="faint text-sm receipt-date">
          Зафиксирован {formatDate(cart.confirmed_at)}
        </p>
      )}

      {shops.map(([source, group]) => (
        <section key={source} className="receipt-shop">
          <h3 className="receipt-shop-name">{group.name}</h3>
          <ul className="receipt-lines">
            {group.lines.map((line) => (
              <li key={line.key}>
                <span className="receipt-line-name">
                  {line.name}
                  <span className="faint text-sm"> · {line.goal}</span>
                </span>
                {line.qty > 1 && (
                  <span className="faint tabular">×{line.qty}</span>
                )}
                <Money value={line.total} />
              </li>
            ))}
          </ul>
          <div className="receipt-subtotal">
            <span className="muted">Подытог</span>
            <Money value={subtotalOf(group.lines)} />
          </div>
        </section>
      ))}

      <div className="receipt-total">
        <span>Итого</span>
        <strong>
          <Money value={cart.total} />
        </strong>
      </div>

      {cart.points_redeemed > 0 && (
        <>
          <div className="cart-line">
            <span>{POINTS} · {cart.points_redeemed}</span>
            <span>
              −<Money value={cart.discount} />
            </span>
          </div>
          <div className="receipt-total">
            <span>К оплате</span>
            <strong>
              <Money value={cart.to_pay} />
            </strong>
          </div>
        </>
      )}
      {cart.points_earned > 0 && (
        <p className="cart-line cart-line--earned">
          <span>Начислено баллами за покупку</span>
          <span>+{cart.points_earned}</span>
        </p>
      )}

      {cart.unavailable.length > 0 && (
        <div className="notice notice-warning receipt-missing">
          Не вошло в список:{" "}
          {cart.unavailable.map((entry) => entry.query).join(", ")}
        </div>
      )}
    </Dialog>
  );
}

interface Line {
  key: string;
  name: string;
  goal: string;
  qty: number;
  total: string;
}

function subtotalOf(lines: Line[]): number {
  return lines.reduce((sum, line) => sum + Number(line.total ?? 0), 0);
}

function formatDate(raw: string): string {
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;

  return date.toLocaleString("ru-RU", {
    day: "numeric",
    month: "long",
    hour: "2-digit",
    minute: "2-digit",
  });
}
