"use client";

import { Button } from "@/components/ui";
import type { PlanView } from "@/lib/types";
import { Thumb } from "@/components/Thumb";

/**
 * The list of positions the buyer is asked to agree to, before anything is
 * priced or reserved.
 *
 * Each line shows the product it stands for — its photograph and its name —
 * not the category it was searched by. The category stays underneath as the
 * small print, because it is what the buyer asked for and what a wrong pick
 * has to be judged against.
 */
export function PlanCard({
  plan,
  approvable,
  busy,
  onApprove,
}: {
  plan: PlanView;
  /** Older lists stay on screen as history but can no longer be approved. */
  approvable: boolean;
  busy: boolean;
  onApprove: () => void;
}) {
  return (
    <div className={approvable ? "plan" : "plan plan-past"}>
      {plan.goal && <p className="plan-goal">{plan.goal}</p>}

      <ul className="plan-items">
        {plan.items.map((item, index) => (
          <li className="plan-item" key={`${item.query}-${index}`}>
            <Thumb src={item.image_url} seed={item.product_id ?? index} size={56} />
            <span className="plan-name">
              {item.picked || item.query}
              {item.picked && <span className="plan-query">{item.query}</span>}
              {item.reason && <span className="plan-reason">{item.reason}</span>}
            </span>
            <span className="plan-amount">
              {item.price ? <span className="plan-price tabular">{formatPrice(item.price)}</span> : null}
              {amountOf(item.qty, item.unit)}
            </span>
            {item.optional && <span className="plan-optional">необязательно</span>}
          </li>
        ))}
      </ul>

      {approvable && (
        <div className="plan-actions">
          <Button variant="primary" onClick={onApprove} disabled={busy}>
            Да, собирай
          </Button>
          <p className="plan-hint">Если что-то не так — напишите, что поправить.</p>
        </div>
      )}
    </div>
  );
}

/** "88,00 с." the way every other price on the screen is written. */
function formatPrice(v: number): string {
  return `${v.toFixed(2).replace(".", ",")} с.`;
}

/** "1 кг", "1,2 кг", "" when the planner gave no amount to show. */
function amountOf(qty?: number, unit?: string): string {
  if (!qty || qty <= 0) return "";
  const rounded = Math.round(qty * 1000) / 1000;
  const text = String(rounded).replace(".", ",");
  return unit ? `${text} ${unit}` : text;
}
