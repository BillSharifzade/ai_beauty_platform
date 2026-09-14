"use client";

import { ThemeToggle } from "@/components/ThemeToggle";
import Link from "next/link";
import { Fragment } from "react";
import type { SessionSummary, User } from "@/lib/types";
import { Brand } from "@/components/Brand";
import {
  DiaryIcon,
  LogoutIcon,
  PlusIcon,
  StoreIcon,
  TrashIcon,
} from "@/components/icons";
import GlassSurface from "@/components/ui/GlassSurface";

/**
 * The rail.
 *
 * Top to bottom: the brand, a new chat, the two fixed places (the diary, and
 * the shop's panel for those who run it), then the past conversations grouped
 * by when they were last touched, then the person. The same order as the rail
 * in the big chat apps, because it is the order people already know — and because it puts
 * the one thing done most, starting a conversation, one tap from the mark.
 */
export function Sidebar({
  user,
  sessions,
  activeId,
  open,
  onOpenSession,
  onNewChat,
  onRemoveSession,
  onSignOut,
}: {
  user: User;
  sessions: SessionSummary[];
  activeId: number | null;
  open: boolean;
  onOpenSession: (id: number) => void;
  onNewChat: () => void;
  onRemoveSession: (id: number) => void;
  onSignOut: () => void;
}) {
  const isAdmin = user.role === "admin" || user.role === "superadmin";
  const groups = groupByDay(sessions);

  return (
    <GlassSurface as="aside" className={open ? "sidebar open" : "sidebar"} height="100%" borderRadius={0} backgroundOpacity={0.82} saturation={1.7} displace={10}>
      <div className="sidebar-head">
        <Brand size={28} />

        <button type="button" className="btn btn-secondary new-chat" onClick={onNewChat}>
          <PlusIcon />
          Новый чат
        </button>
      </div>

      <nav className="sidebar-nav" aria-label="Разделы">
        <Link className="sidebar-link" href="/app/diary">
          <DiaryIcon />
          Бьюти-трекер
        </Link>
        {isAdmin && (
          <Link className="sidebar-link" href="/admin/dashboard">
            <StoreIcon />
            Панель магазина
          </Link>
        )}
      </nav>

      <nav className="session-list" aria-label="История">
        {sessions.length === 0 && (
          <p className="session-empty">
            Здесь будут ваши разговоры — они сохраняются, и к любому можно
            вернуться.
          </p>
        )}

        {groups.map((group) => (
          <Fragment key={group.label}>
            <p className="session-group">{group.label}</p>
            {group.items.map((session) => (
              <div
                key={session.id}
                className={
                  session.id === activeId ? "session-item active" : "session-item"
                }
              >
                <button
                  type="button"
                  className="session-open"
                  onClick={() => onOpenSession(session.id)}
                  aria-current={session.id === activeId ? "page" : undefined}
                >
                  {session.has_confirmed_cart && (
                    <span
                      className="session-dot"
                      aria-hidden="true"
                      title="Список собран"
                    />
                  )}
                  <span className="session-title">
                    {session.title || "Без названия"}
                  </span>
                </button>

                <button
                  type="button"
                  className="session-delete"
                  aria-label={`Удалить «${session.title || "Без названия"}»`}
                  onClick={() => onRemoveSession(session.id)}
                >
                  <TrashIcon size={14} />
                </button>
              </div>
            ))}
          </Fragment>
        ))}
      </nav>

      <div className="sidebar-foot">
        <div className="sidebar-user">
          <span className="avatar" aria-hidden="true">
            {initials(user)}
          </span>
          <span className="sidebar-user-text">
            <span className="sidebar-user-name">{user.name || user.phone}</span>
            <span className="sidebar-user-sub">
              {user.name ? user.phone : "покупатель"}
            </span>
          </span>
          <ThemeToggle size="sm" />
          <button
            type="button"
            className="btn btn-ghost btn-sm btn-icon"
            onClick={onSignOut}
            aria-label="Выйти"
            title="Выйти"
          >
            <LogoutIcon />
          </button>
        </div>
      </div>
    </GlassSurface>
  );
}

function initials(user: User): string {
  const source = user.name?.trim() || user.phone;
  return source.slice(0, 2).toUpperCase();
}

/**
 * Conversations by recency: today, yesterday, the week, everything older.
 *
 * Coarse on purpose. A rail that labels every day is a calendar, and nobody
 * remembers the date they asked about a serum — they remember it was
 * yesterday, or a while ago.
 */
function groupByDay(sessions: SessionSummary[]) {
  const now = new Date();
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const dayMs = 24 * 60 * 60 * 1000;

  const buckets: { label: string; items: SessionSummary[] }[] = [
    { label: "Сегодня", items: [] },
    { label: "Вчера", items: [] },
    { label: "За неделю", items: [] },
    { label: "Раньше", items: [] },
  ];

  for (const session of sessions) {
    const touched = new Date(session.updated_at || session.created_at).getTime();
    const age = startOfToday.getTime() - touched;
    const index =
      age < 0 ? 0 : age < dayMs ? 1 : age < 7 * dayMs ? 2 : 3;
    buckets[index]!.items.push(session);
  }

  return buckets.filter((bucket) => bucket.items.length > 0);
}
