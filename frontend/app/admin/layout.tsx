"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import { useSession } from "@/lib/session";
import { PageLoading } from "@/components/PageLoading";
import type { User } from "@/lib/types";
import { Button, EmptyState } from "@/components/ui";
import { Brand } from "@/components/Brand";
import { ThemeToggle } from "@/components/ThemeToggle";
import {
  CatalogueIcon,
  ChatIcon,
  CloseIcon,
  HomeIcon,
  InboxIcon,
  MenuIcon,
  RecycleIcon,
  RepeatIcon,
  ReportIcon,
  SettingsIcon,
  SourceIcon,
  StoreIcon,
  TagIcon,
  TrendIcon,
  UsersIcon,
} from "@/components/icons";
import GlassSurface from "@/components/ui/GlassSurface";

type NavLink = { href: string; label: string; icon: ReactNode };
type NavGroup = { label: string; links: NavLink[] };

/**
 * The admin shell.
 *
 * The rail is grouped by when a page is read. «Сегодня» is what the agent did
 * overnight and what needs a person: the order queue, the discounts it wants
 * to set, the things shoppers asked for that the shelf never had, the
 * customers who stopped coming. «Магазин» is the catalogue itself and the
 * reports over it. «Управление» is set once. The order is the urgency.
 *
 * The guard here only decides what to render — every endpoint checks the role
 * again on the server. A hidden link is not access control.
 */
