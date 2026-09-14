/* Screens of every GlassSurface: sign-in card, tracker header scrolled (light
 * and dark), chat sidebar, admin rail + phone top bar scrolled, the store
 * select open, the QR dialog, the phone tab bar. */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";
const BASE = "http://localhost:3020", OUT = process.env.OUT ?? "shots-glass-surface";
mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome-stable" });
const problems = [];
async function make(viewport, mobile, scheme) {
  const ctx = await browser.newContext({ viewport, isMobile: mobile, hasTouch: mobile, locale: "ru-RU", colorScheme: scheme });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push("pageerror: " + e.message.slice(0, 160)));
  page.on("console", (m) => { if (m.type() === "error" && !/401|404|Failed to load resource/.test(m.text())) problems.push("console: " + m.text().slice(0, 160)); });
  return { ctx, page };
}
async function signIn(page, phone) {
  await page.goto(BASE + "/app", { waitUntil: "networkidle" });
  if (await page.locator('input[type="tel"]').count()) {
    await page.locator('input[type="tel"]').fill(phone); await page.locator('input[type="password"]').fill("Testpass123");
    await page.getByRole("button", { name: /войти/i }).click(); await page.waitForTimeout(3000);
  }
}
const glassInfo = (page, sel) => page.evaluate((sel) => { const el = document.querySelector(sel); if (!el) return "missing " + sel; const cs = getComputedStyle(el); return `${sel}: ${[...el.classList].filter((c) => c.startsWith("glass-surface")).join(" ")} | backdrop=${cs.backdropFilter.slice(0, 40)} | pos=${cs.position} z=${cs.zIndex}`; }, sel);

for (const scheme of ["light", "dark"]) {
  // signed out: the sign-in card
  { const { ctx, page } = await make({ width: 1440, height: 900 }, false, scheme);
    await page.goto(BASE + "/app", { waitUntil: "networkidle" }); await page.waitForTimeout(800);
    console.log(scheme, await glassInfo(page, ".auth-card"));
    await page.screenshot({ path: `${OUT}/${scheme}-signin.png` }); await ctx.close(); }
  // customer: tracker header scrolled, chat sidebar, phone tab bar
  { const { ctx, page } = await make({ width: 1440, height: 900 }, false, scheme);
    await signIn(page, "992900009999");
    await page.goto(BASE + "/app/diary", { waitUntil: "networkidle" }); await page.waitForTimeout(800);
    await page.evaluate(() => window.scrollTo(0, 70)); await page.waitForTimeout(500);
    console.log(scheme, await glassInfo(page, ".tr-top"));
    await page.screenshot({ path: `${OUT}/${scheme}-tracker-header.png`, clip: { x: 0, y: 0, width: 1440, height: 220 } });
    await page.goto(BASE + "/app", { waitUntil: "networkidle" }); await page.waitForTimeout(800);
    console.log(scheme, await glassInfo(page, ".sidebar"), "|", await glassInfo(page, ".topbar"));
    await page.screenshot({ path: `${OUT}/${scheme}-chat.png` }); await ctx.close(); }
  { const { ctx, page } = await make({ width: 390, height: 844 }, true, scheme);
    await signIn(page, "992900009999");
    await page.goto(BASE + "/app/diary", { waitUntil: "networkidle" }); await page.waitForTimeout(800);
    await page.evaluate(() => window.scrollTo(0, 500)); await page.waitForTimeout(500);
    console.log(scheme, await glassInfo(page, ".tr-tabbar"));
    await page.screenshot({ path: `${OUT}/${scheme}-phone-tracker.png` }); await ctx.close(); }
  // admin: rail, select open, QR dialog, phone top bar scrolled
  { const { ctx, page } = await make({ width: 1440, height: 900 }, false, scheme);
    await signIn(page, "992900000001");
    await page.goto(BASE + "/admin/catalogue", { waitUntil: "networkidle" }); await page.waitForTimeout(800);
    console.log(scheme, await glassInfo(page, ".admin-nav"));
    const sel = page.locator(".select button").first(); if (await sel.count()) { await sel.click(); await page.waitForTimeout(400); console.log(scheme, await glassInfo(page, ".select-list")); }
    await page.screenshot({ path: `${OUT}/${scheme}-admin-select.png` });
    await page.keyboard.press("Escape");
    const qr = page.getByRole("button", { name: /^QR$/ }).first(); if (await qr.count()) { await qr.click(); await page.waitForTimeout(900); console.log(scheme, await glassInfo(page, ".dialog")); await page.screenshot({ path: `${OUT}/${scheme}-admin-dialog.png` }); await page.keyboard.press("Escape"); }
    await ctx.close(); }
  { const { ctx, page } = await make({ width: 390, height: 844 }, true, scheme);
    await signIn(page, "992900000001");
    await page.goto(BASE + "/admin/catalogue", { waitUntil: "networkidle" }); await page.waitForTimeout(800);
    await page.evaluate(() => window.scrollTo(0, 400)); await page.waitForTimeout(500);
    console.log(scheme, await glassInfo(page, ".admin-topbar"));
    await page.screenshot({ path: `${OUT}/${scheme}-phone-admin.png`, clip: { x: 0, y: 0, width: 390, height: 300 } }); await ctx.close(); }
}
await browser.close();
console.log(problems.length ? "PROBLEMS:\n" + [...new Set(problems)].join("\n") : "no page errors");
