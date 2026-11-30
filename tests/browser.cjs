'use strict';
const assert = require('node:assert/strict');
const {chromium} = require(process.env.WATCHTOWER_PLAYWRIGHT);

(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.WATCHTOWER_CHROME,
    headless: true,
  });
  try {
    const page = await browser.newPage({viewport: {width: 1260, height: 860}});
    const unexpected = [];
    page.on('pageerror', (error) => unexpected.push(error.message));
    await page.goto(process.env.WATCHTOWER_BROWSER_URL);
    await page.getByLabel('Administrator token').fill(process.env.WATCHTOWER_TEST_TOKEN);
    await page.getByRole('button', {name: 'Unlock'}).click();
    await page.getByRole('heading', {name: 'Live view'}).waitFor();
    await page.getByRole('button', {name: 'Timeline'}).click();
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    await page.getByRole('button', {name: 'Verify evidence'}).click();
    await page.getByText(/^Verified · /).waitFor();
    await page.getByRole('button', {name: 'Events', exact: true}).click();
    await page.getByRole('heading', {name: 'Near wall'}).waitFor();
    await page.getByRole('button', {name: 'Properties', exact: true}).click();
    await page.getByRole('img', {name: 'Synthetic layout'}).waitFor();
    await page.getByRole('button', {name: 'Sign out'}).click();
    await page.getByRole('heading', {name: 'Unlock Command'}).waitFor();
    assert.deepEqual(unexpected, []);
    process.stdout.write('Browser workflow passed\n');
  } finally {
    await browser.close();
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
