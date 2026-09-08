/*
 * Screenshots of the surfaces that need a session.
 *
 * The earlier pass could only reach the sign-in card, so the chat and the
 * admin panel — the two screens anyone actually works in — went unlooked-at
 * while being described as redesigned. This logs in as the owner and captures
 * both, plus the empty state and a real conversation.
 */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://host.docker.internal:3020";
const OUT = process.env.OUT ?? "shots";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "beauty2026";

mkdirSync(OUT, { recursive: true });

const browser = await chromium.launch();
const problems = [];

for (const theme of ["light", "dark"]) {
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    colorScheme: theme,
    deviceScaleFactor: 2,
    locale: "ru-RU",
  });

  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${theme}] pageerror: ${e.message}`));

  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 45000 });

  // Sign in. The form is reached by label rather than by a brittle selector,
  // so a class rename does not silently turn this into a screenshot of the
  // login page captioned "admin".
  const phone = page.locator('input[type="tel"], input[name="phone"]').first();
  if (await phone.count()) {
    await phone.fill(PHONE);
    await page.locator('input[type="password"]').first().fill(PASS);
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3500);
  }

  const signedIn = !(await page.locator('input[type="password"]').count());
  if (!signedIn) {
    problems.push(`[${theme}] не удалось войти — снимки были бы страницей входа`);
    await ctx.close();
    continue;
  }

  await page.screenshot({ path: `${OUT}/chat-empty-${theme}.png` });

  // A real exchange, so the conversation surfaces are captured with content
  // in them rather than as an empty column.
  const composer = page.locator("textarea").first();
  if (await composer.count()) {
    await composer.fill("Можно ли наносить ретинол с витамином C вместе?");
    await composer.press("Enter");
    // The planner calls a model; this is a real wait, not a token one.
    await page.waitForTimeout(22000);
    await page.screenshot({ path: `${OUT}/chat-answer-${theme}.png` });
  }

  await page.goto(BASE + "/admin", { waitUntil: "networkidle", timeout: 45000 });
  await page.waitForTimeout(2500);
  await page.screenshot({ path: `${OUT}/admin-${theme}.png`, fullPage: true });

  for (const [name, path] of [
    ["dashboard", "/admin/dashboard"],
    ["orders", "/admin/orders"],
    ["reports", "/admin/reports"],
    ["catalogue", "/admin/catalogue"],
  ]) {
    await page.goto(BASE + path, { waitUntil: "networkidle", timeout: 45000 });
    await page.waitForTimeout(3000);
    await page.screenshot({ path: `${OUT}/admin-${name}-${theme}.png`, fullPage: true });
  }

  // The order queue is only half a screen until a row is opened: the passport
  // behind a quantity is the point of the page, so it is captured too.
  await page.goto(BASE + "/admin/orders", { waitUntil: "networkidle", timeout: 45000 });
  await page.waitForTimeout(2500);
  const row = page.locator(".an-table--rows tbody tr").first();
  if (await row.count()) {
    await row.click();
    await page.waitForTimeout(2500);
    await page.screenshot({ path: `${OUT}/admin-order-detail-${theme}.png` });
  }

  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
