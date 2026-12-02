'use strict';
const assert = require('node:assert/strict');
const {createHash} = require('node:crypto');
const {readFile} = require('node:fs/promises');
const {chromium} = require(process.env.WATCHTOWER_PLAYWRIGHT);

async function desktopAlertFixture(page) {
  const url = process.env.WATCHTOWER_BROWSER_URL;
  await page.context().grantPermissions(['notifications'], {origin: new URL(url).origin});
  await page.addInitScript(() => {
    window.testDesktopAlerts = [];
    window.testDesktopCloses = 0;
    const createInterval = window.setInterval.bind(window);
    window.setInterval = (callback, delay, ...args) => createInterval(callback, delay === 10000 ? 100 : delay, ...args);
    window.Notification = new Proxy(window.Notification, {
      get(target, property) {
        return property === 'requestPermission' ? target.requestPermission.bind(target) : Reflect.get(target, property);
      },
      construct(target, args) {
        const notification = Reflect.construct(target, args);
        window.testDesktopAlerts.push(args);
        const close = notification.close.bind(notification);
        notification.close = () => {
          window.testDesktopCloses++;
          close();
        };
        return notification;
      },
    });
  });
  const notice = (id, time, label) => ({id, last_notice: time, label, severity: 'warning'});
  let newest = notice('old-fixture-id', 10, 'Earlier private label');
  await page.route('**/v1/alerts/count', route => route.fulfill({json: {unread: 1, notice: newest}}));
  await page.goto(url);
  const token = page.getByLabel('Access token');
  await token.fill(process.env.WATCHTOWER_TEST_TOKEN);
  await token.press('Enter');
  await page.getByRole('heading', {name: 'Live view'}).waitFor();
  await page.locator('#alert-notice').filter({hasText: newest.label}).waitFor();
  assert.deepEqual(await page.evaluate(() => window.testDesktopAlerts), []);
  await page.locator('nav [data-panel="alerts"]').click();
  await page.getByRole('button', {name: 'Enable desktop alerts'}).click();
  await page.getByRole('button', {name: 'Disable desktop alerts'}).waitFor();
  assert.deepEqual(await page.evaluate(() => window.testDesktopAlerts), []);
  await page.locator('nav [data-panel="live"]').click();
  newest = notice('new-fixture-id', 20, 'New private label');
  await page.waitForFunction(() => window.testDesktopAlerts.length === 1);
  assert.deepEqual(await page.evaluate(() => window.testDesktopAlerts), [
    ['Watchtower alert', {body: 'Open Command to review the alert.', tag: 'watchtower-alert'}],
  ]);
  newest = notice('older-fixture-id', 15, 'Promoted earlier alert');
  await page.locator('#alert-notice').filter({hasText: newest.label}).waitFor();
  assert.equal(await page.evaluate(() => window.testDesktopAlerts.length), 1);
  assert.equal(await page.evaluate(() => window.testDesktopCloses), 1);
  newest = notice('next-fixture-id', 21, 'Another new alert');
  await page.waitForFunction(() => window.testDesktopAlerts.length === 2);
  await page.locator('nav [data-panel="alerts"]').click();
  await page.getByRole('button', {name: 'Disable desktop alerts'}).click();
  await page.getByRole('button', {name: 'Enable desktop alerts'}).waitFor();
  assert.equal(await page.evaluate(() => window.testDesktopCloses), 2);
  newest = notice('disabled-fixture-id', 25, 'Arrived while disabled');
  await page.locator('#alert-notice').filter({hasText: newest.label}).waitFor();
  assert.equal(await page.evaluate(() => window.testDesktopAlerts.length), 2);
  await page.getByRole('button', {name: 'Enable desktop alerts'}).click();
  await page.getByRole('button', {name: 'Disable desktop alerts'}).waitFor();
  newest = notice('last-fixture-id', 30, 'Arrived after re-enabling');
  await page.waitForFunction(() => window.testDesktopAlerts.length === 3);
  await page.locator('#signout').click();
  await page.getByRole('heading', {name: 'Unlock Command'}).waitFor();
  assert.equal(await page.evaluate(() => window.testDesktopCloses), 3);
}

async function liveFreshnessFixture(page) {
  const start = new Date('2026-01-01T00:00:00Z');
  await page.clock.install({time: start});
  await page.clock.pauseAt(new Date(start.getTime() + 60_000));
  const camera = {id: 'A'.repeat(22), name: 'Freshness fixture', state: 'active', source: 'fixture',
    freshness: 'fresh', mode: 'continuous', width: 320, height: 240, last_at: 1, health: '{}'};
  const pollPaused = Promise.withResolvers();
  const releasePoll = Promise.withResolvers();
  let polls = 0;
  await page.route(/\/v1\/cameras\?brief=1$/, async route => {
    if (++polls > 1) {
      pollPaused.resolve();
      await releasePoll.promise;
      await route.fulfill({json: {cameras: [{...camera, freshness: 'unavailable'}]}});
    } else {
      await route.fulfill({json: {cameras: [camera]}});
    }
  });
  await page.route(/\/v1\/live\?camera=/, route => route.fulfill({
    contentType: 'image/png', headers: {'X-Watchtower-Live-Remaining-Ms': '1500'},
    body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR1sAAAAASUVORK5CYII=', 'base64'),
  }));
  try {
    await page.goto(process.env.WATCHTOWER_BROWSER_URL);
    const token = page.getByLabel('Access token');
    await token.fill(process.env.WATCHTOWER_TEST_TOKEN);
    await token.press('Enter');
    const card = page.locator('article').filter({hasText: camera.name});
    await card.locator('img').waitFor();
    const stallDeadline = setTimeout(() => pollPaused.reject(new Error('The second camera poll did not start')), 5000);
    try {
      await Promise.all([page.clock.runFor(600), pollPaused.promise]);
    } finally {
      clearTimeout(stallDeadline);
    }
    await page.clock.runFor(1500);
    await card.getByText('No fresh footage', {exact: true}).waitFor();
    assert.equal(await card.locator('img').isVisible(), false);
    assert.equal(await card.getByRole('button', {name: 'Full screen'}).isEnabled(), false);
  } finally {
    releasePoll.resolve();
  }
}

