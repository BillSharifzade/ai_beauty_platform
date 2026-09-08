/* The redesigned admin pages: sources, one source with its tabs, reports,
 * users, settings — desktop light, two in dark, all on a phone. Also
 * downloads one XLSX export and reads it back to check the workbook shape. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";
import ExcelJS from "exceljs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-admin";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "Testpass123";

mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const problems = [];

async function signIn(page) {
  // The admin shell has no login form of its own: sign in through the chat.
  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
  const phone = page.locator('input[type="tel"]').first();
  if (await phone.count()) {
    await phone.fill(PHONE);
    await page.locator('input[type="password"]').first().fill(PASS);
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3500);
  }
  return !(await page.locator('input[type="password"]').count());
}

async function shoot(page, path, name, { full = false, before } = {}) {
  await page.goto(BASE + path, { waitUntil: "networkidle", timeout: 60000 });
  await page.waitForTimeout(2200);
  if (before) await before(page);
  await page.screenshot({ path: `${OUT}/${name}.png`, fullPage: full });
}

const pages = [
  ["/admin", "sources", { full: true }],
  ["/admin/sources/8", "source", { full: true }],
  ["/admin/sources/8#sync", "source-sync", { full: true }],
  ["/admin/reports", "reports", { full: true }],
  ["/admin/users", "users", { full: false }],
  ["/admin/setup", "setup", { full: true }],
];

for (const [tag, viewport, mobile] of [
  ["desktop", { width: 1440, height: 900 }, false],
  ["mobile", { width: 390, height: 844 }, true],
]) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, locale: "ru-RU", colorScheme: "light", isMobile: mobile, hasTouch: mobile, acceptDownloads: true });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${tag}] pageerror: ${e.message}`));
  page.on("console", (m) => { if (m.type() === "error" && !/401/.test(m.text())) problems.push(`[${tag}] console: ${m.text().slice(0, 160)}`); });
  if (!(await signIn(page))) { problems.push(`[${tag}] не удалось войти`); await ctx.close(); continue; }

  for (const [path, name, opts] of pages) {
    await shoot(page, path, `${tag}-${name}`, { full: opts.full && !mobile });
  }

  if (!mobile) {
    // The report over a period, and one export read back.
    await page.goto(BASE + "/admin/reports", { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2000);
    await page.getByRole("tab", { name: /период/i }).click();
    await page.getByRole("button", { name: /30 дней/i }).click();
    await page.waitForTimeout(3500);
    await page.screenshot({ path: `${OUT}/${tag}-reports-range.png`, fullPage: true });

    const [download] = await Promise.all([
      page.waitForEvent("download", { timeout: 30000 }),
      page.getByRole("button", { name: /экспорт xlsx/i }).click(),
    ]);
    const file = `${OUT}/report.xlsx`;
    await download.saveAs(file);
    const wb = new ExcelJS.Workbook();
    await wb.xlsx.readFile(file);
    const info = wb.worksheets.map((ws) => `${ws.name} (${ws.rowCount} строк, ${ws.columnCount} кол.)`);
    console.log("XLSX листы:", info.join("; "));
    const first = wb.worksheets[1];
    const header = first?.getRow(3);
    const fill = header?.getCell(1).fill;
    if (!fill || fill.type !== "pattern" || String(fill.fgColor?.argb).toUpperCase() !== "F400A1") problems.push("заголовок листа не окрашен в фирменный цвет");
    if (wb.worksheets[0]?.name !== "Сводка") problems.push("нет листа «Сводка» первым");

    for (const [path, name] of [["/admin", "sources"], ["/admin/setup", "setup"], ["/admin/users", "users"]]) {
      await page.emulateMedia({ colorScheme: "dark" });
      await shoot(page, path, `${tag}-${name}-dark`);
      await page.emulateMedia({ colorScheme: "light" });
    }
  }
  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