export default function AdminLayout({ children }: { children: ReactNode }) {
  const { user, checking } = useSession();
  const [open, setOpen] = useState(false);
  const pathname = usePathname();

  // The drawer closes itself on navigation; on a phone the page behind it is
  // the thing the person tapped to see.
  useEffect(() => {
    setOpen(false);
  }, [pathname]);

  if (checking) {
    return <PageLoading />;
  }

  const allowed = user?.role === "admin" || user?.role === "superadmin";

  if (!allowed) {
    return (
      <div className="auth">
        <EmptyState
          title="Доступ закрыт"
          description="Панель магазина доступна только его администраторам."
          action={
            <Link className="btn btn-secondary" href="/app">
              Вернуться в чат
            </Link>
          }
        />
      </div>
    );
  }

  const groups: NavGroup[] = [
    {
      label: "Сегодня",
      links: [
        { href: "/admin/dashboard", label: "Обзор", icon: <HomeIcon /> },
        { href: "/admin/orders", label: "Заявки", icon: <InboxIcon /> },
        { href: "/admin/markdowns", label: "Уценка", icon: <TagIcon /> },
        { href: "/admin/demand", label: "Спрос", icon: <TrendIcon /> },
        { href: "/admin/retention", label: "Возвраты", icon: <RepeatIcon /> },
        { href: "/admin/refresh", label: "Refresh", icon: <RecycleIcon /> },
      ],
    },
    {
      label: "Магазин",
      links: [
        { href: "/admin/catalogue", label: "Каталог", icon: <CatalogueIcon /> },
        { href: "/admin", label: "Источники", icon: <SourceIcon /> },
        { href: "/admin/reports", label: "Отчёты", icon: <ReportIcon /> },
        { href: "/admin/online", label: "Онлайн-канал", icon: <StoreIcon /> },
        { href: "/admin/prompts", label: "Что спрашивают", icon: <ReportIcon /> },
      ],
    },
    {
      label: "Инструменты",
      links: [
        { href: "/admin/deadstock", label: "Мёртвый остаток", icon: <TagIcon /> },
        { href: "/admin/promos", label: "Акции", icon: <TagIcon /> },
        { href: "/admin/gaps", label: "Дыры ассортимента", icon: <CatalogueIcon /> },
        { href: "/admin/supply", label: "Поставки и цена", icon: <TrendIcon /> },
        { href: "/admin/dialogues", label: "Диалоги", icon: <ReportIcon /> },
        { href: "/admin/cards", label: "Карточки", icon: <CatalogueIcon /> },
        { href: "/admin/variants", label: "Варианты", icon: <CatalogueIcon /> },
        { href: "/admin/brands", label: "Бренды", icon: <StoreIcon /> },
        { href: "/admin/till", label: "Касса", icon: <InboxIcon /> },
      ],
    },
    // Setup and users are superadmin-only, and so are the endpoints behind
    // them. Hiding the group is a courtesy, not the control: /setup/seed
    // refuses a shop admin whether or not they can see the tab.
    ...(user.role === "superadmin"
      ? [
          {
            label: "Управление",
            links: [
              { href: "/admin/users", label: "Пользователи", icon: <UsersIcon /> },
              { href: "/admin/setup", label: "Настройка", icon: <SettingsIcon /> },
            ],
          },
        ]
      : []),
  ];

  const current = groups
    .flatMap((group) => group.links)
    .find((link) => isActive(pathname, link.href));

  return (
    <div className="admin">
      {open && (
        <div
          className="admin-scrim"
          onClick={() => setOpen(false)}
          role="presentation"
        />
      )}

      <GlassSurface
        as="nav"
        className={open ? "admin-nav open" : "admin-nav"}
        aria-label="Разделы панели"
        height="100dvh"
        borderRadius={0}
        backgroundOpacity={0.82}
        saturation={1.7}
        displace={10}
      >
        <div className="admin-nav-brand">
          <Brand size={30} sub="панель магазина" />
          <Button
            variant="ghost"
            size="sm"
            className="btn-icon admin-nav-close"
            onClick={() => setOpen(false)}
            aria-label="Закрыть меню"
          >
            <CloseIcon />
          </Button>
        </div>

        <div className="admin-nav-groups">
          {groups.map((group) => (
            <div className="admin-nav-group" key={group.label}>
              <span className="admin-nav-group-label">{group.label}</span>
              <div className="admin-nav-links">
                {group.links.map((link) => (
                  <Link
                    key={link.href}
                    href={link.href}
                    className={
                      isActive(pathname, link.href)
                        ? "admin-nav-link active"
                        : "admin-nav-link"
                    }
                    aria-current={isActive(pathname, link.href) ? "page" : undefined}
                  >
                    {link.icon}
                    {link.label}
                  </Link>
                ))}
              </div>
            </div>
          ))}
        </div>

        <div className="admin-nav-foot">
          <div className="admin-nav-user">
            <span className="avatar" aria-hidden="true">
              {initials(user)}
            </span>
            <span className="admin-nav-user-text">
              <span className="admin-nav-user-name">{user.name || user.phone}</span>
              <span className="admin-nav-user-role">
                {user.role === "superadmin" ? "суперадмин" : "админ магазина"}
              </span>
            </span>
          </div>
          <div className="admin-nav-theme">
            <ThemeToggle size="sm" />
          </div>
          <Link className="admin-nav-back" href="/app">
            <ChatIcon />
            Вернуться в чат
          </Link>
        </div>
      </GlassSurface>

      <main className="admin-main">
        <GlassSurface as="header" className="admin-topbar" borderRadius={0} backgroundOpacity={0.7} saturation={1.7} displace={10}>
          <Button
            variant="ghost"
            className="btn-icon"
            onClick={() => setOpen(true)}
            aria-label="Меню"
          >
            <MenuIcon />
          </Button>
          <span className="admin-topbar-title">{current?.label ?? "Панель"}</span>
        </GlassSurface>

        <div className="admin-inner" key={pathname}>
          {children}
        </div>
      </main>
    </div>
  );
}

function isActive(pathname: string, href: string): boolean {
  if (href === "/admin") return pathname === "/admin" || pathname.startsWith("/admin/sources");
  return pathname.startsWith(href);
}

function initials(user: User): string {
  const source = user.name?.trim() || user.phone;
  return source.slice(0, 2).toUpperCase();
}
