/* The basket side of Hayat Refresh: the toggle on a draft, the receipt after
 * confirming with points, and the tracker's tiles after the grid fix. Signs in
 * as the admin, whose newest chat holds a draft basket. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-refresh";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "Testpass123";

mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const problems = [];
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, locale: "ru-RU", colorScheme: "light" });
const page = await ctx.newPage();
page.on("pageerror", (e) => problems.push(`pageerror: ${e.message}`));
page.on("console", (m) => { if (m.type() === "error" && !/401/.test(m.text())) problems.push(`console: ${m.text().slice(0, 160)}`); });

await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
const phone = page.locator('input[type="tel"]').first();
if (await phone.count()) {
  await phone.fill(PHONE);
  await page.locator('input[type="password"]').first().fill(PASS);
  await page.getByRole("button", { name: /войти/i }).click();
  await page.waitForTimeout(3500);
}
await page.locator(".session-open").first().click();
await page.waitForTimeout(3000);
const foot = page.locator(".cart-foot").first();
if (!(await foot.count())) problems.push("корзина не показана");
await foot.scrollIntoViewIfNeeded();
await page.screenshot({ path: `${OUT}/desktop-cart-toggle.png` });
const toggle = page.locator(".cart-bonus .switch").first();
if (!(await toggle.count())) problems.push("переключатель бонусов не показан");
else { await toggle.click(); await page.waitForTimeout(500); await page.screenshot({ path: `${OUT}/desktop-cart-toggle-on.png` }); }
const confirm = page.getByRole("button", { name: /подтвердить список/i }).first();
if (await confirm.count()) { await confirm.click(); await page.waitForTimeout(3500); await page.screenshot({ path: `${OUT}/desktop-cart-receipt.png` }); }
if (!(await page.locator(".cart-line--pay").count())) problems.push("строка «К оплате» не показана после подтверждения");

await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
await page.waitForTimeout(3000);
const section = page.locator('section[aria-labelledby="t-refresh"]');
await section.scrollIntoViewIfNeeded();
await page.waitForTimeout(500);
await page.screenshot({ path: `${OUT}/desktop-refresh-tiles.png` });

await ctx.close();
await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
