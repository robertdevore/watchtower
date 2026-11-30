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
    await page.getByLabel('Access token').fill(process.env.WATCHTOWER_TEST_TOKEN);
    await page.getByRole('button', {name: 'Unlock'}).click();
    await page.getByRole('heading', {name: 'Live view'}).waitFor();
    await page.getByText('Browser notification · info', {exact: true}).waitFor();
    await page.getByRole('button', {name: 'Timeline'}).click();
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    await page.getByRole('button', {name: 'Verify evidence'}).click();
    await page.getByText(/^Verified · /).waitFor();
    await page.getByRole('button', {name: 'Events', exact: true}).click();
    await page.getByRole('heading', {name: 'Near wall'}).waitFor();
    await page.getByRole('button', {name: /^Alerts/}).click();
    await page.getByRole('heading', {name: 'Motion notice'}).waitFor();
    await page.getByLabel('Show alerts').selectOption('resolved');
    await page.getByRole('heading', {name: 'Near-wall activity notice'}).waitFor();
    await page.getByText(/false positive/).waitFor();
    await page.locator('summary').filter({hasText: 'Alert policies and maintenance'}).click();
    const newRule = page.locator('details').filter({has: page.locator(':scope > summary', {hasText: 'New alert rule'})});
    await newRule.locator('summary').click();
    await newRule.getByLabel('Rule label').fill('Browser alert policy');
    await newRule.getByLabel('Observation').selectOption('camera_offline');
    await newRule.getByRole('button', {name: 'Create alert rule'}).click();
    await page.locator('summary').filter({hasText: 'Browser alert policy'}).waitFor();
    await page.getByRole('button', {name: 'Reports', exact: true}).click();
    await page.getByLabel('Report type', {exact: true}).selectOption('motion');
    await page.getByRole('button', {name: 'Generate report'}).click();
    await page.getByRole('heading', {name: 'Motion Activity Report'}).waitFor();
    await page.getByLabel('Export format', {exact: true}).selectOption('csv');
    const traffic = page.waitForEvent('download');
    await page.getByRole('button', {name: 'Download report'}).click();
    const artifact = await traffic;
    assert.equal(artifact.suggestedFilename(), 'watchtower-motion.csv');
    await page.getByText('Report schedules', {exact: true}).click();
    await page.getByText('Nightly review', {exact: true}).first().waitFor();
    await page.getByRole('button', {name: 'Workflows', exact: true}).click();
    await page.getByText('New workflow', {exact: true}).click();
    await page.getByLabel('Workflow name').fill('Browser camera health');
    await page.getByLabel('Workflow type', {exact: true}).selectOption('camera-health');
    await page.getByLabel('Workflow camera').selectOption({label: 'Synthetic evaluation'});
    await page.getByRole('button', {name: 'Create workflow'}).click();
    const newWorkflow = page.locator('article').filter({hasText: 'Browser camera health'});
    await newWorkflow.getByRole('button', {name: 'Approve and enable workflow'}).click();
    await newWorkflow.getByRole('button', {name: 'Disable workflow'}).click();
    await newWorkflow.getByRole('button', {name: 'Approve and enable workflow'}).waitFor();
    await page.getByRole('button', {name: 'Properties', exact: true}).click();
    await page.getByRole('img', {name: 'Synthetic layout'}).waitFor();
    await page.locator('.cartographer-map image').waitFor();
    assert.equal(await page.locator('.map-calibrated').count(), 1);
    await page.getByLabel('Zone motion', {exact: true}).check();
    assert.equal(await page.locator('.map-activity').count(), 1);
    await page.getByLabel('Estimated blind spots', {exact: true}).check();
    assert.ok(await page.locator('.map-blind').count() > 0);
    await page.getByLabel('Add map item').selectOption('room');
    await page.getByLabel('Map item label').fill('Browser utility room');
    await page.getByRole('button', {name: 'Draw rectangle on map'}).click();
    const drawing = page.getByRole('img', {name: 'Synthetic layout'});
    await drawing.click({position: {x: 330, y: 180}});
    await drawing.click({position: {x: 420, y: 245}});
    await page.getByRole('button', {name: 'Apply map item'}).click();
    await page.getByRole('button', {name: 'Save property'}).click();
    await page.getByRole('img', {name: 'Synthetic layout'}).locator('text').filter({hasText: 'Browser utility room'}).waitFor();
    await page.getByText('Create property', {exact: true}).click();
    await page.getByLabel('New property name').fill('Second browser layout');
    await page.getByRole('button', {name: 'Create layout'}).click();
    await page.getByRole('img', {name: 'Second browser layout'}).waitFor();
    await page.getByText('Manage floor plan', {exact: true}).click();
    await page.getByLabel('Floor plan image').setInputFiles({
      name: 'synthetic-plan.png', mimeType: 'image/png', buffer: Buffer.from(process.env.WATCHTOWER_BROWSER_PLAN_B64, 'base64'),
    });
    await page.getByRole('button', {name: 'Upload floor plan'}).click();
    await page.getByRole('img', {name: 'Second browser layout'}).locator('image').waitFor();

    await page.getByLabel('Property layout').selectOption({label: 'Synthetic layout'});
    await page.getByRole('img', {name: 'Synthetic layout'}).locator('text').filter({hasText: 'Browser utility room'}).waitFor();

    await page.getByRole('button', {name: 'Sign out'}).click();
    await page.getByRole('heading', {name: 'Unlock Command'}).waitFor();
    await page.getByLabel('Access token').fill(process.env.WATCHTOWER_TEST_TOKEN);
    await page.getByRole('button', {name: 'Unlock'}).click();
    await page.getByRole('button', {name: 'Viewer sessions'}).click();
    await page.getByLabel('Session label').fill('Browser reviewer');
    await page.getByLabel('Permission').selectOption('review');
    await page.getByRole('checkbox', {name: 'Synthetic evaluation'}).check();
    await page.getByRole('button', {name: 'Create viewer session'}).click();
    const issued = page.getByLabel('Issued viewer token');
    await issued.filter({hasText: /Expires/}).waitFor();
    const token = (await issued.textContent()).split(' · ')[0];
    await page.getByRole('button', {name: 'Sign out'}).click();
    await page.getByLabel('Access token').fill(token);
    await page.getByRole('button', {name: 'Unlock'}).click();
    await page.getByText('Browser reviewer', {exact: true}).waitFor();
    assert.equal(await page.getByRole('button', {name: 'Cameras', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Viewer sessions'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: /^Alerts/}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Reports', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Workflows', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Properties', exact: true}).count(), 0);
    await page.getByRole('button', {name: 'Timeline'}).click();
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    assert.equal(await page.getByRole('button', {name: 'Verify evidence'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Download frame'}).count(), 0);
    await page.getByRole('button', {name: 'Events', exact: true}).click();
    await page.getByRole('heading', {name: 'Near wall'}).waitFor();
    assert.deepEqual(unexpected, []);
    process.stdout.write('Browser workflow passed\n');
  } finally {
    await browser.close();
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
