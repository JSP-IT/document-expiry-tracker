// Captures the README screenshots from two running instances with demo data, one English and one Finnish:
//   docker build -t document-expiry-tracker:local .
//   docker run -d --name det-en -p 127.0.0.1:3301:8080 -e ADMIN_EMAIL=admin@example.com \
//     -e ADMIN_PASSWORD=admin-demo-2026 -e ADMIN_NAME="Alex Admin" -e DEMO_DATA=true document-expiry-tracker:local
//   docker run -d --name det-fi -p 127.0.0.1:3302:8080 -e ADMIN_EMAIL=admin@example.com \
//     -e ADMIN_PASSWORD=admin-demo-2026 -e ADMIN_NAME="Aino Pääkäyttäjä" -e DEMO_DATA=true -e DEFAULT_LANGUAGE=fi \
//     document-expiry-tracker:local
//   npm install --no-save playwright-core
//   node scripts/screenshots.mjs
// Uses the locally installed Microsoft Edge (set BROWSER_CHANNEL=chrome for Google Chrome).
import { chromium } from 'playwright-core';
import { mkdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const en = process.env.EN_URL ?? 'http://127.0.0.1:3301';
const fi = process.env.FI_URL ?? 'http://127.0.0.1:3302';
const out = fileURLToPath(new URL('../docs/screenshots/', import.meta.url));
await mkdir(out, { recursive: true });

const browser = await chromium.launch({ channel: process.env.BROWSER_CHANNEL ?? 'msedge' });
const problems = [];

async function session(base, label, viewport = { width: 1280, height: 860 }, scheme = 'light') {
  const context = await browser.newContext({ viewport, deviceScaleFactor: 1, colorScheme: scheme });
  const page = await context.newPage();
  page.on('console', (m) => { if (m.type() === 'error' || m.type() === 'warning') problems.push(`[${label}] console: ${m.text()}`); });
  page.on('pageerror', (e) => problems.push(`[${label}] page error: ${e.message}`));
  await page.goto(`${base}/login`);
  await page.fill('input[name=email]', 'admin@example.com');
  await page.fill('input[name=password]', 'admin-demo-2026');
  await Promise.all([page.waitForURL((u) => !u.pathname.startsWith('/login')), page.click('form[action="/login"] button[type=submit]')]);
  return { page, base };
}

async function shot({ page, base }, path, name, options = {}) {
  await page.goto(`${base}${path}`);
  if (options.before) await options.before(page);
  await page.waitForTimeout(300);
  await page.screenshot({ path: out + name, fullPage: options.fullPage ?? false });
  console.log('saved', name);
}

async function firstDocument(s, query) {
  await s.page.goto(`${s.base}/documents?q=${encodeURIComponent(query)}`);
  return s.page.locator('table.docs tbody a').first().getAttribute('href');
}

const e = await session(en, 'en');
await shot(e, '/', 'dashboard.png', { fullPage: true });
await shot(e, '/documents', 'documents.png', { fullPage: true });
const forklift = await firstDocument(e, 'Forklift 2');
await shot(e, forklift, 'document.png', { fullPage: true });
await shot(e, forklift + '/edit', 'document-form.png', { fullPage: true });
await shot(e, '/calendar', 'calendar.png', { fullPage: true });
await shot(e, '/categories', 'categories.png');
await shot(e, '/settings', 'settings.png');

const f = await session(fi, 'fi');
await shot(f, '/', 'dashboard-fi.png', { fullPage: true });
await shot(f, '/documents?status=expiring', 'documents-fi.png');

const dark = await session(en, 'en-dark', { width: 1280, height: 860 }, 'dark');
await shot(dark, '/', 'dashboard-dark.png');

const phone = await session(en, 'phone', { width: 390, height: 844 });
await shot(phone, '/documents?status=expiring', 'mobile.png');

await browser.close();
if (problems.length) {
  console.error(problems.join('\n'));
  process.exit(1);
}
