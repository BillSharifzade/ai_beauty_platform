"use client";

import { useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { CompatResult, ProductHit } from "@/lib/types";
import { Button, TextInput } from "@/components/ui";
import { CloseIcon } from "@/components/icons";
import { Thumb } from "@/components/Thumb";

/**
 * «Можно ли это вместе?»
 *
 * Type what you use, pick it from the shelf, press the button. The answer
 * lists only the pairs the actives table calls conflicts — acids with
 * retinol and the like — and says how to separate them. A product nobody
 * can find on the shelf is listed as unresolved, not guessed about.
 */
export function CompatChecker() {
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<ProductHit[]>([]);
  const [chosen, setChosen] = useState<ProductHit[]>([]);
  const [names, setNames] = useState<string[]>([]);
  const [result, setResult] = useState<CompatResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  // Search as you type, a beat after the last keystroke.
  useEffect(() => {
    const q = query.trim();
    if (q.length < 2) {
      setHits([]);
      return;
    }
    const id = setTimeout(() => {
      api
        .searchProducts(q)
        .then((list) => setHits(list.filter((h) => !chosen.some((c) => c.id === h.id))))
        .catch(() => setHits([]));
    }, 250);
    return () => clearTimeout(id);
  }, [query, chosen]);

  const add = (hit: ProductHit) => {
    setChosen((list) => [...list, hit]);
    setQuery("");
    setHits([]);
    setResult(null);
  };

  const addName = () => {
    const name = query.trim();
    if (!name) return;
    setNames((list) => [...list, name]);
    setQuery("");
    setHits([]);
    setResult(null);
  };

  const check = async () => {
    setBusy(true);
    setError("");
    try {
      setResult(await api.compat(chosen.map((c) => c.id), names));
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось проверить");
    } finally {
      setBusy(false);
    }
  };

  const count = chosen.length + names.length;

  return (
    <div className="card compat">
      <div className="compat-search">
        <TextInput
          value={query}
          placeholder="Начните вводить: ретинол, тонер, крем…"
          aria-label="Найти средство"
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              if (hits[0]) add(hits[0]);
              else addName();
            }
          }}
        />
        {hits.length > 0 && (
          <ul className="compat-hits" role="listbox">
            {hits.map((h) => (
              <li key={h.id} role="option" aria-selected={false}>
                <button type="button" className="compat-hit" onClick={() => add(h)}>
                  <Thumb src={h.image_url} seed={h.id} size={32} />
                  <span className="compat-hit-text">
                    <span>{h.name}</span>
                    <span className="faint text-xs">
                      {[h.brand, h.product_type].filter(Boolean).join(" · ")}
                      {!h.in_stock ? " · нет в наличии" : ""}
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {count > 0 && (
        <ul className="compat-chosen">
          {chosen.map((c) => (
            <li key={c.id} className="compat-item">
              <Thumb src={c.image_url} seed={c.id} size={28} />
              <span className="compat-item-name">{c.name}</span>
              <button type="button" className="compat-remove" aria-label={`Убрать ${c.name}`} onClick={() => setChosen((l) => l.filter((x) => x.id !== c.id))}>
                <CloseIcon size={12} />
              </button>
            </li>
          ))}
          {names.map((n) => (
            <li key={`n-${n}`} className="compat-item compat-item--name">
              <span className="compat-item-name">«{n}»</span>
              <button type="button" className="compat-remove" aria-label={`Убрать ${n}`} onClick={() => setNames((l) => l.filter((x) => x !== n))}>
                <CloseIcon size={12} />
              </button>
            </li>
          ))}
        </ul>
      )}

      <div className="row row-between row-wrap">
        <span className="muted text-sm">
          {count === 0 ? "Добавьте два или больше средства" : `${count} в проверке`}
        </span>
        <Button variant="primary" size="sm" busy={busy} disabled={count < 2} onClick={() => void check()}>
          Проверить сочетаемость
        </Button>
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {result && (
        <div className="compat-result page-in">
          <p
            className={
              result.conflicts.length > 0
                ? "notice notice-warning"
                : result.unknown.length > 0
                  ? "notice"
                  : "notice notice-done"
            }
          >
            {result.verdict}
          </p>
          {result.conflicts.map((c) => (
            <div className="compat-conflict" key={`${c.a}-${c.b}`}>
              <strong>
                {c.a} × {c.b}
              </strong>
              <p>{c.text}</p>
              <span className="faint text-xs">
                {c.products_a.join(", ")} — и — {c.products_b.join(", ")}
              </span>
            </div>
          ))}
          {result.alternatives.map((alt) => (
            <div className="compat-alt" key={alt.instead_of_id}>
              <span className="label">Вместо «{alt.instead_of}»</span>
              {alt.options.length === 0 && alt.note && <p className="faint text-sm">{alt.note}</p>}
              {alt.options.map((o) => (
                <div className="compat-option" key={o.id}>
                  <Thumb src={o.image_url} seed={o.id} size={40} />
                  <div className="compat-option-text">
                    <span className="compat-option-name">{o.name}</span>
                    {/* Written from the fields by the server: what it lacks
                        and what it is known not to clash with. */}
                    <span className="compat-option-why">{o.why}</span>
                    {o.actives.length > 0 && (
                      <span className="faint text-xs">{o.actives.join(", ")}</span>
                    )}
                  </div>
                  <span className="compat-option-price">{o.price} с.</span>
                </div>
              ))}
            </div>
          ))}
          {result.products.length > 0 && (
            <ul className="compat-products">
              {result.products.map((p) => (
                <li key={p.id}>
                  <span className="compat-item-name">{p.name}</span>
                  <span className="compat-actives">
                    {p.actives.length ? p.actives.join(", ") : p.known ? "из перечня активов ничего" : "состав не записан"}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {result.unresolved.length > 0 && (
            <p className="faint text-sm">Не нашли на полке: {result.unresolved.join(", ")}</p>
          )}
        </div>
      )}
    </div>
  );
}
