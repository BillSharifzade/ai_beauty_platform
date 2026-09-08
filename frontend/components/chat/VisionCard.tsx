"use client";

import type { VisionResult, VisionMatch, VisionCandidate } from "@/lib/types";
import { Button } from "@/components/ui";

/**
 * What the shop found in a photograph.
 *
 * Three things are kept separate on purpose, because merging any two of them
 * is the failure this feature exists to avoid:
 *
 *   what was read off the label — the assistant's understanding, which can be
 *   wrong and which the person can correct;
 *   what we have exactly — the thing photographed, on our shelf;
 *   what we offer instead — a substitute, labelled as one, with the reason.
 *
 * A single merged list of "results" gives a buyer no way to tell which entry
 * is the product they photographed and which is our suggestion. They find out
 * when it arrives.
 */
export function VisionCard({
  result,
  onAsk,
  onDismiss,
}: {
  result: VisionResult;
  onAsk?: (text: string) => void;
  onDismiss?: () => void;
}) {
  const kindText: Record<string, string> = {
    single_product: "средство на фото",
    shelf: "полка",
    list_screenshot: "список",
    receipt: "чек",
    face_photo: "фотография кожи",
    unclear: "разобрать не удалось",
  };

  return (
    <section className="vision" aria-label="Что нашлось по фотографии">
      <header className="vision-head">
        <h3>Разобрал фотографию</h3>
        <span className="vision-kind">{kindText[result.kind] ?? result.kind}</span>
        {onDismiss && (
          <Button variant="ghost" size="sm" onClick={onDismiss}>
            Убрать
          </Button>
        )}
      </header>

      {result.notes && <p className="vision-notes">{result.notes}</p>}

      {/* A refusal about the picture itself. Shown instead of the "nothing
          recognised" line, because nothing was meant to be recognised: a photo
          of skin is not a photo of a product, and pretending to read a skin
          type off it is the substitution this product refuses to make. */}
      {result.notice && (
        <p
          className={
            result.notice_code === "face_refused"
              ? "vision-notice vision-notice--refusal"
              : "vision-notice"
          }
        >
          {result.notice}
        </p>
      )}

      {result.matches.length === 0 && !result.notice && (
        <p className="vision-empty">
          На фотографии не удалось разобрать ни одного средства. Попробуйте снять
          этикетку прямо и поближе — или просто напишите, что нужно.
        </p>
      )}

      {result.matches.map((m, i) => (
        <Match key={i} match={m} onAsk={onAsk} />
      ))}
    </section>
  );
}

function Match({ match, onAsk }: { match: VisionMatch; onAsk?: (t: string) => void }) {
  const it = match.item;
  const actives = (it.actives ?? [])
    .map((a) => (a.percent ? `${a.name} ${a.percent}%` : a.name))
    .filter(Boolean);

  const title =
    [it.brand, it.product_type].filter(Boolean).join(" ") || it.raw_label || "средство";

  return (
    <article className="vision-match">
      <header>
        <h4>{title}</h4>
        {it.volume_ml > 0 && <span className="vision-meta">{it.volume_ml} мл</span>}
        {it.spf > 0 && <span className="vision-meta">SPF {it.spf}</span>}
        {it.shade && <span className="vision-meta">оттенок {it.shade}</span>}
      </header>

      {actives.length > 0 && (
        <p className="vision-actives">Состав по этикетке: {actives.join(", ")}</p>
      )}

      {/* The model's own doubt, shown rather than hidden. A reader who knows
          the label was blurry can decide whether to trust the match. */}
      {it.uncertainty && <p className="vision-doubt">Разобрал не полностью: {it.uncertainty}</p>}

      {match.exact && match.exact.length > 0 && (
        <div className="vision-group">
          <span className="label">Это есть у нас</span>
          {match.exact.map((c) => (
            <Candidate key={c.product_id} c={c} />
          ))}
        </div>
      )}

      {match.analogues && match.analogues.length > 0 && (
        <div className="vision-group">
          <span className="label">Не то же самое, но по тому же составу</span>
          {match.analogues.map((c) => (
            <Candidate key={c.product_id} c={c} />
          ))}
        </div>
      )}

      {match.notice && (
        <p
          className={
            match.notice_code === "shade_refused"
              ? "vision-notice vision-notice--refusal"
              : "vision-notice"
          }
        >
          {match.notice}
        </p>
      )}

      {onAsk && (
        <Button variant="ghost" size="sm" onClick={() => onAsk(askAbout(match, title, actives))}>
          Спросить об этом в чате
        </Button>
      )}
    </article>
  );
}

/**
 * The question the button sends.
 *
 * It used to send «Подбери что-нибудь вместо: …», which the planner read as
 * a shopping request and answered with a substitute — for a product that
 * was on the shelf. The message now says what it is about («по фото»), so
 * the server hands it to the consultant, which has the reading, and asks the
 * question a buyer actually has: is it here, and if not, what is close.
 */
function askAbout(match: VisionMatch, title: string, actives: string[]): string {
  const exact = match.exact?.[0];
  if (exact) return `По фото: расскажите про ${exact.name} — цена, наличие, для чего.`;
  const what = actives.length > 0 ? `${title} (${actives.join(", ")})` : title;
  return `По фото: есть ли у вас ${what}? Если нет, что есть похожего по составу?`;
}

function Candidate({ c }: { c: VisionCandidate }) {
  return (
    <div className="vision-item">
      <div>
        <span className="vision-item-name">{c.name}</span>
        {/* The reason is written by the matcher from the fields, never by a
            model after the fact — it is the only thing that lets a buyer judge
            a substitution rather than accept it. */}
        <span className="vision-item-why">{c.why}</span>
      </div>
      <div className="vision-item-right">
        <span className="tabular">{c.price}</span>
        <span className={c.available > 0 ? "vision-stock" : "vision-stock vision-stock--out"}>
          {c.available > 0 ? `${c.available} шт` : "нет"}
        </span>
      </div>
    </div>
  );
}
