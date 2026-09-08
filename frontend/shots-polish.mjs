/* Screenshots of the tracker's polish pass: the rhythm chips with «много
 * солнца» pressed (recovery tip, the active step flagged), and the share
 * card dialog. Leaves the flag as it found it. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-polish";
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
    viewport, deviceScaleFactor: 2, locale: "ru-RU", colorScheme: "light", isMobile: mobile, hasTouch: mobile,
  });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${tag}] pageerror: ${e.message}`));
  page.on("console", (m) => {
    if (m.type() === "error" && !/401/.test(m.text())) problems.push(`[${tag}] console: ${m.text().slice(0, 160)}`);
  });

  if (!(await signIn(page))) { problems.push(`[${tag}] не удалось войти`); await ctx.close(); continue; }
  await page.waitForTimeout(2500);

  // Press «Много солнца»: a recovery tip appears, the active step is flagged.
  const sun = page.locator('.rhythm-chips .chip', { hasText: "Много солнца" }).first();
  const wasOn = (await sun.getAttribute("aria-pressed")) === "true";
  if (!wasOn) { await sun.click(); await page.waitForTimeout(1800); }
  await page.screenshot({ path: `${OUT}/${tag}-rhythm-sun.png` });
  if (!(await page.locator(".tip--recovery").count())) problems.push(`[${tag}] нет совета recovery после «Много солнца»`);
  if (!(await page.locator(".step-flag").count())) problems.push(`[${tag}] шаг «актив» не помечен`);

  // Open the flagged step so the flag and the guide are both in the shot.
  const flagged = page.locator(".step-row--rest .step-body").first();
  if (await flagged.count()) { await flagged.click(); await page.waitForTimeout(700); await page.screenshot({ path: `${OUT}/${tag}-rhythm-step.png` }); }

  // Dark theme of the same state.
  await page.emulateMedia({ colorScheme: "dark" });
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${OUT}/${tag}-rhythm-dark.png` });
  await page.emulateMedia({ colorScheme: "light" });

  // The share card.
  const share = page.getByRole("button", { name: /поделиться/i }).first();
  await share.scrollIntoViewIfNeeded();
  await share.click();
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${OUT}/${tag}-share.png` });
  const dlg = page.locator(".dialog");
  if (!(await dlg.count())) problems.push(`[${tag}] диалог шеринга не открылся`);
  // Save the card itself for review.
  const dataUrl = await page.locator(".share-preview canvas").first().evaluate((c) => c.toDataURL("image/png"));
  const { writeFileSync } = await import("node:fs");
  writeFileSync(`${OUT}/${tag}-card.png`, Buffer.from(dataUrl.split(",")[1], "base64"));
  await page.keyboard.press("Escape");
  await page.waitForTimeout(400);

  // Leave the flag as it was.
  if (!wasOn) { await sun.scrollIntoViewIfNeeded(); await sun.click(); await page.waitForTimeout(1200); }
  if ((await sun.getAttribute("aria-pressed")) === "true" && !wasOn) problems.push(`[${tag}] флаг не снялся`);

  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