async function liveQualityFixture(page) {
  const camera = {id: 'Q'.repeat(22), name: 'Preview fixture', state: 'active', source: 'fixture',
    freshness: 'fresh', mode: 'continuous', width: 640, height: 360, last_at: 1, health: '{}'};
  const fullRequested = Promise.withResolvers();
  const compactRequested = Promise.withResolvers();
  const releaseFull = Promise.withResolvers();
  const releaseCompact = Promise.withResolvers();
  let fullRequests = 0;
  const response = {
    contentType: 'image/png', headers: {'X-Watchtower-Live-Remaining-Ms': '4000'},
    body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR1sAAAAASUVORK5CYII=', 'base64'),
  };
  await page.route(/\/v1\/cameras\?brief=1$/, route => route.fulfill({json: {cameras: [camera]}}));
  await page.route(/\/v1\/live\?camera=/, async route => {
    const quality = new URL(route.request().url()).searchParams.get('quality');
    if (quality === 'compact') {
      compactRequested.resolve();
      await releaseCompact.promise;
    } else if (++fullRequests === 1) {
      fullRequested.resolve();
      await releaseFull.promise;
    }
    await route.fulfill({...response, headers: {...response.headers, 'X-Watchtower-Live-Quality': quality || 'full'}});
  });
  try {
    await page.goto(process.env.WATCHTOWER_BROWSER_URL);
    const token = page.getByLabel('Access token');
    await token.fill(process.env.WATCHTOWER_TEST_TOKEN);
    await token.press('Enter');
    await fullRequested.promise;
    const card = page.locator('article').filter({hasText: camera.name});
    const quality = page.getByRole('combobox', {name: 'Live quality'});
    assert.equal(await quality.inputValue(), 'full');
    await quality.selectOption('compact');
    releaseFull.resolve();
    await compactRequested.promise;
    assert.equal(await card.locator('img').isVisible(), false, 'a full-detail response in flight cannot overwrite the selected quality');
    releaseCompact.resolve();
    await card.locator('img').waitFor({state: 'visible'});
    assert.match(await card.locator('small').textContent(), /Source 640 × 360/);
    await quality.selectOption('full');
    await card.locator('img').waitFor({state: 'visible'});
    assert.equal(fullRequests, 2);
  } finally {
    releaseFull.resolve();
    releaseCompact.resolve();
  }
}

async function liveLayoutFixture(page) {
  const first = {id: 'A'.repeat(22), name: 'North fixture', group_name: 'North', state: 'active',
    source: 'fixture', freshness: 'fresh', mode: 'continuous', width: 640, height: 360, last_at: 1, health: '{}'};
  const second = {...first, id: 'B'.repeat(22), name: 'South fixture', group_name: 'South'};
  const third = {...first, id: 'C'.repeat(22), name: 'North entry'};
  const fourth = {...second, id: 'D'.repeat(22), name: 'South entry'};
  const releaseFirst = Promise.withResolvers();
  let cameras = [first, second, third];
  const requested = [];
  await page.route(/\/v1\/cameras\?brief=1$/, route => route.fulfill({json: {cameras}}));
  await page.route(/\/v1\/live\?camera=/, async route => {
    const camera = new URL(route.request().url()).searchParams.get('camera');
    const initial = !requested.includes(camera);
    requested.push(camera);
    if (camera === first.id && initial) await releaseFirst.promise;
    return route.fulfill({
      contentType: 'image/png', headers: {'X-Watchtower-Live-Remaining-Ms': '4000'},
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR1sAAAAASUVORK5CYII=', 'base64'),
    });
  });

  await page.goto(process.env.WATCHTOWER_BROWSER_URL);
  const token = page.getByLabel('Access token');
  await token.fill(process.env.WATCHTOWER_TEST_TOKEN);
  await token.press('Enter');
  const grid = page.locator('.live-grid');
  const card = grid.locator('article');
  const single = page.getByRole('combobox', {name: 'Live cameras'});
  const group = page.getByRole('combobox', {name: 'Camera group'});
  const columns = page.getByRole('combobox', {name: 'Grid columns'});
  try {
    await grid.locator('img:visible').nth(1).waitFor();
    assert.equal(await card.filter({hasText: first.name}).locator('img').isVisible(), false);
  } finally {
    releaseFirst.resolve();
  }
  await grid.locator('img:visible').nth(2).waitFor();
  assert.equal(await card.count(), 3);
  await columns.selectOption('3');
  const renderedColumns = () => grid.evaluate(grid => getComputedStyle(grid).gridTemplateColumns.split(' ').length);
  assert.equal(await renderedColumns(), 3);
  await page.setViewportSize({width: 640, height: 800});
  assert.equal(await renderedColumns(), 1);

  await group.selectOption('North');
  assert.equal(await card.count(), 2);
  await single.selectOption(first.id);
  assert.equal(await card.count(), 1);
  assert.equal(await columns.isDisabled(), true);
  assert.equal(await card.locator('h2').textContent(), first.name);
  assert.match(await card.locator('small').textContent(), /Last frame fetch \d+ ms/);
  await single.selectOption(third.id);
  await card.locator('img').waitFor({state: 'visible'});
  assert.equal(await card.locator('h2').textContent(), third.name);

  await page.getByRole('button', {name: 'Pause live'}).press('Enter');
  assert.equal(await card.locator('img').isVisible(), false);
  assert.equal(await card.getByText('Preview paused', {exact: true}).isVisible(), true);
  const pausedRequests = requested.length;
  cameras = [first, second, {...third, last_at: 2}, fourth];
  await page.getByText('4 registered', {exact: false}).waitFor();
  assert.equal(requested.length, pausedRequests);
  await page.getByRole('button', {name: 'Resume live'}).press('Enter');
  await card.locator('img').waitFor({state: 'visible'});
  assert.deepEqual(requested.slice(pausedRequests), [third.id]);

  cameras = [first, second];
  await grid.getByText('Selected camera unavailable.', {exact: true}).waitFor();
  assert.equal(await card.count(), 0);
  assert.equal(await single.inputValue(), third.id);
  assert.deepEqual(requested.slice(pausedRequests), [third.id]);
  await single.selectOption('');
  await card.locator('img').waitFor({state: 'visible'});
  assert.equal(await card.locator('h2').textContent(), first.name);
}

