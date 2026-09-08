"use client";

import { useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { ConceptSuggestion, SourceView, TagRun } from "@/lib/types";
import { Button, Checkbox } from "@/components/ui";
import { SparklesIcon } from "@/components/icons";

/**
 * The tagging vocabulary for a shop.
 *
 * Without it a new shop only matches on exact product names, so "что нужно для
 * ремонта ванной" finds nothing — precisely the request the assistant exists
 * for. The model proposes; the admin decides what is actually true of their
 * catalogue.
 */
export function ConceptsPanel({
  source,
  onApplied,
}: {
  source: SourceView;
  onApplied: () => void;
}) {
  const [concepts, setConcepts] = useState<ConceptSuggestion[] | null>(null);
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [tagging, setTagging] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const [run, setRun] = useState<TagRun | null>(null);

  const suggest = async () => {
    setBusy(true);
    setError(null);
    setDone(null);
    try {
      const result = await api.suggestConcepts(source.id);
      setConcepts(result.concepts);
      setChosen(new Set(result.concepts.map((concept) => concept.name)));
    } catch (err) {
      setError(messageOf(err, "Не удалось предложить разметку"));
    } finally {
      setBusy(false);
    }
  };

  const apply = async () => {
    if (!concepts) return;

    const selected = concepts.filter((concept) => chosen.has(concept.name));
    if (selected.length === 0) return;

    setBusy(true);
    setError(null);
    try {
      const result = await api.applyConcepts(source.id, selected);
      setDone(result.message);
      setConcepts(null);
      onApplied();
    } catch (err) {
      setError(messageOf(err, "Не удалось применить разметку"));
    } finally {
      setBusy(false);
    }
  };

  // One round only covers the products it was shown, so a large catalogue
  // keeps a tail nothing matches. This walks the remainder until it stops
  // shrinking — and applies what it finds without asking, because that is what
  // pressing "разметить весь каталог" means.
  const tagEverything = async () => {
    setTagging(true);
    setError(null);
    setDone(null);
    setRun(null);
    try {
      setRun(await api.tagCatalogue(source.id));
      onApplied();
    } catch (err) {
      setError(messageOf(err, "Не удалось разметить каталог"));
    } finally {
      setTagging(false);
    }
  };

  const toggle = (name: string) =>
    setChosen((current) => {
      const next = new Set(current);
      if (next.has(name)) {
        next.delete(name);
      } else {
        next.add(name);
      }
      return next;
    });

  const untagged = source.products - source.tagged;

  return (
    <section className="panel">
      <div className="panel-head">
        <h2 className="panel-title">Разметка каталога</h2>
        <span className="faint text-sm">
          размечено {source.tagged.toLocaleString("ru-RU")} из{" "}
          {source.products.toLocaleString("ru-RU")}
        </span>
      </div>

      <p className="panel-hint">
        Без разметки товары находятся только по точному названию. Ассистент
        прочитает выборку названий и предложит, какими словами покупатели будут
        их просить.
      </p>

      {untagged > 0 && source.products > 0 && (
        <p className="notice notice-warning">
          {untagged.toLocaleString("ru-RU")} товаров без тегов — их найдут только
          по названию.
        </p>
      )}

      <div className="row row-wrap">
        <Button
          variant="primary"
          busy={tagging}
          disabled={source.products === 0 || untagged === 0}
          onClick={() => void tagEverything()}
        >
          <SparklesIcon />
          Разметить весь каталог
        </Button>
        <Button
          variant="secondary"
          busy={busy && !concepts}
          disabled={source.products === 0}
          onClick={() => void suggest()}
        >
          Предложить и подтвердить вручную
        </Button>
        {source.products === 0 && (
          <span className="faint text-sm">Сначала загрузите товары.</span>
        )}
      </div>

      {run && (
        <p className="notice">
          Проходов: {run.rounds}, новых групп: {run.concepts}. Размечено{" "}
          {run.tagged.toLocaleString("ru-RU")} из{" "}
          {run.total.toLocaleString("ru-RU")}
          {run.untagged > 0 && `, без тегов осталось ${run.untagged}`}.
          {run.note ? ` ${run.note}` : ""}
        </p>
      )}

      {done && <p className="notice">{done}</p>}

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {concepts && concepts.length > 0 && (
        <>
          <p className="panel-hint">
            Снимите то, чего в вашем каталоге нет: по лишнему правилу подберётся
            не тот товар.
          </p>

          <div className="concept-list">
            {concepts.map((concept) => (
              <div className="concept" key={concept.name}>
                <Checkbox
                  checked={chosen.has(concept.name)}
                  label={`Использовать концепт ${concept.name}`}
                  onChange={() => toggle(concept.name)}
                />
                <div className="concept-body">
                  <span className="concept-name">{concept.name}</span>
                  {concept.description && (
                    <span className="concept-meta">{concept.description}</span>
                  )}
                  <span className="concept-meta">
                    просят как: {concept.aliases.join(", ") || "—"}
                  </span>
                  <span className="concept-meta">
                    ищем по: {concept.patterns.join(", ")}
                  </span>
                </div>
              </div>
            ))}
          </div>

          <div className="row">
            <span className="spacer" />
            <Button
              variant="primary"
              busy={busy}
              disabled={chosen.size === 0}
              onClick={() => void apply()}
            >
              Применить ({chosen.size})
            </Button>
          </div>
        </>
      )}
    </section>
  );
}

function messageOf(error: unknown, fallback: string): string {
  return error instanceof RequestError ? error.message : fallback;
}
