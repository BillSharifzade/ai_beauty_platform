"use client";

import { useState } from "react";
import { api, RequestError } from "@/lib/api";
import type {
  ColumnMapping,
  ConnectionKind,
  InspectResponse,
  SourceView,
} from "@/lib/types";
import {
  Button,
  Field,
  Select,
  TextArea,
  TextInput,
} from "@/components/ui";
import { SparklesIcon } from "@/components/icons";

const KIND_OPTIONS = [
  {
    value: "postgres",
    label: "База данных PostgreSQL",
    hint: "читаем таблицу по расписанию",
  },
  { value: "api", label: "HTTP API", hint: "дёргаем их эндпойнт" },
  { value: "csv", label: "CSV-файл", hint: "загружаете вручную" },
];

const OUR_FIELDS: { key: keyof ColumnMapping; label: string; hint: string }[] = [
  { key: "ext_id", label: "Идентификатор", hint: "Обязательно" },
  { key: "name", label: "Название", hint: "Обязательно" },
  { key: "price", label: "Цена", hint: "" },
  { key: "stock", label: "Остаток", hint: "" },
  { key: "is_rx", label: "Рецептурный", hint: "" },
];

/**
 * Connecting a shop, in the order it actually happens: say where the data is,
 * let the assistant read it and propose a mapping, correct the proposal, save.
 *
 * The proposal is never saved on its own. A wrong guess here would import
 * prices into the stock column and nobody would notice until a buyer did.
 */
