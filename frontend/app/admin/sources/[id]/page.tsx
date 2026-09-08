"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SourceStatus, SourceView } from "@/lib/types";
import { dateTime, num } from "@/lib/format";
import { Badge, Button, EmptyState, Field, Select, Skeleton, Switch, TextArea, TextInput } from "@/components/ui";
import { BackIcon, CatalogueIcon, SettingsIcon, SourceIcon, SparklesIcon, SyncIcon, TagIcon } from "@/components/icons";
import { ConceptsPanel } from "@/components/admin/ConceptsPanel";
import { ConnectionPanel } from "@/components/admin/ConnectionPanel";
import { StructurePanel } from "@/components/admin/StructurePanel";
import { SyncPanel } from "@/components/admin/SyncPanel";

const STATUS_OPTIONS = [
  { value: "draft", label: "черновик", hint: "покупатели не видят" },
  { value: "live", label: "виден покупателям" },
  { value: "disabled", label: "выключен" },
];

const STATUS_LABEL: Record<SourceStatus, string> = {
  draft: "черновик",
  live: "виден покупателям",
  disabled: "выключен",
};

const STATUS_TONE: Record<SourceStatus, "neutral" | "ok" | "warn"> = {
  draft: "warn",
  live: "ok",
  disabled: "neutral",
};

type Tab = "settings" | "connection" | "sync" | "concepts" | "structure";

const TABS: { key: Tab; label: string; icon: React.ReactNode }[] = [
  { key: "settings", label: "Настройки", icon: <SettingsIcon /> },
  { key: "connection", label: "Подключение", icon: <SourceIcon /> },
  { key: "sync", label: "Синхронизация", icon: <SyncIcon /> },
  { key: "concepts", label: "Разметка", icon: <TagIcon /> },
  { key: "structure", label: "Структура", icon: <SparklesIcon /> },
];

/**
 * One shop.
 *
 * A header that says what it is and how it is doing, then one panel at a
 * time. The five panels used to sit one under another on a page three
 * screens long; each is a different job done on a different day, and a
 * person who came to fix the connection should not scroll past the concept
 * dictionary to find it.
 */
export default function SourcePage() {
  const params = useParams<{ id: string }>();
  const sourceId = Number(params.id);

  const [source, setSource] = useState<SourceView | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("settings");

  const load = useCallback(async () => {
    try {
      const sources = await api.listSources();
      setSource(sources.find((item) => item.id === sourceId) ?? null);
      setError(null);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось загрузить источник");
    } finally {
      setLoading(false);
    }
  }, [sourceId]);

  useEffect(() => {
    void load();
  }, [load]);

  // The tab lives in the hash so a link to «the sync of this shop» exists.
  useEffect(() => {
    const fromHash = window.location.hash.replace("#", "") as Tab;
    if (TABS.some((t) => t.key === fromHash)) setTab(fromHash);
  }, []);
  const openTab = (next: Tab) => {
    setTab(next);
    window.history.replaceState(null, "", `#${next}`);
  };

  if (loading) {
    return (
      <div className="an" aria-busy="true">
        <Skeleton height="2rem" width="40%" />
        <Skeleton height="6rem" />
        <Skeleton height="20rem" />
      </div>
    );
  }

  if (!source) {
    return (
      <EmptyState
        title="Источник не найден"
        description={error ?? "Возможно, у вас нет к нему доступа."}
        action={
          <Link className="btn btn-secondary" href="/admin">
            К списку источников
          </Link>
        }
      />
    );
  }

  const sync = source.sync;

  return (
    <div className="an page-in">
      <header className="src-head">
        <Link className="link-button row src-back" href="/admin">
          <BackIcon /> Источники
        </Link>
        <div className="src-head-row">
          <div className="src-head-title">
            <h1 className="admin-title">{source.name}</h1>
            <span className="src-head-meta">
              <code>{source.code}</code> · {source.category}
            </span>
          </div>
          <Badge tone={STATUS_TONE[source.status]}>{STATUS_LABEL[source.status]}</Badge>
        </div>
        <dl className="src-facts">
          <div>
            <dt>Товаров</dt>
            <dd>{num(source.products)}</dd>
          </div>
          <div>
            <dt>Снято с продажи</dt>
            <dd>{num(source.retired)}</dd>
          </div>
          <div>
            <dt>Подключение</dt>
            <dd>{source.connection ? source.connection.kind : "загрузчик"}</dd>
          </div>
          <div>
            <dt>Синхронизация</dt>
            <dd className={sync?.last_error ? "is-danger" : ""}>
              {sync?.last_error ? "ошибка" : sync?.last_ok_at ? dateTime(sync.last_ok_at) : "не настроена"}
            </dd>
          </div>
        </dl>
      </header>

      <nav className="tabs" aria-label="Разделы магазина">
        {TABS.map((t) => (
          <button
            key={t.key}
            type="button"
            className={tab === t.key ? "tab active" : "tab"}
            aria-current={tab === t.key ? "page" : undefined}
            onClick={() => openTab(t.key)}
          >
            {t.icon}
            {t.label}
          </button>
        ))}
      </nav>

      <div key={tab} className="page-in">
        {tab === "settings" && <SettingsPanel source={source} onSaved={setSource} />}
        {tab === "connection" && <ConnectionPanel source={source} onSaved={setSource} />}
        {tab === "sync" && <SyncPanel source={source} onSynced={() => void load()} />}
        {tab === "concepts" && <ConceptsPanel source={source} onApplied={() => void load()} />}
        {tab === "structure" && <StructurePanel source={source} />}
      </div>

      <p className="an-foot">
        <CatalogueIcon /> Товары этого магазина — в{" "}
        <Link className="an-link" href="/admin/catalogue">
          каталоге
        </Link>
        .
      </p>
    </div>
  );
}

