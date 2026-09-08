"use client";

import type { ReactNode } from "react";
import { CatalogueIcon, DiaryIcon, SettingsIcon, SunIcon } from "@/components/icons";

export type TrackerTab = "today" | "diary" | "products" | "profile";

export const TRACKER_TABS: { key: TrackerTab; label: string; icon: ReactNode }[] = [
  { key: "today", label: "Сегодня", icon: <SunIcon /> },
  { key: "diary", label: "Дневник", icon: <DiaryIcon /> },
  { key: "products", label: "Мои средства", icon: <CatalogueIcon /> },
  { key: "profile", label: "Профиль", icon: <SettingsIcon /> },
];

export function isTrackerTab(v: string | null | undefined): v is TrackerTab {
  return TRACKER_TABS.some((t) => t.key === v);
}

/**
 * The four screens of the tracker.
 *
 * Rendered twice and shown once: as pills in the top bar on a desktop, as a
 * bar along the bottom on a phone — where the thumb is. Same keys, same
 * order, so a person moving between the two finds things where they were.
 */
export function TabBar({
  active,
  onChange,
  variant,
}: {
  active: TrackerTab;
  onChange: (tab: TrackerTab) => void;
  variant: "top" | "bottom";
}) {
  return (
    <nav className={variant === "bottom" ? "tr-tabbar" : "tr-tabs"} aria-label="Разделы трекера">
      {TRACKER_TABS.map((t) => (
        <button
          key={t.key}
          type="button"
          className={active === t.key ? "active" : ""}
          aria-current={active === t.key ? "page" : undefined}
          onClick={() => onChange(t.key)}
        >
          {t.icon}
          <span>{t.label}</span>
        </button>
      ))}
    </nav>
  );
}
