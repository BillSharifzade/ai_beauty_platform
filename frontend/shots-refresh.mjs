/* Screenshots of Hayat Refresh: the tracker section, declaring a bag and the
 * code dialog, then the counter's page with the decision dialog, and the
 * figures after accepting. Signs in as the superadmin, who is also a buyer. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-refresh";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "Testpass123";

mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const problems = [];

async function signIn(page, path) {
  await page.goto(BASE + path, { waitUntil: "networkidle", timeout: 60000 });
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

  if (!(await signIn(page, "/app/diary"))) { problems.push(`[${tag}] не удалось войти`); await ctx.close(); continue; }
  await page.waitForTimeout(2500);

  // The section, with the form.
  const section = page.locator('section[aria-labelledby="t-refresh"]');
  await section.scrollIntoViewIfNeeded();
  await page.waitForTimeout(600);
  await page.screenshot({ path: `${OUT}/${tag}-refresh-section.png` });

  // Declare a bag: pick a suggested/searched product on the first line, add a
  // second line, submit, and keep the code dialog.
  const picker = section.locator(".refresh-picker input").first();
  await picker.fill("крем");
  await page.waitForTimeout(1200);
  const hit = section.locator(".compat-hit").first();
  if (await hit.count()) await hit.click();
  await section.getByRole("button", { name: /ещё баночка/i }).click();
  await page.waitForTimeout(300);
  await section.getByRole("button", { name: /получить код/i }).click();
  await page.waitForTimeout(2000);
  const dlg = page.locator(".dialog");
  if (!(await dlg.count())) problems.push(`[${tag}] диалог с кодом не открылся`);
  await page.screenshot({ path: `${OUT}/${tag}-refresh-code.png` });
  const code = (await page.locator(".refresh-code-text").first().textContent().catch(() => "")) ?? "";
  await page.keyboard.press("Escape");
  await page.waitForTimeout(500);
  await section.scrollIntoViewIfNeeded();
  await page.screenshot({ path: `${OUT}/${tag}-refresh-list.png` });

  // The counter: the queue, the decision, the figures.
  if (!mobile) {
    await page.goto(BASE + "/admin/refresh?code=" + encodeURIComponent(code.trim()), { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2500);
    if (!(await page.locator(".dialog").count())) problems.push(`[${tag}] заявка по коду не открылась`);
    await page.screenshot({ path: `${OUT}/${tag}-admin-decide.png` });
    const accept = page.getByRole("button", { name: /принять и начислить/i }).first();
    if (await accept.count()) { await accept.click(); await page.waitForTimeout(2500); }
    await page.goto(BASE + "/admin/refresh", { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2500);
    await page.getByRole("tab", { name: /приняты/i }).click();
    await page.waitForTimeout(1500);
    await page.screenshot({ path: `${OUT}/${tag}-admin.png` });
    await page.screenshot({ path: `${OUT}/${tag}-admin-full.png`, fullPage: true });
    await page.emulateMedia({ colorScheme: "dark" });
    await page.waitForTimeout(500);
    await page.screenshot({ path: `${OUT}/${tag}-admin-dark.png` });
  }
  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