export function ConnectionPanel({
  source,
  onSaved,
}: {
  source: SourceView;
  onSaved: (next: SourceView) => void;
}) {
  const existing = source.connection;

  const [kind, setKind] = useState<ConnectionKind>(existing?.kind ?? "postgres");
  const [secret, setSecret] = useState("");
  const [table, setTable] = useState(existing?.table ?? "");
  const [url, setUrl] = useState(existing?.url ?? "");
  const [itemsPath, setItemsPath] = useState(existing?.items_path ?? "");
  const [sample, setSample] = useState("");
  const [interval, setInterval] = useState(existing?.interval_seconds ?? 300);

  const [mapping, setMapping] = useState<ColumnMapping>(
    existing?.mapping ?? { ext_id: "", name: "" },
  );
  const [inspected, setInspected] = useState<InspectResponse | null>(null);

  const [inspecting, setInspecting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [tables, setTables] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);

  const setField = (key: keyof ColumnMapping, value: string) =>
    setMapping((current) => ({ ...current, [key]: value }));

  const loadTables = async () => {
    setError(null);
    try {
      setTables(await api.listTables(source.id, secret || undefined));
    } catch (err) {
      setError(messageOf(err, "Не удалось получить список таблиц"));
    }
  };

  const inspect = async () => {
    setInspecting(true);
    setError(null);
    setNote(null);
    try {
      const result = await api.inspectSource(source.id, {
        kind,
        secret: secret || undefined,
        table: table || undefined,
        url: url || undefined,
        sample: sample || undefined,
      });
      setInspected(result);
      setMapping(result.mapping);
      setNote(result.note ?? null);
    } catch (err) {
      setError(messageOf(err, "Не удалось прочитать данные"));
    } finally {
      setInspecting(false);
    }
  };

  const save = async () => {
    setSaving(true);
    setError(null);
    try {
      const next = await api.saveConnection(source.id, {
        kind,
        secret: secret || undefined,
        table: table || undefined,
        url: url || undefined,
        items_path: itemsPath || undefined,
        mapping,
        interval_seconds: interval,
      });
      setSecret("");
      onSaved(next);
    } catch (err) {
      setError(messageOf(err, "Не удалось сохранить подключение"));
    } finally {
      setSaving(false);
    }
  };

  const columns = inspected?.columns ?? [];
  const ready = Boolean(mapping.ext_id && mapping.name);

  return (
    <section className="panel">
      <div className="panel-head">
        <h2 className="panel-title">Подключение</h2>
        {existing?.has_secret && (
          <span className="faint text-sm">
            доступ сохранён: {existing.secret_mask}
          </span>
        )}
      </div>

      <Field label="Откуда берём каталог">
        {(id) => (
          <Select
            id={id}
            value={kind}
            onChange={(next) => setKind(next as ConnectionKind)}
            options={KIND_OPTIONS}
          />
        )}
      </Field>

      {kind === "postgres" && (
        <>
          <Field
            label="Строка подключения"
            hint={
              existing?.has_secret
                ? "Оставьте пустым, чтобы не менять сохранённый доступ. Нужен пользователь только на чтение."
                : "Нужен пользователь только на чтение. Хранится в зашифрованном виде и обратно не показывается."
            }
          >
            {(id) => (
              <TextInput
                id={id}
                type="password"
                value={secret}
                placeholder="postgres://readonly:пароль@host:5432/shop"
                onChange={(event) => setSecret(event.target.value)}
              />
            )}
          </Field>

          <div className="row row-wrap">
            <Button variant="secondary" onClick={() => void loadTables()}>
              Показать таблицы
            </Button>
            {tables.length > 0 && (
              <span className="faint text-sm">найдено: {tables.length}</span>
            )}
          </div>

          <Field label="Таблица с товарами">
            {(id) =>
              tables.length > 0 ? (
                <Select
                  id={id}
                  value={table}
                  onChange={setTable}
                  options={tables.map((name) => ({ value: name, label: name }))}
                />
              ) : (
                <TextInput
                  id={id}
                  value={table}
                  placeholder="public.products"
                  onChange={(event) => setTable(event.target.value)}
                />
              )
            }
          </Field>
        </>
      )}

      {kind === "api" && (
        <>
          <Field label="Адрес">
            {(id) => (
              <TextInput
                id={id}
                value={url}
                placeholder="https://shop.example/api/products"
                onChange={(event) => setUrl(event.target.value)}
              />
            )}
          </Field>

          <Field
            label="Токен"
            hint="Если API требует авторизацию. Уходит в заголовок Authorization."
          >
            {(id) => (
              <TextInput
                id={id}
                type="password"
                value={secret}
                onChange={(event) => setSecret(event.target.value)}
              />
            )}
          </Field>

          <Field
            label="Путь до списка"
            hint="Например data.items, если товары лежат внутри объекта. Пусто — если ответ и есть список."
          >
            {(id) => (
              <TextInput
                id={id}
                value={itemsPath}
                onChange={(event) => setItemsPath(event.target.value)}
              />
            )}
          </Field>
        </>
      )}

      {kind === "csv" && (
        <Field
          label="Несколько строк файла"
          hint="Вставьте заголовок и пару строк — по ним будет предложено сопоставление."
        >
          {(id) => (
            <TextArea
              id={id}
              value={sample}
              placeholder={"artikul,naimenovanie,cena,ostatok\nA1,Кровать Ольга,1250.00,4"}
              onChange={(event) => setSample(event.target.value)}
            />
          )}
        </Field>
      )}

      <div className="row row-wrap">
        <Button variant="secondary" busy={inspecting} onClick={() => void inspect()}>
          <SparklesIcon />
          Прочитать и предложить сопоставление
        </Button>
        {note && <span className="faint text-sm">{note}</span>}
      </div>

      {columns.length > 0 && (
        <>
          <p className="panel-hint">
            Проверьте сопоставление: именно по нему товары попадут в каталог.
          </p>

          <div className="mapping-grid">
            {OUR_FIELDS.map((field) => (
              <Field key={field.key} label={field.label} hint={field.hint}>
                {(id) => (
                  <Select
                    id={id}
                    value={mapping[field.key] ?? ""}
                    onChange={(next) => setField(field.key, next)}
                    placeholder="— нет —"
                    options={[
                      { value: "", label: "— нет —" },
                      ...columns.map((column) => ({
                        value: column,
                        label: column,
                      })),
                    ]}
                  />
                )}
              </Field>
            ))}
          </div>

          {inspected && inspected.sample.length > 0 && (
            <div className="sample-scroll">
              <table className="sample-table">
                <thead>
                  <tr>
                    {columns.map((column) => (
                      <th key={column}>{column}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {inspected.sample.map((row, index) => (
                    <tr key={index}>
                      {columns.map((column) => (
                        <td key={column}>{row[column] ?? ""}</td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}

      {kind !== "csv" && (
        <Field label="Как часто синхронизировать" hint="В секундах, не реже минуты.">
          {(id) => (
            <TextInput
              id={id}
              type="number"
              min={60}
              value={interval}
              onChange={(event) => setInterval(Number(event.target.value))}
            />
          )}
        </Field>
      )}

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="row">
        <span className="spacer" />
        <Button
          variant="primary"
          busy={saving}
          disabled={!ready}
          onClick={() => void save()}
        >
          Сохранить подключение
        </Button>
      </div>

      {!ready && (
        <p className="field-hint">
          Пока не выбраны идентификатор и название, сохранять нечего.
        </p>
      )}
    </section>
  );
}

function messageOf(error: unknown, fallback: string): string {
  return error instanceof RequestError ? error.message : fallback;
}
