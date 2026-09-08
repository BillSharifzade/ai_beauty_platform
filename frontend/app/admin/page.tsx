"use client";

import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SourceStatus, SourceView } from "@/lib/types";
import { dateTime, num, plural } from "@/lib/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Field,
  Select,
  Skeleton,
  SkeletonTiles,
  TextArea,
  TextInput,
} from "@/components/ui";
import { Kpi } from "@/components/charts/Kpi";
import { ArrowRightIcon, PlusIcon, SourceIcon, StoreIcon } from "@/components/icons";

// What kind of shop a source is.
//
// These have to stay in step with the domains the enrichment assigns in
// internal/service/enrich.go — an admin filtering by a category the classifier
// never writes gets an empty list and no explanation.
const CATEGORIES = [
  { value: "cosmetics", label: "косметика и уход" },
  { value: "fragrance", label: "парфюмерия" },
  { value: "decorative", label: "декоративная косметика" },
  { value: "haircare", label: "уход за волосами" },
  { value: "tools", label: "аксессуары" },
  { value: "other", label: "другое" },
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

const KIND_LABEL: Record<string, string> = {
  postgres: "PostgreSQL",
  mysql: "MySQL",
  csv: "CSV-файл",
  http: "HTTP API",
  api: "HTTP API",
  synth: "загрузчик",
};

type Filter = "all" | SourceStatus;

const FILTER_LABEL: Record<Filter, string> = {
  all: "Все",
  live: "Видны",
  draft: "Черновики",
  disabled: "Выключены",
};

/**
 * The shops the assistant sells from.
 *
 * One card per shop: what it is, whether buyers can see it, how much is on
 * the shelf, where the catalogue comes from and when it last arrived. The
 * figures across the top are the same numbers summed, so the page answers
 * «сколько у нас всего» before anyone opens a card.
 */
export default function SourcesPage() {
  const [sources, setSources] = useState<SourceView[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [filter, setFilter] = useState<Filter>("all");

  const load = useCallback(async () => {
    try {
      setSources(await api.listSources());
      setError(null);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось загрузить источники");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const summary = useMemo(() => {
    const live = sources.filter((s) => s.status === "live").length;
    const products = sources.reduce((n, s) => n + s.products, 0);
    const retired = sources.reduce((n, s) => n + s.retired, 0);
    const connected = sources.filter((s) => s.connection).length;
    const failing = sources.filter((s) => s.sync?.last_error).length;
    const lastOk = sources
      .map((s) => s.sync?.last_ok_at)
      .filter((v): v is string => Boolean(v))
      .sort()
      .at(-1);
    return { live, products, retired, connected, failing, lastOk };
  }, [sources]);

  const visible = filter === "all" ? sources : sources.filter((s) => s.status === filter);
  const counts = {
    all: sources.length,
    live: sources.filter((s) => s.status === "live").length,
    draft: sources.filter((s) => s.status === "draft").length,
    disabled: sources.filter((s) => s.status === "disabled").length,
  };

  return (
    <div className="an page-in">
      <header className="admin-head">
        <div>
          <h1>Источники</h1>
          <p>Магазины, из которых собирается корзина. Пока источник в черновике, покупатели его не видят.</p>
        </div>
        <div className="admin-head-actions">
          <Button variant="primary" onClick={() => setCreating(true)}>
            <PlusIcon />
            Подключить магазин
          </Button>
        </div>
      </header>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {loading ? (
        <SkeletonTiles />
      ) : (
        <section className="an-tiles stagger">
          <Kpi
            label="Видны покупателям"
            value={num(summary.live)}
            unit={`из ${num(sources.length)}`}
            hint={sources.length - summary.live > 0 ? `${num(sources.length - summary.live)} в черновике или выключены` : "все магазины в работе"}
          />
          <Kpi label="Товаров на полках" value={num(summary.products)} hint={`${num(summary.retired)} ${plural(summary.retired, "снят", "снято", "снято")} с продажи`} />
          <Kpi
            label="Подключено к системе магазина"
            value={num(summary.connected)}
            unit={`из ${num(sources.length)}`}
            hint={summary.connected === 0 ? "каталог загружен загрузчиком" : "синхронизируются сами"}
          />
          <Kpi
            label="Последняя синхронизация"
            value={summary.lastOk ? relative(summary.lastOk) : "—"}
            hint={summary.failing > 0 ? `${num(summary.failing)} с ошибкой` : "без ошибок"}
          />
        </section>
      )}

      <div className="an-section-head">
        <div className="segmented src-filter" role="tablist" aria-label="Статус">
          {(["all", "live", "draft", "disabled"] as Filter[]).map((f) => (
            <button
              key={f}
              type="button"
              role="tab"
              aria-selected={filter === f}
              aria-pressed={filter === f}
              onClick={() => setFilter(f)}
            >
              {FILTER_LABEL[f]} <span className="src-filter-count">{counts[f]}</span>
            </button>
          ))}
        </div>
      </div>

      {loading ? (
        <div className="source-grid" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <div className="source-card" key={i}>
              <Skeleton height="1.2rem" width="55%" />
              <Skeleton height="0.8rem" width="35%" />
              <Skeleton height="0.9rem" width="90%" />
              <Skeleton height="2rem" width="70%" />
            </div>
          ))}
        </div>
      ) : sources.length === 0 ? (
        <EmptyState
          title="Ни одного источника"
          description="Подключите магазин, чтобы ассистенту было где искать товары."
          action={
            <Button variant="primary" onClick={() => setCreating(true)}>
              Подключить магазин
            </Button>
          }
        />
      ) : visible.length === 0 ? (
        <EmptyState title="В этом статусе магазинов нет" description="Выберите другой статус выше." />
      ) : (
        <div className="source-grid stagger">
          {visible.map((source) => (
            <SourceCard key={source.id} source={source} />
          ))}
        </div>
      )}

      {creating && (
        <CreateSourceDialog
          onClose={() => setCreating(false)}
          onCreated={() => {
            setCreating(false);
            void load();
          }}
        />
      )}
    </div>
  );
}

