"use client";

import { useCallback, useEffect, useState } from "react";
import QRCode from "qrcode";
import { api, RequestError } from "@/lib/api";
import type {
  ProductHit,
  RefreshMaterial,
  RefreshReturn,
  RefreshRules,
  RefreshSuggestion,
  RefreshSummary,
} from "@/lib/types";
import { Badge, Button, Dialog, Select, Skeleton, SkeletonTiles, TextArea, TextInput } from "@/components/ui";
import { BarChart, ChartCard } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { Explain } from "@/components/Explain";
import { Thumb } from "@/components/Thumb";
import { CloseIcon, PlusIcon, TrashIcon } from "@/components/icons";
import { num, plural, shortDate } from "@/lib/format";
import GlassSurface from "@/components/ui/GlassSurface";

/**
 * The take-back programme, from the buyer's side.
 *
 * Empty containers go back to the shop; bonuses come back to the buyer. The
 * section is four things in the order they are used: the balance, a form to
 * declare a bag and get a code for the counter, the code itself, and the
 * bags so far with what the counter said about each. The rules — what is
 * taken and what it earns — come from the server and are shown as a table,
 * because a person deciding whether to rinse a jar wants the table, not a
 * paragraph.
 */
export function Refresh() {
  const [data, setData] = useState<RefreshSummary | null>(null);
  const [error, setError] = useState("");
  const [issued, setIssued] = useState<RefreshReturn | null>(null);
  const [showing, setShowing] = useState<RefreshReturn | null>(null);

  const reload = useCallback(async () => {
    try {
      setData(await api.refresh());
      setError("");
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось загрузить программу");
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const cancel = async (id: number) => {
    try {
      await api.cancelReturn(id);
      await reload();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось отменить");
    }
  };

  const rules = data?.rules;
  const somoni = data ? data.balance * data.rules.point_value : 0;
  const hasMonths = data?.months.some((m) => m.containers > 0) ?? false;

  return (
    <div className="refresh">
      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {data ? (
        <section className="an-tiles stagger">
          <Kpi
            label="Баллов на счёте"
            value={num(data.balance)}
            unit={`= ${num(somoni)} с.`}
            hint={`за баночки ${num(data.earned_refresh)} · за покупки ${num(data.earned_buying)} · списать до ${Math.round(data.rules.max_redeem_share * 100)}% списка`}
          />
          <Kpi label="Ждут приёмки" value={num(data.pending_points)} hint="баллов в несданных заявках" />
          <Kpi label="Сдано баночек" value={num(data.containers)} hint="принято на кассе" />
          <Kpi label="Списано на покупки" value={num(data.redeemed)} hint={`из ${num(data.earned)} начисленных`} />
        </section>
      ) : (
        <SkeletonTiles />
      )}

      {data && hasMonths && (
        <ChartCard title="Баночки по месяцам" hint="принятые на кассе, за полгода">
          <BarChart
            bars={data.months.map((m) => ({
              label: monthLabel(m.month),
              value: m.containers,
              hint: `${m.points} ${plural(m.points, "балл", "балла", "баллов")}`,
            }))}
            format={num}
            label="баночек"
            height={160}
            labelEvery={1}
          />
        </ChartCard>
      )}

      {rules && (
        <Explain title="Что принимают и сколько баллов">
          <div className="an-table-wrap">
            <table className="an-table refresh-materials">
              <thead>
                <tr>
                  <th>Тара</th>
                  <th className="num">Баллов за шт.</th>
                  <th>Как подготовить</th>
                </tr>
              </thead>
              <tbody>
                {rules.materials.map((m) => (
                  <tr key={m.code} className={m.accepted ? "" : "muted"}>
                    <td>{m.label}</td>
                    <td className="num tabular">{m.accepted ? m.points : "—"}</td>
                    <td>{m.how}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p>
            Баллы — один счёт: их начисляют за сданные баночки и за покупки в чате (
            {Math.round(rules.purchase_accrual_share * 100)}% оплаченной суммы). 1 балл = {rules.point_value} сомони.
            Списываются при подтверждении списка — не больше {Math.round(rules.max_redeem_share * 100)}% суммы.
            Одновременно не больше {rules.max_open} несданных заявок; заявку можно отменить, пока её не приняли.
          </p>
        </Explain>
      )}

      {data && (
        <DeclareForm
          rules={data.rules}
          suggestions={data.suggestions}
          onDeclared={(ret) => {
            setIssued(ret);
            void reload();
          }}
        />
      )}

      <ReturnsList
        returns={data?.returns ?? null}
        materials={rules?.materials ?? []}
        onCancel={(id) => void cancel(id)}
        onShow={setShowing}
      />

      {issued && rules && <CodeDialog ret={issued} materials={rules.materials} onClose={() => setIssued(null)} />}
      {showing && rules && <CodeDialog ret={showing} materials={rules.materials} onClose={() => setShowing(null)} />}
    </div>
  );
}

/* ---- Declaring a bag ------------------------------------------------------- */

type Picked = { id: number; name: string; brand?: string; image_url?: string };
type Line = { key: number; product?: Picked; material: string; qty: number };

function DeclareForm({
  rules,
  suggestions,
  onDeclared,
}: {
  rules: RefreshRules;
  suggestions: RefreshSuggestion[];
  onDeclared: (ret: RefreshReturn) => void;
}) {
  const accepted = rules.materials.filter((m) => m.accepted);
  const first = accepted[0]?.code ?? "plastic";
  const [lines, setLines] = useState<Line[]>([{ key: 1, material: first, qty: 1 }]);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const pointsOf = (code: string) => rules.materials.find((m) => m.code === code)?.points ?? 0;
  const expected = lines.reduce((sum, l) => sum + pointsOf(l.material) * l.qty, 0);

  const update = (key: number, patch: Partial<Line>) =>
    setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));
  const remove = (key: number) => setLines((ls) => (ls.length > 1 ? ls.filter((l) => l.key !== key) : ls));
  const add = () =>
    setLines((ls) => (ls.length >= rules.max_items ? ls : [...ls, { key: Date.now(), material: first, qty: 1 }]));

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      const ret = await api.declareReturn(
        lines.map((l) => ({ product_id: l.product?.id, material: l.material, qty: l.qty })),
        note.trim() || undefined,
      );
      setLines([{ key: Date.now(), material: first, qty: 1 }]);
      setNote("");
      onDeclared(ret);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось оформить заявку");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card refresh-form">
      <div className="refresh-form-head">
        <h3>Сдать баночки</h3>
        <span className="muted text-sm">до {rules.max_items} позиций в одной заявке</span>
      </div>

      <div className="refresh-lines">
        {lines.map((line) => (
          <div className="refresh-line" key={line.key}>
            <ProductPicker
              value={line.product}
              suggestions={suggestions}
              onChange={(product) => update(line.key, { product })}
            />
            <Select
              aria-label="Вид тары"
              value={line.material}
              options={accepted.map((m) => ({
                value: m.code,
                label: m.label,
                hint: `${m.points} ${plural(m.points, "балл", "балла", "баллов")} за шт.`,
              }))}
              onChange={(v) => update(line.key, { material: v })}
            />
            <TextInput
              type="number"
              min={1}
              max={rules.max_qty}
              value={line.qty}
              aria-label="Количество"
              onChange={(e) =>
                update(line.key, { qty: Math.max(1, Math.min(rules.max_qty, Number(e.target.value) || 1)) })
              }
            />
            <Button
              variant="ghost"
              className="btn-icon"
              aria-label="Убрать строку"
              disabled={lines.length === 1}
              onClick={() => remove(line.key)}
            >
              <TrashIcon />
            </Button>
          </div>
        ))}
      </div>

      <div className="row">
        <Button variant="secondary" size="sm" onClick={add} disabled={lines.length >= rules.max_items}>
          <PlusIcon />
          Ещё баночка
        </Button>
      </div>

      <div className="field">
        <label className="field-label" htmlFor="refresh-note">
          Заметка для кассы
        </label>
        <TextArea
          id="refresh-note"
          rows={2}
          value={note}
          placeholder="Например: крышки сняла, флаконы сполоснула"
          onChange={(e) => setNote(e.target.value)}
        />
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="refresh-form-foot">
        <span className="muted text-sm">
          Ожидается <strong>{expected}</strong> {plural(expected, "балл", "балла", "баллов")} — начислятся после
          приёмки на кассе
        </span>
        <Button variant="primary" busy={busy} onClick={() => void submit()}>
          Получить код для кассы
        </Button>
      </div>
    </div>
  );
}

/** A product from the shelf, or nothing: the bag may hold jars bought anywhere. */
function ProductPicker({
  value,
  suggestions,
  onChange,
}: {
  value?: Picked;
  suggestions: RefreshSuggestion[];
  onChange: (p?: Picked) => void;
}) {
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<ProductHit[]>([]);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    if (q.trim().length < 2) {
      setHits([]);
      return;
    }
    let alive = true;
    const t = setTimeout(() => {
      api
        .searchProducts(q)
        .then((h) => {
          if (alive) setHits(h);
        })
        .catch(() => {});
    }, 250);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [q]);

  if (value) {
    return (
      <div className="refresh-chosen">
        <Thumb src={value.image_url} seed={value.id} size={32} />
        <span className="refresh-chosen-name">{value.name}</span>
        <button type="button" className="compat-remove" aria-label="Другой товар" onClick={() => onChange(undefined)}>
          <CloseIcon />
        </button>
      </div>
    );
  }

  const list: (Picked & { hint?: string })[] =
    q.trim().length >= 2
      ? hits.map((h) => ({ id: h.id, name: h.name, brand: h.brand, image_url: h.image_url, hint: h.product_type }))
      : suggestions.map((s) => ({ id: s.product_id, name: s.name, brand: s.brand, image_url: s.image_url, hint: s.origin }));

  return (
    <div className="compat-search refresh-picker">
      <TextInput
        value={q}
        placeholder="Что за средство (необязательно)"
        aria-label="Товар"
        onChange={(e) => {
          setQ(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 150)}
      />
      {open && list.length > 0 && (
        <GlassSurface className="compat-hits" role="listbox" borderRadius={14} backgroundOpacity={0.86} saturation={1.7} displace={8}>
          {list.map((p) => (
            <button
              type="button"
              className="compat-hit"
              key={p.id}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                onChange({ id: p.id, name: p.name, brand: p.brand, image_url: p.image_url });
                setQ("");
                setOpen(false);
              }}
            >
              <Thumb src={p.image_url} seed={p.id} size={32} />
              <span className="compat-hit-text">
                <span>{p.name}</span>
                <span className="muted text-xs">{[p.brand, p.hint].filter(Boolean).join(" · ")}</span>
              </span>
            </button>
          ))}
        </GlassSurface>
      )}
    </div>
  );
}

/* ---- The code -------------------------------------------------------------- */

function CodeDialog({
  ret,
  materials,
  onClose,
}: {
  ret: RefreshReturn;
  materials: RefreshMaterial[];
  onClose: () => void;
}) {
  const [png, setPng] = useState<string | null>(null);

  // The code opens the counter's page with itself filled in, so a scan is
  // one motion rather than a scan and six letters typed.
  useEffect(() => {
    let alive = true;
    QRCode.toDataURL(`${window.location.origin}/admin/refresh?code=${encodeURIComponent(ret.code)}`, {
      errorCorrectionLevel: "M",
      margin: 2,
      width: 512,
    })
      .then((d) => {
        if (alive) setPng(d);
        return d;
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [ret.code]);

  return (
    <Dialog
      title="Код для кассы"
      onClose={onClose}
      footer={
        <Button variant="primary" onClick={onClose}>
          Готово
        </Button>
      }
    >
      <div className="refresh-code">
        {png ? <img src={png} alt={`QR-код ${ret.code}`} /> : <Skeleton width={240} height={240} />}
        <strong className="refresh-code-text">{ret.code}</strong>
        <p className="muted text-sm">
          Покажите код на кассе любого магазина сети вместе с пакетом. После приёмки на счёт придут{" "}
          {ret.points_expected} {plural(ret.points_expected, "балл", "балла", "баллов")} — или столько, сколько
          насчитает кассир, если что-то не примут.
        </p>
        <ul className="refresh-code-items">
          {ret.items.map((i) => (
            <li key={i.id}>
              {materialLabel(materials, i.material)} ×{i.qty}
              {i.product_name ? ` · ${i.product_name}` : ""}
            </li>
          ))}
        </ul>
      </div>
    </Dialog>
  );
}

/* ---- The bags so far -------------------------------------------------------- */

function ReturnsList({
  returns,
  materials,
  onCancel,
  onShow,
}: {
  returns: RefreshReturn[] | null;
  materials: RefreshMaterial[];
  onCancel: (id: number) => void;
  onShow: (ret: RefreshReturn) => void;
}) {
  if (!returns) {
    return (
      <div className="card refresh-list" aria-busy="true">
        <Skeleton height="2.4rem" />
        <Skeleton height="2.4rem" />
      </div>
    );
  }
  if (returns.length === 0) {
    return (
      <div className="card">
        <div className="empty-state">
          <h3>Пока ни одной заявки</h3>
          <p>Оформите первую выше: код, пакет с пустыми баночками на кассу — и баллы на счёте.</p>
        </div>
      </div>
    );
  }
  return (
    <div className="card refresh-list">
      {returns.map((r) => (
        <div className="refresh-row" key={r.id}>
          <div className="refresh-row-main">
            <strong className="tabular">{r.code}</strong>
            <span className="muted text-xs">
              {shortDate(r.created_at)}
              {r.source_name ? ` · ${r.source_name}` : ""}
            </span>
            <span className="text-sm">
              {r.items.map((i) => `${materialLabel(materials, i.material)} ×${i.qty}`).join(", ")}
            </span>
            {r.staff_note && <span className="muted text-xs">Касса: {r.staff_note}</span>}
          </div>
          <StatusBadge r={r} />
          <div className="row">
            {r.status === "pending" && (
              <>
                <Button size="sm" variant="secondary" onClick={() => onShow(r)}>
                  Код
                </Button>
                <Button size="sm" variant="ghost" onClick={() => onCancel(r.id)}>
                  Отменить
                </Button>
              </>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}

function StatusBadge({ r }: { r: RefreshReturn }) {
  switch (r.status) {
    case "pending":
      return <Badge tone="warn">ждёт приёмки · +{r.points_expected}</Badge>;
    case "accepted":
      return <Badge tone="ok">+{r.points} {plural(r.points, "балл", "балла", "баллов")}</Badge>;
    case "rejected":
      return <Badge tone="danger">не принято</Badge>;
    default:
      return <Badge>отменена</Badge>;
  }
}

function materialLabel(materials: RefreshMaterial[], code: string): string {
  return materials.find((m) => m.code === code)?.label.toLowerCase() ?? code;
}

function monthLabel(month: string): string {
  const d = new Date(`${month}-01T12:00:00`);
  return Number.isNaN(d.getTime()) ? month : d.toLocaleDateString("ru-RU", { month: "short" });
}
