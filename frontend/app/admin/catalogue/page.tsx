"use client";

import Link from "next/link";

import { useCallback, useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { CatalogueProduct, CatalogueResponse, SourceView } from "@/lib/types";
import { num } from "@/lib/format";
import { QrDialog } from "./QrDialog";
import { IngredientsDialog } from "./IngredientsDialog";
import {
  Badge,
  Button,
  EmptyState,
  Field,
  Money,
  Select,
  SkeletonTable,
  Switch,
  TextInput,
} from "@/components/ui";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Thumb } from "@/components/Thumb";

const PAGE_SIZE = 50;

/**
 * What the assistant actually has to search.
 *
 * Read-only about the catalogue: names, prices and stock arrive from the
 * shop's own system. Two things are not in that system and belong here — a
 * shelf label to print, and the composition off the box.
 */
export default function CataloguePage() {
  const [sources, setSources] = useState<SourceView[]>([]);
  const [sourceId, setSourceId] = useState(0);
  const [term, setTerm] = useState("");
  const [query, setQuery] = useState("");
  const [includeDeleted, setIncludeDeleted] = useState(false);
  const [missingOnly, setMissingOnly] = useState(false);
  const [offset, setOffset] = useState(0);

  const [data, setData] = useState<CatalogueResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [qrFor, setQrFor] = useState<CatalogueProduct | null>(null);
  const [editing, setEditing] = useState<CatalogueProduct | null>(null);

  useEffect(() => {
    api
      .listSources()
      .then(setSources)
      .catch(() => setSources([]));
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setData(
        await api.catalogue({
          sourceId: sourceId || undefined,
          q: query || undefined,
          includeDeleted,
          missingIngredients: missingOnly,
          limit: PAGE_SIZE,
          offset,
        }),
      );
      setError(null);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось загрузить каталог");
    } finally {
      setLoading(false);
    }
  }, [includeDeleted, missingOnly, offset, query, sourceId]);

  useEffect(() => {
    void load();
  }, [load]);

  const total = data?.total ?? 0;
  const page = Math.floor(offset / PAGE_SIZE) + 1;
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  const exportMeta = (): WorkbookMeta => ({
    title: "Каталог",
    subtitle: "выгрузка текущей страницы каталога",
    facts: [
      { label: "Товаров в выгрузке", value: data?.products.length ?? 0, format: "int" },
      { label: "Всего по фильтру", value: data?.total ?? 0, format: "int" },
      { label: "В наличии", value: (data?.products ?? []).filter((p) => p.stock > 0).length, format: "int" },
      { label: "С составом", value: (data?.products ?? []).filter((p) => p.ingredients).length, format: "int" },
    ],
  });
  const exportSheets = (): Sheet[] => [
    {
      name: "Каталог",
      note: "товары в текущем списке, с ценой, остатком и составом",
      columns: [
        { key: "id", header: "ID", format: "int" },
        { key: "name", header: "Название" },
        { key: "brand", header: "Марка" },
        { key: "product_type", header: "Вид" },
        { key: "source", header: "Магазин" },
        { key: "ext_id", header: "Код магазина" },
        { key: "price", header: "Цена", format: "money" },
        { key: "stock", header: "Остаток", format: "int" },
        { key: "tags", header: "Теги" },
        { key: "ingredients", header: "Состав (INCI)" },
        { key: "retired", header: "Снят с продажи", format: "bool" },
        { key: "image_url", header: "Фото" },
      ],
      rows: (data?.products ?? []).map((p) => ({
        ...p,
        brand: p.brand ?? "",
        product_type: p.product_type ?? "",
        price: Number(p.price),
        tags: p.tags.join(", "),
        ingredients: p.ingredients ?? "",
        retired: Boolean(p.retired),
        image_url: p.image_url ?? "",
      })),
      totals: ["stock"],
    },
  ];

  return (
    <div className="page-in stack" style={{ gap: "var(--space-8)" }}>
      <header className="admin-head">
        <div>
          <h1>Каталог</h1>
          <p>
            То, что ассистент видит при поиске. Цены и остатки приходят из магазина — отсюда можно
            вписать состав с упаковки и распечатать QR-код на полку.
          </p>
        </div>
        <div className="admin-head-actions">
          <ExportButton name="каталог" sheets={exportSheets} meta={exportMeta} disabled={!data || data.products.length === 0} />
        </div>
      </header>

      <form
        className="toolbar"
        onSubmit={(event) => {
          event.preventDefault();
          setOffset(0);
          setQuery(term);
        }}
      >
        <Field label="Магазин">
          {(id) => (
            <Select
              id={id}
              value={String(sourceId)}
              onChange={(next) => {
                setOffset(0);
                setSourceId(Number(next));
              }}
              options={[
                { value: "0", label: "все доступные" },
                ...sources.map((source) => ({ value: String(source.id), label: source.name })),
              ]}
            />
          )}
        </Field>

        <Field label="Поиск по названию">
          {(id) => (
            <TextInput
              id={id}
              value={term}
              placeholder="сыворотка"
              onChange={(event) => setTerm(event.target.value)}
            />
          )}
        </Field>

        <Button type="submit" variant="secondary">
          Найти
        </Button>

        <Switch
          checked={includeDeleted}
          onChange={(next) => {
            setOffset(0);
            setIncludeDeleted(next);
          }}
          label="Снятые с продажи"
        />

        <Switch
          checked={missingOnly}
          onChange={(next) => {
            setOffset(0);
            setMissingOnly(next);
          }}
          label="Только без состава"
        />
      </form>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {loading && !data ? (
        <SkeletonTable rows={8} cols={6} />
      ) : !data || data.products.length === 0 ? (
        <EmptyState title="Ничего не нашлось" description="Измените запрос или выберите другой магазин." />
      ) : (
        <>
          <div className="table-wrap" style={loading ? { opacity: 0.6 } : undefined}>
            <table className="table">
              <thead>
                <tr>
                  <th>Товар</th>
                  <th>Магазин</th>
                  <th>Код</th>
                  <th className="num">Цена</th>
                  <th className="num">Остаток</th>
                  <th>Состав</th>
                  <th className="num">Хватает / хранится, дн</th>
                  <th>Метка</th>
                </tr>
              </thead>
              <tbody className="stagger">
                {data.products.map((product) => (
                  <tr key={product.id} className={product.retired ? "table-row-muted" : undefined}>
                    <td>
                      <div className="cat-cell">
                        <Thumb src={product.image_url} alt="" seed={product.id} />
                        <div className="cat-text">
                          <span className="cat-name">
                            {product.name}
                            {product.retired && <Badge tone="danger">снят</Badge>}
                            {product.is_rx && <Badge tone="warn">рецепт</Badge>}
                          </span>
                          <span className="cat-sub">
                            {[product.brand, product.product_type].filter(Boolean).join(" · ") || "—"}
                          </span>
                        </div>
                      </div>
                    </td>
                    <td className="muted">{product.source}</td>
                    <td className="faint tabular">{product.ext_id}</td>
                    <td className="num">
                      <Money value={product.price} />
                    </td>
                    <td className="num">
                      {product.stock > 0 ? (
                        <span className="tabular">{num(product.stock)}</span>
                      ) : (
                        <Badge tone="danger">нет</Badge>
                      )}
                    </td>
                    <td>
                      <Button size="sm" variant="ghost" onClick={() => setEditing(product)}>
                        {product.ingredients ? "Состав" : <Badge tone="warn">состава нет</Badge>}
                      </Button>
                    </td>
                    <td className="num">
                      <LifecycleCell product={product} />
                    </td>
                    <td className="num">
                      <Link className="btn btn-ghost btn-sm" href={`/admin/catalogue/${product.id}/guide`}>
                        Гайд
                      </Link>
                      <Button size="sm" variant="ghost" onClick={() => setQrFor(product)}>
                        QR
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="pager">
            <span className="muted text-sm">
              {num(total)} товаров · страница {page} из {pages}
            </span>
            <span className="row">
              <Button variant="secondary" size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}>
                Назад
              </Button>
              <Button variant="secondary" size="sm" disabled={offset + PAGE_SIZE >= total} onClick={() => setOffset(offset + PAGE_SIZE)}>
                Дальше
              </Button>
            </span>
          </div>
        </>
      )}

      {qrFor && <QrDialog product={qrFor} onClose={() => setQrFor(null)} />}

      {editing && (
        <IngredientsDialog
          product={editing}
          onClose={() => setEditing(null)}
          onSaved={(updated) =>
            setData((current) =>
              current === null
                ? current
                : { ...current, products: current.products.map((p) => (p.id === updated.id ? updated : p)) },
            )
          }
        />
      )}
    </div>
  );
}


/**
 * The shop's two numbers on a product, edited in place. Empty means «as the
 * kind» and shows the effective value in faint type; a typed number is the
 * product's own and is saved on blur for every store's row of the good.
 */
function LifecycleCell({ product }: { product: CatalogueProduct }) {
  const info = product.lifecycle;
  const [usage, setUsage] = useState<string>(info?.usage_days ? String(info.usage_days) : "");
  const [shelf, setShelf] = useState<string>(info?.shelf_life_days ? String(info.shelf_life_days) : "");
  const [state, setState] = useState<"" | "saving" | "saved" | "error">("");

  const save = async () => {
    setState("saving");
    try {
      await api.setProductLifecycle(product.id, {
        usage_days: Number(usage) || 0,
        shelf_life_days: Number(shelf) || 0,
      });
      setState("saved");
    } catch {
      setState("error");
    }
  };

  return (
    <span className="lc-cell" title={info?.step_ru ? `вид: ${info.step_ru}` : undefined}>
      <input
        className="field-input lc-input"
        type="number"
        min={0}
        max={3650}
        placeholder={info ? String(info.effective_usage) : "—"}
        value={usage}
        onChange={(e) => setUsage(e.target.value)}
        onBlur={() => void save()}
        aria-label="Хватает, дней"
      />
      <span className="faint">/</span>
      <input
        className="field-input lc-input"
        type="number"
        min={0}
        max={3650}
        placeholder={info ? String(info.effective_shelf) : "—"}
        value={shelf}
        onChange={(e) => setShelf(e.target.value)}
        onBlur={() => void save()}
        aria-label="Хранится, дней"
      />
      {state === "saved" && <span className="faint">✓</span>}
      {state === "error" && <Badge tone="danger">не сохранилось</Badge>}
    </span>
  );
}