async function livePictureInPictureFixture(page) {
  const camera = {id: 'P'.repeat(22), name: 'Floating fixture', state: 'active', source: 'fixture',
    freshness: 'fresh', mode: 'continuous', width: 320, height: 240, last_at: 1, health: '{}'};
  let cameras = [camera];
  let firstPoll = true;
  let initialFrame = true;
  let frameRequests = 0;
  const releasePoll = Promise.withResolvers();
  await page.route(/\/v1\/cameras\?brief=1$/, async route => {
    if (!firstPoll) await releasePoll.promise;
    firstPoll = false;
    await route.fulfill({json: {cameras}});
  });
  await page.route(/\/v1\/live\?camera=/, route => {
    const remaining = initialFrame ? '2500' : '4000';
    initialFrame = false;
    frameRequests++;
    return route.fulfill({
      contentType: 'image/png', headers: {'X-Watchtower-Live-Remaining-Ms': remaining},
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR1sAAAAASUVORK5CYII=', 'base64'),
    });
  });

  try {
    await page.goto(process.env.WATCHTOWER_BROWSER_URL);
    const token = page.getByLabel('Access token');
    await token.fill(process.env.WATCHTOWER_TEST_TOKEN);
    await token.press('Enter');
    const card = page.locator('article').filter({hasText: camera.name});
    const show = card.getByRole('button', {name: 'Picture-in-picture', exact: true});
    await card.locator('img').waitFor({state: 'visible'});
    await show.press('Enter');
    await page.waitForFunction(() => {
      const floating = window.documentPictureInPicture?.window;
      return floating?.document.querySelector('img')?.naturalWidth === 1;
    });
    assert.equal(await card.locator('img').count(), 0);
    assert.equal(await card.getByRole('button', {name: 'Full screen'}).isDisabled(), true);
    assert.equal(await page.evaluate(() =>
      window.documentPictureInPicture.window.document.querySelector('small').textContent), 'Synthetic fixture');
    assert.equal(frameRequests, 1);
    await page.waitForFunction(() => {
      const doc = window.documentPictureInPicture.window.document;
      return doc.querySelector('img').hidden && doc.querySelector('.feed span').textContent === 'No fresh footage';
    });
    await page.evaluate(() => window.documentPictureInPicture.window.close());
    await show.waitFor();
    assert.equal(await card.locator('img').isVisible(), false);

    cameras = [{...camera, last_at: 2}];
    releasePoll.resolve();
    await card.locator('img').waitFor({state: 'visible'});
    await show.press('Enter');
    await page.waitForFunction(() => Boolean(window.documentPictureInPicture?.window?.document.querySelector('.feed')));
    await page.getByRole('button', {name: 'Pause live'}).press('Enter');
    await page.waitForFunction(() => {
      const doc = window.documentPictureInPicture.window.document;
      return doc.querySelector('img').hidden && doc.querySelector('.feed span').textContent === 'Preview paused';
    });
    cameras = [];
    await card.waitFor({state: 'detached'});
    assert.equal(await page.evaluate(() => Boolean(window.documentPictureInPicture.window)), false);

    cameras = [{...camera, last_at: 3}];
    await page.getByRole('button', {name: 'Resume live'}).press('Enter');
    await card.locator('img').waitFor({state: 'visible'});
    await show.press('Enter');
    await page.waitForFunction(() => Boolean(window.documentPictureInPicture?.window?.document.querySelector('.feed')));
    await page.locator('#signout').press('Enter');
    await page.getByRole('heading', {name: 'Unlock Command'}).waitFor();
    assert.equal(await page.evaluate(() => Boolean(window.documentPictureInPicture.window)), false);
  } finally {
    releasePoll.resolve();
  }
}

async function recordingDeletionFixture(page) {
  const protectedFrame = {id: 'P'.repeat(22), received_at: 1000, protected: 1};
  const removableFrame = {id: 'R'.repeat(22), camera_id: 'A'.repeat(22), received_at: 2000, protected: 0};
  let frames = [removableFrame, protectedFrame];
  let bookmark = null;
  const deletions = [];
  await page.addInitScript(() => {
    window.fixtureConfirmation = false;
    window.fixturePrompts = [];
    window.confirm = message => {
      window.fixturePrompts.push(message);
      return window.fixtureConfirmation;
    };
  });
  await page.route(/\/v1\/recordings(?:\?|$)/, route => route.fulfill({json: {frames}}));
  await page.route(/\/v1\/recordings\/frame\?id=/, route => route.fulfill({
    contentType: 'image/png',
    body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR1sAAAAASUVORK5CYII=', 'base64'),
  }));
  await page.route('**/v1/recordings/delete', route => {
    deletions.push(route.request().postDataJSON());
    frames = [protectedFrame];
    return route.fulfill({json: {id: removableFrame.id, deleted: true, media_removal_pending: true}});
  });
  await page.route(/\/v1\/recordings\/bookmarks(?:\?|$)/, route => {
    if (route.request().method() === 'GET') return route.fulfill({json: {bookmarks: bookmark ? [{...bookmark,
      footage_available: Number(frames.includes(removableFrame))}] : []}});
    const data = route.request().postDataJSON();
    assert.equal(data.id, removableFrame.id);
    bookmark = data.action === 'save' ? {frame_id: data.id, camera_id: removableFrame.camera_id,
      received_at: removableFrame.received_at, label: data.label} : null;
    return route.fulfill({json: {id: data.id}});
  });
  await page.goto(process.env.WATCHTOWER_BROWSER_URL);
  const token = page.getByLabel('Access token');
  await token.fill(process.env.WATCHTOWER_TEST_TOKEN);
  await token.press('Enter');
  await page.getByRole('button', {name: 'Timeline', exact: true}).click();
  const unprotect = page.getByRole('button', {name: 'Unprotect frame'});
  const remove = page.getByRole('button', {name: 'Delete displayed frame'});
  await unprotect.waitFor();
  assert.equal(await remove.count(), 0);
  await page.getByLabel('Recorded frame').fill('1');
  await remove.waitFor();
  await page.getByLabel('Bookmark label').fill('Fixture bookmark');
  await page.getByRole('button', {name: 'Save bookmark'}).click();
  const open = page.getByRole('button', {name: 'Open bookmark'});
  await open.waitFor();
  const bookmarkQuery = page.waitForRequest(request => new URL(request.url()).searchParams.get('since') === '2000');
  await open.click();
  const params = new URL((await bookmarkQuery).url()).searchParams;
  assert.equal(params.get('before'), '2001');
  assert.equal(params.get('camera'), removableFrame.camera_id);
  await remove.waitFor();
  await remove.click();
  assert.deepEqual(deletions, []);
  assert.match((await page.evaluate(() => window.fixturePrompts))[0], /^Permanently delete the displayed recording from /);
  await page.evaluate(() => { window.fixtureConfirmation = true; });
  await remove.click();
  await page.getByText('Recording removed from playback. File removal is queued.', {exact: true}).waitFor();
  assert.deepEqual(deletions, [{id: removableFrame.id, confirm: true}]);
  await unprotect.waitFor();
  assert.equal(await remove.count(), 0);
  await page.getByText('Recording unavailable.', {exact: true}).waitFor();
  assert.equal(await open.count(), 0);
  await page.getByRole('button', {name: 'Remove bookmark'}).click();
  await page.getByText('No bookmarks in this range.').waitFor();
  const prompts = await page.evaluate(() => window.fixturePrompts);
  assert.equal(prompts.length, 3);
  assert.equal(prompts[1], prompts[0]);
  assert.equal(prompts[2], 'Remove the bookmark “Fixture bookmark”?');
}