function SourceCard({ source }: { source: SourceView }) {
  const kind = source.connection ? (KIND_LABEL[source.connection.kind] ?? source.connection.kind) : "загрузчик";
  const sync = source.sync;
  const failing = Boolean(sync?.last_error);
  const category = CATEGORIES.find((c) => c.value === source.category)?.label ?? source.category;

  return (
    <Link href={`/admin/sources/${source.id}`} className={`source-card ${source.status === "disabled" ? "source-card--off" : ""}`}>
      <div className="source-card-head">
        <span className={`source-card-mark ${source.status === "live" ? "is-live" : ""}`} aria-hidden="true">
          <StoreIcon />
        </span>
        <div className="source-card-title">
          <div className="source-card-name">{source.name}</div>
          <div className="source-card-code">
            {source.code} · {category}
          </div>
        </div>
      </div>
      <div className="source-card-badges">
        <Badge tone={STATUS_TONE[source.status]}>{STATUS_LABEL[source.status]}</Badge>
      </div>

      {source.description && <p className="source-card-desc">{source.description}</p>}

      <div className="source-stats">
        <span className="source-stat">
          <strong>{num(source.products)}</strong>
          <span>товаров</span>
        </span>
        <span className="source-stat">
          <strong>{num(source.retired)}</strong>
          <span>снято с продажи</span>
        </span>
        <span className="source-stat">
          <strong>{kind}</strong>
          <span>откуда каталог</span>
        </span>
      </div>

      <div className="source-card-foot">
        <span className={`source-sync ${failing ? "is-failing" : sync?.last_ok_at ? "is-ok" : ""}`}>
          <span className="source-sync-dot" aria-hidden="true" />
          {failing
            ? `ошибка синхронизации · ${sync?.last_run_at ? relative(sync.last_run_at) : ""}`
            : sync?.last_ok_at
              ? `синхронизировано ${relative(sync.last_ok_at)}`
              : "синхронизация не настроена"}
        </span>
        <span className="source-card-open">
          Открыть <ArrowRightIcon />
        </span>
      </div>
    </Link>
  );
}

/** «5 мин назад», «вчера», or a date for anything older than a week. */
function relative(iso: string): string {
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return iso;
  const diff = Date.now() - t;
  const min = Math.round(diff / 60000);
  if (min < 1) return "только что";
  if (min < 60) return `${min} мин назад`;
  const h = Math.round(min / 60);
  if (h < 24) return `${h} ч назад`;
  const d = Math.round(h / 24);
  if (d === 1) return "вчера";
  if (d < 7) return `${d} ${plural(d, "день", "дня", "дней")} назад`;
  return dateTime(iso);
}

function CreateSourceDialog({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [code, setCode] = useState("");
  const [name, setName] = useState("");
  const [category, setCategory] = useState("cosmetics");
  const [description, setDescription] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.createSource({ code, name, category, description });
      onCreated();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось создать источник");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title="Новый магазин"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Отмена
          </Button>
          <Button variant="primary" busy={busy} disabled={!code.trim() || !name.trim()} onClick={() => void submit()}>
            <SourceIcon />
            Создать
          </Button>
        </>
      }
    >
      <div className="stack">
        <p className="muted text-sm">
          Магазин появится черновиком: подключите каталог и синхронизацию на его странице, затем
          включите видимость покупателям.
        </p>
        <Field label="Код" hint="Латиницей, без пробелов. По нему ассистент выбирает магазин.">
          {(id) => <TextInput id={id} value={code} placeholder="hayat:hb-dushanbe" onChange={(e) => setCode(e.target.value)} />}
        </Field>
        <Field label="Название">
          {(id) => <TextInput id={id} value={name} placeholder="Hayat Beauty — Душанбе Молл" onChange={(e) => setName(e.target.value)} />}
        </Field>
        <Field label="Категория" hint="Сначала по ней отбираются кандидаты, и только потом ассистент выбирает магазин.">
          {(id) => <Select id={id} value={category} onChange={setCategory} options={CATEGORIES} />}
        </Field>
        <Field label="Описание" hint="Это читает ассистент, когда решает, куда идти за товаром.">
          {(id) => (
            <TextArea
              id={id}
              value={description}
              placeholder="Магазин косметики и ухода: уход за лицом и телом, декоративная косметика, парфюмерия."
              onChange={(e) => setDescription(e.target.value)}
            />
          )}
        </Field>
        {error && (
          <p className="notice notice-danger" role="alert">
            {error}
          </p>
        )}
      </div>
    </Dialog>
  );
}
