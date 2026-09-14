"use client";

import { useEffect, useMemo, useState, type CSSProperties } from "react";
import { api, RequestError } from "@/lib/api";
import type { CompatResult, ProductHit } from "@/lib/types";
import { Button, TextInput } from "@/components/ui";
import { CloseIcon } from "@/components/icons";
import { Thumb } from "@/components/Thumb";
import GlassSurface from "@/components/ui/GlassSurface";

/**
 * «Можно ли это вместе?» — side by side.
 *
 * Products go into slots, like two phones on a comparison page; the answer
 * is a table with a column per product and a row per thing worth comparing
 * — actives, what clashes with what, what to take instead — under a single
 * verdict. Only pairs the actives table calls conflicts are listed, and a
 * product nobody can find on the shelf stays a named slot, not a guess.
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

  // The table's columns: the products the server resolved, with the shelf
  // facts (price, type, stock) from the slot they came from.
  const columns = useMemo(() => {
    if (!result) return [];
    return result.products.map((p) => {
      const hit = chosen.find((c) => c.id === p.id);
      const clashes = result.conflicts.filter((c) => c.products_a.includes(p.name) || c.products_b.includes(p.name));
      const hot = new Set(clashes.flatMap((c) => [c.a, c.b]));
      const partners = new Set(
        clashes.flatMap((c) => (c.products_a.includes(p.name) ? c.products_b : c.products_a)).filter((n) => n !== p.name),
      );
      return { ...p, hit, clashes, hot, partners: [...partners] };
    });
  }, [result, chosen]);

  const pairs = useMemo(() => {
    const n = (result?.products.length ?? 0) + (result?.unresolved.length ?? 0);
    return (n * (n - 1)) / 2;
  }, [result]);

  return (
    <div className="card cmp">
      <div className="cmp-slots">
        {chosen.map((c, i) => (
          <div className="cmp-slot" key={c.id}>
            <button type="button" className="cmp-slot-remove" aria-label={`Убрать ${c.name}`} onClick={() => { setChosen((l) => l.filter((x) => x.id !== c.id)); setResult(null); }}>
              <CloseIcon size={12} />
            </button>
            <Thumb src={c.image_url} seed={c.id} size={56} />
            <span className="cmp-slot-name">{c.name}</span>
            <span className="cmp-slot-meta">{[c.brand, c.product_type].filter(Boolean).join(" · ") || (i === 0 ? "первое" : "")}</span>
          </div>
        ))}
        {names.map((n) => (
          <div className="cmp-slot" key={`n-${n}`}>
            <button type="button" className="cmp-slot-remove" aria-label={`Убрать ${n}`} onClick={() => { setNames((l) => l.filter((x) => x !== n)); setResult(null); }}>
              <CloseIcon size={12} />
            </button>
            <span className="cmp-slot-plus" aria-hidden="true">?</span>
            <span className="cmp-slot-name">«{n}»</span>
            <span className="cmp-slot-meta">своими словами, на полке не искали</span>
          </div>
        ))}
        <div className="cmp-slot cmp-slot--add">
          {count === 0 && <span className="cmp-slot-plus" aria-hidden="true">+</span>}
          <div className="compat-search" style={{ width: "100%" }}>
            <TextInput
              value={query}
              placeholder={count === 0 ? "Первое средство…" : "Добавить ещё…"}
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
              <GlassSurface as="ul" className="compat-hits" role="listbox" borderRadius={14} backgroundOpacity={0.86} saturation={1.7} displace={8}>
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
              </GlassSurface>
            )}
          </div>
          <span className="cmp-slot-meta">{count < 2 ? "нужно хотя бы два" : "можно и больше"}</span>
        </div>
      </div>

      <div className="row row-between row-wrap">
        <span className="muted text-sm">
          {count === 0 ? "Соберите пару: ретинол и кислоты, тонер и крем — что угодно с полки" : `${count} в сравнении`}
        </span>
        <Button variant="primary" size="sm" busy={busy} disabled={count < 2} onClick={() => void check()}>
          Сравнить сочетаемость
        </Button>
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {result && (
        <div className="compat-result page-in">
          <div className={`cmp-verdict ${result.conflicts.length > 0 ? "cmp-verdict--conflict" : result.unknown.length > 0 ? "" : "cmp-verdict--ok"}`}>
            <span className="cmp-verdict-score" aria-hidden="true">
              {result.conflicts.length > 0 ? `${pairs - result.conflicts.length}/${pairs}` : result.unknown.length > 0 ? "?" : "✓"}
            </span>
            <div>
              <strong>
                {result.conflicts.length > 0
                  ? `${result.conflicts.length} ${result.conflicts.length === 1 ? "конфликт" : result.conflicts.length < 5 ? "конфликта" : "конфликтов"} из ${pairs} ${pairs === 1 ? "пары" : "пар"}`
                  : result.unknown.length > 0
                    ? "Состав известен не у всех"
                    : "Сочетаются"}
              </strong>
              <p>{result.verdict}</p>
            </div>
          </div>

          {columns.length > 0 && (
            <div className="cmp-table-wrap">
              <div className="cmp-table" style={{ "--cols": columns.length } as CSSProperties} role="table" aria-label="Сравнение средств">
                <div className="cmp-cell cmp-cell--label" role="rowheader" />
                {columns.map((c) => (
                  <div className="cmp-cell" role="columnheader" key={`h-${c.id}`}>
                    <div className="cmp-head">
                      <Thumb src={c.image_url ?? c.hit?.image_url} seed={c.id} size={56} />
                      <span className="cmp-head-name">{c.name}</span>
                    </div>
                  </div>
                ))}

                <div className="cmp-cell cmp-cell--label" role="rowheader">Марка</div>
                {columns.map((c) => (
                  <div className="cmp-cell" role="cell" key={`b-${c.id}`}>{c.brand ?? c.hit?.brand ?? <span className="cmp-muted">—</span>}</div>
                ))}

                <div className="cmp-cell cmp-cell--label" role="rowheader">Тип · цена</div>
                {columns.map((c) => (
                  <div className="cmp-cell" role="cell" key={`t-${c.id}`}>
                    {c.hit?.product_type ?? <span className="cmp-muted">—</span>}
                    {c.hit ? ` · ${c.hit.price} с.` : ""}
                    {c.hit && !c.hit.in_stock ? <span className="cmp-muted"> · нет в наличии</span> : ""}
                  </div>
                ))}

                <div className="cmp-cell cmp-cell--label" role="rowheader">Активы</div>
                {columns.map((c) => (
                  <div className="cmp-cell" role="cell" key={`a-${c.id}`}>
                    {c.actives.length > 0 ? (
                      <span className="cmp-chips">
                        {c.actives.map((a) => (
                          <span className={c.hot.has(a) ? "cmp-chip cmp-chip--hot" : "cmp-chip"} key={a}>{a}</span>
                        ))}
                      </span>
                    ) : (
                      <span className="cmp-muted">{c.known ? "из перечня активов ничего" : "состав не записан"}</span>
                    )}
                  </div>
                ))}

                <div className="cmp-cell cmp-cell--label" role="rowheader">Конфликтует с</div>
                {columns.map((c) => (
                  <div className="cmp-cell" role="cell" key={`c-${c.id}`}>
                    {c.partners.length > 0 ? (
                      <span className="cmp-bad">{c.partners.join(", ")}</span>
                    ) : c.known ? (
                      <span className="cmp-ok">ни с чем из набора</span>
                    ) : (
                      <span className="cmp-muted">неизвестно</span>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          {result.conflicts.length > 0 && (
            <div className="cmp-pairs">
              {result.conflicts.map((c) => (
                <div className="cmp-pair" key={`${c.a}-${c.b}`}>
                  <span className="cmp-pair-mark" aria-hidden="true">!</span>
                  <strong>
                    {c.a} × {c.b}
                  </strong>
                  <p>
                    {c.text}
                    <span className="faint text-xs"> — {c.products_a.join(", ")} и {c.products_b.join(", ")}</span>
                  </p>
                </div>
              ))}
            </div>
          )}

          {result.alternatives.map((alt) => (
            <div className="compat-alt" key={alt.instead_of_id}>
              <span className="label">Вместо «{alt.instead_of}»</span>
              {alt.options.length === 0 && alt.note && <p className="faint text-sm">{alt.note}</p>}
              {alt.options.map((o) => (
                <div className="compat-option" key={o.id}>
                  <Thumb src={o.image_url} seed={o.id} size={40} />
                  <div className="compat-option-text">
                    <span className="compat-option-name">{o.name}</span>
                    <span className="compat-option-why">{o.why}</span>
                    {o.actives.length > 0 && <span className="faint text-xs">{o.actives.join(", ")}</span>}
                  </div>
                  <span className="compat-option-price">{o.price} с.</span>
                </div>
              ))}
            </div>
          ))}

          {result.unresolved.length > 0 && (
            <p className="faint text-sm">Не нашли на полке: {result.unresolved.join(", ")} — в таблице их нет, но пары с ними считаются неизвестными.</p>
          )}
        </div>
      )}
    </div>
  );
}
