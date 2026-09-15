"use client";

import { useEffect, useState } from "react";
import type { Cart, CartGoal, CartItem, MissingItem, RefreshSummary, CartOptions } from "@/lib/types";
import { Badge, Button, Checkbox, Money, Switch } from "@/components/ui";
import { api } from "@/lib/api";
import { plural } from "@/lib/format";
import { TrashIcon, WarnIcon } from "@/components/icons";
import { ProductCard } from "./ProductCard";
import { POINTS, REFRESH } from "@/lib/brand";

interface Props {
  cart: Cart;
  busy: boolean;
  onSelect: (itemId: number, productId: number, qty?: number) => void;
  onExclude: (itemId: number, excluded: boolean) => void;
  onAlternative: (itemId: number, productId: number) => void;
  onDelete: (itemId: number) => void;
  onClear: () => void;
  /** Confirm, spending this many Refresh points (zero for none). */
  onConfirm: (redeemPoints: number, options: CartOptions) => void;
  onShowReceipt: () => void;
  onSpinoff: () => void;
}

const MISSING_REASON: Record<MissingItem["reason"], string> = {
  excluded: "вы выключили",
  // Every live shop is searched now, so a gap is a gap everywhere.
  not_found: "нет ни в одном магазине",
  out_of_stock: "закончился",
  nothing_selected: "ничего не выбрано",
};

