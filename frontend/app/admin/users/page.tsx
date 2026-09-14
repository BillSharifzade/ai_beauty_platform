"use client";

import Link from "next/link";

import { useCallback, useEffect, useMemo, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { AdminUser, SourceView, UserRole } from "@/lib/types";
import { dateTime, num, numDate } from "@/lib/format";
import { Badge, Button, Dialog, EmptyState, Field, Select, SkeletonTable, SkeletonTiles, TextInput } from "@/components/ui";
import { Kpi } from "@/components/charts/Kpi";
import { ExportButton } from "@/components/ExportButton";
import type { Sheet, WorkbookMeta } from "@/lib/xlsx";
import { Explain } from "@/components/Explain";
import { CloseIcon, PlusIcon } from "@/components/icons";

const ROLE_OPTIONS = [
  { value: "customer", label: "покупатель" },
  { value: "admin", label: "админ магазина" },
  { value: "superadmin", label: "суперадмин" },
];

const ROLE_LABEL: Record<UserRole, string> = {
  customer: "покупатель",
  admin: "админ магазина",
  superadmin: "суперадмин",
};

const LEVEL_LABEL: Record<string, string> = { read: "чтение", manage: "управление" };

const LEVEL_OPTIONS = [
  { value: "read", label: "чтение", hint: "только смотреть каталог" },
  { value: "manage", label: "управление", hint: "менять подключение и синк" },
];

type Filter = "all" | UserRole;

const FILTER_LABEL: Record<Filter, string> = {
  all: "Все",
  customer: "Покупатели",
  admin: "Админы",
  superadmin: "Суперадмины",
};

/**
 * Who can do what.
 *
 * Three roles and a grant per shop. The table is the whole permission
 * model: a superadmin sees everything, a shop admin sees the shops on their
 * row, a customer sees the chat. Nothing is hidden in a second screen.
 */
export default function UsersPage() {
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [sources, setSources] = useState<SourceView[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [granting, setGranting] = useState<AdminUser | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");

  const load = useCallback(async () => {
    try {
      const [nextUsers, nextSources] = await Promise.all([api.listAdminUsers(), api.listSources()]);
      setUsers(nextUsers);
      setSources(nextSources);
      setError(null);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось загрузить пользователей");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const changeRole = async (user: AdminUser, role: UserRole) => {
    try {
      await api.setUserRole(user.id, role);
      await load();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось изменить роль");
    }
  };

  const revoke = async (user: AdminUser, sourceId: number) => {
    try {
      await api.revokeAccess(user.id, sourceId);
      await load();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось отобрать доступ");
    }
  };

  const counts = useMemo(
    () => ({
      all: users.length,
      customer: users.filter((u) => u.role === "customer").length,
      admin: users.filter((u) => u.role === "admin").length,
      superadmin: users.filter((u) => u.role === "superadmin").length,
      granted: users.filter((u) => u.grants.length > 0).length,
    }),
    [users],
  );

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return users
      .filter((u) => filter === "all" || u.role === filter)
      .filter((u) => !q || u.phone.includes(q) || (u.name ?? "").toLowerCase().includes(q))
      .sort((a, b) => rank(a.role) - rank(b.role) || a.created_at.localeCompare(b.created_at));
  }, [users, query, filter]);

  const exportMeta = (): WorkbookMeta => ({
    title: "Пользователи",
    subtitle: "аккаунты, роли и доступ к магазинам",
    filters: {
      Роль: filter === "all" ? "все" : ROLE_LABEL[filter],
      ...(query.trim() ? { Поиск: query.trim() } : {}),
    },
    facts: [
      { label: "Всего", value: users.length, format: "int" },
      { label: "Покупателей", value: counts.customer, format: "int" },
      { label: "Админов магазинов", value: counts.admin, format: "int" },
      { label: "Суперадминов", value: counts.superadmin, format: "int" },
    ],
  });

  const exportSheets = (): Sheet[] => [
    {
      name: "Пользователи",
      note: "в текущем фильтре",
      columns: [
        { key: "id", header: "ID", format: "int" },
        { key: "phone", header: "Телефон" },
        { key: "name", header: "Имя" },
        { key: "role", header: "Роль" },
        { key: "grants", header: "Доступ к магазинам" },
        { key: "grant_count", header: "Магазинов", format: "int" },
        { key: "created_at", header: "Зарегистрирован", format: "datetime" },
      ],
      rows: visible.map((u) => ({
        id: u.id,
        phone: u.phone,
        name: u.name ?? "",
        role: ROLE_LABEL[u.role],
        grants: u.role === "superadmin" ? "все магазины" : u.grants.map((g) => `${g.source_name} (${LEVEL_LABEL[g.level] ?? g.level})`).join(", "),
        grant_count: u.role === "superadmin" ? sources.length : u.grants.length,
        created_at: u.created_at,
      })),
    },
    {
      name: "Доступы",
      note: "каждый выданный доступ отдельной строкой",
      columns: [
        { key: "phone", header: "Телефон" },
        { key: "name", header: "Имя" },
        { key: "source_name", header: "Магазин" },
        { key: "source_code", header: "Код магазина" },
        { key: "level", header: "Уровень" },
      ],
      rows: users.flatMap((u) =>
        u.grants.map((g) => ({
          phone: u.phone,
          name: u.name ?? "",
          source_name: g.source_name,
          source_code: g.source_code,
          level: LEVEL_LABEL[g.level] ?? g.level,
        })),
      ),
    },
  ];

  return (
    <div className="an page-in">
      <header className="admin-head">
        <div>
          <h1>Пользователи</h1>
          <p>Админ магазина видит только свои источники и те, что вы ему выдали. Суперадмин видит всё.</p>
        </div>
        <div className="admin-head-actions">
          <ExportButton name="пользователи" sheets={exportSheets} meta={exportMeta} disabled={users.length === 0} />
        </div>
      </header>

      <Explain title="Как устроены роли">
        Покупатель видит чат и трекер. Админ магазина — панель, но только те магазины, что выданы ему
        ниже: «чтение» показывает каталог и отчёты, «управление» позволяет менять подключение и
        запускать синхронизацию. Суперадмин видит всё и раздаёт роли. Аккаунты появляются сами при
        регистрации в чате — здесь только меняют, что им можно.
      </Explain>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {loading ? (
        <SkeletonTiles />
      ) : (
        <section className="an-tiles stagger">
          <Kpi label="Всего аккаунтов" value={num(users.length)} hint="зарегистрировались в чате" />
          <Kpi label="Покупателей" value={num(counts.customer)} hint="видят чат и трекер" />
          <Kpi label="Админов магазинов" value={num(counts.admin)} hint={`${num(counts.granted)} с выданным доступом`} />
          <Kpi label="Суперадминов" value={num(counts.superadmin)} hint="видят всё" />
        </section>
      )}

      <div className="users-toolbar">
        <div className="segmented src-filter" role="tablist" aria-label="Роль">
          {(["all", "customer", "admin", "superadmin"] as Filter[]).map((f) => (
            <button key={f} type="button" role="tab" aria-selected={filter === f} aria-pressed={filter === f} onClick={() => setFilter(f)}>
              {FILTER_LABEL[f]} <span className="src-filter-count">{counts[f]}</span>
            </button>
          ))}
        </div>
        <TextInput value={query} placeholder="Телефон или имя" aria-label="Поиск" onChange={(e) => setQuery(e.target.value)} />
      </div>

      {loading ? (
        <SkeletonTable rows={3} cols={4} />
      ) : visible.length === 0 ? (
        <EmptyState title="Никого не нашли" description="Измените поиск или роль." />
      ) : (
        <div className="an-table-wrap">
          <table className="an-table users-table">
            <thead>
              <tr>
                <th>Пользователь</th>
                <th>Роль</th>
                <th>Доступ к магазинам</th>
                <th className="num">Зарегистрирован</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((user) => (
                <tr key={user.id}>
                  <td>
                    <span className="user-cell">
                      <span className={`user-avatar user-avatar--${user.role}`} aria-hidden="true">
                        {initials(user.name || user.phone)}
                      </span>
                      <span className="user-cell-text">
                        <strong>
                          <Link href={`/admin/users/${user.id}`}>{user.name || "Без имени"}</Link>
                        </strong>
                        <span className="tabular an-muted">{user.phone}</span>
                      </span>
                    </span>
                  </td>
                  <td>
                    <Select
                      value={user.role}
                      aria-label={`Роль пользователя ${user.phone}`}
                      onChange={(next) => void changeRole(user, next as UserRole)}
                      options={ROLE_OPTIONS}
                    />
                  </td>
                  <td>
                    {user.role === "superadmin" ? (
                      <Badge tone="accent">все магазины</Badge>
                    ) : user.role === "customer" ? (
                      <span className="faint text-sm">не нужен</span>
                    ) : (
                      <div className="grants">
                        {user.grants.map((grant) => (
                          <span className="grant" key={grant.source_id} title={LEVEL_LABEL[grant.level] ?? grant.level}>
                            {grant.source_name}
                            <span className="grant-level">{LEVEL_LABEL[grant.level] ?? grant.level}</span>
                            <button type="button" aria-label={`Отобрать доступ к ${grant.source_name}`} onClick={() => void revoke(user, grant.source_id)}>
                              <CloseIcon size={12} />
                            </button>
                          </span>
                        ))}
                        <Button size="sm" variant="ghost" onClick={() => setGranting(user)}>
                          <PlusIcon /> выдать
                        </Button>
                      </div>
                    )}
                  </td>
                  <td className="num tabular an-muted" title={dateTime(user.created_at)}>
                    {numDate(user.created_at)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {granting && (
        <GrantDialog
          user={granting}
          sources={sources}
          onClose={() => setGranting(null)}
          onGranted={() => {
            setGranting(null);
            void load();
          }}
        />
      )}
    </div>
  );
}

function rank(role: UserRole): number {
  return role === "superadmin" ? 0 : role === "admin" ? 1 : 2;
}

function initials(s: string): string {
  const words = s.trim().split(/\s+/).filter(Boolean);
  if (words.length >= 2 && /\D/.test(s)) return (words[0]![0]! + words[1]![0]!).toUpperCase();
  if (/\D/.test(s)) return s.slice(0, 2).toUpperCase();
  return s.slice(-2);
}

function GrantDialog({
  user,
  sources,
  onClose,
  onGranted,
}: {
  user: AdminUser;
  sources: SourceView[];
  onClose: () => void;
  onGranted: () => void;
}) {
  const available = sources.filter((source) => !user.grants.some((grant) => grant.source_id === source.id));

  const [sourceId, setSourceId] = useState(available[0]?.id ?? 0);
  const [level, setLevel] = useState<"read" | "manage">("read");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.grantAccess(user.id, sourceId, level);
      onGranted();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось выдать доступ");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={`Доступ для ${user.name || user.phone}`}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Отмена
          </Button>
          <Button variant="primary" busy={busy} disabled={sourceId === 0} onClick={() => void submit()}>
            Выдать
          </Button>
        </>
      }
    >
      <div className="stack">
        {available.length === 0 ? (
          <p className="muted">Все доступные магазины уже выданы.</p>
        ) : (
          <>
            <Field label="Магазин">
              {(id) => (
                <Select
                  id={id}
                  value={String(sourceId)}
                  onChange={(next) => setSourceId(Number(next))}
                  options={available.map((source) => ({ value: String(source.id), label: source.name }))}
                />
              )}
            </Field>
            <Field label="Уровень" hint="Чтение — только смотреть каталог. Управление — менять подключение и синхронизацию.">
              {(id) => <Select id={id} value={level} onChange={(next) => setLevel(next as "read" | "manage")} options={LEVEL_OPTIONS} />}
            </Field>
          </>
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
