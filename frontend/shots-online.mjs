import { chromium } from "playwright";
import { mkdirSync } from "node:fs";
const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = "shots-online"; mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch({ executablePath: process.env.CHROME });
const problems = [];
for (const [tag, viewport, mobile] of [["mobile", { width: 390, height: 844 }, true]]) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, locale: "ru-RU", colorScheme: "light", isMobile: mobile, hasTouch: mobile });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${tag}] pageerror: ${e.message}`));
  page.on("console", (m) => { if (m.type() === "error" && !/401/.test(m.text())) problems.push(`[${tag}] console: ${m.text().slice(0, 160)}`); });
  await page.goto(BASE + "/app", { waitUntil: "domcontentloaded", timeout: 60000 });
  const phone = page.locator('input[type="tel"]').first();
  if (await phone.count()) { await phone.fill("992900000001"); await page.locator('input[type="password"]').first().fill("Testpass123"); await page.getByRole("button", { name: /войти/i }).click(); await page.waitForTimeout(3500); }
  await page.goto(BASE + "/admin/online", { waitUntil: "domcontentloaded", timeout: 60000 });
  await page.waitForTimeout(3000);
  await page.screenshot({ path: `${OUT}/${tag}-online.png`, fullPage: !mobile });
  if (!mobile) {
    const july = page.getByRole("tab", { name: /июль/i });
    if (await july.count()) { await july.click(); await page.waitForTimeout(2500); await page.screenshot({ path: `${OUT}/${tag}-online-july.png` }); }
    await page.goto(BASE + "/app/diary?tab=products", { waitUntil: "domcontentloaded", timeout: 60000 });
    await page.waitForTimeout(3000);
    await page.locator('section[aria-labelledby="t-refresh"]').scrollIntoViewIfNeeded();
    await page.screenshot({ path: `${OUT}/${tag}-points.png` });
  }
  await ctx.close();
}
await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