function SettingsPanel({ source, onSaved }: { source: SourceView; onSaved: (next: SourceView) => void }) {
  const [name, setName] = useState(source.name);
  const [category, setCategory] = useState(source.category);
  const [description, setDescription] = useState(source.description);
  const [disclaimer, setDisclaimer] = useState(source.disclaimer ?? "");
  const [excludeRx, setExcludeRx] = useState(source.exclude_rx);
  const [status, setStatus] = useState<SourceStatus>(source.status);

  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const dirty =
    name !== source.name ||
    category !== source.category ||
    description !== source.description ||
    disclaimer !== (source.disclaimer ?? "") ||
    excludeRx !== source.exclude_rx ||
    status !== source.status;

  const save = async () => {
    setBusy(true);
    setError(null);
    setSaved(false);
    try {
      onSaved(await api.updateSource(source.id, { name, category, description, disclaimer, exclude_rx: excludeRx, status }));
      setSaved(true);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="panel">
      <div className="panel-head">
        <h2 className="panel-title">Настройки магазина</h2>
        <span className="muted text-sm">то, что читает ассистент и видят покупатели</span>
      </div>

      <div className="panel-grid">
        <div className="stack">
          <Field label="Название">{(id) => <TextInput id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
          <Field label="Категория">{(id) => <TextInput id={id} value={category} onChange={(e) => setCategory(e.target.value)} />}</Field>
          <Field label="Виден покупателям" hint="Черновик синхронизируется, но в чат не попадает.">
            {(id) => <Select id={id} value={status} onChange={(next) => setStatus(next as SourceStatus)} options={STATUS_OPTIONS} />}
          </Field>
          <Switch checked={excludeRx} onChange={setExcludeRx} label="Скрывать рецептурные препараты" />
        </div>
        <div className="stack">
          <Field label="Описание для ассистента" hint="По нему ассистент решает, идти ли за товаром сюда.">
            {(id) => <TextArea id={id} rows={4} value={description} onChange={(e) => setDescription(e.target.value)} />}
          </Field>
          <Field label="Предупреждение покупателю" hint="Показывается под результатами из этого магазина. Для аптек — обязательно.">
            {(id) => <TextArea id={id} rows={3} value={disclaimer} onChange={(e) => setDisclaimer(e.target.value)} />}
          </Field>
        </div>
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="row row-between row-wrap">
        <span className="muted text-sm">{saved && !dirty ? "Сохранено" : dirty ? "Есть несохранённые изменения" : ""}</span>
        <Button variant="primary" busy={busy} disabled={!dirty} onClick={() => void save()}>
          Сохранить
        </Button>
      </div>
    </section>
  );
}