async function historyPaginationFixture(page) {
  await page.route(/\/v1\/recordings\/frame\?id=/, route => route.fulfill({
    contentType: 'image/png',
    body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jR1sAAAAASUVORK5CYII=', 'base64'),
  }));
  await page.goto(process.env.WATCHTOWER_BROWSER_URL);
  await page.getByLabel('Access token').fill(process.env.WATCHTOWER_TEST_TOKEN);
  await page.getByRole('button', {name: 'Unlock'}).click();
  await page.getByRole('button', {name: 'Timeline', exact: true}).click();
  const paged = pathname => page.waitForResponse(response => {
    const url = new URL(response.url());
    return url.pathname === pathname && url.searchParams.has('cursor');
  });
  const pageOfFrames = paged('/v1/recordings');
  await page.getByRole('button', {name: 'Older recording frames'}).click();
  const oldFrames = await pageOfFrames;
  assert.equal(oldFrames.status(), 200);
  assert.ok((await oldFrames.json()).frames.length);
  await page.getByRole('button', {name: 'Newer recording frames'}).click();
  await page.getByRole('button', {name: 'Older recording frames'}).waitFor();
  await page.getByText('Timeline events', {exact: true}).click();
  await page.getByLabel('Event type').selectOption('motion');
  await page.getByLabel('Zone name').fill('Café + freight');
  const filtered = page.waitForResponse(response => new URL(response.url()).searchParams.get('zone') === 'Café + freight');
  await page.getByRole('button', {name: 'Filter events'}).click();
  assert.equal((await filtered).status(), 200);
  const pageOfEvents = paged('/v1/events');
  await page.getByRole('button', {name: 'Older events'}).click();
  const oldEvents = await pageOfEvents;
  assert.equal(oldEvents.status(), 200);
  const search = new URL(oldEvents.url()).searchParams;
  assert.equal(search.get('zone'), 'Café + freight');
  assert.equal(search.get('kind'), 'motion');
  assert.equal((await oldEvents.json()).events.length, 2);
  const newestEvents = page.waitForResponse(response => {
    const url = new URL(response.url());
    return url.pathname === '/v1/events' && !url.searchParams.has('cursor') &&
      url.searchParams.get('zone') === 'Café + freight' && url.searchParams.get('kind') === 'motion';
  });
  const [, firstPage] = await Promise.all([page.getByRole('button', {name: 'Newer events'}).press('Enter'), newestEvents]);
  assert.equal(firstPage.status(), 200);
  await page.getByRole('button', {name: 'Older events'}).waitFor();
}

