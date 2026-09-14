"use client";

import { useEffect, useState } from "react";
import { MoonIcon, SunIcon } from "@/components/icons";
import { readTheme, setTheme, THEME_EVENT, type Theme } from "@/lib/theme";

const order: Theme[] = ["system", "light", "dark"];
const labels: Record<Theme, string> = {
  system: "Как в системе",
  light: "Светлая",
  dark: "Тёмная",
};

/** The «auto» glyph: half sun, half moon. */
function AutoIcon() {
  return (
    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden="true">
      <circle cx="12" cy="12" r="4.5" />
      <path d="M12 7.5v9" />
      <path d="M12 7.5a4.5 4.5 0 0 1 0 9" fill="currentColor" stroke="none" />
      <path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4" />
    </svg>
  );
}

/**
 * The one theme control, the same everywhere: three segments — as in the
 * system, light, dark — and the chosen one is always visible. It reads the
 * stored choice after mount, never during render, so the server and the
 * first client paint agree.
 *
 * It replaced two shapes (a cycling icon button and a labelled row): the
 * button showed the resolved colour, not the choice, so its first press on a
 * light system — «as in the system» → «light» — changed nothing on screen.
 */
export function ThemeToggle({ size = "md" }: { size?: "sm" | "md" }) {
  const [theme, setState] = useState<Theme>("system");

  useEffect(() => {
    const sync = () => setState(readTheme());
    sync();
    window.addEventListener(THEME_EVENT, sync);
    return () => window.removeEventListener(THEME_EVENT, sync);
  }, []);

  return (
    <div
      className={size === "sm" ? "theme-seg theme-seg--sm" : "theme-seg"}
      role="radiogroup"
      aria-label="Тема оформления"
      data-theme-choice={theme}
    >
      {order.map((t) => (
        <button
          key={t}
          type="button"
          role="radio"
          aria-checked={theme === t}
          aria-label={labels[t]}
          title={labels[t]}
          onClick={() => setTheme(t)}
        >
          {t === "system" ? <AutoIcon /> : t === "light" ? <SunIcon /> : <MoonIcon />}
        </button>
      ))}
    </div>
  );
}
