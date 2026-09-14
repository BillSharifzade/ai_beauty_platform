"use client";

import { useState, type MouseEvent } from "react";
import type { CartOption, ProductGuide } from "@/lib/types";
import { Badge, Money } from "@/components/ui";
import { api } from "@/lib/api";
import { ProductGuideView } from "@/components/ProductGuideView";

/**
 * One offered product, as a card.
 *
 * The list used to be rows: a checkbox, a name clipped with an ellipsis, a
 * price. That shape works when the choice is between quantities of the same
 * thing, and fails here — cosmetics are chosen by looking. Two serums differing
 * only in the active are indistinguishable as two lines of text, and the buyer
 * picks the cheaper one because price is the only thing the row let them
 * compare.
 *
 * So the card leads with a picture, and every fact under it is one a person
 * uses to tell jars apart: who makes it, what is in it, how much of it there
 * is. The picture is usually missing — a catalogue is photographed over months
 * — which is the whole reason the empty state is designed rather than left to
 * a broken-image box. A card with no photograph has to look finished, because
 * for a long while most of them will be that card.
 */
export function ProductCard({
  option,
  selectable,
  busy,
  onToggle,
}: {
  option: CartOption;
  selectable: boolean;
  busy: boolean;
  onToggle?: (chosen: boolean) => void;
}) {
  const name = shortName(option);

  // An active the name already says is not worth a chip. The catalogue names
  // products after their active — "пенка для умывания центелла" — so printing
  // the chip unconditionally puts "центелла" on the card twice and spends the
  // one row that could have carried something the buyer does not already know.
  const actives = (option.actives ?? []).filter(
    (a) => !name.toLowerCase().includes(a.name.toLowerCase()),
  );

  const out = option.stock <= 0;
  const disabled = busy || out || !selectable;

  const className = [
    "pcard",
    option.chosen ? "pcard--on" : "",
    out ? "pcard--out" : "",
    selectable ? "pcard--pick" : "",
  ]
    .filter(Boolean)
    .join(" ");

  // The whole card is the hit target when it is a choice, and a plain article
  // when it is not — rather than a card with a small checkbox in the corner,
  // which is a 24px target for a decision the entire card is about.
  const Tag = selectable ? "button" : "article";

  return (
    <Tag
      type={selectable ? "button" : undefined}
      className={className}
      disabled={selectable ? disabled : undefined}
      aria-pressed={selectable ? option.chosen : undefined}
      onClick={selectable ? () => onToggle?.(!option.chosen) : undefined}
    >
      <Shot option={option} />

      <div className="pcard-body">
        {option.brand && <span className="pcard-brand">{option.brand}</span>}
        <span className="pcard-name">{name}</span>

        {actives.length > 0 && (
          <ul className="pcard-actives">
            {actives.map((a) => (
              <li key={a.name}>
                {a.name}
                {a.percent ? ` ${trim(a.percent)}%` : ""}
              </li>
            ))}
          </ul>
        )}

        <div className="pcard-meta">
          {option.volume_ml && <span>{trim(option.volume_ml)} мл</span>}
          {option.spf ? <span>SPF {option.spf}</span> : null}
        </div>

        {option.stores && option.stores.length > 0 && (
          <span className="pcard-stores">в наличии: {option.stores.join(", ")}</span>
        )}

        <div className="pcard-foot">
          <strong className="pcard-price">
            {option.old_price && (
              <s className="pcard-was">
                <Money value={option.old_price} />
              </s>
            )}
            <Money value={option.price} />
          </strong>
          {out ? (
            <Badge tone="danger">нет</Badge>
          ) : option.stock <= 3 ? (
            /* A low number is worth printing; a high one is noise. "27 шт" on
               a card tells a buyer nothing they will act on, "2 шт" does. */
            <span className="pcard-left">осталось {option.stock}</span>
          ) : null}
        </div>

        {/* Why it is cheaper, in the same breath as the price.
            The reason is written by the shop's own agent from the batch's date
            — «срок годности до 12.11 — скидка 20%» — and it is never dropped to
            make the card tidier. A struck-through price with no explanation
            reads as a promotion, and this is not one: it is stock with a date
            on it, and the buyer is entitled to know that before they take it
            home. */}
        {option.discount_reason && (
          <span className="pcard-why">{option.discount_reason}</span>
        )}

        <HowToUse productId={option.product_id} />
        <AlertButton productId={option.product_id} />
      </div>

      {option.chosen && (
        <span className="pcard-check" aria-hidden="true">
          ✓
        </span>
      )}
    </Tag>
  );
}

