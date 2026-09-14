/* Audit pass for the liquid-glass layer: every route, phone and desktop,
 * light and dark; page errors and console errors are collected and printed.
 * Run from frontend/: CHROME=/usr/bin/google-chrome-stable node shots-glass.mjs */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-glass";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "Testpass123";

mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const problems = [];

const ROUTES = [
  "/app",
  "/app/diary",
  "/admin",
  "/admin/dashboard",
  "/admin/catalogue",
  "/admin/lifecycle",
  "/admin/prompts",
  "/admin/markdowns",
  "/admin/users",
  "/admin/reports",
  "/admin/demand",
  "/admin/online",
  "/admin/orders",
  "/admin/retention",
  "/admin/refresh",
  "/admin/setup",
];

async function signIn(page) {
  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
  const phone = page.locator('input[type="tel"]').first();
  if (await phone.count()) {
    await phone.fill(PHONE);
    await page.locator('input[type="password"]').first().fill(PASS);
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3000);
  }
  return !(await page.locator('input[type="password"]').count());
}

for (const scheme of ["light", "dark"]) {
  for (const [tag, viewport, mobile] of [
    ["desktop", { width: 1440, height: 900 }, false],
    ["mobile", { width: 390, height: 844 }, true],
  ]) {
    const label = `${scheme}-${tag}`;
    const ctx = await browser.newContext({
      viewport,
      deviceScaleFactor: 1,
      locale: "ru-RU",
      colorScheme: scheme,
      isMobile: mobile,
      hasTouch: mobile,
    });
    const page = await ctx.newPage();
    let route = "";
    page.on("pageerror", (e) => problems.push(`[${label} ${route}] pageerror: ${e.message.slice(0, 200)}`));
    page.on("console", (m) => {
      if (m.type() === "error" && !/401|404|Failed to load resource/.test(m.text()))
        problems.push(`[${label} ${route}] console: ${m.text().slice(0, 200)}`);
    });
    if (!(await signIn(page))) {
      problems.push(`[${label}] не удалось войти`);
      await ctx.close();
      continue;
    }
    for (const r of ROUTES) {
      route = r;
      try {
        await page.goto(BASE + r, { waitUntil: "networkidle", timeout: 60000 });
        await page.waitForTimeout(800);
        // Horizontal overflow is a bug on every page.
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        if (over > 2) problems.push(`[${label} ${r}] horizontal overflow ${over}px`);
        const name = r.replace(/\//g, "_").replace(/^_/, "") || "root";
        await page.screenshot({ path: `${OUT}/${label}-${name}.png`, fullPage: r === "/app/diary" });
      } catch (e) {
        problems.push(`[${label} ${r}] ${String(e.message).slice(0, 160)}`);
      }
    }
    await ctx.close();
  }
}
await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
