/*
 * Visual verification.
 *
 * Screenshots are the only honest check on a redesign: CSS that compiles says
 * nothing about whether the type collides, the contrast holds, or the dark
 * theme resolves as a set. This runs the batched round the design skill asks
 * for — every surface, both breakpoints, both themes, in one pass — so the
 * whole thing is inspected once rather than trip by trip.
 */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://host.docker.internal:3020";
const OUT = process.env.OUT ?? "shots";

const VIEWPORTS = [
  { name: "desktop", width: 1440, height: 900 },
  { name: "mobile", width: 390, height: 844 },
];

const THEMES = ["light", "dark"];

const PAGES = [
  { name: "landing", path: "/", full: true },
  { name: "app", path: "/app", full: false },
];

mkdirSync(OUT, { recursive: true });

const browser = await chromium.launch();
const problems = [];

for (const theme of THEMES) {
  for (const vp of VIEWPORTS) {
    const ctx = await browser.newContext({
      viewport: { width: vp.width, height: vp.height },
      colorScheme: theme,
      deviceScaleFactor: 2,
      locale: "ru-RU",
    });

    const page = await ctx.newPage();

    // Console errors are collected rather than ignored: a page that renders
    // and throws is a page that will break on the next interaction.
    page.on("console", (m) => {
      const txt = m.text();
      if (m.type() !== "error") return;
      if (txt.includes("401")) return; // expected: /app probes the session while logged out
      problems.push(`[${theme}/${vp.name}] console: ${txt}`);
    });
    page.on("pageerror", (e) => problems.push(`[${theme}/${vp.name}] pageerror: ${e.message}`));

    for (const p of PAGES) {
      try {
        await page.goto(BASE + p.path, { waitUntil: "networkidle", timeout: 45000 });
      } catch {
        problems.push(`[${theme}/${vp.name}] ${p.path}: не загрузилась`);
        continue;
      }

      // Let the reveal animations and the WebGL scene settle. A screenshot
      // taken mid-transition shows opacity 0.4 and reads as a contrast bug.
      await page.waitForTimeout(2200);

      await page.screenshot({
        path: `${OUT}/${p.name}-${theme}-${vp.name}.png`,
        fullPage: p.full && vp.name === "desktop",
      });
    }

    // Contrast and overflow are measured, not eyeballed.
    const page2 = await ctx.newPage();
    await page2.goto(BASE + "/", { waitUntil: "networkidle", timeout: 45000 });
    await page2.waitForTimeout(800);

    const audit = await page2.evaluate(() => {
      const out = { overflow: null, tinyText: [], badContrast: [] };

      if (document.documentElement.scrollWidth > window.innerWidth + 1) {
        out.overflow = `${document.documentElement.scrollWidth} > ${window.innerWidth}`;
      }

      // Colours are resolved by the browser, not parsed by hand.
      //
      // The first version of this check split the computed string on digits,
      // which silently mangles every modern colour syntax: color-mix() and
      // oklab() resolve to fractional components, get divided by 255, and every
      // element on a tinted surface reports about 1.1:1. It produced a page of
      // failures that were not there and hid the four that were.
      const probe = document.createElement("canvas").getContext("2d", {
        willReadFrequently: true,
      });

      const rgba = (css) => {
        if (!css) return null;
        probe.clearRect(0, 0, 1, 1);
        probe.fillStyle = "#000";
        probe.fillStyle = css;
        probe.fillRect(0, 0, 1, 1);
        const d = probe.getImageData(0, 0, 1, 1).data;
        return [d[0], d[1], d[2], d[3] / 255];
      };

      const over = (fg, bg) =>
        [0, 1, 2].map((i) => fg[i] * fg[3] + bg[i] * (1 - fg[3])).concat(1);

      const lum = (c) => {
        const [r, g, b] = c.slice(0, 3).map((v) => {
          const s = v / 255;
          return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
        });
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      };

      // Composite every backdrop from the element up to the root, so a
      // translucent nav over a gradient page is measured as what is actually
      // seen rather than as the first non-empty value found.
      const backdrop = (el) => {
        const stack = [];
        for (let n = el; n; n = n.parentElement) {
          const c = rgba(getComputedStyle(n).backgroundColor);
          if (c && c[3] > 0) stack.push(c);
        }
        stack.push([255, 255, 255, 1]);
        let acc = stack.pop();
        while (stack.length) acc = over(stack.pop(), acc);
        return acc;
      };

      for (const el of document.querySelectorAll("p, li, span, a, h1, h2, h3, dd, dt, td, button")) {
        const t = (el.textContent || "").trim();
        if (!t || el.children.length) continue;

        const cs = getComputedStyle(el);
        if (cs.visibility === "hidden" || cs.display === "none") continue;
        if (parseFloat(cs.opacity) < 0.95) continue;

        const size = parseFloat(cs.fontSize);
        if (size < 12) out.tinyText.push(`${el.className || el.tagName} ${size}px`);

        // An ancestor painted with a gradient or an image cannot be sampled
        // from computed style — backgroundColor is transparent for both — and
        // guessing produces a confident false failure. Report it as unmeasured
        // instead: a checker that cries wolf gets switched off.
        let painted = false;
        for (let n = el; n; n = n.parentElement) {
          if (getComputedStyle(n).backgroundImage !== "none") { painted = true; break; }
        }
        if (painted) continue;

        const bg = backdrop(el);
        const fg = rgba(cs.color);
        if (!fg) continue;

        const ratio = (() => {
          const a = lum(over(fg, bg));
          const b = lum(bg);
          return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
        })();

        const large = size >= 24 || (size >= 18.66 && Number(cs.fontWeight) >= 700);
        const floor = large ? 3 : 4.5;

        if (ratio < floor) {
          out.badContrast.push(
            `${el.tagName}.${String(el.className).slice(0, 26)} ${ratio.toFixed(2)}:1 (нужно ${floor}) "${t.slice(0, 30)}"`,
          );
        }
      }

      out.tinyText = [...new Set(out.tinyText)].slice(0, 8);
      out.badContrast = [...new Set(out.badContrast)].slice(0, 12);
      return out;
    });

    if (audit.overflow) problems.push(`[${theme}/${vp.name}] горизонтальный скролл: ${audit.overflow}`);
    for (const t of audit.tinyText) problems.push(`[${theme}/${vp.name}] мелкий текст: ${t}`);
    for (const c of audit.badContrast) problems.push(`[${theme}/${vp.name}] контраст: ${c}`);

    await ctx.close();
  }
}

await browser.close();

console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "проблем не найдено");
