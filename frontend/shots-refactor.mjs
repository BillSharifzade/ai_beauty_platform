/*
 * Screenshots for the redesign pass: sign-in, the chat (fresh and mid-answer),
 * the diary, every admin page, and the phone layout of the chat and the admin
 * shell. Light and dark. Page errors and console errors are collected so a
 * broken component does not pass as a quiet screenshot.
 */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-refactor";
const PHONE = process.env.PHONE ?? "992900000001";
const PASS = process.env.PASS ?? "Testpass123";
const THEMES = (process.env.THEMES ?? "light,dark").split(",");
const ASK = process.env.ASK !== "0";

mkdirSync(OUT, { recursive: true });

// The installed Playwright wants its headless shell; the machine has the full
// chromium build instead, so the path is passed in.
const browser = await chromium.launch(
  process.env.CHROME ? { executablePath: process.env.CHROME } : {},
);
const problems = [];

async function signIn(page, theme) {
  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
  const phone = page.locator('input[type="tel"]').first();
  if (await phone.count()) {
    await page.screenshot({ path: `${OUT}/auth-${theme}.png` });
    await phone.fill(PHONE);
    await page.locator('input[type="password"]').first().fill(PASS);
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3000);
  }
  return !(await page.locator('input[type="password"]').count());
}

function watch(page, tag) {
  page.on("pageerror", (e) => problems.push(`[${tag}] pageerror: ${e.message}`));
  page.on("console", (msg) => {
    if (msg.type() === "error") problems.push(`[${tag}] console: ${msg.text().slice(0, 200)}`);
  });
}

for (const theme of THEMES) {
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    colorScheme: theme,
    deviceScaleFactor: 2,
    locale: "ru-RU",
  });
  const page = await ctx.newPage();
  watch(page, theme);

  if (!(await signIn(page, theme))) {
    problems.push(`[${theme}] не удалось войти`);
    await ctx.close();
    continue;
  }

  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${OUT}/chat-empty-${theme}.png` });

  if (ASK) {
    const composer = page.locator("textarea").first();
    await composer.fill("Кожа сухая, стягивает после умывания — что взять до 300 сомони");
    await composer.press("Enter");
    await page.waitForTimeout(3000);
    await page.screenshot({ path: `${OUT}/chat-typing-${theme}.png` });
    await page.waitForTimeout(24000);
    await page.screenshot({ path: `${OUT}/chat-answer-${theme}.png`, fullPage: false });

    // Push the conversation to a list and a basket, so the plan card, the
    // product cards and the cart are captured with the new styling. Each
    // step is a model call, so each wait is real.
    const skip = page.locator(".refinement-skip").first();
    if (await skip.count()) {
      await skip.click();
      await page.waitForTimeout(26000);
      await page.screenshot({ path: `${OUT}/chat-plan-${theme}.png` });
    }
    const approve = page.locator(".plan-actions .btn-primary").first();
    if (await approve.count()) {
      await approve.click();
      await page.waitForTimeout(26000);
      await page.screenshot({ path: `${OUT}/chat-cart-${theme}.png` });
      await page.screenshot({ path: `${OUT}/chat-cart-full-${theme}.png`, fullPage: true });
    }
  }

  if (process.env.ONLY_CHAT === "1") {
    await ctx.close();
    continue;
  }

  // The diary: write today, then look at the rest of the page.
  await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
  await page.waitForTimeout(2500);
  await page.screenshot({ path: `${OUT}/diary-top-${theme}.png` });
  const groups = page.locator('.diary-axes [role="radiogroup"]');
  const n = await groups.count();
  for (let i = 0; i < n; i++) {
    await groups.nth(i).getByRole("radio", { name: String(2 + (i % 3)) }).click();
  }
  const chip = page.locator(".diary-context .chip").first();
  if (await chip.count()) await chip.click();
  const save = page.getByRole("button", { name: /записать день|сохранить исправления/i });
  if (await save.count()) {
    await save.click();
    await page.waitForTimeout(2000);
  }
  await page.screenshot({ path: `${OUT}/diary-entry-${theme}.png` });
  await page.screenshot({ path: `${OUT}/diary-full-${theme}.png`, fullPage: true });

  // Admin, every page.
  for (const [name, path] of [
    ["sources", "/admin"],
    ["dashboard", "/admin/dashboard"],
    ["orders", "/admin/orders"],
    ["markdowns", "/admin/markdowns"],
    ["demand", "/admin/demand"],
    ["retention", "/admin/retention"],
    ["reports", "/admin/reports"],
    ["catalogue", "/admin/catalogue"],
    ["users", "/admin/users"],
    ["setup", "/admin/setup"],
  ]) {
    await page.goto(BASE + path, { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2500);
    await page.screenshot({ path: `${OUT}/admin-${name}-${theme}.png` });
    await page.screenshot({ path: `${OUT}/admin-${name}-full-${theme}.png`, fullPage: true });
  }

  const source = page.locator(".source-card").first();
  await page.goto(BASE + "/admin", { waitUntil: "networkidle", timeout: 60000 });
  await page.waitForTimeout(1500);
  if (await source.count()) {
    await source.click();
    await page.waitForTimeout(2500);
    await page.screenshot({ path: `${OUT}/admin-source-${theme}.png`, fullPage: true });
  }

  await page.goto(BASE + "/admin/orders", { waitUntil: "networkidle", timeout: 60000 });
  await page.waitForTimeout(2000);
  const row = page.locator(".an-table--rows tbody tr").first();
  if (await row.count()) {
    await row.click();
    await page.waitForTimeout(2000);
    await page.screenshot({ path: `${OUT}/admin-order-detail-${theme}.png` });
  }

  await ctx.close();
}

// The phone. Light only; the layout is the question here, not the palette.
if (process.env.ONLY_CHAT !== "1") {
  const ctx = await browser.newContext({
    viewport: { width: 390, height: 844 },
    colorScheme: "light",
    deviceScaleFactor: 2,
    isMobile: true,
    hasTouch: true,
    locale: "ru-RU",
  });
  const page = await ctx.newPage();
  watch(page, "mobile");

  if (await signIn(page, "mobile")) {
    await page.waitForTimeout(1500);
    await page.screenshot({ path: `${OUT}/m-chat-empty.png` });
    await page.getByRole("button", { name: /меню/i }).first().click();
    await page.waitForTimeout(600);
    await page.screenshot({ path: `${OUT}/m-chat-sidebar.png` });
    await page.keyboard.press("Escape");

    await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2000);
    await page.screenshot({ path: `${OUT}/m-diary.png` });

    await page.goto(BASE + "/admin/dashboard", { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2500);
    await page.screenshot({ path: `${OUT}/m-admin-dashboard.png` });
    // The top bar is sticky inside a scrolling main; Playwright's viewport
    // check is confused by that, so the click is forced at the element.
    await page.locator(".admin-topbar button").first().click({ force: true });
    await page.waitForTimeout(600);
    await page.screenshot({ path: `${OUT}/m-admin-drawer.png` });

    await page.goto(BASE + "/admin/orders", { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(2500);
    await page.screenshot({ path: `${OUT}/m-admin-orders.png` });
  } else {
    problems.push("[mobile] не удалось войти");
  }
  await ctx.close();
}

await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "снимки сделаны, ошибок страницы нет");
