/*
 * Screenshots of the offered products as cards.
 *
 * The list has to be built by a real conversation — the cards render from a
 * cart, and a cart only exists after the planner has answered — so this asks
 * for something the shop stocks, waits for the picks, and opens the
 * alternatives, which is where the grid of choices actually appears.
 */
import { chromium } from "playwright";
import { mkdirSync } from "node:fs";

const BASE = process.env.BASE ?? "http://host.docker.internal:3020";
const OUT = process.env.OUT ?? "shots";
mkdirSync(OUT, { recursive: true });

const browser = await chromium.launch();
const problems = [];

for (const theme of ["light", "dark"]) {
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 950 },
    colorScheme: theme,
    deviceScaleFactor: 2,
    locale: "ru-RU",
  });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`[${theme}] pageerror: ${e.message}`));

  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 45000 });
  const phone = page.locator('input[type="tel"], input[name="phone"]').first();
  if (await phone.count()) {
    await phone.fill("992900000002");
    await page.locator('input[type="password"]').first().fill("beauty2026");
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3500);
  }

  await page.locator("textarea").first().fill("Кожа жирная, нужен гель для умывания и тоник");
  await page.locator("textarea").first().press("Enter");
  await page.waitForTimeout(26000);

  // The plan is offered before it is priced: the products — and so the cards
  // — only exist once it is accepted.
  const go = page.getByRole("button", { name: /да, собирай/i });
  if (await go.count()) {
    await go.first().click();
    await page.waitForTimeout(14000);
  }

  // Open every "другие варианты" — the grid of offers is behind them.
  const toggles = page.locator(".options-toggle");
  const n = await toggles.count();
  for (let i = 0; i < n; i++) await toggles.nth(i).click();
  await page.waitForTimeout(900);

  const cards = await page.locator(".pcard").count();
  if (cards === 0) problems.push(`[${theme}] карточек на экране нет (toggles: ${n})`);

  await page.screenshot({ path: `${OUT}/cards-${theme}.png`, fullPage: true });

  const grid = page.locator(".pcard-grid").first();
  if (await grid.count()) {
    await grid.screenshot({ path: `${OUT}/cards-close-${theme}.png` });
  }

  // The card is a control: it has to be reachable and operable from the
  // keyboard, not only by pointer.
  const first = page.locator(".pcard--pick").first();
  if (await first.count()) {
    await first.focus();
    await page.screenshot({ path: `${OUT}/cards-focus-${theme}.png` });
    const tag = await first.evaluate((el) => el.tagName);
    if (tag !== "BUTTON") problems.push(`[${theme}] карточка-выбор — не кнопка, а ${tag}`);
  }

  await ctx.close();
}

// Narrow viewport: the grid lives in a chat column, which is the tightest
// place it has to hold up.
const ctx = await browser.newContext({
  viewport: { width: 390, height: 844 },
  deviceScaleFactor: 2,
  locale: "ru-RU",
  isMobile: true,
  hasTouch: true,
});
const page = await ctx.newPage();
await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 45000 });
const phone = page.locator('input[type="tel"], input[name="phone"]').first();
if (await phone.count()) {
  await phone.fill("992900000002");
  await page.locator('input[type="password"]').first().fill("beauty2026");
  await page.getByRole("button", { name: /войти/i }).click();
  await page.waitForTimeout(3500);
}
await page.locator("textarea").first().fill("Кожа жирная, нужен гель для умывания");
await page.locator("textarea").first().press("Enter");
await page.waitForTimeout(26000);
const mgo = page.getByRole("button", { name: /да, собирай/i });
if (await mgo.count()) {
  await mgo.first().click();
  await page.waitForTimeout(14000);
}
const t = page.locator(".options-toggle");
if (await t.count()) await t.first().click();
await page.waitForTimeout(900);
await page.screenshot({ path: `${OUT}/cards-mobile.png`, fullPage: true });

// Anything scrolling sideways means the grid does not fit its column.
const overflow = await page.evaluate(
  () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
);
if (overflow > 1) problems.push(`[mobile] страница едет вбок на ${overflow}px`);

await ctx.close();
await browser.close();
console.log(problems.length ? "НАЙДЕНО:\n" + problems.join("\n") : "карточки сняты, проблем нет");