export function CartView({
  cart,
  busy,
  onSelect,
  onExclude,
  onAlternative,
  onDelete,
  onClear,
  onConfirm,
  onShowReceipt,
  onSpinoff,
}: Props) {
  const confirmed = cart.status === "confirmed";
  const [options, setOptions] = useState<CartOptions>({});
  const [slotLocal, setSlotLocal] = useState("");
  const incomplete = cart.goals.filter((goal) => !goal.complete);

  // The take-back points: the one choice at confirmation. The balance is read when
  // a draft is shown; the cap is the rules' share of the total, and the
  // server refuses anything above it rather than trimming quietly.
  const [bonus, setBonus] = useState<RefreshSummary | null>(null);
  const [useBonus, setUseBonus] = useState(false);
  useEffect(() => {
    if (confirmed) return;
    let alive = true;
    api
      .refresh()
      .then((summary) => {
        if (alive) setBonus(summary);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [confirmed]);
  const maxPoints = bonus
    ? Math.max(
        0,
        Math.min(
          bonus.balance,
          Math.floor((Number(cart.total) * bonus.rules.max_redeem_share) / bonus.rules.point_value),
        ),
      )
    : 0;
  const spend = useBonus ? maxPoints : 0;

  // A confirmed basket is still rendered from live data every time it is
  // opened, so a position that was out of stock on Monday can be back on
  // Tuesday. The chat it belongs to is closed for good, which is the deal —
  // but a buyer told the rice is back needs somewhere to go with that.
  const gaps = cart.goals.some((goal) =>
    goal.missing.some((missing) => missing.reason !== "excluded"),
  );

  return (
    <section className="cart" aria-label="Корзина">
      {cart.goals.map((goal) => (
        <GoalBlock
          key={goal.id}
          goal={goal}
          // A list is priced across every shop now, so each line has to say
          // which counter it belongs to. With one shop the label is noise.
          showShop={cart.shops.length > 1}
          readOnly={confirmed}
          busy={busy}
          onSelect={onSelect}
          onExclude={onExclude}
          onAlternative={onAlternative}
          onDelete={onDelete}
        />
      ))}

      <footer className="cart-foot">
        {cart.shops.length > 1 && (
          <ul className="shop-totals">
            {cart.shops.map((shop) => (
              <li key={shop.source}>
                <span className="muted">{shop.source_name}</span>
                <Money value={shop.total} />
              </li>
            ))}
          </ul>
        )}

        <div className="cart-total">
          <span>Итого</span>
          <strong>
            <Money value={cart.total} />
          </strong>
        </div>

        {!confirmed && bonus && bonus.balance > 0 && (
          <div className="cart-bonus">
            <Switch
              checked={useBonus && maxPoints > 0}
              disabled={maxPoints === 0 || busy}
              label={
                maxPoints > 0
                  ? `Списать ${maxPoints} ${plural(maxPoints, "балл", "балла", "баллов")} ${REFRESH} (−${maxPoints * bonus.rules.point_value} с.)`
                  : `${POINTS}: ${bonus.balance} — на этот список списать не получится`
              }
              onChange={setUseBonus}
            />
            <span className="muted text-xs">
              у вас {bonus.balance} · не больше {Math.round(bonus.rules.max_redeem_share * 100)}% суммы
            </span>
            {spend > 0 && (
              <div className="cart-line cart-line--pay">
                <span>К оплате</span>
                <strong>
                  <Money value={Number(cart.total) - spend * bonus.rules.point_value} />
                </strong>
              </div>
            )}
          </div>
        )}

        {confirmed && cart.points_redeemed > 0 && (
          <>
            <div className="cart-line">
              <span>{POINTS} · {cart.points_redeemed}</span>
              <span>
                −<Money value={cart.discount} />
              </span>
            </div>
            <div className="cart-line cart-line--pay">
              <span>К оплате</span>
              <strong>
                <Money value={cart.to_pay} />
              </strong>
            </div>
          </>
        )}
        {confirmed && cart.points_earned > 0 && (
          <div className="cart-line cart-line--earned">
            <span>Начислено баллами за покупку</span>
            <span>+{cart.points_earned}</span>
          </div>
        )}

        {!confirmed && (
          <div className="cart-options">
            <label className="row">
              <input type="checkbox" checked={options.gift_wrap ?? false} onChange={(e) => setOptions({ ...options, gift_wrap: e.target.checked })} />
              <span>Это подарок — упаковать</span>
            </label>
            {options.gift_wrap && (
              <input className="field-input" value={options.gift_card ?? ""} maxLength={300} placeholder="Текст открытки (до 300 знаков)" onChange={(e) => setOptions({ ...options, gift_card: e.target.value })} />
            )}
            <div className="cart-options-row">
              <span className="muted text-sm">Самовывоз:</span>
              <select className="field-input" value={options.pickup_source ?? ""} onChange={(e) => setOptions({ ...options, pickup_source: e.target.value || undefined })}>
                <option value="">не нужен</option>
                {cart.shops.map((s) => (
                  <option key={s.source} value={s.source}>{s.source_name || s.source}</option>
                ))}
              </select>
              {options.pickup_source && (
                <input className="field-input" type="datetime-local" min={new Date().toISOString().slice(0, 16)} value={slotLocal} onChange={(e) => { setSlotLocal(e.target.value); setOptions({ ...options, pickup_slot: e.target.value ? new Date(e.target.value).toISOString() : undefined }); }} aria-label="Когда забрать" />
              )}
            </div>
          </div>
        )}
        {!confirmed && (
          <div className="cart-actions">
            <Button variant="ghost" size="sm" onClick={onClear} disabled={busy}>
              Очистить
            </Button>
            <Button
              variant="primary"
              onClick={() => onConfirm(spend, options)}
              busy={busy}
              disabled={cart.item_count === 0}
            >
              Подтвердить список
            </Button>
          </div>
        )}

        {!confirmed && incomplete.length > 0 && (
          <p className="notice notice-warning">
            <WarnIcon />{" "}
            {incomplete.length === 1 && incomplete[0]
              ? `Для «${incomplete[0].goal}» не хватает: ${incomplete[0].missing
                  .map((m) => m.query)
                  .join(", ")}`
              : `Не хватает позиций в задачах: ${incomplete
                  .map((goal) => `«${goal.goal}»`)
                  .join(", ")}`}
          </p>
        )}

        {confirmed && (
          <div className="cart-actions">
            <Button variant="secondary" onClick={onShowReceipt}>
              Показать список
            </Button>
            {gaps && (
              <Button variant="ghost" onClick={onSpinoff} disabled={busy}>
                Собрать недостающее в новом чате
              </Button>
            )}
          </div>
        )}
      </footer>
    </section>
  );
}

function GoalBlock({
  goal,
  showShop,
  readOnly,
  busy,
  onSelect,
  onExclude,
  onAlternative,
  onDelete,
}: {
  goal: CartGoal;
  showShop: boolean;
  readOnly: boolean;
  busy: boolean;
  onSelect: Props["onSelect"];
  onExclude: Props["onExclude"];
  onAlternative: Props["onAlternative"];
  onDelete: Props["onDelete"];
}) {
  const required = goal.items.filter((item) => item.role === "core");
  const optional = goal.items.filter((item) => item.role === "optional");

  return (
    <article className="goal">
      <header className="goal-head">
        <h3 className="goal-title">{goal.goal}</h3>
        <Completeness goal={goal} />
      </header>

      {/* What to buy, stated plainly before any product is proposed. The
          detailed picks live below; this is the part you read out loud. */}
      <div className="needs">
        <p className="needs-title">Что понадобится</p>

        <ul className="needs-list">
          {required.map((item) => (
            <NeedRow key={item.id} item={item} />
          ))}
        </ul>

        {/* Split rather than tagged one by one: "вот без чего не обойтись" and
            "вот что улучшит" are two different lists, and the buyer standing in
            a shop reads the first one. */}
        {optional.length > 0 && (
          <>
            <p className="needs-title needs-title-soft">По желанию</p>
            <ul className="needs-list">
              {optional.map((item) => (
                <NeedRow key={item.id} item={item} />
              ))}
            </ul>
          </>
        )}
      </div>

      <ul className="goal-items">
        {goal.items.map((item) => (
          <ItemRow
            key={item.id}
            showShop={showShop}
            item={item}
            readOnly={readOnly}
            busy={busy}
            onSelect={onSelect}
            onExclude={onExclude}
            onDelete={onDelete}
          />
        ))}
      </ul>

      {goal.missing.length > 0 && (
        <div className="missing">
          <p className="missing-title">
            Чтобы полноценно закрыть задачу, не хватает:
          </p>
          <ul className="missing-list">
            {goal.missing.map((missing) => (
              <li key={missing.item_id} className="missing-item">
                <div className="row row-wrap">
                  <strong>{missing.query}</strong>
                  <span className="faint text-sm">
                    {MISSING_REASON[missing.reason]}
                  </span>
                </div>

                {missing.alternatives.length > 0 && (
                  <ul className="alternatives">
                    {missing.alternatives.map((alternative) => (
                      <li key={alternative.product_id}>
                        <span className="alternative-name">
                          {alternative.name}
                          {/* The same rule as the product card: a lower price
                              never appears without the expiry that caused it. */}
                          {alternative.discount_reason && (
                            <span className="alternative-why">
                              {alternative.discount_reason}
                            </span>
                          )}
                        </span>
                        <span className="muted text-sm">
                          {alternative.source_name}
                        </span>
                        {alternative.old_price && (
                          <s className="muted text-sm">
                            <Money value={alternative.old_price} />
                          </s>
                        )}
                        <Money value={alternative.price} />
                        {readOnly ? (
                          <span className="faint text-sm">есть сейчас</span>
                        ) : (
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={busy}
                            onClick={() =>
                              onAlternative(
                                missing.item_id,
                                alternative.product_id,
                              )
                            }
                          >
                            Взять здесь
                          </Button>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
    </article>
  );
}

/** Shows how much of a task is actually covered, not just how much was found. */
function Completeness({ goal }: { goal: CartGoal }) {
  if (goal.core_total === 0) {
    return null;
  }

  const percent = Math.round((goal.core_ready / goal.core_total) * 100);

  return (
    <div className="completeness">
      <div
        className="completeness-bar"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={goal.core_total}
        aria-valuenow={goal.core_ready}
        aria-label={`Собрано ${goal.core_ready} из ${goal.core_total} обязательных позиций`}
      >
        <span
          className={
            goal.complete && goal.needs_check === 0 ? "fill fill-ok" : "fill fill-warn"
          }
          style={{ width: `${percent}%` }}
        />
      </div>
      <span className="text-sm muted tabular">
        {goal.core_ready}/{goal.core_total}
      </span>
      {/* Three different truths, told apart. "всё есть" is reserved for the
          case where nothing at all is missing — printing it above a position
          marked "не нашлось" contradicts the screen the buyer is looking at. */}
      {!goal.complete ? (
        <Badge tone="warn">неполный</Badge>
      ) : goal.needs_check > 0 ? (
        <Badge tone="warn">проверьте количества</Badge>
      ) : goal.optional_missing > 0 ? (
        <Badge tone="ok">
          всё нужное есть, кроме {goal.optional_missing} по желанию
        </Badge>
      ) : (
        <Badge tone="ok">всё есть</Badge>
      )}
    </div>
  );
}

/** One line of the requirements list: what to buy and how much. */
function NeedRow({ item }: { item: CartItem }) {
  const ok = needState(item) === "ok";

  return (
    <li className={ok ? "need" : "need need-off"}>
      <span className="need-mark" aria-hidden="true">
        {ok ? "✓" : "—"}
      </span>
      <span className="need-name">{item.query}</span>
      <span className="need-qty tabular">{amountOf(item)}</span>
      <span className="need-note">{needNote(item)}</span>
    </li>
  );
}

/** Whether this position will actually end up in the basket. */
function needState(item: CartItem): "ok" | "off" {
  if (item.excluded || item.options.length === 0) return "off";
  return item.options.some((option) => option.chosen && !option.issue)
    ? "ok"
    : "off";
}

function needNote(item: CartItem): string {
  if (item.excluded) return "выключено";
  if (item.options.length === 0) return "не нашлось";
  if (!item.options.some((option) => option.chosen && !option.issue)) {
    return "ничего не выбрано";
  }
  return item.coverage_verified ? "" : "проверьте количество";
}

function amountOf(item: CartItem): string {
  if (!item.requested_qty || Number(item.requested_qty) <= 0) return "";
  return `${trimNumber(item.requested_qty)} ${item.requested_unit ?? ""}`.trim();
}

/** Trims "2.000" down to "2" without turning "0.5" into "1". */
function trimNumber(raw: string): string {
  const value = Number(raw);
  return Number.isFinite(value) ? String(value) : raw;
}

function ItemRow({
  item,
  showShop,
  readOnly,
  busy,
  onSelect,
  onExclude,
  onDelete,
}: {
  item: CartItem;
  showShop: boolean;
  readOnly: boolean;
  busy: boolean;
  onSelect: Props["onSelect"];
  onExclude: Props["onExclude"];
  onDelete: Props["onDelete"];
}) {
  const [open, setOpen] = useState(false);
  const chosen = item.options.filter((option) => option.chosen);
  const unavailable = item.options.length === 0;

  // Picking another variant answers the same position, so it takes the count
  // that position already has. Sending one made «нужно 6 шт» quietly become a
  // single bottle the moment the buyer preferred a different one — the line
  // still said six and the total was for one.
  const heldQty = Math.max(1, chosen[0]?.qty ?? 1);

  const needed =
    item.requested_qty && Number(item.requested_qty) > 0
      ? `${trimNumber(item.requested_qty)} ${item.requested_unit ?? ""}`.trim()
      : "";

  return (
    <li className={item.excluded ? "item item-off" : "item"}>
      <div className="item-head">
        {!readOnly && (
          <Checkbox
            checked={!item.excluded}
            disabled={busy || unavailable}
            label={
              item.excluded
                ? `Вернуть «${item.query}» в список`
                : `Убрать «${item.query}» из списка`
            }
            onChange={(next) => onExclude(item.id, !next)}
          />
        )}

        <div className="item-name">
          <span className="item-query">{item.query}</span>
          {/* What to buy and how much is the point of the list, so it is set
              in the line itself rather than hidden under the product. */}
          {needed && <span className="item-need tabular">{needed}</span>}
          {showShop && <Badge>{item.source_name}</Badge>}
          {item.role === "optional" && <Badge>по желанию</Badge>}
        </div>

        <span className="item-total">
          <Money value={item.total} />
        </span>

        {!readOnly && (
          <Button
            variant="ghost"
            size="sm"
            className="btn-icon"
            aria-label={`Удалить «${item.query}»`}
            disabled={busy}
            onClick={() => onDelete(item.id)}
          >
            <TrashIcon />
          </Button>
        )}
      </div>

      {/* A position moved to another shop says so in its own line: a card
          from «Ватан» in a list built for «Садбарг», with no word about it,
          reads as a mistake rather than as the gap it closed. */}
      {item.note && <p className="item-moved">{item.note}</p>}

      {chosen.length > 0 && (
        <ul className="pcard-grid pcard-grid--chosen">
          {chosen.map((option) => (
            <li key={option.product_id}>
              <ProductCard option={option} selectable={false} busy={busy} />

              {option.issue ? (
                <Badge tone="danger">{option.issue}</Badge>
              ) : (
                <>
                  {!readOnly && (
                    <span className="qty">
                      <Button
                        size="sm"
                        variant="ghost"
                        className="btn-icon"
                        aria-label="Меньше"
                        disabled={busy}
                        onClick={() =>
                          onSelect(
                            item.id,
                            option.product_id,
                            Math.max(0, (option.qty ?? 1) - 1),
                          )
                        }
                      >
                        −
                      </Button>
                      <span className="tabular">{option.qty ?? 1}</span>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="btn-icon"
                        aria-label="Больше"
                        disabled={busy}
                        onClick={() =>
                          onSelect(item.id, option.product_id, (option.qty ?? 1) + 1)
                        }
                      >
                        +
                      </Button>
                    </span>
                  )}
                </>
              )}
            </li>
          ))}
        </ul>
      )}

      {item.coverage && !item.excluded && (
        <p
          className={
            item.coverage_verified ? "item-coverage" : "item-coverage warn"
          }
        >
          {!item.coverage_verified && <WarnIcon />}
          {item.coverage}
        </p>
      )}

      {unavailable && <p className="item-issue">{item.issue}</p>}

      {!readOnly && item.options.length > 1 && (
        <>
          <button
            type="button"
            className="options-toggle"
            aria-expanded={open}
            onClick={() => setOpen((value) => !value)}
          >
            {open ? "Скрыть варианты" : `Другие варианты (${item.options.length})`}
          </button>

          {open && (
            <ul className="pcard-grid">
              {item.options.map((option) => (
                <li key={option.product_id}>
                  <ProductCard
                    option={option}
                    selectable
                    busy={busy}
                    onToggle={(next) =>
                      onSelect(item.id, option.product_id, next ? heldQty : 0)
                    }
                  />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </li>
  );
}