/**
 * The photograph, or what stands in for it.
 *
 * The stand-in is derived from the product id, so a given product keeps the
 * same wash every time it is drawn and a grid of unphotographed products reads
 * as a set of distinct things rather than as one repeated placeholder. It is a
 * deliberate surface, not an error state — nothing here says "missing".
 */
function Shot({ option }: { option: CartOption }) {
  if (option.image_url) {
    return (
      <div className="pcard-shot">
        {/* Not next/image: these URLs come from supplier feeds and brand sites
            that are not in the remote-patterns allowlist, and adding a wildcard
            to load them through the optimizer would proxy arbitrary hosts. */}
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img
          src={option.image_url}
          alt={option.image_alt ?? option.name}
          loading="lazy"
          decoding="async"
        />
      </div>
    );
  }

  const hue = (Number(option.product_id) * 47) % 90;

  return (
    <div
      className="pcard-shot pcard-shot--empty"
      style={{ "--wash": `${300 + hue - 45}` } as React.CSSProperties}
      aria-hidden="true"
    >
      <svg viewBox="0 0 32 40" width="28" height="35" fill="none">
        <path
          d="M13 3h6v5l4 5v22a2 2 0 0 1-2 2H11a2 2 0 0 1-2-2V13l4-5V3Z"
          stroke="currentColor"
          strokeWidth="1.4"
          strokeLinejoin="round"
        />
        <path d="M9 24h14" stroke="currentColor" strokeWidth="1.4" opacity=".5" />
      </svg>
    </div>
  );
}

/**
 * The name with the parts the card already prints taken out of it.
 *
 * The catalogue stores a name built for a shelf label — "Loya пенка для
 * умывания центелла, 150 мл" — where brand and volume are baked in because a
 * label has nowhere else to put them. A card does: the brand is the eyebrow
 * above and the volume is in the meta row below. Left alone, both appear
 * twice, and the duplication crowds out the only part that distinguishes one
 * card from the next — which is exactly what the two-line clamp then cuts.
 *
 * Both are removed only when they demonstrably match the fields being shown,
 * so a name that does not follow the pattern is passed through untouched
 * rather than trimmed by guesswork.
 */
function shortName(option: CartOption): string {
  let name = option.name;

  if (option.brand && name.toLowerCase().startsWith(option.brand.toLowerCase())) {
    name = name.slice(option.brand.length).trimStart();
  }

  if (option.volume_ml) {
    // Matched literally rather than by pattern: a decimal volume ("0.5") would
    // otherwise contribute a "." that matches any character.
    const tail = `, ${trim(option.volume_ml)} мл`;
    if (name.endsWith(tail)) {
      name = name.slice(0, -tail.length);
    }
  }

  return name.trim() || option.name;
}

/** "15.00" → "15", but "0.5" stays "0.5". */
function trim(raw: string): string {
  const value = Number(raw);
  return Number.isFinite(value) ? String(value) : raw;
}


/**
 * «Как пользоваться» on the card, fetched when opened: most products have
 * no guide yet, and a card must not pay for one it will not show.
 */
function HowToUse({ productId }: { productId: number }) {
  const [state, setState] = useState<"idle" | "loading" | "none" | "open">("idle");
  const [guide, setGuide] = useState<ProductGuide | null>(null);

  if (state === "none") return null;
  const open = (e: MouseEvent) => {
    e.stopPropagation();
    e.preventDefault();
    if (state === "open") {
      setState("idle");
      return;
    }
    if (guide) {
      setState("open");
      return;
    }
    setState("loading");
    api
      .productGuide(productId)
      .then((g) => {
        setGuide(g);
        setState("open");
      })
      .catch(() => setState("none"));
  };
  return (
    <span className="pcard-howto" onClick={(e) => e.stopPropagation()}>
      <button type="button" className="pcard-howto-btn" onClick={open}>
        {state === "loading" ? "…" : state === "open" ? "Скрыть" : "Как пользоваться"}
      </button>
      {state === "open" && guide && <ProductGuideView guide={guide} compact />}
    </span>
  );
}


/** «Сообщить, когда подешевеет» — one alert per product per person. */
function AlertButton({ productId }: { productId: number }) {
  const [on, setOn] = useState(false);
  const [busy, setBusy] = useState(false);
  return (
    <button
      type="button"
      className="pcard-alert"
      aria-pressed={on}
      disabled={busy}
      onClick={(e) => {
        e.stopPropagation();
        setBusy(true);
        const req = on ? api.deletePriceAlert(productId) : api.setPriceAlert(productId);
        void req.then(() => setOn(!on)).catch(() => {}).finally(() => setBusy(false));
      }}
    >
      {on ? "Сообщу, когда подешевеет ✓" : "Сообщить, когда подешевеет"}
    </button>
  );
}
