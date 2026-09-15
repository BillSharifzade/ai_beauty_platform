"use client";

import { useCallback, useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { RefreshDecision, RefreshReturn, RefreshStats, RefreshStatus } from "@/lib/types";
import { dateTime, num, plural, shortDate } from "@/lib/format";
import {
  Badge,
  Button,
  Dialog,
  EmptyState,
  Select,
  SkeletonChart,
  SkeletonTable,
  SkeletonTiles,
  TextArea,
  TextInput,
} from "@/components/ui";
import { BarChart, ChartCard, Donut, RankedBars } from "@/components/charts";
import { Kpi } from "@/components/charts/Kpi";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";
import { REFRESH } from "@/lib/brand";

type Filter = RefreshStatus | "all";

const FILTERS: { key: Filter; label: string }[] = [
  { key: "pending", label: "Ждут приёмки" },
  { key: "accepted", label: "Приняты" },
  { key: "rejected", label: "Отклонены" },
  { key: "cancelled", label: "Отменены" },
  { key: "all", label: "Все" },
];

const STATUS_LABEL: Record<RefreshStatus, string> = {
  pending: "ждёт приёмки",
  accepted: "принята",
  rejected: "отклонена",
  cancelled: "отменена",
};

/**
 * The take-back programme, from the counter's side.
 *
 * A code comes in — typed, or scanned into ?code= — and a person looks in
 * the bag, corrects the lines to what is actually there, and presses accept.
 * The ledger is credited with what they found, never with the estimate. The
 * figures over the queue are the programme's: bags per week, what kind of
 * container comes back, who brings the most.
 */
export default function RefreshAdminPage() {
  const [stats, setStats] = useState<RefreshStats | null>(null);
  const [filter, setFilter] = useState<Filter>("pending");
  const [code, setCode] = useState("");
  const [rows, setRows] = useState<RefreshReturn[] | null>(null);
  const [selected, setSelected] = useState<RefreshReturn | null>(null);
  const [error, setError] = useState("");

  const loadStats = useCallback(
    () => api.refreshStats().then(setStats).catch((err: Error) => setError(err.message)),
    [],
  );
  const loadRows = useCallback((f: Filter, c: string) => {
    setRows(null);
    return api
      .refreshReturns(f, c)
      .then(setRows)
      .catch((err: Error) => setError(err.message));
  }, []);

  useEffect(() => {
    void loadStats();
  }, [loadStats]);

  useEffect(() => {
    void loadRows(filter, code);
  }, [filter, code, loadRows]);

  // A code scanned at the counter lands here as ?code=; open it at once.
  useEffect(() => {
    const c = new URLSearchParams(window.location.search).get("code");
    if (c) setCode(c);
  }, []);
  useEffect(() => {
    const only = rows && rows.length === 1 ? rows[0] : undefined;
    if (code && only && only.status === "pending") setSelected(only);
  }, [code, rows]);

  const decided = async () => {
    setSelected(null);
    await Promise.all([loadRows(filter, code), loadStats()]);
  };

  const exportMeta = (): WorkbookMeta => ({
    title: REFRESH,
    subtitle: "пустые баночки на переработку — заявки, приёмка, баллы",
    filters: { Фильтр: code ? `код ${code}` : FILTERS.find((f) => f.key === filter)?.label ?? filter },
    facts: stats
      ? [
          { label: "Ждут приёмки", value: stats.pending, format: "int" },
          { label: "Баночек принято всего", value: stats.containers, format: "int" },
          { label: "Баночек за месяц", value: stats.containers_month, format: "int" },
          { label: "Баллов начислено", value: stats.points_issued, format: "int" },
          { label: "Списано на покупки", value: stats.points_redeemed, format: "int" },
          { label: "Участников", value: stats.participants, format: "int" },
        ]
      : [],
  });
  const exportSheets = (): Sheet[] => [
    {
      name: "Заявки",
      note: "заявки в текущем фильтре, построчно",
      columns: [
        { key: "code", header: "Код" },
        { key: "customer", header: "Покупатель" },
        { key: "phone", header: "Телефон" },
        { key: "status", header: "Статус" },
        { key: "containers", header: "Баночек", format: "int" },
        { key: "materials", header: "Тара" },
        { key: "points_expected", header: "Ожидалось баллов", format: "int" },
        { key: "points", header: "Начислено", format: "int" },
        { key: "source_name", header: "Магазин" },
        { key: "created_at", header: "Создана", format: "datetime" },
        { key: "decided_at", header: "Решение", format: "datetime" },
        { key: "note", header: "Заметка покупателя" },
        { key: "staff_note", header: "Комментарий кассы" },
      ],
      rows: (rows ?? []).map((r) => ({
        code: r.code,
        customer: r.customer?.name || "",
        phone: r.customer?.phone ?? "",
        status: STATUS_LABEL[r.status],
        containers: r.items.reduce((s, i) => s + i.qty, 0),
        materials: summarise(r, stats),
        points_expected: r.points_expected,
        points: r.points,
        source_name: r.source_name ?? "",
        created_at: r.created_at,
        decided_at: r.decided_at ?? "",
        note: r.note,
        staff_note: r.staff_note,
      })),
      totals: ["containers", "points_expected", "points"],
    },
    {
      name: "Строки заявок",
      note: "каждая баночка отдельной строкой",
      columns: [
        { key: "code", header: "Код" },
        { key: "product_name", header: "Средство" },
        { key: "material", header: "Тара" },
        { key: "qty", header: "Шт.", format: "int" },
        { key: "points", header: "Баллов", format: "int" },
        { key: "status", header: "Статус заявки" },
      ],
      rows: (rows ?? []).flatMap((r) =>
        r.items.map((i) => ({
          code: r.code,
          product_name: i.product_name,
          material: stats?.rules.materials.find((m) => m.code === i.material)?.label ?? i.material,
          qty: i.qty,
          points: i.points,
          status: STATUS_LABEL[r.status],
        })),
      ),
      totals: ["qty", "points"],
    },
    {
      name: "По неделям",
      columns: [
        { key: "week", header: "Неделя с", format: "date" },
        { key: "containers", header: "Баночек принято", format: "int" },
      ],
      rows: stats?.weeks ?? [],
      totals: ["containers"],
    },
    {
      name: "По виду тары",
      columns: [
        { key: "label", header: "Тара" },
        { key: "containers", header: "Баночек", format: "int" },
      ],
      rows: stats?.materials ?? [],
      totals: ["containers"],
    },
    {
      name: "Участники",
      note: "кто сдал больше всех",
      columns: [
        { key: "label", header: "Покупатель" },
        { key: "containers", header: "Баночек", format: "int" },
        { key: "points", header: "Баллов", format: "int" },
      ],
      rows: stats?.top ?? [],
    },
  ];

  if (error && !stats) return <EmptyState title="Не удалось загрузить" description={error} />;

  return (
    <div className="an page-in">
      <header className="an-head">
        <h1 className="admin-title">{REFRESH}</h1>
        <div className="an-head-actions">
          <ExportButton name="refresh" sheets={exportSheets} meta={exportMeta} disabled={!rows} />
        </div>
      </header>

      <Explain title="Как это работает">
        Покупатель оформляет заявку в трекере и получает код. На кассе смотрят в пакет, поправляют строки
        под то, что действительно принесли, и нажимают «Принять» — баллы начисляются по тому, что нашли,
        а не по тому, что заявили. Один балл — один сомони, списывается при подтверждении списка в чате,
        не больше {stats ? Math.round(stats.rules.max_redeem_share * 100) : 20}% суммы.
      </Explain>

      {stats ? (
        <section className="an-tiles stagger">
          <Kpi label="Ждут приёмки" value={num(stats.pending)} hint="заявок с кодом на руках" />
          <Kpi
            label="Баночек за месяц"
            value={num(stats.containers_month)}
            now={stats.containers_month}
            before={stats.containers_prev_month}
            format={num}
            hint={`всего принято ${num(stats.containers)}`}
          />
          <Kpi label="Баллов начислено" value={num(stats.points_issued)} hint="за всё время" />
          <Kpi
            label="Списано на покупки"
            value={num(stats.points_redeemed)}
            hint={stats.points_issued > 0 ? `${Math.round((stats.points_redeemed / stats.points_issued) * 100)}% начисленных` : "пока ничего"}
          />
          <Kpi label="Участников" value={num(stats.participants)} hint="сдали хотя бы раз" />
        </section>
      ) : (
        <SkeletonTiles />
      )}

      <div className="chart-grid-2">
        {stats ? (
          <ChartCard title="Баночки по неделям" hint="принятые, двенадцать недель">
            <BarChart
              bars={stats.weeks.map((w) => ({ label: shortDate(w.week), value: w.containers }))}
              format={num}
              label="баночек"
              height={200}
              labelEvery={2}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={200} />
        )}

        {stats ? (
          <ChartCard title="Что возвращают" hint="по виду тары">
            <Donut
              slices={stats.materials.map((m, i) => ({
                label: m.label.toLowerCase(),
                value: m.containers,
                tone: (["brand", "ink", "muted", "warn"] as const)[i % 4],
              }))}
              centerLabel="баночек"
              format={num}
              size={150}
              thickness={16}
            />
          </ChartCard>
        ) : (
          <SkeletonChart height={200} />
        )}
      </div>

      {stats && stats.top.length > 0 && (
        <ChartCard title="Кто сдаёт больше всех" hint="по принятым баночкам">
          <RankedBars
            rows={stats.top.map((t) => ({
              label: t.label,
              value: t.containers,
              hint: `${t.points} ${plural(t.points, "балл", "балла", "баллов")}`,
            }))}
            format={num}
          />
        </ChartCard>
      )}

      <section>
        <div className="an-section-head">
          <h2 className="an-h2">Заявки</h2>
          <span className="an-muted">ждущие — старые сверху; код с кассы открывает заявку сразу</span>
        </div>

        <div className="refresh-queue-bar">
          <div className="segmented" role="tablist" aria-label="Статус">
            {FILTERS.map((f) => (
              <button
                key={f.key}
                type="button"
                role="tab"
                aria-selected={filter === f.key && !code}
                aria-pressed={filter === f.key && !code}
                onClick={() => {
                  setCode("");
                  setFilter(f.key);
                }}
              >
                {f.label}
              </button>
            ))}
          </div>
          <TextInput
            value={code}
            placeholder="Код с кассы, например HR-7K3M2Q"
            aria-label="Код заявки"
            onChange={(e) => setCode(e.target.value)}
          />
        </div>

        {!rows ? (
          <SkeletonTable rows={5} cols={7} />
        ) : rows.length === 0 ? (
          <EmptyState
            title={code ? "Заявка с таким кодом не найдена" : "Здесь пусто"}
            description={code ? "Проверьте код: буквы O и I в нём не используются." : "Заявки появятся, когда покупатели оформят их в трекере."}
          />
        ) : (
          <div className="an-table-wrap">
            <table className="an-table">
              <thead>
                <tr>
                  <th>Код</th>
                  <th>Покупатель</th>
                  <th>Тара</th>
                  <th className="num">Баночек</th>
                  <th className="num">Баллов</th>
                  <th className="num">Создана</th>
                  <th>Статус</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.id}>
                    <td className="tabular">
                      <strong>{r.code}</strong>
                    </td>
                    <td>
                      {r.customer?.name || "—"}
                      <span className="an-muted"> · {r.customer?.phone}</span>
                    </td>
                    <td>{summarise(r, stats)}</td>
                    <td className="num tabular">{r.items.reduce((s, i) => s + i.qty, 0)}</td>
                    <td className="num tabular">{r.status === "accepted" ? r.points : <span className="an-muted">≈{r.points_expected}</span>}</td>
                    <td className="num tabular an-muted">{dateTime(r.created_at)}</td>
                    <td>
                      <StatusBadge r={r} />
                    </td>
                    <td className="num">
                      {r.status === "pending" ? (
                        <Button size="sm" variant="primary" onClick={() => setSelected(r)}>
                          Принять
                        </Button>
                      ) : (
                        <Button size="sm" variant="ghost" onClick={() => setSelected(r)}>
                          Открыть
                        </Button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {stats && stats.recent.length > 0 && (
        <section>
          <div className="an-section-head">
            <h2 className="an-h2">Последние решения</h2>
            <span className="an-muted">что кассы приняли и отклонили</span>
          </div>
          <div className="an-table-wrap">
            <table className="an-table">
              <thead>
                <tr>
                  <th>Когда</th>
                  <th>Код</th>
                  <th>Магазин</th>
                  <th className="num">Баночек</th>
                  <th className="num">Баллов</th>
                  <th>Решение</th>
                </tr>
              </thead>
              <tbody>
                {stats.recent.map((r) => (
                  <tr key={r.id}>
                    <td className="tabular an-muted">{r.decided_at ? dateTime(r.decided_at) : "—"}</td>
                    <td className="tabular">{r.code}</td>
                    <td>{r.source_name || "—"}</td>
                    <td className="num tabular">{r.items.reduce((s, i) => s + i.qty, 0)}</td>
                    <td className="num tabular">{r.points}</td>
                    <td>
                      <StatusBadge r={r} />
                      {r.staff_note && <span className="an-muted"> · {r.staff_note}</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {selected && stats && (
        <DecideDialog ret={selected} stats={stats} onClose={() => setSelected(null)} onDecided={decided} />
      )}
    </div>
  );
}

/* ---- The decision ----------------------------------------------------------- */

function DecideDialog({
  ret,
  stats,
  onClose,
  onDecided,
}: {
  ret: RefreshReturn;
  stats: RefreshStats;
  onClose: () => void;
  onDecided: () => Promise<void>;
}) {
  const accepted = stats.rules.materials.filter((m) => m.accepted);
  const readOnly = ret.status !== "pending";
  const [items, setItems] = useState(
    ret.items.map((i) => ({ id: i.id, material: i.material, qty: i.qty, name: i.product_name })),
  );
  const [source, setSource] = useState<string>(
    ret.source ? String(ret.source) : stats.stores[0] ? String(stats.stores[0].id) : "",
  );
  const [note, setNote] = useState(ret.staff_note);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const pointsOf = (code: string) => accepted.find((m) => m.code === code)?.points ?? 0;
  const total = items.reduce((s, i) => s + pointsOf(i.material) * i.qty, 0);

  const decide = async (accept: boolean) => {
    setBusy(true);
    setError("");
    try {
      const body: RefreshDecision = {
        accept,
        staff_note: note.trim() || undefined,
        source: source ? Number(source) : undefined,
        items: accept ? items.map(({ id, material, qty }) => ({ id, material, qty })) : undefined,
      };
      await api.decideReturn(ret.id, body);
      await onDecided();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить решение");
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={`Заявка ${ret.code}`}
      onClose={onClose}
      wide
      footer={
        readOnly ? (
          <Button variant="secondary" onClick={onClose}>
            Закрыть
          </Button>
        ) : (
          <>
            <Button variant="danger" size="sm" busy={busy} onClick={() => void decide(false)}>
              Отклонить
            </Button>
            <Button variant="primary" size="sm" busy={busy} onClick={() => void decide(true)}>
              Принять и начислить {total}
            </Button>
          </>
        )
      }
    >
      <div className="stack">
        <p className="muted text-sm">
          {ret.customer?.name || "Покупатель"} · {ret.customer?.phone} · создана {dateTime(ret.created_at)}
          {ret.note ? ` · «${ret.note}»` : ""}
          {readOnly ? ` · ${STATUS_LABEL[ret.status]}` : ""}
        </p>

        <div className="an-table-wrap">
          <table className="an-table">
            <thead>
              <tr>
                <th>Средство</th>
                <th>Тара</th>
                <th className="num">Шт.</th>
                <th className="num">Баллов</th>
              </tr>
            </thead>
            <tbody>
              {items.map((it, idx) => (
                <tr key={it.id}>
                  <td>{it.name || <span className="an-muted">не указано</span>}</td>
                  <td>
                    {readOnly ? (
                      accepted.find((m) => m.code === it.material)?.label ?? it.material
                    ) : (
                      <Select
                        aria-label="Тара"
                        value={it.material}
                        options={accepted.map((m) => ({ value: m.code, label: m.label }))}
                        onChange={(v) => setItems((ls) => ls.map((l, i) => (i === idx ? { ...l, material: v } : l)))}
                      />
                    )}
                  </td>
                  <td className="num">
                    {readOnly ? (
                      it.qty
                    ) : (
                      <TextInput
                        type="number"
                        min={1}
                        max={stats.rules.max_qty}
                        value={it.qty}
                        aria-label="Количество"
                        onChange={(e) =>
                          setItems((ls) =>
                            ls.map((l, i) =>
                              i === idx
                                ? { ...l, qty: Math.max(1, Math.min(stats.rules.max_qty, Number(e.target.value) || 1)) }
                                : l,
                            ),
                          )
                        }
                      />
                    )}
                  </td>
                  <td className="num tabular">{pointsOf(it.material) * it.qty}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {!readOnly && (
          <div className="refresh-decide-grid">
            <div className="field">
              <span className="field-label">Магазин</span>
              <Select
                aria-label="Магазин"
                value={source}
                options={stats.stores.map((s) => ({ value: String(s.id), label: s.name }))}
                onChange={setSource}
              />
            </div>
            <div className="field">
              <label className="field-label" htmlFor="staff-note">
                Комментарий покупателю
              </label>
              <TextArea
                id="staff-note"
                rows={2}
                value={note}
                placeholder="Например: аэрозоль не приняли"
                onChange={(e) => setNote(e.target.value)}
              />
            </div>
          </div>
        )}

        {error && (
          <p className="notice notice-danger" role="alert">
            {error}
          </p>
        )}
      </div>
    </Dialog>
  );
}

function StatusBadge({ r }: { r: RefreshReturn }) {
  switch (r.status) {
    case "pending":
      return <Badge tone="warn">ждёт приёмки</Badge>;
    case "accepted":
      return <Badge tone="ok">принята</Badge>;
    case "rejected":
      return <Badge tone="danger">отклонена</Badge>;
    default:
      return <Badge>отменена</Badge>;
  }
}

function summarise(r: RefreshReturn, stats: RefreshStats | null): string {
  const label = (code: string) =>
    stats?.rules.materials.find((m) => m.code === code)?.label.toLowerCase() ?? code;
  return r.items.map((i) => `${label(i.material)} ×${i.qty}`).join(", ");
}
