/* The reports page: the period picker, and the period view behind it. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";
const BASE = process.env.BASE ?? "http://host.docker.internal:3020";
const OUT = "shots";
mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch();
const problems = [];

for (const theme of ["light", "dark"]) {
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 1000 }, colorScheme: theme,
    deviceScaleFactor: 2, locale: "ru-RU",
  });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${theme}] pageerror: ${e.message}`));

  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 45000 });
  const phone = page.locator('input[type="tel"], input[name="phone"]').first();
  if (await phone.count()) {
    await phone.fill("992900000001");
    await page.locator('input[type="password"]').first().fill("beauty2026");
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3500);
  }

  await page.goto(BASE + "/admin/reports", { waitUntil: "networkidle", timeout: 45000 });
  await page.waitForTimeout(2500);
  await page.screenshot({ path: `${OUT}/reports-day-${theme}.png`, fullPage: true });

  if ((await page.locator(".an-date").count()) < 3) {
    problems.push(`[${theme}] календарей на странице меньше трёх`);
  }

  await page.getByRole("button", { name: "30 дней" }).click();
  await page.waitForTimeout(4000);
  await page.screenshot({ path: `${OUT}/reports-range-${theme}.png`, fullPage: true });

  if (!(await page.getByText(/Период /).count())) {
    problems.push(`[${theme}] заголовок периода не появился`);
  }

  await ctx.close();
}

const ctx = await browser.newContext({
  viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, locale: "ru-RU",
  isMobile: true, hasTouch: true,
});
const page = await ctx.newPage();
await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 45000 });
const phone = page.locator('input[type="tel"], input[name="phone"]').first();
if (await phone.count()) {
  await phone.fill("992900000001");
  await page.locator('input[type="password"]').first().fill("beauty2026");
  await page.getByRole("button", { name: /войти/i }).click();
  await page.waitForTimeout(3500);
}
await page.goto(BASE + "/admin/reports", { waitUntil: "networkidle", timeout: 45000 });
await page.waitForTimeout(2500);
await page.screenshot({ path: `${OUT}/reports-mobile.png`, fullPage: true });
const over = await page.evaluate(
  () => document.documentElement.scrollWidth - document.documentElement.clientWidth);
if (over > 1) problems.push(`[mobile] страница едет вбок на ${over}px`);
await ctx.close();

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "отчёты сняты, проблем нет");
