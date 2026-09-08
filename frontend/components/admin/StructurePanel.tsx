"use client";

import { useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { EnrichRun, SourceView } from "@/lib/types";
import { Badge, Button } from "@/components/ui";
import { SparklesIcon } from "@/components/icons";

/**
 * The structural reading of a shop's catalogue.
 *
 * Concepts say what a shop decided a group is. This says what a product is:
 * its kind, what narrows it, whose brand it carries, and which part of the
 * assortment it belongs to. The two are different axes and the second is the
 * one that separates "горчичный порошок" from "порошок стиральный" — they
 * share their only noun, so nothing about the names tells them apart.
 *
 * The worker does this by itself, on a timer, for anything unread. This panel
 * exists so an admin who just loaded a catalogue can watch it happen instead
 * of wondering whether it will.
 */
export function StructurePanel({ source }: { source: SourceView }) {
  const [run, setRun] = useState<EnrichRun | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const enrich = async () => {
    setBusy(true);
    setError(null);
    try {
      setRun(await api.enrichSource(source.id));
    } catch (err) {
      setError(
        err instanceof RequestError ? err.message : "Не удалось разобрать каталог",
      );
    } finally {
      setBusy(false);
    }
  };

  const complete = run !== null && run.enriched >= run.live && run.live > 0;

  return (
    <section className="panel">
      <div className="panel-head">
        <h2 className="panel-title">Структура товаров</h2>
        {run && (
          <Badge tone={complete ? "ok" : "warn"}>
            {complete ? "каталог прочитан" : "прочитан не весь"}
          </Badge>
        )}
      </div>

      <p className="panel-hint">
        Модель один раз читает каждое название и раскладывает его на вид товара,
        признаки, марку и раздел ассортимента, а затем строит вектор для
        семантического поиска. Раздел работает как граница: запрос о еде не
        достанет бытовую химию, даже если у них общее слово в названии.
      </p>

      <p className="panel-hint">
        Разбор идёт через OpenAI: партия из 40 названий — один вызов модели плюс
        один на векторы. Это единственное место, где за товар платят; на запрос
        покупателя модель уже не зовут, он читает готовые данные.
      </p>

      <p className="panel-hint">
        Запускается автоматически, раз в минуту, для всего непрочитанного.
        Кнопка ниже не добавляет работы — она только не даёт ждать до
        следующего раза. <strong>Если каталог уже прочитан, нажатие не стоит
        ничего:</strong> товар считается прочитанным, пока его название не
        изменилось, так что к модели обращений просто не будет.
      </p>

      <div className="row row-wrap">
        <Button variant="secondary" busy={busy} onClick={() => void enrich()}>
          <SparklesIcon />
          Разобрать сейчас
        </Button>
        <span className="faint text-sm">
          {source.products.toLocaleString("ru-RU")} товаров в каталоге
        </span>
      </div>

      {run && (
        <>
          <div className="source-stats">
            <span className="source-stat">
              <strong>{run.enriched.toLocaleString("ru-RU")}</strong>
              <span>разобрано</span>
            </span>
            <span className="source-stat">
              <strong>{run.typed.toLocaleString("ru-RU")}</strong>
              <span>с видом товара</span>
            </span>
            <span className="source-stat">
              <strong>{run.embedded.toLocaleString("ru-RU")}</strong>
              <span>векторов</span>
            </span>
            <span className="source-stat">
              <strong>{run.types.toLocaleString("ru-RU")}</strong>
              <span>видов товаров</span>
            </span>
          </div>

          <p className="faint text-sm">
            За этот проход прочитано {run.read.toLocaleString("ru-RU")} из{" "}
            {run.pending.toLocaleString("ru-RU")} ожидавших, за {run.took}.
            {!complete &&
              " Остаток дочитает воркер — или нажмите ещё раз, если ждать не хочется."}
          </p>

          {run.note && <p className="notice">{run.note}</p>}
        </>
      )}

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}
