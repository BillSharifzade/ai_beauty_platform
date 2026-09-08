/* The redesigned tracker: four screens, desktop and phone, light and dark;
 * a tap on the quick check; the bottom bar on a phone. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-tracker2";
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
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, locale: "ru-RU", colorScheme: "light", isMobile: mobile, hasTouch: mobile });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${tag}] pageerror: ${e.message}`));
  page.on("console", (m) => { if (m.type() === "error" && !/401/.test(m.text())) problems.push(`[${tag}] console: ${m.text().slice(0, 160)}`); });
  if (!(await signIn(page))) { problems.push(`[${tag}] не удалось войти`); await ctx.close(); continue; }
  await page.waitForTimeout(2500);

  await page.screenshot({ path: `${OUT}/${tag}-today.png` });
  if (!mobile) await page.screenshot({ path: `${OUT}/${tag}-today-full.png`, fullPage: true });

  // One tap for the diary.
  const four = page.locator(".qc-scale button").nth(3);
  if (await four.count()) {
    await four.scrollIntoViewIfNeeded();
    await four.click();
    await page.waitForTimeout(1500);
    if ((await four.getAttribute("aria-pressed")) !== "true") problems.push(`[${tag}] быстрая отметка не сохранилась`);
    await page.screenshot({ path: `${OUT}/${tag}-quick.png` });
  } else problems.push(`[${tag}] нет быстрой отметки`);

  // The other three screens, through the bar that is visible here.
  const bar = mobile ? ".tr-tabbar" : ".tr-tabs";
  for (const [key, label] of [["diary", /дневник/i], ["products", /средства/i], ["profile", /профиль/i]]) {
    await page.locator(`${bar} button`, { hasText: label }).first().click();
    await page.waitForTimeout(1800);
    if (!new URL(page.url()).searchParams.get("tab")) problems.push(`[${tag}] вкладка ${key} не попала в адрес`);
    await page.screenshot({ path: `${OUT}/${tag}-${key}.png` });
    if (!mobile) await page.screenshot({ path: `${OUT}/${tag}-${key}-full.png`, fullPage: true });
  }

  // Deep link and dark theme.
  await page.goto(BASE + "/app/diary?tab=today", { waitUntil: "networkidle", timeout: 60000 });
  await page.waitForTimeout(2000);
  if (!(await page.locator(".tr-hero").count())) problems.push(`[${tag}] deep link на «Сегодня» не открыл экран`);
  await page.emulateMedia({ colorScheme: "dark" });
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${OUT}/${tag}-today-dark.png` });
  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
