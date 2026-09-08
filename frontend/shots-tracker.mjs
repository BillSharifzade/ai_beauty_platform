/* Screenshots of the beauty tracker: today's checklist, an opened step guide,
 * the makeup tab, the compatibility checker with a result, reminders, and the
 * phone layout. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-tracker";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "Testpass123";

mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const problems = [];

async function signIn(page) {
  await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
  const phone = page.locator('input[type="tel"]').first();
  if (await phone.count()) {
    await phone.fill(PHONE);
    await page.locator('input[type="password"]').first().fill(PASS);
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3500);
  }
  return !(await page.locator('input[type="password"]').count());
}

for (const [tag, viewport, mobile] of [
  ["desktop", { width: 1440, height: 900 }, false],
  ["mobile", { width: 390, height: 844 }, true],
]) {
  const ctx = await browser.newContext({
    viewport,
    deviceScaleFactor: 2,
    locale: "ru-RU",
    colorScheme: "light",
    isMobile: mobile,
    hasTouch: mobile,
    permissions: ["notifications"],
  });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${tag}] pageerror: ${e.message}`));
  page.on("console", (m) => {
    if (m.type() === "error" && !/401/.test(m.text())) problems.push(`[${tag}] console: ${m.text().slice(0, 160)}`);
  });

  if (!(await signIn(page))) {
    problems.push(`[${tag}] не удалось войти`);
    await ctx.close();
    continue;
  }
  await page.waitForTimeout(2500);
  await page.screenshot({ path: `${OUT}/${tag}-today.png` });

  // Tick a step and open its guide.
  const box = page.locator(".step-row .check").nth(1);
  if (await box.count()) await box.click();
  const body = page.locator(".step-row .step-body").nth(1);
  if (await body.count()) await body.click();
  await page.waitForTimeout(800);
  const wait = page.locator(".wait .chip").first();
  if (await wait.count()) await wait.click();
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${OUT}/${tag}-step-open.png` });

  // Makeup tab.
  await page.getByRole("tab", { name: /макияж/i }).click();
  await page.waitForTimeout(2500);
  await page.screenshot({ path: `${OUT}/${tag}-makeup.png` });

  if (!mobile) {
    await page.screenshot({ path: `${OUT}/${tag}-full.png`, fullPage: true });
  }

  // Compatibility: two products with a known conflict.
  const search = page.locator(".compat-search input").first();
  await search.scrollIntoViewIfNeeded();
  for (const q of ["ретинол", "гликолев"]) {
    await search.fill(q);
    await page.waitForTimeout(900);
    const hit = page.locator(".compat-hit").first();
    if (await hit.count()) await hit.click();
    await page.waitForTimeout(400);
  }
  const checkBtn = page.getByRole("button", { name: /проверить сочетаемость/i });
  if (await checkBtn.count()) {
    await checkBtn.click();
    await page.waitForTimeout(2000);
  }
  await page.locator(".compat").scrollIntoViewIfNeeded();
  await page.screenshot({ path: `${OUT}/${tag}-compat.png` });

  await page.locator(".reminders").scrollIntoViewIfNeeded();
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${OUT}/${tag}-reminders.png` });

  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
