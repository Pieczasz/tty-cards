// Playwright is not a dependency. Run with:
//   pnpm dlx playwright@latest install chromium
//   pnpm dlx --package=playwright@latest node scripts/make-og.mjs
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const webDir = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const MS_FOR_FONT_FALLBACK_TO_SETTLE = 400;

async function loadChromium() {
  try {
    return (await import("playwright")).chromium;
  } catch {
    console.error(
      "playwright is not available. See the header of this file for the command.",
    );
    process.exit(1);
  }
}

const chromium = await loadChromium();
const browser = await chromium.launch();

const page = await browser.newPage({
  viewport: { width: 1200, height: 630 },
  deviceScaleFactor: 1,
});
await page.goto(`file://${webDir}/scripts/og-template.html`, {
  waitUntil: "load",
});
await page.waitForTimeout(MS_FOR_FONT_FALLBACK_TO_SETTLE);
await page.screenshot({ path: `${webDir}/public/og.png` });

await browser.close();
console.log("wrote public/og.png");