(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.WATCHTOWER_CHROME,
    headless: true,
    args: process.env.WATCHTOWER_RELAY_BROWSER
      ? ['--ignore-certificate-errors-spki-list=' + process.env.WATCHTOWER_RELAY_BROWSER]
      : [],
  });
  try {
    const page = await browser.newPage({viewport: {width: 1260, height: 860}});
    if (process.env.WATCHTOWER_HISTORY_BROWSER) {
      await historyPaginationFixture(page);
      process.stdout.write('Browser history paged recordings and filtered events in both directions\n');
      return;
    }
    const unexpected = [];
    page.on('pageerror', (error) => unexpected.push(error.message));
    if (process.env.WATCHTOWER_LIVE_PIP_FIXTURE) {
      await livePictureInPictureFixture(page);
      assert.deepEqual(unexpected, []);
      process.stdout.write('Native picture-in-picture open, freshness, pause, revoke and sign-out passed\n');
      return;
    }
    if (process.env.WATCHTOWER_LIVE_LAYOUT_FIXTURE) {
      await liveLayoutFixture(page);
      await page.close();
      for (const fixture of [liveQualityFixture, liveFreshnessFixture]) {
        const livePage = await browser.newPage({viewport: {width: 1260, height: 860}});
        livePage.on('pageerror', (error) => unexpected.push(error.message));
        await fixture(livePage);
        await livePage.close();
      }
      assert.deepEqual(unexpected, []);
      process.stdout.write('Browser switching, responsive grid, pause, quality and live freshness passed\n');
      return;
    }
    if (process.env.WATCHTOWER_LIVE_QUALITY_FIXTURE) {
      await liveQualityFixture(page);
      assert.deepEqual(unexpected, []);
      process.stdout.write('Browser live quality selection and stale-response guard passed\n');
      return;
    }
    if (process.env.WATCHTOWER_DESKTOP_ALERT_FIXTURE) {
      await desktopAlertFixture(page);
      assert.deepEqual(unexpected, []);
      process.stdout.write('Browser desktop alert consent, privacy, deduplication and sign-out passed\n');
      return;
    }
    await page.goto(process.env.WATCHTOWER_BROWSER_URL);
    const accessToken = page.getByLabel('Access token');
    const primary = !process.env.WATCHTOWER_RELAY_BROWSER && !process.env.WATCHTOWER_SYNC_BROWSER;
    if (primary) {
      await accessToken.fill('A'.repeat(43));
      await accessToken.press('Tab');
      assert.equal(await page.getByRole('button', {name: 'Unlock'}).evaluate(el => el === document.activeElement), true);
      await page.keyboard.press('Enter');
      const notice = page.locator('#message');
      await notice.filter({hasText: /session required|token rejected/i}).waitFor();
      assert.equal(await notice.getAttribute('aria-live'), 'polite');
      assert.equal(await accessToken.evaluate(el => el === document.activeElement), true);
    }
    await accessToken.fill(process.env.WATCHTOWER_TEST_TOKEN);
    await accessToken.press('Enter');
    await page.getByRole('heading', {name: 'Live view'}).waitFor();
    if (primary) {
      const liveNav = page.getByRole('button', {name: 'Live view', pressed: true});
      await page.waitForFunction(() => document.activeElement?.dataset.panel === 'live');
      assert.equal(await liveNav.getAttribute('aria-pressed'), 'true');

      const skip = page.locator('a.skip-link');
      await skip.focus();
      assert.equal(await skip.evaluate(el => getComputedStyle(el).clipPath), 'none');
      await skip.press('Enter');
      await page.waitForFunction(() => document.activeElement?.matches('#workspace h1'));
      await page.keyboard.press('Tab');
      assert.equal(await page.getByLabel('Camera group').evaluate(el => el === document.activeElement), true);

      const camerasNav = page.getByRole('button', {name: 'Cameras', exact: true});
      await camerasNav.press('Enter');
      await page.waitForFunction(() => document.activeElement?.matches('#workspace h1') && document.activeElement.textContent === 'Cameras');
      assert.equal(await camerasNav.getAttribute('aria-pressed'), 'true');

      const cameraRequestPaused = Promise.withResolvers();
      const finishCameraRequest = Promise.withResolvers();
      await page.route('**/v1/cameras', async route => {
        cameraRequestPaused.resolve();
        await finishCameraRequest.promise;
        await route.continue();
      }, {times: 1});
      await camerasNav.press('Enter');
      await cameraRequestPaused.promise;
      const signOut = page.getByRole('button', {name: 'Sign out'});
      await signOut.focus();
      finishCameraRequest.resolve();
      await page.locator('#workspace > .stack').waitFor({state: 'attached'});
      assert.equal(await signOut.evaluate(el => el === document.activeElement), true);

      await page.getByRole('button', {name: 'Live view', exact: true}).press('Enter');
      await page.waitForFunction(() => document.activeElement?.matches('#workspace h1') && document.activeElement.textContent === 'Live view');
    }
    if (process.env.WATCHTOWER_RELAY_BROWSER) {
      await page.getByText('Relay review fixture · Relay', {exact: true}).waitFor();
      assert.equal(await page.getByRole('button', {name: 'Cameras', exact: true}).count(), 0);
      assert.equal(await page.getByRole('button', {name: 'Command Center', exact: true}).count(), 0);
      await page.getByRole('button', {name: 'Timeline', exact: true}).click();
      await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
      assert.equal(await page.getByRole('button', {name: 'Verify evidence'}).count(), 0);
      await page.getByText('Timeline events', {exact: true}).click();
      await page.getByText('No events match these filters.').or(page.locator('details[open] .record').first()).waitFor();
      assert.equal(await page.getByRole('heading', {name: 'Alert history'}).count(), 0);
      await page.getByRole('button', {name: 'Analyst', exact: true}).click();
      await page.getByLabel('Ask about activity').fill('Show motion last 24 hours');
      await page.getByRole('button', {name: 'Ask Analyst'}).click();
      await page.getByText(/Cited observations/).click();
      await page.getByRole('button', {name: 'View cited frame'}).first().click();
      await page.getByRole('img', {name: 'Recorded frame from Synthetic evaluation'}).first().waitFor();
      assert.deepEqual(unexpected, []);
      process.stdout.write('Browser Relay review passed\n');
      return;
    }
    if (process.env.WATCHTOWER_SYNC_BROWSER) {
      await page.getByLabel('Workspace layout').selectOption('playback');
      await page.getByRole('heading', {name: 'Synchronized playback'}).waitFor();
      await page.getByRole('checkbox', {name: 'Synthetic evaluation'}).check();
      await page.getByRole('checkbox', {name: 'File fixture'}).check();
      await page.getByRole('button', {name: 'Load synchronized recordings'}).click();
      await page.getByLabel('Shared recording timestamp').waitFor();
      await page.getByText(/ms before cursor/).first().waitFor();
      await page.getByText(/No retained frame within/).first().waitFor();
      assert.equal(await page.locator('.command-sync-grid article').count(), 2);
      await page.getByRole('button', {name: 'Timeline', exact: true}).click();
      await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
      await page.locator('#workspace select').filter({
        has: page.locator('option', {hasText: /^File fixture$/}),
      }).selectOption({label: 'File fixture'});
      await page.getByRole('button', {name: 'Load recordings'}).click();
      await page.getByText('Timeline events', {exact: true}).click();
      await page.getByRole('heading', {name: 'Motion review fixture'}).waitFor();
      const closedFinding = page.locator('article').filter({
        has: page.getByRole('heading', {name: 'Elevated motion · Café + freight', exact: true}),
      });
      await closedFinding.getByText(/^Inference for a closed UTC hour/).waitFor();
      const citedFinding = page.waitForResponse(response => {
        const url = new URL(response.url());
        return url.pathname === '/v1/recordings/frame' && url.searchParams.get('id') === process.env.WATCHTOWER_FINDING_FRAME;
      });
      await closedFinding.getByRole('button', {name: 'Open finding recording'}).click();
      assert.equal((await citedFinding).status(), 200);
      await page.getByRole('button', {name: 'Intelligence', exact: true}).click();
      await page.getByRole('heading', {name: 'Elevated motion · File fixture'}).waitFor();
      await page.getByText('Motion baselines', {exact: true}).click();
      await page.getByLabel('Baseline camera').selectOption({label: 'File fixture'});
      await page.getByRole('button', {name: 'Freeze baseline'}).click();
      await page.getByRole('button', {name: 'Resume adaptation'}).click();
      await page.getByRole('button', {name: 'Freeze baseline'}).waitFor();
      await page.getByRole('button', {name: 'Inspect supporting recording'}).click();
      await page.getByRole('heading', {name: 'Evidence lineage'}).waitFor();
      assert.equal(await page.getByLabel('Retained evidence').inputValue(), process.env.WATCHTOWER_FINDING_FRAME);
      await page.getByRole('button', {name: 'Verify selected evidence'}).click();
      await page.getByText('SHA-256 verified', {exact: true}).waitFor();
      await page.getByRole('button', {name: 'Intelligence', exact: true}).click();
      await page.getByText('Motion baselines', {exact: true}).click();
      await page.getByLabel('Baseline camera').selectOption({label: 'File fixture'});
      await page.getByRole('button', {name: 'Freeze baseline'}).waitFor();
      await page.getByLabel('Reference period').selectOption('weekday_hour');
      page.once('dialog', dialog => dialog.accept());
      await page.getByRole('button', {name: 'Reset baseline'}).click();
      await page.getByText(/Collecting · Adapting · 0 reference hours/).waitFor();
      assert.equal(await page.getByLabel('Reference period').inputValue(), 'weekday_hour');
      await page.getByRole('button', {name: 'Properties', exact: true}).click();
      const layout = page.getByLabel('Property layout');
      await layout.selectOption(process.env.WATCHTOWER_CORRELATION_PROPERTY);
      await page.getByText('Inferred event associations', {exact: true}).click();
      await page.getByRole('heading', {name: 'Shared UPS'}).waitFor();
      await page.getByRole('button', {name: 'Inspect recording · Synthetic evaluation'}).first().waitFor();
      await page.getByText('Event correlation groups', {exact: true}).click();
      await page.getByRole('button', {name: 'Add correlation group'}).click();
      await page.getByLabel('Group name').fill('PoE dependency');
      await page.getByLabel('Association type').selectOption('dependency');
      await page.getByLabel('Upstream camera').selectOption({label: 'Synthetic evaluation'});
      await page.getByLabel('Dependent camera').selectOption({label: 'File fixture'});
      await page.getByRole('button', {name: 'Apply correlation group'}).click();
      const groups = page.getByText('Event correlation groups', {exact: true});
      const previousGroups = await groups.elementHandle();
      const savedProperty = page.waitForResponse(response =>
        response.url().endsWith('/v1/properties') && response.request().method() === 'POST');
      await page.getByRole('button', {name: 'Save property'}).click();
      assert.equal((await savedProperty).status(), 200);
      await previousGroups.waitForElementState('hidden');
      await groups.click();
      await page.getByRole('button', {name: 'Edit PoE dependency'}).waitFor();
      assert.deepEqual(unexpected, []);
      process.stdout.write('Browser synchronized playback and finding evidence passed\n');
      return;
    }
    await page.getByRole('button', {name: 'Cameras', exact: true}).click();
    const pairing = page.locator('details').filter({has: page.getByText('Pairing status', {exact: true})});
    await pairing.locator('summary').press('Enter');
    await pairing.getByText(/^Available tickets \d+ .*Pending approval \d+$/).waitFor();
    await pairing.getByText(/^Camera approved · /).first().waitFor();
    if (process.env.WATCHTOWER_LAN) {
      const qr = page.locator('details').filter({has: page.getByText('Pair with a QR code', {exact: true})});
      await qr.locator('summary').press('Enter');
      await qr.getByLabel('HTTPS camera gateway address').fill('https://' + process.env.WATCHTOWER_LAN);
      const response = page.waitForResponse(reply => new URL(reply.url()).pathname === '/v1/pairing/qr');
      const [, rendered] = await Promise.all([qr.getByRole('button', {name: 'Create pairing QR code'}).press('Enter'), response]);
      assert.equal(rendered.status(), 201);
      const image = qr.getByRole('img', {name: 'Single-use Watchtower pairing QR code'});
      await image.waitFor();
      await page.waitForFunction(() => [...document.images].some(img => img.alt === 'Single-use Watchtower pairing QR code' && img.naturalWidth === 360));
    }
    await page.getByText('Discover ONVIF cameras', {exact: true}).click();
    const interfaces = page.waitForResponse((response) => response.url().endsWith('/v1/camera-discovery'));
    await page.getByRole('button', {name: 'Load eligible interfaces'}).click();
    assert.equal((await interfaces).status(), 200);
    const confirmation = page.getByLabel('I authorize discovery on this network');
    const noInterfaces = page.getByText('No eligible private IPv4 interfaces.');
    await confirmation.or(noInterfaces).waitFor();
    if (await confirmation.count()) {
      await page.getByRole('button', {name: 'Send discovery probe'}).click();
      await page.getByText('Confirm authorization for the selected network.').waitFor();
    }
    const preset = page.getByLabel('Workspace layout');
    assert.equal(await preset.locator('option').count(), 7);
    await page.getByRole('button', {name: 'Command Center', exact: true}).click();
    await page.getByRole('heading', {name: 'Camera and network status'}).waitFor();
    await page.getByRole('img', {name: 'Retained recording coverage in retained frames/hour'}).waitFor();
    await page.getByLabel('History camera').selectOption({label: 'Synthetic evaluation'});
    await page.getByText('Reported camera battery', {exact: true}).waitFor();
    await page.getByText('Customize dashboard panels', {exact: true}).click();
    await page.getByLabel('Custom layout name').fill('Browser command');
    await page.getByLabel('Camera and network status', {exact: true}).uncheck();
    await page.getByLabel('Camera health width', {exact: true}).selectOption('wide');
    await page.getByRole('button', {name: 'Move up Camera health', exact: true}).click();
    await page.getByRole('button', {name: 'Save as custom layout'}).click();
    await page.getByRole('heading', {name: 'Camera health', exact: true}).waitFor();
    assert.equal(await page.locator('.command-card').first().getAttribute('data-panel-id'), 'camera-health');
    assert.ok(await page.locator('.command-card').first().evaluate(el => el.classList.contains('command-card-wide')));
    assert.equal(await page.getByRole('heading', {name: 'Camera and network status'}).count(), 0);
    await page.getByLabel('Workspace layout').selectOption('intelligence');
    await page.getByRole('heading', {name: 'Intelligence', exact: true}).waitFor();
    await page.getByRole('button', {name: 'Evidence', exact: true}).click();
    await page.getByRole('heading', {name: 'Evidence lineage'}).waitFor();
    const evidenceFrame = process.env.WATCHTOWER_EVIDENCE_FRAME;
    if (evidenceFrame) await page.getByLabel('Retained evidence').selectOption(evidenceFrame);
    const lineage = page.getByRole('list', {name: 'Evidence relationships'});
    const captureNode = lineage.getByRole('listitem').filter({has: page.getByRole('heading', {name: 'Camera capture', exact: true})});
    const recordingNode = lineage.getByRole('listitem').filter({has: page.getByRole('heading', {name: 'Retained JPEG', exact: true})});
    await captureNode.getByText(/^Device-reported capture time /).waitFor();
    await recordingNode.getByText(/^Station receipt /).waitFor();
    await recordingNode.getByText('Protected from retention', {exact: true}).waitFor();
    await lineage.getByRole('heading', {name: 'Linked events', exact: true}).waitFor();
    await lineage.getByText(/^motion · /).waitFor();
    assert.ok((await captureNode.boundingBox()).x < (await recordingNode.boundingBox()).x);
    await page.setViewportSize({width: 390, height: 844});
    assert.ok((await captureNode.boundingBox()).y < (await recordingNode.boundingBox()).y);
    assert.ok(await lineage.evaluate(graph => graph.scrollWidth <= graph.clientWidth));
    await page.setViewportSize({width: 1260, height: 860});
    const evidenceResponse = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === '/v1/evidence' && (!evidenceFrame || url.searchParams.get('id') === evidenceFrame);
    });
    await page.getByRole('button', {name: 'Verify selected evidence'}).click();
    const verification = await evidenceResponse;
    assert.equal(verification.status(), 200, 'The selected fixture recording must be readable');
    assert.equal((await verification.json()).verified, true, 'The selected fixture recording must match its stored digest');
    await page.getByText('SHA-256 verified', {exact: true}).waitFor();
    await page.getByText('Capture provenance', {exact: true}).press('Enter');
    await page.getByText(/^Retained at capture · motion mode/).waitFor();
    await page.getByText(/^Near wall · Motion threshold 25/).waitFor();
    const exportHistory = lineage.locator('details').filter({has: page.getByText('Prepared exports', {exact: true})});
    await exportHistory.locator('summary').press('Enter');
    await exportHistory.getByText(/^Normalized JPEG ·/).first().waitFor();
    await page.getByRole('button', {name: 'Zones', exact: true}).click();
    await page.getByRole('img', {name: 'Synthetic evaluation region diagram'}).waitFor();
    await page.getByRole('button', {name: 'Add exclusion zone'}).press('Enter');
    const regionForm = page.locator('details[open]').filter({has: page.getByText('Exclusion zone', {exact: true})});
    await regionForm.getByLabel('Region shape').selectOption('polygon');
    await regionForm.getByLabel('Points (one X, Y pair per line)').fill('920, 880\n990, 880\n970, 990');
    await page.locator('.map-exclusion').waitFor();
    await page.getByRole('button', {name: 'Save camera regions'}).click();
    await page.getByText('Saved camera regions.', {exact: true}).waitFor();

    await page.getByLabel('Workspace layout').selectOption('surveillance');
    await page.getByRole('heading', {name: 'Live view'}).waitFor();
    await page.getByText('Browser notification · info', {exact: true}).waitFor();
    const historicalFrame = page.waitForResponse(response => new URL(response.url()).pathname === '/v1/recordings/frame');
    const [, firstFrame] = await Promise.all([
      page.getByRole('button', {name: 'Timeline', exact: true}).press('Enter'), historicalFrame,
    ]);
    assert.equal(firstFrame.status(), 200);
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    await page.getByRole('button', {name: 'Verify evidence'}).click();
    await page.getByText(/^Verified · /).waitFor();
    const frameImage = page.getByRole('img', {name: 'Historical recording'});
    const initialImage = await frameImage.getAttribute('src');
    await page.getByRole('button', {name: 'Set clip start'}).click();
    await page.getByLabel('Recorded frame').press('ArrowRight');
    await page.waitForFunction(previous => document.querySelector('img[alt="Historical recording"]').src !== previous, initialImage);
    await page.getByRole('button', {name: 'Set clip end'}).click();
    const clipResponse = page.waitForResponse(response => new URL(response.url()).pathname === '/v1/export/clip');
    const clipDownload = page.waitForEvent('download');
    await page.getByRole('button', {name: 'Download MP4 clip'}).click();
    const clip = await clipResponse;
    assert.equal(clip.status(), 200);
    const file = await clipDownload;
    assert.equal(file.suggestedFilename(), 'watchtower-clip.mp4');
    const bytes = await readFile(await file.path());
    assert.equal(bytes.subarray(4, 8).toString(), 'ftyp');
    assert.equal(createHash('sha256').update(bytes).digest('hex'), clip.headers()['x-watchtower-clip-sha256']);
    await page.getByRole('img', {name: /retained frame marks by station receipt time/}).waitFor();
    const zoomRequest = () => page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === '/v1/recordings' && url.searchParams.has('since') && url.searchParams.has('before');
    });
    const narrower = zoomRequest();
    await page.getByRole('button', {name: 'Zoom in', exact: true}).click();
    const narrowQuery = new URL((await narrower).url()).searchParams;
    await page.getByLabel('Visible Timeline range').filter({hasText: 'Zoomed to'}).waitFor();
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    const wider = zoomRequest();
    await page.getByRole('button', {name: 'Zoom out', exact: true}).click();
    const wideQuery = new URL((await wider).url()).searchParams;
    assert.equal(Number(wideQuery.get('before')) - Number(wideQuery.get('since')),
      2 * (Number(narrowQuery.get('before')) - Number(narrowQuery.get('since'))));
    await page.getByRole('button', {name: 'Reset zoom'}).click();
    await page.getByLabel('Visible Timeline range').filter({hasText: 'Using the selected date range'}).waitFor();
    await page.getByText('Timeline events', {exact: true}).click();
    await page.getByLabel('Event type').selectOption('motion');
    await page.getByLabel('Zone name').fill('Near wall');
    const filteredEvents = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === '/v1/events' && url.searchParams.get('kind') === 'motion' && url.searchParams.get('zone') === 'Near wall';
    });
    await page.getByRole('button', {name: 'Filter events'}).click();
    assert.equal((await filteredEvents).status(), 200);
    const eventMedia = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === '/v1/recordings/frame' && url.searchParams.get('id') === process.env.WATCHTOWER_EVIDENCE_FRAME;
    });
    await page.getByRole('button', {name: 'Open event recording'}).first().click();
    assert.equal((await eventMedia).status(), 200);
    await page.getByText('Recording segments', {exact: true}).click();
    const segmentRequest = page.waitForResponse(response => new URL(response.url()).searchParams.has('segment_start'));
    await page.getByRole('button', {name: 'Open segment'}).first().click();
    const selection = await segmentRequest;
    assert.equal(selection.status(), 200);
    assert.ok((await selection.json()).frames.length);
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    await page.getByRole('button', {name: 'Events', exact: true}).click();
    await page.getByRole('heading', {name: 'Near wall'}).waitFor();
    await page.getByRole('button', {name: 'Analyst', exact: true}).click();
    await page.getByLabel('Ask about activity').fill('When was movement detected last 24 hours?');
    await page.getByRole('button', {name: 'Ask Analyst'}).click();
    await page.getByText(/Cited observations/).click();
    await page.getByRole('button', {name: 'View cited frame'}).first().click();
    await page.getByRole('img', {name: 'Recorded frame from Synthetic evaluation'}).first().waitFor();
    await page.getByLabel('Ask about activity').fill('What about last 24 hours?');
    await page.getByRole('button', {name: 'Ask Analyst'}).click();
    await page.getByRole('heading', {name: 'What about last 24 hours?'}).waitFor();
    assert.equal(await page.getByRole('log').locator('article').count(), 2);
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
    await page.route('**/v1/diagnostics', async route => {
      const response = await route.fetch();
      const diagnostics = await response.json();
      diagnostics.gateway.vision_workers = {in_flight: 0, capacity: 2, busy_responses: 0, sampled: 4, failed: 3,
        failure_reasons: {timeout: 2, invalid_output: 1, canceled: 0}};
      await route.fulfill({response, json: diagnostics});
    }, {times: 1});
    await page.getByRole('button', {name: 'Storage & diagnostics', exact: true}).click();
    await page.getByText(/^Recording filesystem ·/).waitFor();
    await page.getByRole('heading', {name: 'Recording storage forecast'}).waitFor();
    await page.getByText(/per day at the measured recording rate/).waitFor();
    await page.getByText(/^Unused media quota ·/).waitFor();
    await page.getByText(/^Writable filesystem space ·/).waitFor();
    await page.getByText(/^Station peak resident memory ·/).waitFor();
    await page.getByText(/^Station CPU since start ·/).waitFor();
    await page.getByText(/^LAN gateway ·/).waitFor();
    await page.getByText('Vision failure reasons · timeout (2) · invalid output (1)', {exact: true}).waitFor();
    const receiptDownload = page.waitForEvent('download');
    await page.getByRole('button', {name: 'Download diagnostic receipt'}).click();
    const receiptFile = await receiptDownload;
    assert.equal(receiptFile.suggestedFilename(), 'watchtower-diagnostic-receipt.json');
    const receipt = JSON.parse(await readFile(await receiptFile.path(), 'utf8'));
    assert.equal(receipt.schema, 'watchtower.diagnostic-receipt/v1');
    assert.equal(receipt.gateway.state, 'online');
    assert.equal(receipt.recording_volume.state, 'read_write_mount');
    const inference = page.getByLabel('Inference interval (ms)');
    await inference.fill('9000');
    const savedPolicy = page.waitForResponse(response =>
      response.url().endsWith('/v1/storage') && response.request().method() === 'POST');
    await page.getByRole('button', {name: 'Apply storage policy'}).click();
    assert.equal((await savedPolicy).status(), 200);
    const policy = await page.request.get(new URL('/v1/diagnostics', process.env.WATCHTOWER_BROWSER_URL).toString(), {
      headers: {Authorization: 'Bearer ' + process.env.WATCHTOWER_TEST_TOKEN},
    });
    assert.equal((await policy.json()).settings.object_interval_ms, 9000);
    assert.equal(await page.getByLabel('Object detector').inputValue(), 'apple-vision');
    await inference.waitFor();
    assert.equal(await inference.inputValue(), '9000');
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
    const originalMap = await drawing.elementHandle();
    await page.getByRole('button', {name: 'Save property'}).click();
    await originalMap.waitForElementState('hidden');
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
    let releaseLayouts;
    const layoutsPending = new Promise(resolve => { releaseLayouts = resolve; });
    await page.route('**/v1/command/layouts', async route => {
      await layoutsPending;
      await route.continue();
    }, {times: 1});
    await page.getByLabel('Access token').fill(process.env.WATCHTOWER_TEST_TOKEN);
    await page.getByRole('button', {name: 'Unlock'}).click();
    await page.getByRole('button', {name: 'Viewer sessions'}).click();
    const sessionLabel = page.getByLabel('Session label');
    try {
      await sessionLabel.fill('Browser reviewer');
    } finally {
      releaseLayouts();
    }
    await page.getByLabel('Workspace layout').waitFor();
    assert.equal(await page.getByRole('button', {name: 'Viewer sessions', pressed: true}).count(), 1);
    assert.equal(await sessionLabel.inputValue(), 'Browser reviewer');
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
    assert.deepEqual(await page.getByLabel('Workspace layout').locator('option').allTextContents(), ['Live Surveillance', 'Playback', 'Minimal']);

    assert.equal(await page.getByRole('button', {name: 'Cameras', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Viewer sessions'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: /^Alerts/}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Reports', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Workflows', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Properties', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Command Center', exact: true}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Evidence', exact: true}).count(), 0);
    await page.getByRole('button', {name: 'Timeline', exact: true}).click();
    await page.getByRole('heading', {name: /^Historical ·/}).waitFor();
    assert.equal(await page.getByRole('button', {name: 'Verify evidence'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Download frame'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Set clip start'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Delete displayed frame'}).count(), 0);
    assert.equal(await page.getByRole('button', {name: 'Save bookmark'}).count(), 0);
    await page.getByRole('button', {name: 'Events', exact: true}).click();
    await page.getByRole('heading', {name: 'Near wall'}).waitFor();
    assert.deepEqual(unexpected, []);
    const freshnessPage = await browser.newPage();
    try { await liveFreshnessFixture(freshnessPage); } finally { await freshnessPage.close(); }
    const deletionPage = await browser.newPage();
    try { await recordingDeletionFixture(deletionPage); } finally { await deletionPage.close(); }
    process.stdout.write('Browser workflow, stalled-refresh live expiry, recording deletion and Timeline bookmarks passed\n');
  } finally {
    await browser.close();
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
