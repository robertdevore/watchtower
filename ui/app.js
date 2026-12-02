'use strict';

const $ = (selector) => document.querySelector(selector);
const workspace = $('#workspace');
let credential = '';
let profile = null;
let panel = 'live';
let generation = 0;
let refreshTimer = null;
let sessionTimer = null;
let alertTimer = null;
let alertPoll = 0;
let noticeKey = null;
let desktopAlerts = null;
let playbackTimer = null;
let playbackRequest = 0;
let liveGroup = '';
let liveQuality = 'full';
let liveCamera = '';
let liveColumns = 'auto';
let closeLiveView = null;
const urls = new Set();
const liveFrameTimers = new Map();

function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}
function action(text, handler) {
  const button = element('button', text);
  button.type = 'button';
  button.addEventListener('click', async () => {
    button.disabled = true;
    try { await handler(); } catch (error) { message(error.message); }
    finally { button.disabled = false; }
  });
  return button;
}
function message(text = '') { $('#message').textContent = text; }
function localTime(value) { return value ? new Date(value).toLocaleString() : 'Unavailable'; }
function focusView() {
  const heading = workspace.querySelector('h1');
  if (heading) heading.tabIndex = -1;
  (heading || workspace).focus();
}

async function requestResponse(path, data, timeout = 5000, cancellation) {
  const issued = credential;
  const headers = {'Authorization': 'Bearer ' + issued};
  if (data !== undefined) headers['Content-Type'] = data instanceof Blob ? data.type : 'application/json';
  const response = await fetch('/v1/' + path, {
    headers,
    method: data === undefined ? 'GET' : 'POST',
    body: data instanceof Blob || data === undefined ? data : JSON.stringify(data),
    cache: 'no-store',
    signal: cancellation ? AbortSignal.any([cancellation, AbortSignal.timeout(timeout)]) : AbortSignal.timeout(timeout),
  });
  if (!response.ok) {
    let code = 'request_failed';
    try { code = (await response.json()).error || code; } catch {}
    if (response.status === 401 && issued && issued === credential) signOut('Session expired or token rejected.');
    const error = new Error(code.replaceAll('_', ' ') + ' (' + response.status + ')');
    error.status = response.status;
    error.code = code;
    throw error;
  }
  return response;
}

async function request(path, data, binary = false) {
  const response = await requestResponse(path, data);
  return binary ? response.blob() : response.json();
}

async function requestLiveFrame(camera, quality = 'full', cancellation) {
  const started = performance.now();
  let path = 'live?camera=' + encodeURIComponent(camera);
  if (quality === 'compact') path += '&quality=compact';
  const response = await requestResponse(path, undefined, 5000, cancellation);
  if (quality === 'compact' && response.headers.get('X-Watchtower-Live-Quality') !== quality) {
    throw new Error('Compact preview unavailable');
  }
  const remaining = Number(response.headers.get('X-Watchtower-Live-Remaining-Ms'));
  if (!Number.isInteger(remaining) || remaining < 1 || remaining > 4000) throw new Error('Frame freshness unavailable');
  const blob = await response.blob();
  return {blob, deadline: started + remaining, fetchMs: Math.round(performance.now() - started)};
}

function current(id) { return credential && generation === id; }
function cancelLiveExpiry(img) {
  const expiry = liveFrameTimers.get(img);
  if (expiry) expiry.owner.clearTimeout(expiry.timer);
  liveFrameTimers.delete(img);
}
function clearImage(img) {
  cancelLiveExpiry(img);
  if (img.src.startsWith('blob:')) {
    URL.revokeObjectURL(img.src);
    urls.delete(img.src);
  }
  img.removeAttribute('src');
  img.hidden = true;
}
function paint(img, blob) {
  clearImage(img);
  const url = URL.createObjectURL(blob);
  urls.add(url);
  img.src = url;
  img.hidden = false;
}
function paintLiveFrame(img, frame, expire) {
  const remaining = frame.deadline - performance.now();
  if (remaining <= 0) { expire(); return false; }
  paint(img, frame.blob);
  return scheduleLiveExpiry(img, frame.deadline, expire);
}
function scheduleLiveExpiry(img, deadline, expire) {
  cancelLiveExpiry(img);
  const remaining = deadline - performance.now();
  if (remaining <= 0) { expire(); return false; }
  const owner = img.ownerDocument.defaultView || window;
  const timer = owner.setTimeout(expire, Math.floor(remaining));
  liveFrameTimers.set(img, {owner, timer, deadline, expire});
  return true;
}
function moveLiveFeed(feed, img, destination) {
  destination.replaceWith(feed);
  const expiry = liveFrameTimers.get(img);
  if (expiry) scheduleLiveExpiry(img, expiry.deadline, expiry.expire);
}
function retire() {
  generation++;
  closeLiveView?.();
  closeLiveView = null;
  playbackRequest++;
  clearTimeout(refreshTimer);
  clearTimeout(playbackTimer);
  for (const img of liveFrameTimers.keys()) clearImage(img);
  for (const url of urls) URL.revokeObjectURL(url);
  urls.clear();
  workspace.replaceChildren();
}

function signOut(reason = '') {
  credential = '';
  profile = null;
  liveCamera = '';
  liveGroup = '';
  liveQuality = 'full';
  liveColumns = 'auto';
  resetCommandWorkspace();
  clearInterval(sessionTimer);
  clearInterval(alertTimer);
  stopDesktopAlerts();
  setAlertCount(0);
  setAlertNotice(null);
  $('#token').value = '';
  retire();
  $('#command').hidden = true;
  $('#signout').hidden = true;
  $('#unlock').hidden = false;
  $('#connection').textContent = 'Signed out';
  message(reason);
  $('#token').focus({preventScroll: true});
}
$('#signout').addEventListener('click', () => signOut());
$('.skip-link').addEventListener('click', (event) => {
  event.preventDefault();
  focusView();
});
$('#auth').addEventListener('submit', async (event) => {
  event.preventDefault();
  const submit = event.currentTarget.querySelector('button');
  if (submit.disabled) return;
  submit.disabled = true;
  credential = $('#token').value.trim();
  try {
    profile = await request('session');
    $('#token').value = '';
    $('#unlock').hidden = true;
    $('#signout').hidden = false;
    $('#command').hidden = false;
    $('#connection').textContent = profile.label + (profile.transport === 'relay' ? ' · Relay' : '');
    for (const button of document.querySelectorAll('nav button')) {
      button.hidden = !canOpen(button.dataset.panel);
    }
    if (!isAdministrator()) {
      sessionTimer = setInterval(async () => {
        if (profile && Date.now() >= profile.expires_at) {
          signOut('Viewer session expired.');
          return;
        }
        try { await request('session'); } catch {}
      }, 5000);
    }
    if (isAdministrator()) {
      void refreshAlertCount();
      alertTimer = setInterval(refreshAlertCount, 10000);
    }
    const initialGeneration = generation;
    await loadWorkspaceOptions();
    if (!current(initialGeneration)) return;
    $('#navigation button[data-panel="live"]').focus({preventScroll: true});
    await openPanel('live', {focusContent: false});
  } catch (error) { signOut(error.message); }
  finally { submit.disabled = false; }
});
$('#navigation').addEventListener('click', async (event) => {
  const selected = event.target.dataset.panel;
  if (selected) await openPanel(selected);
});

function isAdministrator() { return profile?.role === 'administrator'; }
function canOpen(panelName) {
  return panelName === 'live' || isAdministrator() || (profile?.recordings && ['recordings', 'syncPlayback', 'events', 'analyst'].includes(panelName));
}

async function openPanel(selected, {focusContent = true} = {}) {
  if (!canOpen(selected)) return;
  retire();
  panel = selected;
  message();
  for (const button of document.querySelectorAll('nav button')) {
    button.setAttribute('aria-pressed', String(button.dataset.panel === panel));
  }
  const id = generation;
  if (focusContent) workspace.focus();
  try {
    await ({live, cameras, recordings, events, alerts, reports, analyst, workflows, properties, zones, storage, viewers, commandCenter, intelligenceView, syncPlayback, evidenceIndex})[panel](id);
  } catch (error) {
    if (current(id)) message(error.message);
  }
  if (focusContent && current(id) && document.activeElement === workspace) focusView();
}

function cameraBox(camera, toggleFloating) {
  const card = element('article', undefined, 'card');
  const title = element('h2', camera.name);
  const status = element('span', '', 'badge');
  const head = element('header');
  head.append(title, status);
  const feed = element('div', undefined, 'feed');
  const unavailable = element('span', 'Waiting for a fresh frame');
  const img = element('img');
  img.alt = 'View from ' + camera.name;
  img.hidden = true;
  feed.append(unavailable, img);
  const health = element('small');
  const full = action('Full screen', () => feed.requestFullscreen());
  full.disabled = true;
  card.append(head, feed, health);
  const buttons = element('div', undefined, 'row');
  buttons.append(full);
  const picture = action('Picture-in-picture', () => toggleFloating(camera.id));
  if (window.documentPictureInPicture) buttons.append(picture);
  if (isAdministrator()) buttons.append(action('Save displayed frame', async () => {
    if (img.hidden) throw new Error('Wait for a fresh frame.');
    const a = element('a');
    a.href = img.src;
    a.download = camera.id + '.jpg';
    a.click();
  }));
  card.append(buttons);
  return {card, status, health, img, feed, unavailable, full, picture, camera, time: 0, pending: null, fetchMs: null};
}

function liveChoices(control, choices, selected) {
  if (control.options.length !== choices.length ||
      choices.some(([value, label], index) => control.options[index].value !== value || control.options[index].text !== label)) {
    control.replaceChildren(...choices.map(([value, label]) => {
      const option = element('option', label);
      option.value = value;
      return option;
    }));
  }
  control.value = selected;
}

async function live(id) {
  const meters = element('div', '', 'metrics');
  const controls = element('div', undefined, 'row live-controls');
  const groups = selectControl(controls, 'Camera group', []);
  const cameras = selectControl(controls, 'Live cameras', []);
  const columns = selectControl(controls, 'Grid columns', [['auto', 'Automatic'], ['1', 'One'], ['2', 'Two'], ['3', 'Three']]);
  columns.value = liveColumns;
  const quality = selectControl(controls, 'Live quality', [['full', 'Full detail'], ['compact', 'Compact (up to 320 × 240)']]);
  quality.value = liveQuality;
  const grid = element('div', undefined, 'grid live-grid');
  const empty = element('p', 'Checking camera access', 'muted');
  grid.append(empty);
  const cards = new Map();
  let rows = null;
  let paused = false;
  let floating = null;
  let openingFloating = false;
  const pause = action('Pause live', () => {
    paused = !paused;
    pause.textContent = paused ? 'Resume live' : 'Pause live';
    render();
  });
  controls.append(pause);
  workspace.append(element('h1', 'Live view'), meters, controls, grid);

  function conceal(card, text, badge = 'Unavailable') {
    card.pending?.abort();
    card.pending = null;
    clearImage(card.img);
    card.unavailable.hidden = false;
    card.unavailable.textContent = text;
    card.status.classList.remove('fresh');
    card.status.textContent = badge;
    card.health.textContent = '';
    card.full.disabled = true;
    card.time = 0;
    card.fetchMs = null;
  }

  function closeFloating() {
    if (!floating) return;
    const preview = floating;
    preview.restore();
    preview.window.close();
  }

  async function toggleFloating(cameraId) {
    const card = cards.get(cameraId);
    if (!card || openingFloating) return;
    if (floating?.card === card) { closeFloating(); return; }
    closeFloating();
    openingFloating = true;
    try {
      const preview = await window.documentPictureInPicture.requestWindow({width: 480, height: 400});
      if (!current(id) || cards.get(cameraId) !== card) { preview.close(); return; }
      const sheet = element('link');
      sheet.rel = 'stylesheet';
      sheet.href = new URL('/app.css', location.href).href;
      preview.document.head.append(sheet);
      preview.document.title = 'Watchtower Live View';
      preview.document.body.className = 'live-floating';
      const heading = element('h1', card.camera.name);
      if (card.camera.source === 'fixture') heading.append(element('small', 'Synthetic fixture'));
      const slot = element('div');
      preview.document.body.append(heading, slot);
      const placeholder = element('p', 'Preview in picture-in-picture', 'feed');
      card.feed.before(placeholder);
      const restore = () => {
        if (floating?.window !== preview) return;
        floating = null;
        moveLiveFeed(card.feed, card.img, placeholder);
        card.picture.textContent = 'Picture-in-picture';
        card.full.disabled = card.img.hidden;
      };
      preview.addEventListener('pagehide', restore, {once: true});
      floating = {window: preview, card, restore};
      moveLiveFeed(card.feed, card.img, slot);
      card.picture.textContent = 'Return to Live View';
      card.full.disabled = true;
    } finally { openingFloating = false; }
  }

  closeLiveView = () => {
    for (const card of cards.values()) conceal(card, 'No fresh footage');
    closeFloating();
  };

  function updateDetails(card, camera) {
    let report = {};
    try { report = JSON.parse(camera.health) ?? {}; } catch {}
    const details = ['Source ' + camera.width + ' × ' + camera.height, 'Mode ' + camera.mode];
    if (report.battery_percent >= 0) details.push('Battery ' + report.battery_percent + '%');
    if (camera.receipt_age_ms != null) details.push('Receipt age at poll ' + (camera.receipt_age_ms / 1000).toFixed(1) + ' s');
    if (card.fetchMs != null) details.push('Last frame fetch ' + card.fetchMs + ' ms');
    if (camera.indexed_frames_5s != null) details.push((camera.indexed_frames_5s / 5).toFixed(1) + ' indexed FPS (5 s)');
    if (camera.last_recorded != null) details.push(camera.last_recorded ? 'Latest frame retained' : 'Latest frame temporary');
    if (camera.recent_motion === 1) details.push('Motion observed in last 4 s');
    card.health.textContent = details.join(' · ');
  }

  async function updateCard(card, camera) {
    if (paused) { conceal(card, 'Preview paused', 'Paused'); return; }
    if (camera.freshness !== 'fresh') { conceal(card, 'No fresh footage'); return; }
    updateDetails(card, camera);
    if (card.time === camera.last_at || card.pending) return;

    const pending = new AbortController();
    card.pending = pending;
    try {
      const frame = await requestLiveFrame(camera.id, liveQuality, pending.signal);
      if (!current(id) || card.pending !== pending) return;
      if (!paintLiveFrame(card.img, frame, () => conceal(card, 'No fresh footage'))) return;
      card.time = camera.last_at;
      card.fetchMs = frame.fetchMs;
      updateDetails(card, camera);
      card.unavailable.hidden = true;
      card.full.disabled = floating?.card === card;
      card.status.classList.add('fresh');
      card.status.textContent = camera.source === 'fixture' ? 'Synthetic fixture' : 'Live';
    } catch (error) {
      if (current(id) && card.pending === pending) conceal(card, 'Frame unavailable');
    } finally {
      if (card.pending === pending) card.pending = null;
    }
  }

  function render() {
    grid.dataset.columns = liveCamera ? '1' : liveColumns;
    columns.disabled = Boolean(liveCamera);
    if (!rows) return;
    const names = [...new Set(rows.map(camera => camera.group_name).filter(Boolean))];
    if (!names.includes(liveGroup)) liveGroup = '';
    liveChoices(groups, [['', 'All groups'], ...names.map(name => [name, name])], liveGroup);
    const eligible = rows.filter(camera => camera.state === 'active' && (!liveGroup || camera.group_name === liveGroup));
    const options = eligible.map(camera => [camera.id, camera.name]);
    if (liveCamera && !eligible.some(camera => camera.id === liveCamera)) options.push([liveCamera, 'Selected camera unavailable']);
    liveChoices(cameras, [['', 'All active cameras'], ...options], liveCamera);
    const selected = eligible.filter(camera => !liveCamera || camera.id === liveCamera);
    meters.textContent = rows.length + ' registered · ' + rows.filter(camera => camera.freshness === 'fresh').length + ' receiving frames';
    const visible = new Set(selected.map(camera => camera.id));
    for (const [key, card] of cards) {
      if (visible.has(key)) continue;
      conceal(card, 'No fresh footage');
      if (floating?.card === card) closeFloating();
      card.card.remove();
      cards.delete(key);
    }
    empty.hidden = selected.length > 0;
    empty.textContent = liveCamera ? 'Selected camera unavailable.' : 'No active cameras in this group.';

    for (const camera of selected) {
      let card = cards.get(camera.id);
      if (!card) {
        card = cameraBox(camera, toggleFloating);
        cards.set(camera.id, card);
        grid.append(card.card);
      }
      void updateCard(card, camera);
    }
  }

  groups.addEventListener('change', () => {
    liveGroup = groups.value;
    liveCamera = '';
    render();
  });
  cameras.addEventListener('change', () => {
    liveCamera = cameras.value;
    render();
  });
  columns.addEventListener('change', () => {
    liveColumns = columns.value;
    render();
  });
  quality.addEventListener('change', () => {
    liveQuality = quality.value;
    for (const card of cards.values()) conceal(card, 'Waiting for selected quality');
    render();
  });

  async function update() {
    if (!current(id)) return;
    try {
      const result = await request('cameras?brief=1');
      if (!current(id)) return;
      rows = result.cameras;
      render();
      message();
    } catch (error) {
      if (current(id)) {
        rows = null;
        for (const card of cards.values()) conceal(card, 'Connection unavailable');
        if (!cards.size) empty.textContent = 'Connection unavailable.';
        message(error.message);
      }
    } finally {
      if (current(id)) refreshTimer = setTimeout(update, 500);
    }
  }
  await update();
}

function labeled(section, text, control) {
  const label = element('label');
  label.append(element('span', text), element('br'), control);
  section.append(label);
  return control;
}
function input(section, text, value = '', tag = 'input') {
  const control = element(tag);
  control.value = value;
  return labeled(section, text, control);
}
function heading(title) { workspace.append(element('h1', title)); }

function cameraDiscoveryPanel() {
  const panel = element('details');
  panel.append(element('summary', 'Discover ONVIF cameras'));
  const fields = element('div');
  const result = element('output');
  panel.append(action('Load eligible interfaces', async () => {
    const {interfaces} = await request('camera-discovery');
    fields.replaceChildren();
    result.replaceChildren();
    if (!interfaces.length) {
      result.textContent = 'No eligible private IPv4 interfaces.';
      return;
    }
    const link = selectControl(fields, 'Network interface', interfaces.map(({interface: name, subnet}, index) => [index, name + ' · ' + subnet]));
    const subnet = input(fields, 'Authorized IPv4 subnet', interfaces[0].subnet);
    fields.append(element('p', 'The probe reaches the selected network link. The subnet filters replies.', 'muted'));
    const checkbox = element('input');
    checkbox.type = 'checkbox';
    labeled(fields, 'I authorize discovery on this network', checkbox);
    link.addEventListener('change', () => {
      subnet.value = interfaces[Number(link.value)].subnet;
      checkbox.checked = false;
    });
    subnet.addEventListener('input', () => { checkbox.checked = false; });
    fields.append(action('Send discovery probe', async () => {
      if (!checkbox.checked) {
        result.textContent = 'Confirm authorization for the selected network.';
        return;
      }
      checkbox.checked = false;
      result.textContent = 'Waiting for camera responses…';
      try {
        const {candidates} = await request('camera-discovery', {
          interface: interfaces[Number(link.value)].interface,
          subnet: subnet.value.trim(),
          confirmed: true,
        });
        const list = element('ul');
        for (const {endpoint} of candidates) {
          const row = element('li');
          row.append(element('code', endpoint));
          list.append(row);
        }
        result.replaceChildren(candidates.length ? list : 'No matching ONVIF candidates replied.');
      } catch (error) {
        result.textContent = error.message;
        throw error;
      }
    }));
  }), fields, result);
  return panel;
}

async function cameras(id) {
  heading('Cameras');
  workspace.append(cameraDiscoveryPanel());
  const pairing = element('output');
  const pairingStatus = element('details', undefined, 'setting');
  const pairingSummary = element('output');
  const pairingActivity = element('ul');
  pairingStatus.append(element('summary', 'Pairing status'), pairingSummary, pairingActivity);
  const pairingLabels = {
    ticket_created: 'Ticket created', device_claimed: 'Camera claimed', approve: 'Camera approved',
    rotate: 'Credential rotated', revoke: 'Camera revoked',
  };
  let pairingRequest = 0;
  async function refreshPairingStatus() {
    const serial = ++pairingRequest;
    const status = await request('pairing');
    if (!current(id) || !pairingStatus.open || serial !== pairingRequest) return;
    pairingSummary.textContent = 'Available tickets ' + status.available_tickets +
      (status.next_expiry_at ? ' · Next expiry ' + localTime(status.next_expiry_at) : '') +
      ' · Pending approval ' + status.pending_cameras.length;
    pairingActivity.replaceChildren(...status.activity.map(entry => element('li',
      pairingLabels[entry.action] + ' · ' + localTime(entry.time) + (entry.camera_id ? ' · ' + entry.camera_id : ''))));
    if (!status.activity.length) pairingActivity.append(element('li', 'No enrollment activity'));
  }
  pairingStatus.addEventListener('toggle', () => {
    if (pairingStatus.open) refreshPairingStatus().catch(error => { if (current(id)) message(error.message); });
  });
  workspace.append(action('Create pairing ticket', async () => {
    const data = await request('pairing', {});
    if (!current(id)) return;
    pairing.textContent = data.ticket + ' · Expires ' + localTime(data.expires_at);
    if (pairingStatus.open) await refreshPairingStatus();
  }));
  workspace.append(pairing, element('p', 'Approve pending cameras after checking the name on the device.'), action('Refresh cameras', () => openPanel('cameras')));
  const qr = element('details', undefined, 'setting');
  qr.append(element('summary', 'Pair with a QR code'));
  const gateway = input(qr, 'HTTPS camera gateway address', '');
  gateway.placeholder = 'https://192.168.1.10:8781';
  const picture = element('img');
  picture.alt = 'Single-use Watchtower pairing QR code';
  picture.width = 240;
  picture.height = 240;
  picture.hidden = true;
  const deadline = element('output');
  let qrExpiry;
  let qrRequest = 0;
  gateway.addEventListener('input', () => {
    qrRequest++;
    clearTimeout(qrExpiry);
    clearImage(picture);
    deadline.textContent = '';
  });
  qr.append(action('Create pairing QR code', async () => {
    const serial = ++qrRequest;
    const data = await request('pairing/qr', {address: gateway.value.trim()});
    if (!current(id) || !qr.open || serial !== qrRequest) return;
    clearTimeout(qrExpiry);
    const png = Uint8Array.from(atob(data.png_base64), character => character.charCodeAt(0));
    paint(picture, new Blob([png], {type: 'image/png'}));
    deadline.textContent = 'Private pairing code · Expires ' + localTime(data.expires_at);
    qrExpiry = setTimeout(() => {
      clearImage(picture);
      deadline.textContent = 'Pairing code expired';
    }, Math.max(0, data.expires_at - Date.now()));
    if (pairingStatus.open) await refreshPairingStatus();
  }), deadline, picture);
  workspace.append(qr);
  workspace.append(pairingStatus);
  const {cameras: rows} = await request('cameras');
  if (!current(id)) return;
  const list = element('div', undefined, 'stack');
  workspace.append(list);
  for (const camera of rows) {
    const card = element('article', undefined, 'setting');
    card.append(element('h2', camera.name), element('p', camera.source + ' · ' + camera.state + ' · Last frame ' + localTime(camera.last_at), 'muted'));
    const controls = element('div', undefined, 'row');
    for (const [label, operation] of [['Approve', 'approve'], ['Disable', 'disable'], ['Enable', 'enable'], ['Revoke', 'revoke']]) {
      if ({approve: 'pending', disable: 'active', enable: 'disabled'}[operation] &&
          {approve: 'pending', disable: 'active', enable: 'disabled'}[operation] !== camera.state) continue;
      controls.append(action(label, async () => {
        if (operation === 'revoke' && !window.confirm('Revoke this camera credential?')) return;
        await request('cameras', {id: camera.id, action: operation});
        await openPanel('cameras');
      }));
    }
    card.append(controls);
    if (camera.state === 'active' && camera.mode === 'manual') {
      const manual = element('div', undefined, 'row');
      const minutes = input(manual, 'Manual recording minutes', '15');
      minutes.type = 'number';
      minutes.min = 1;
      minutes.max = 60;
      minutes.required = true;
      const status = element('output');
      function showDeadline(deadline) {
        status.textContent = deadline ? 'Manual window ends ' + localTime(deadline) : 'Manual recording stopped';
      }
      showDeadline(camera.manual_recording_until);
      manual.append(action('Start recording', async () => {
        if (!minutes.reportValidity()) return;
        const result = await request('cameras', {id: camera.id, action: 'start-recording', duration_minutes: minutes.valueAsNumber});
        if (current(id)) showDeadline(result.manual_recording_until);
      }), action('Stop recording', async () => {
        await request('cameras', {id: camera.id, action: 'stop-recording'});
        if (current(id)) showDeadline(null);
      }), status);
      card.append(manual);
    }
    const config = element('details');
    config.append(element('summary', 'Configure recording and regions'));
    const name = input(config, 'Camera name', camera.name);
    const group = input(config, 'Group', camera.group_name);
    const tags = input(config, 'Tags (JSON list)', camera.tags, 'textarea');
    const mode = labeled(config, 'Recording mode', element('select'));
    for (const [value, label] of [['off', 'Off'], ['continuous', 'Continuous'], ['motion', 'Motion'], ['object', 'Object'],
      ['scheduled', 'Scheduled'], ['manual', 'Manual'], ['event', 'Event only']]) {
      const option = element('option', label);
      option.value = value;
      mode.append(option);
    }
    mode.value = camera.mode;
    const retention = input(config, 'Camera retention in hours (blank uses station policy)', camera.retention_hours ?? '');
    retention.type = 'number';
    retention.min = 1;
    retention.max = 8760;
    config.append(element('small', 'Reducing retention can expire existing unprotected recordings.'));
    const segment = input(config, 'Recording segment duration (seconds)', camera.segment_seconds ?? 30);
    segment.type = 'number';
    segment.min = 5;
    segment.max = 30;
    segment.required = true;
    const start = input(config, 'Schedule opens at hour (UTC)', camera.schedule_start);
    start.type = 'number';
    const end = input(config, 'Schedule closes at hour (UTC)', camera.schedule_end);
    end.type = 'number';
    const masks = input(config, 'Privacy rectangles (JSON, 0–1000)', camera.masks, 'textarea');
    const zones = input(config, 'Motion zones (JSON)', camera.zones, 'textarea');
    config.append(action('Save camera settings', async () => {
      if (!retention.reportValidity() || !segment.reportValidity()) return;
      await request('cameras', {id: camera.id, name: name.value, group: group.value, tags: JSON.parse(tags.value), mode: mode.value, retention_hours: retention.value === '' ? null : retention.valueAsNumber, segment_seconds: segment.valueAsNumber, schedule_start: Number(start.value), schedule_end: Number(end.value), masks: JSON.parse(masks.value), zones: JSON.parse(zones.value)});
      await openPanel('cameras');
    }));
    card.append(config);
    list.append(card);
  }
}

const historyEventLabels = {
  motion: 'Motion', object: 'Object observations', object_enter: 'Object entered zone',
  object_exit: 'Object left zone', package_presence_changed: 'Package presence changed',
  equipment_presence_changed: 'Equipment presence changed', exposure_change: 'Exposure changed',
  camera_stale: 'Camera stopped sending frames', camera_restored: 'Camera resumed',
  recording_write_failure: 'Recording write failed', recording_write_recovered: 'Recording write recovered',
};

async function recordings(id) {
  heading('Timeline');
  const filter = element('div', undefined, 'row');
  const camera = labeled(filter, 'Camera', element('select'));

  const since = input(filter, 'From');
  since.type = 'datetime-local';
  const until = input(filter, 'To');
  until.type = 'datetime-local';
  const windowStatus = element('output');
  windowStatus.setAttribute('aria-label', 'Visible Timeline range');
  const zoomControls = element('div', undefined, 'row');
  const timeAxis = element('div', undefined, 'timeline-axis');
  timeAxis.hidden = true;
  const eventPanel = element('details');
  const eventControls = element('div', undefined, 'row');
  const eventType = selectControl(eventControls, 'Event type', [['', 'All events'], ...Object.entries(historyEventLabels)]);
  const eventZone = input(eventControls, 'Zone name');
  eventZone.maxLength = 80;
  const eventRows = element('div', undefined, 'stack');
  const eventPager = element('div', undefined, 'row');
  eventPanel.append(element('summary', 'Timeline events'), eventControls, eventRows, eventPager);
  const contextRows = isAdministrator() ? element('div', undefined, 'stack') : null;
  if (contextRows) eventPanel.append(contextRows);
  let eventRequest = 0;
  let zoomBounds = null;
  let latestEventTime = null;
  const list = element('div', undefined, 'stack');
  const recordingPager = element('div', undefined, 'row');
  let recordingPages = [null];
  const segmentPanel = element('details');
  const segmentList = element('div', undefined, 'stack');
  segmentPanel.append(element('summary', 'Recording segments'), segmentList);
  let segmentRequest = 0;
  const player = element('section', undefined, 'player');
  const time = element('h2', 'Historical playback');
  const feed = element('div', undefined, 'feed');
  const img = element('img');
  img.alt = 'Historical recording';
  img.hidden = true;
  feed.append(img);
  const controls = element('div', undefined, 'row');
  const slider = element('input');
  slider.type = 'range';
  slider.min = '0';
  slider.max = '0';
  slider.value = '0';
  slider.setAttribute('aria-label', 'Recorded frame');
  const speed = element('select');
  speed.setAttribute('aria-label', 'Playback speed');
  for (const value of ['0.5', '1', '2']) { const option = element('option', value + '×'); option.value = value; speed.append(option); }
  speed.value = '1';
  const evidence = element('output');
  let rows = [];
  let playing = 0;
  let displayedFrame = null;
  let protectionButton = null;
  let deleteButton = null;
  const bookmarks = isAdministrator() ? element('details') : null;
  const cameraNames = new Map();
  const bookmarkList = element('div', undefined, 'stack');
  const bookmarkEditor = element('div', undefined, 'row');
  const bookmarkLabel = bookmarks ? input(bookmarkEditor, 'Bookmark label') : null;
  const clipControls = profile.exports ? element('div', undefined, 'row') : null;
  let clipStart = null;
  let clipEnd = null;
  let resetClip = null;
  let bookmarkRequest = 0;
  let filters = '';
  function setDisplayedFrame(frame) {
    if (bookmarks) {
      bookmarkEditor.hidden = !frame;
      if (displayedFrame?.id !== frame?.id) bookmarkLabel.value = '';
    }
    displayedFrame = frame;
    if (deleteButton) deleteButton.hidden = !frame || Boolean(frame.protected);
    if (protectionButton) {
      protectionButton.hidden = !frame;
      protectionButton.textContent = frame?.protected ? 'Unprotect frame' : 'Protect frame';
    }
  }
  const stopPlayback = () => { playing++; clearTimeout(playbackTimer); };
  async function show(index) {
    const serial = ++playbackRequest;
    evidence.textContent = '';
    if (!rows[index]) return;
    const frame = rows[index];
    try {
      const blob = await request('recordings/frame?id=' + frame.id, undefined, true);
      if (!current(id) || serial !== playbackRequest) return;
      paint(img, blob);
      slider.value = index;
      setDisplayedFrame(frame);
      time.textContent = 'Historical · ' + localTime(frame.received_at);
    } catch (error) {
      if (current(id) && serial === playbackRequest) {
        clearImage(img);
        setDisplayedFrame(null);
        time.textContent = 'Historical frame unavailable';
        message(error.message);
      }
    }
  }
  async function play(index, run) {
    if (playing !== run || !current(id) || index >= rows.length - 1) return;
    const delay = rows[index + 1].received_at - rows[index].received_at;
    if (delay > 5000) {
      message('Recording gap. Select a later frame to continue.');
      return;
    }
    await show(index + 1);
    if (playing === run && current(id)) playbackTimer = setTimeout(() => play(index + 1, run), Math.max(100, delay / Number(speed.value)));
  }
  slider.addEventListener('input', () => { stopPlayback(); void show(Number(slider.value)); });
  controls.append(action('Play', () => { stopPlayback(); return play(Number(slider.value), playing); }),
    action('Pause', stopPlayback), slider, speed);
  if (profile.exports) controls.append(action('Verify evidence', async () => {
      const frame = displayedFrame;
      if (!frame) return;
      const result = await request('evidence?id=' + frame.id);
      if (current(id) && displayedFrame === frame) evidence.textContent = (result.verified ? 'Verified · ' : 'Digest mismatch · ') + result.frame.digest;
    }), action('Download frame', async () => {
      const frame = displayedFrame;
      if (!frame) return;
      const blob = await request('export/frame?id=' + frame.id, undefined, true);
      if (!current(id)) return;
      const url = URL.createObjectURL(blob);
      urls.add(url);
      const link = element('a');
      link.href = url;
      link.download = frame.id + '.jpg';
      link.click();
      setTimeout(() => {
        URL.revokeObjectURL(url);
        urls.delete(url);
      }, 30000);
    }));
  if (clipControls) {
    const status = element('output');
    status.setAttribute('aria-label', 'Clip selection');
    const download = action('Download MP4 clip', async () => {
      if (!clipStart || !clipEnd) return;
      const response = await requestResponse('export/clip', {first_frame: clipStart.id, last_frame: clipEnd.id}, 35000);
      const blob = await response.blob();
      if (current(id)) downloadReport(blob, 'watchtower-clip.mp4');
    });
    resetClip = () => {
      clipStart = null;
      clipEnd = null;
      update();
    };
    const clear = action('Clear clip selection', resetClip);
    const last = action('Set clip end', () => {
      if (!clipStart || !displayedFrame) return;
      clipEnd = displayedFrame;
      update();
    });
    function update() {
      const duration = clipEnd && clipEnd.received_at - clipStart.received_at;
      download.hidden = !(duration > 0 && duration <= 60000);
      clear.hidden = !clipStart;
      last.disabled = !clipStart;
      status.textContent = !clipStart ? 'Choose the first and last frame to export an MP4 derivative.'
        : !clipEnd ? 'Clip starts at ' + localTime(clipStart.received_at)
          : duration <= 0 || duration > 60000 ? 'Choose a later frame within 60 seconds.'
            : 'Selected clip · ' + (duration / 1000).toFixed(3) + ' seconds';
    }
    clipControls.append(action('Set clip start', () => {
      if (!displayedFrame) return;
      clipStart = displayedFrame;
      clipEnd = null;
      update();
    }), last, clear, download, status);
    update();
  }
  if (isAdministrator()) {
    protectionButton = action('Protect frame', async () => {
      const frame = displayedFrame;
      if (!frame) return;
      const protect = frame.protected ? 0 : 1;
      if (!protect && !window.confirm('Remove protection from this recording?')) return;
      await request('evidence', {id: frame.id, protected: protect});
      frame.protected = protect;
      if (current(id) && displayedFrame === frame) {
        setDisplayedFrame(frame);
        evidence.textContent = protect ? 'Frame protected from automatic retention.' : 'Frame protection removed.';
      }
    });
    deleteButton = action('Delete displayed frame', async () => {
      stopPlayback();
      const frame = displayedFrame;
      if (!frame || frame.protected) return;
      if (!window.confirm('Permanently delete the displayed recording from ' + localTime(frame.received_at) + '?')) return;
      playbackRequest++;
      const result = await request('recordings/delete', {id: frame.id, confirm: true});
      if (!current(id)) return;
      await refreshReview();
      if (current(id)) message(result.media_removal_pending ? 'Recording removed from playback. File removal is queued.' : 'Recording deleted.');
    });
    bookmarkLabel.required = true;
    bookmarkLabel.maxLength = 80;
    bookmarkEditor.append(action('Save bookmark', async () => {
      const frame = displayedFrame;
      if (!frame || !bookmarkLabel.reportValidity()) return;
      await request('recordings/bookmarks', {id: frame.id, action: 'save', label: bookmarkLabel.value.trim()});
      if (!current(id)) return;
      if (displayedFrame === frame) bookmarkLabel.value = '';
      if (bookmarks.open) await loadBookmarks();
      else bookmarks.open = true;
      if (current(id)) message('Bookmark saved.');
    }));
    setDisplayedFrame(null);
    controls.append(protectionButton, deleteButton);
  }
  player.append(time, feed, controls, evidence);
  if (clipControls) player.append(clipControls);
  if (bookmarks) player.append(bookmarkEditor);
  player.hidden = true;
  function recordingFilters() {
    const search = new URLSearchParams();
    if (camera.value) search.set('camera', camera.value);
    if (since.value) search.set('since', Date.parse(since.value));
    if (until.value) search.set('before', Date.parse(until.value));
    return search;
  }
  function reviewFilters() {
    const search = new URLSearchParams(filters);
    if (zoomBounds) {
      search.set('since', zoomBounds.from);
      search.set('before', zoomBounds.before);
    }
    return search;
  }
  function refreshReview(preferredFrame = '') {
    return Promise.all([load(null, preferredFrame), loadBookmarks(), loadSegments(), loadEvents()]);
  }
  function zoom(factor) {
    const search = reviewFilters();
    const ceiling = Date.now() + 1;
    const latest = rows.at(-1)?.received_at ?? latestEventTime;
    const before = Math.min(ceiling, Number(search.get('before') ?? (latest == null ? ceiling : latest + 1)));
    const earliest = rows[0]?.received_at ?? before - 300000;
    const from = Math.max(0, Math.min(before - 1, Number(search.get('since') ?? Math.min(earliest, before - 5000))));
    const fullWidth = Math.max(1, before - from);
    const width = factor < 1
      ? Math.min(fullWidth, Math.max(1000, Math.floor(fullWidth * factor)))
      : Math.min(ceiling, fullWidth * factor);
    const focus = displayedFrame?.received_at ?? Math.floor((from + before) / 2);
    const left = factor < 1 ? from : 0;
    const right = (factor < 1 ? before : ceiling) - width;
    const start = Math.max(left, Math.min(right, focus - Math.floor(width / 2)));
    zoomBounds = {from: start, before: start + width};
    return refreshReview(displayedFrame?.id);
  }
  function showTimeAxis(search) {
    const from = Number(search.get('since') ?? rows[0]?.received_at);
    const before = Number(search.get('before') ?? (rows.length ? rows.at(-1).received_at + 1 : undefined));
    timeAxis.replaceChildren();
    timeAxis.hidden = !(before > from);
    if (timeAxis.hidden) return;
    const track = element('div', undefined, 'timeline-axis-track');
    track.setAttribute('role', 'img');
    track.setAttribute('aria-label', rows.length + ' retained frame marks by station receipt time');
    for (const frame of rows) {
      const marker = element('span');
      marker.style.left = ((frame.received_at - from) / (before - from) * 100) + '%';
      track.append(marker);
    }
    const dates = element('div', undefined, 'timeline-axis-dates');
    dates.append(element('small', localTime(from)), element('small', localTime(before)));
    timeAxis.append(track, dates);
  }
  function showHistoryPager(pager, pages, next, label, loadPage) {
    async function changePage(stack) {
      await loadPage(stack);
      if (current(id)) pager.querySelector('button')?.focus({preventScroll: true});
    }
    if (pages.length > 1) pager.append(action('Newer ' + label, () => changePage(pages.slice(0, -1))));
    if (next) pager.append(action('Older ' + label, () => changePage([...pages, next])));
  }
  function loadEvents() {
    if (!eventPanel.open) return;
    const search = reviewFilters();
    if (eventZone.value.trim()) search.set('zone', eventZone.value.trim());
    const context = contextRows ? request('recordings/context?' + search) : null;
    if (eventType.value) search.set('kind', eventType.value);
    contextRows?.replaceChildren();
    return loadEventPage(search, [null], context);
  }
  async function loadEventPage(filters, pages, context = null) {
    const serial = ++eventRequest;
    const search = new URLSearchParams(filters);
    if (pages.at(-1)) search.set('cursor', pages.at(-1));
    eventRows.replaceChildren();
    eventPager.replaceChildren();
    const [{events: matches, next_cursor}, history] = await Promise.all([request('events?' + search), context]);
    if (!current(id) || !eventPanel.open || serial !== eventRequest) return;
    if (pages.length === 1) latestEventTime = matches[0]?.time ?? null;
    if (!matches.length) eventRows.append(element('p', 'No events match these filters.'));
    for (const event of matches) {
      const row = element('article', undefined, 'record');
      let detail;
      try { detail = JSON.parse(event.detail); } catch {}
      const objects = Array.isArray(detail?.objects) ? detail.objects : [];
      const zones = [...new Set([detail?.zone, ...objects.flatMap(object => object?.zones ?? [])].filter(Boolean))];
      row.append(element('h3', historyEventLabels[event.kind] || event.kind.replaceAll('_', ' ')),
        element('small', localTime(event.time)));
      if (zones.length) row.append(element('span', zones.join(', ')));
      if (event.footage_available && event.recording_received_at != null) {
        row.append(action('Open event recording', () => load({
          frame_id: event.frame_id, camera_id: event.camera_id, received_at: event.recording_received_at,
        })));
      } else row.append(element('span', 'No retained recording.', 'muted'));
      eventRows.append(row);
    }
    showHistoryPager(eventPager, pages, next_cursor, 'events', next => loadEventPage(filters, next));
    if (history) showContext(history);
  }
  function showContext(history) {
    function appendRecording(row, entry, label) {
      if (!entry.recording_id || entry.recording_received_at == null) {
        row.append(element('span', 'No retained recording.', 'muted'));
        return;
      }
      row.append(action(label, () => load({
        frame_id: entry.recording_id, camera_id: entry.camera_id, received_at: entry.recording_received_at,
      })));
    }
    contextRows.append(element('h2', 'Alert history'));
    if (!history.alerts.length) contextRows.append(element('p', 'No alerts opened in this range.'));
    if (history.alerts_has_more) contextRows.append(element('p', 'Showing the newest 50 alerts. Narrow the range to see earlier alerts.'));
    for (const alert of history.alerts) {
      const row = element('article', undefined, 'record');
      const status = alert.resolved_at ? alert.resolution.replaceAll('_', ' ') : alert.acknowledged_at ? 'Acknowledged' : 'Active';
      row.append(element('h3', alert.label), element('span', alert.severity + ' · ' + status),
        element('small', 'Opened ' + localTime(alert.opened_at) + ' · Last seen ' + localTime(alert.last_seen)));
      appendRecording(row, alert, 'Open alert recording');
      contextRows.append(row);
    }
    contextRows.append(element('h2', 'Intelligence findings'));
    if (!history.findings.length) contextRows.append(element('p', 'No elevated motion findings in this range.'));
    if (history.findings_has_more) contextRows.append(element('p', 'Showing the newest 50 findings. Narrow the range to see earlier findings.'));
    for (const finding of history.findings) {
      const row = element('article', undefined, 'record');
      const {baseline} = finding;
      row.append(element('h3', 'Elevated motion' + (finding.zone ? ' · ' + finding.zone : '')),
        element('span', (finding.provisional ? 'Provisional inference' : 'Inference for a closed UTC hour') + ' · ' +
          baseline.similar_window_events + ' observed motion events · Comparable-hour median ' + baseline.median),
        element('small', localTime(finding.from) + ' – ' + localTime(finding.to)));
      appendRecording(row, finding, 'Open finding recording');
      contextRows.append(row);
    }
  }
  async function loadBookmarks() {
    if (!bookmarks?.open) return;
    const serial = ++bookmarkRequest;
    const {bookmarks: saved} = await request('recordings/bookmarks?' + reviewFilters());
    if (!current(id) || !bookmarks.open || serial !== bookmarkRequest) return;
    bookmarkList.replaceChildren();
    if (!saved.length) bookmarkList.append(element('p', 'No bookmarks in this range.'));
    for (const bookmark of saved) {
      const row = element('article', undefined, 'record');
      row.append(element('h3', bookmark.label), element('span', cameraNames.get(bookmark.camera_id) || bookmark.camera_id),
        element('small', localTime(bookmark.received_at)));
      if (bookmark.footage_available) row.append(action('Open bookmark', () => load(bookmark)));
      else row.append(element('span', 'Recording unavailable.', 'muted'));
      row.append(action('Remove bookmark', async () => {
        if (!window.confirm('Remove the bookmark “' + bookmark.label + '”?')) return;
        await request('recordings/bookmarks', {id: bookmark.frame_id, action: 'remove'});
        if (current(id)) await loadBookmarks();
      }));
      bookmarkList.append(row);
    }
  }
  async function loadSegments() {
    if (!segmentPanel.open) return;
    const serial = ++segmentRequest;
    segmentList.replaceChildren();
    const search = reviewFilters();
    if (!search.has('camera')) return;
    search.set('group', 'segments');
    const {segments, has_more} = await request('recordings?' + search);
    if (!current(id) || !segmentPanel.open || serial !== segmentRequest) return;
    if (!segments.length) segmentList.append(element('p', 'No recording segments in this range.'));
    if (has_more) segmentList.append(element('p', 'Showing the newest 100 segments. Narrow the date range to see earlier segments.'));
    for (const segment of segments) {
      const row = element('article', undefined, 'record');
      row.append(element('h3', 'Segment starting ' + localTime(segment.started_at)),
        element('span', segment.segment_seconds + ' second window · ' + segment.frames + ' indexed frames'),
        element('small', 'First frame ' + localTime(segment.first_received_at) + ' · Last frame ' + localTime(segment.last_received_at)),
        action('Open segment', () => load(segment)));
      segmentList.append(row);
    }
  }
  segmentPanel.addEventListener('toggle', () => loadSegments().catch(error => { if (current(id)) message(error.message); }));
  eventControls.append(action('Filter events', loadEvents));
  eventPanel.addEventListener('toggle', () => loadEvents().catch(error => { if (current(id)) message(error.message); }));
  async function load(selection = null, preferredFrame = '', pages = [null]) {
    stopPlayback();
    resetClip?.();
    const serial = ++playbackRequest;
    clearImage(img);
    setDisplayedFrame(null);
    player.hidden = true;
    recordingPager.replaceChildren();
    const search = reviewFilters();
    const bookmark = selection?.frame_id ? selection : null;
    if (bookmark) {
      search.set('camera', bookmark.camera_id);
      search.set('since', bookmark.received_at);
      search.set('before', bookmark.received_at + 1);
    } else if (selection) {
      search.set('segment_start', selection.started_at);
      search.set('segment_seconds', selection.segment_seconds);
    } else if (pages.at(-1)) {
      search.set('cursor', pages.at(-1));
    }
    const response = await request('recordings?' + search);
    if (!current(id) || serial !== playbackRequest) return;
    rows = bookmark ? response.frames.filter(frame => frame.id === bookmark.frame_id) : response.frames.reverse();
    showTimeAxis(search);
    windowStatus.textContent = zoomBounds
      ? 'Zoomed to ' + localTime(zoomBounds.from) + ' – ' + localTime(zoomBounds.before)
      : 'Using the selected date range.';
    const gaps = rows.filter((frame, index) => index > 0 && frame.received_at - rows[index - 1].received_at > 5000).length;
    list.textContent = rows.length ? rows.length + ' retained frames · ' + localTime(rows[0].received_at) + ' to ' + localTime(rows.at(-1).received_at) : 'No recordings in this range.';
    if (gaps) list.append(element('p', gaps + (gaps === 1 ? ' recording gap longer than five seconds.' : ' recording gaps longer than five seconds.'), 'muted'));
    if (selection) {
      recordingPager.append(action('Return to recording results', () => load(null, '', recordingPages)));
    } else {
      recordingPages = pages;
      showHistoryPager(recordingPager, pages, response.next_cursor, 'recording frames', next => load(null, '', next));
    }
    if (bookmark && !rows.length) message('Linked recording unavailable.');
    if (!rows.length) return;
    slider.max = rows.length - 1;
    player.hidden = false;
    await show(Math.max(0, rows.findIndex(frame => frame.id === preferredFrame)));
  }
  filter.append(action('Load recordings', () => {
    const search = recordingFilters();
    if (search.has('since') && search.has('before') && Number(search.get('since')) >= Number(search.get('before'))) {
      message('Choose a To time later than From.');
      return;
    }
    filters = search.toString();
    zoomBounds = null;
    latestEventTime = null;
    return refreshReview();
  }));
  zoomControls.append(action('Zoom in', () => zoom(0.5)), action('Zoom out', () => zoom(2)),
    action('Reset zoom', () => {
      zoomBounds = null;
      return refreshReview(displayedFrame?.id);
    }), windowStatus);
  workspace.append(filter, zoomControls, timeAxis, segmentPanel, eventPanel, list, recordingPager, player);
  if (bookmarks) {
    bookmarks.append(element('summary', 'Bookmarks'), bookmarkList);
    bookmarks.addEventListener('toggle', () => loadBookmarks().catch(error => { if (current(id)) message(error.message); }));
    workspace.append(bookmarks);
  }
  const response = await request('cameras');
  if (!current(id)) return;
  for (const row of response.cameras) {
    cameraNames.set(row.id, row.name);
    const option = element('option', row.name);
    option.value = row.id;
    camera.append(option);
  }
  filters = recordingFilters().toString();
  await load();
}

async function events(id) {
  heading('Events');
  const [observations, registry, summary] = await Promise.all([
    request('events'), request('cameras'), isAdministrator() ? request('intelligence') : null,
  ]);
  if (!current(id)) return;
  const names = new Map(registry.cameras.map((camera) => [camera.id, camera.name]));
  if (summary) workspace.append(element('p', summary.motion.reduce((sum, row) => sum + row.events, 0) + ' observed motion events in the last 24 hours.', 'metrics'));
  const list = element('div', undefined, 'stack');
  workspace.append(list);
  if (!observations.events.length) list.append(element('p', 'No events.'));
  for (const finding of summary?.findings ?? []) list.append(motionFindingCard(finding, names, 'h2'));
  for (const observation of observations.events) {
    const detail = JSON.parse(observation.detail);
    const row = element('article', undefined, 'record');
    const transition = ['object_enter', 'object_exit', 'package_presence_changed', 'equipment_presence_changed'].includes(observation.kind);
    const title = observation.kind === 'motion' ? detail.zone : (historyEventLabels[observation.kind] || observation.kind.replaceAll('_', ' '));
    row.append(element('h2', title), element('span', names.get(observation.camera_id) || observation.camera_id),
      element('small', localTime(observation.time)));
    if (transition) row.append(element('span', [detail.zone, detail.class, detail.transition === 'enter' ? 'Presence confirmed' : 'Absence confirmed'].join(' · ')));
    if (observation.kind === 'motion') row.append(element('span', Math.round(detail.changed_fraction * 100) + '% of samples changed'));
    if (observation.kind === 'exposure_change') row.append(element('span', [detail.zone, detail.direction].filter(Boolean).join(' · ')));
    if (observation.kind === 'object') for (const observed of detail.objects) {
      row.append(element('span', observed.label + ' ' + Math.round(observed.confidence * 100) + '%' +
        (observed.zones.length ? ' · ' + observed.zones.join(', ') : '')));
    }
    if (observation.footage_available) row.append(action('Show frame', async () => {
      const blob = await request('recordings/frame?id=' + observation.frame_id, undefined, true);
      if (!current(id)) return;
      let img = row.querySelector('img');
      if (!img) { img = element('img'); img.width = 240; img.alt = 'Historical motion frame'; row.append(img); }
      paint(img, blob);
    }));
    if (isAdministrator() && !observation.acknowledged) row.append(action('Acknowledge', async () => {
      await request('events/ack', {id: observation.id});
      await openPanel('events');
    }));
    if (isAdministrator() && observation.footage_available) {
      const retention = element('details');
      retention.append(element('summary', 'Recording retention'));
      const hours = input(retention, 'Retention hours (blank uses camera policy)', observation.retention_hours ?? '');
      hours.type = 'number';
      hours.min = 1;
      hours.max = 8760;
      retention.append(action('Save event retention', async () => {
        if (!hours.reportValidity()) return;
        await request('events/retention', {id: observation.id, retention_hours: hours.value === '' ? null : hours.valueAsNumber});
        if (current(id)) message('Event retention saved.');
      }));
      row.append(retention);
    }
    list.append(row);
  }
}

async function storage(id) {
  heading('Storage & diagnostics');
  const [data, detector] = await Promise.all([request('diagnostics'), request('detectors')]);
  if (!current(id)) return;
  workspace.append(action('Download diagnostic receipt', async () => {
    const receipt = await request('diagnostic-receipt', undefined, true);
    if (current(id)) downloadReport(receipt, 'watchtower-diagnostic-receipt.json');
  }));
  if (data.media_available === false) workspace.append(element('p', 'Recording volume unavailable. Reconnect it to resume recording and retention.', 'metrics'));
  const volume = data.media_filesystem;
  if (volume) {
    workspace.append(element('p', 'Recording filesystem · ' + formatBytes(volume.used_bytes) + ' used of ' +
      formatBytes(volume.total_bytes) + ' · ' + formatBytes(volume.available_bytes) + ' available to Watchtower', 'metrics'));
    if (volume.read_only) workspace.append(element('p', 'Recording volume is mounted read-only.', 'metrics'));
  } else if (data.media_available) {
    workspace.append(element('p', 'Recording filesystem capacity unavailable.', 'metrics'));
  }
  if (data.recording_forecast) {
    const forecast = data.recording_forecast;
    const section = element('section', undefined, 'setting');
    section.append(element('h2', 'Recording storage forecast'));
    if (forecast.state === 'collecting') {
      section.append(element('p', 'Collecting at least five minutes of recording history.'));
    } else if (forecast.state === 'no_recordings') {
      section.append(element('p', 'No recordings in the measured period. The station has no rate to project.'));
    } else {
      const size = bytes => {
        if (bytes >= 1048576) return formatBytes(bytes);
        if (bytes >= 1024) return (bytes / 1024).toLocaleString(undefined, {maximumFractionDigits: 1}) + ' KiB';
        return bytes.toLocaleString() + ' B';
      };
      section.append(element('p', size(forecast.bytes_per_day) + ' per day at the measured recording rate.', 'metrics'));
      const duration = seconds => {
        if (seconds === 0) return 'now';
        if (seconds < 60) return 'in less than a minute';
        if (seconds < 3600) return 'in about ' + Math.round(seconds / 60) + ' min';
        if (seconds < 86400) return 'in about ' + Math.round(seconds / 3600) + ' hr';
        const days = Math.round(seconds / 86400);
        return 'in about ' + days.toLocaleString() + (days === 1 ? ' day' : ' days');
      };
      const limits = element('ul');
      limits.append(element('li', 'Unused media quota · ' + size(forecast.quota_headroom_bytes) +
        ' · reaches its limit ' + duration(forecast.seconds_to_quota)));
      if (forecast.seconds_to_filesystem_limit !== null) {
        limits.append(element('li', 'Writable filesystem space · ' + size(forecast.filesystem_headroom_bytes) +
          ' · reaches its limit ' + duration(forecast.seconds_to_filesystem_limit)));
      }
      section.append(limits, element('p', 'Measured from ' + localTime(forecast.window_from) + ' to ' + localTime(forecast.window_to) +
        '. Estimates assume this workload continues and no space is reclaimed.', 'muted'));
    }
    workspace.append(section);
  }
  if (data.recording_write_incidents_last_24h?.length) {
    const categories = {
      volume_unavailable: 'volume unavailable', space_exhausted: 'filesystem space exhausted',
      read_only: 'read-only volume', permission_denied: 'write permission denied',
      destination_exists: 'destination exists', io_error: 'I/O error', publisher_timeout: 'publisher timeout',
      media_quota_full: 'station media quota reached',
    };
    const breakdown = data.recording_write_incidents_last_24h.map(row =>
      row.incidents.toLocaleString() + ' ' + (categories[row.category] || 'unclassified'));
    workspace.append(element('p', 'Recording write incidents in the last 24 hours · ' + breakdown.join(' · '), 'metrics'));
  }
  const usage = data.station_process;
  if (usage?.average_cpu_percent_one_core != null) workspace.append(element('p',
    'Station CPU since start · ' + usage.average_cpu_percent_one_core.toLocaleString() + '% of one core', 'metrics'));
  if (usage?.peak_rss_bytes != null) workspace.append(element('p',
    'Station peak resident memory · ' + formatBytes(usage.peak_rss_bytes), 'metrics'));
  const gateway = data.gateway;
  if (gateway?.state === 'online') {
    const ingress = gateway.ingress;
    workspace.append(element('p', 'LAN gateway · ' + ingress.in_flight + '/' + ingress.capacity + ' active requests · ' +
      ingress.busy_responses + ' busy responses · ' + gateway.upstream_errors + ' upstream errors', 'metrics'));
    const workers = gateway.vision_workers;
    workspace.append(element('p', workers ? 'Native Vision workers · ' + workers.in_flight + '/' +
      workers.capacity + ' active · ' + workers.busy_responses + ' busy responses · ' +
      workers.sampled + ' samples · ' + workers.failed + ' failed samples' : 'Native Vision workers disabled.', 'metrics'));
    const visionFailures = {
      preparation_failed: 'input preparation', model_verification_failed: 'model verification',
      timeout: 'timeout', canceled: 'canceled', execution_failed: 'detector execution', invalid_output: 'invalid output',
    };
    const reasons = Object.entries(visionFailures)
      .filter(([key]) => workers?.failure_reasons?.[key] > 0)
      .map(([key, label]) => label + ' (' + workers.failure_reasons[key].toLocaleString() + ')');
    if (reasons.length) workspace.append(element('p', 'Vision failure reasons · ' + reasons.join(' · '), 'metrics'));
  } else if (gateway?.state === 'unavailable') {
    workspace.append(element('p', 'LAN gateway diagnostics unavailable.', 'metrics'));
  }
  workspace.append(element('p', data.media_bytes.toLocaleString() + ' bytes of media · ' + data.recorded_frames + ' recorded frames · ' + data.unacknowledged_events + ' unacknowledged events', 'metrics'));
  const config = element('section', undefined, 'setting');
  const hours = input(config, 'Retention hours', data.settings.retention_hours);
  hours.type = 'number';
  const quota = input(config, 'Media quota in bytes', data.settings.quota_bytes);
  quota.type = 'number';
  const motion = element('input');
  motion.type = 'checkbox';
  motion.checked = data.settings.motion_enabled === 1;
  labeled(config, 'Motion processing', motion);
  const objects = element('input');
  objects.type = 'checkbox';
  objects.checked = data.settings.object_enabled === 1;
  objects.disabled = detector.models.length === 0 && !objects.checked;
  labeled(config, 'Local object detection', objects);
  const choices = detector.models.map(model => [model.id, model.id === 'apple-vision'
    ? 'Apple Vision (person and animal)' : 'Core ML ' + model.version + ' · ' + model.id.slice(0, 12)]);
  if (!choices.some(([value]) => value === detector.selected)) choices.push([detector.selected, 'Previously selected detector is unavailable']);
  const selected = selectControl(config, 'Object detector', choices);
  selected.value = detector.selected;
  const interval = input(config, 'Inference interval (ms)', data.settings.object_interval_ms);
  interval.type = 'number';
  interval.min = 4000;
  interval.max = 12000;
  const confidence = input(config, 'Global confidence floor (%)', data.settings.object_confidence_percent);
  confidence.type = 'number';
  confidence.min = 30;
  confidence.max = 99;
  if (detector.hardware) {
    const hardware = detector.hardware;
    config.append(element('small', hardware.architecture + ' · ' + hardware.logical_cpus + ' logical CPUs · Imported models use CPU only.'));
  }
  const status = element('p', '', 'muted');
  function describeDetector() {
    const model = detector.models.find(item => item.id === selected.value);
    const sample = detector.metrics.find(item => item.model === selected.value);
    status.textContent = model ? 'Approved labels: ' + model.labels.join(', ') + ' · License: ' + model.license : 'Install a compatible detector on the station.';
    if (sample) status.textContent += ' · ' + sample.successes + '/' + sample.attempts + ' samples succeeded · mean ' +
      Math.round(sample.total_ms / sample.attempts) + ' ms · last: ' + sample.latest_state;
  }
  selected.addEventListener('change', describeDetector);
  describeDetector();
  config.append(status);
  config.append(action('Apply storage policy', async () => {
    const result = await request('storage', {retention_hours: Number(hours.value), quota_bytes: Number(quota.value), motion_enabled: Number(motion.checked), object_enabled: Number(objects.checked), object_model: selected.value, object_interval_ms: Number(interval.value), object_confidence_percent: Number(confidence.value)});
    await openPanel('storage');
    if (result.media_available === false) message('Storage policy saved. Reconnect the recording volume to apply retention.');
    else if (!result.within_quota) message('Protected footage prevents reaching the quota.');
  }));
  const counts = element('ul');
  for (const cameras of data.camera_states) counts.append(element('li', cameras.source + ' · ' + cameras.state + ' · ' + cameras.count));
  for (const job of data.maintenance) counts.append(element('li', job.job + ' · Last run ' + localTime(job.last_run) + ' · ' + job.runs + ' runs'));
  counts.append(element('li', data.pending_media_removals + ' pending file removals'));
  workspace.append(config, counts);
}

async function viewers(id) {
  heading('Viewer sessions');
  const [{sessions}, {cameras: registry}] = await Promise.all([request('viewer-sessions'), request('cameras')]);
  if (!current(id)) return;
  const panel = element('section', undefined, 'setting');
  const name = input(panel, 'Session label');
  const role = labeled(panel, 'Permission', element('select'));
  for (const [value, label] of [['live', 'Live only'], ['review', 'Live and recordings'], ['export', 'Live, recordings and export']]) {
    const option = element('option', label);
    option.value = value;
    role.append(option);
  }
  const hours = input(panel, 'Expires after (hours)', '8');
  hours.type = 'number';
  hours.min = '1';
  hours.max = '168';

  const grants = element('fieldset');
  grants.append(element('legend', 'Cameras'));
  const controls = registry.filter((camera) => ['active', 'disabled'].includes(camera.state)).map((camera) => {
    const control = element('input');
    control.type = 'checkbox';
    control.value = camera.id;
    const label = element('label');
    label.append(control, document.createTextNode(' ' + camera.name));
    grants.append(label);
    return control;
  });
  if (!controls.length) grants.append(element('p', 'Approve a camera before creating a viewer session.'));
  panel.append(grants);
  const issued = element('output');
  issued.setAttribute('aria-label', 'Issued viewer token');
  issued.setAttribute('aria-live', 'polite');
  const list = element('div', undefined, 'stack');

  function showIssued(result) {
    issued.textContent = result.token + ' · Expires ' + localTime(result.expires_at);
  }

  async function renderSessions() {
    const data = await request('viewer-sessions');
    if (!current(id)) return;
    draw(data.sessions);
  }

  function draw(rows) {
    list.replaceChildren();
    if (!rows.length) list.append(element('p', 'No active viewer sessions.'));
    for (const entry of rows) {
      const row = element('article', undefined, 'setting');
      row.append(element('h2', entry.label), element('p', entry.role + ' · ' + entry.cameras.length + ' cameras · Expires ' + localTime(entry.expires_at)));
      const buttons = element('div', undefined, 'row');
      buttons.append(action('Rotate token', async () => {
        if (!window.confirm('Replace this viewer token? The current token will stop working.')) return;
        const result = await request('viewer-sessions', {action: 'rotate', id: entry.id});
        if (current(id)) showIssued(result);
      }), action('Revoke session', async () => {
        if (!window.confirm('Revoke this viewer session?')) return;
        await request('viewer-sessions', {action: 'revoke', id: entry.id});
        issued.textContent = '';
        await renderSessions();
      }));
      row.append(buttons);
      list.append(row);
    }
  }

  panel.append(action('Create viewer session', async () => {
    const cameras = controls.filter((control) => control.checked).map((control) => control.value);
    if (!cameras.length) throw new Error('Select at least one camera.');
    const result = await request('viewer-sessions', {action: 'create', label: name.value, role: role.value, hours: Number(hours.value), cameras});
    if (!current(id)) return;
    showIssued(result);
    await renderSessions();
  }), element('p', 'Copy the issued token for the viewer. It is shown once.'), issued);
  workspace.append(panel, list);
  draw(sessions);
}

const alertKinds = {
  motion: 'Motion', object: 'Object', zone: 'Zone activity', package: 'Package classification',
  camera_offline: 'Camera offline', recording_failure: 'Recording failure', storage: 'Storage',
  battery: 'Low battery', thermal: 'Thermal level', finding: 'Intelligence finding', summary: 'Daily summary',
};

function setAlertCount(count) {
  $('[data-panel="alerts"]').textContent = count > 0 ? 'Alerts (' + count + ')' : 'Alerts';
}

function setAlertNotice(notice) {
  const key = notice ? notice.id + ':' + notice.last_notice : null;
  if (key === noticeKey) return;
  noticeKey = key;
  const banner = $('#alert-notice');
  banner.hidden = !notice;
  banner.textContent = notice ? notice.label + ' · ' + notice.severity : '';
}

async function refreshAlertCount() {
  const issued = credential;
  const poll = ++alertPoll;
  try {
    const result = await request('alerts/count');
    if (issued === credential && poll === alertPoll && isAdministrator()) {
      setAlertCount(result.unread);
      setAlertNotice(result.notice);
      showDesktopAlert(result.notice);
    }
  } catch {}
}

function desktopAlertLabel() {
  return desktopAlerts ? 'Disable desktop alerts' : 'Enable desktop alerts';
}

function closeDesktopAlert() {
  if (!desktopAlerts?.notification) return;
  desktopAlerts.notification.close();
  desktopAlerts.notification = null;
}

function stopDesktopAlerts() {
  closeDesktopAlert();
  desktopAlerts = null;
  const button = $('#desktop-alerts');
  if (button) button.textContent = desktopAlertLabel();
}

function showDesktopAlert(notice) {
  if (!desktopAlerts) return;
  if (Notification.permission !== 'granted') {
    stopDesktopAlerts();
    return;
  }
  if (!notice || notice.last_notice < desktopAlerts.lastNotice) {
    closeDesktopAlert();
    return;
  }
  if (notice.last_notice === desktopAlerts.lastNotice) return;
  desktopAlerts.lastNotice = notice.last_notice;
  try {
    closeDesktopAlert();
    const notification = new Notification('Watchtower alert', {
      body: 'Open Command to review the alert.',
      tag: 'watchtower-alert',
    });
    desktopAlerts.notification = notification;
    notification.onclick = () => {
      if (!isAdministrator() || desktopAlerts?.notification !== notification) return;
      window.focus();
      closeDesktopAlert();
      void openPanel('alerts');
    };
  } catch {
    stopDesktopAlerts();
    message('This browser could not display desktop alerts.');
  }
}

function selectControl(section, label, options) {
  const control = labeled(section, label, element('select'));
  control.setAttribute('aria-label', label);
  for (const [value, text] of options) {
    const option = element('option', text);
    option.value = value;
    control.append(option);
  }
  return control;
}

function numberControl(section, label, value, minimum, maximum) {
  const control = input(section, label, String(value));
  control.type = 'number';
  control.min = String(minimum);
  control.max = String(maximum);
  return control;
}

async function alerts(id) {
  heading('Alerts');
  const filter = element('div', undefined, 'row');
  const state = selectControl(filter, 'Show alerts', [['active', 'Active'], ['resolved', 'Resolved'], ['all', 'All']]);
  if (window.isSecureContext && typeof Notification === 'function') {
    const desktop = action(desktopAlertLabel(), async () => {
      if (desktopAlerts) {
        stopDesktopAlerts();
        message('Desktop alerts disabled.');
        return;
      }
      if (await Notification.requestPermission() !== 'granted') {
        if (current(id)) message('Desktop alerts require permission in your browser.');
        return;
      }
      const {notice} = await request('alerts/count');
      if (!current(id) || !isAdministrator()) return;
      desktopAlerts = {lastNotice: notice?.last_notice ?? 0, notification: null};
      desktop.textContent = desktopAlertLabel();
      message('Desktop alerts enabled for this Command session.');
    });
    desktop.id = 'desktop-alerts';
    filter.append(desktop);
  }
  const list = element('div', undefined, 'stack');
  const settings = element('details');
  settings.append(element('summary', 'Alert policies and maintenance'));
  workspace.append(filter, list, settings);
  let refresh = 0;

  async function load() {
    const serial = ++refresh;
    const {alerts: incidents, unread} = await request('alerts?state=' + state.value);
    if (!current(id) || refresh !== serial) return;
    setAlertCount(unread);
    list.replaceChildren();
    if (!incidents.length) list.append(element('p', 'No ' + (state.value === 'all' ? '' : state.value + ' ') + 'alerts.'));
    for (const incident of incidents) {
      const card = element('article', undefined, 'setting');
      const status = incident.resolved_at ? String(incident.resolution).replaceAll('_', ' ') : (incident.acknowledged_at ? 'Acknowledged' : 'New');
      card.append(element('h2', incident.label),
        element('p', [incident.severity, incident.camera_name || 'Station', status].join(' · ')),
        element('small', incident.occurrences + ' observations · Last seen ' + localTime(incident.last_seen)));
      const detail = JSON.parse(incident.detail);
      if (incident.kind === 'summary') card.append(element('p', detail.alerts + ' alerts opened during the prior UTC day. ' + detail.unacknowledged + ' are unacknowledged.'));
      else {
        const description = detail.zone || detail.category || (detail.value === undefined ? detail.reason : detail.value + ' · Threshold ' + detail.threshold);
        if (description) card.append(element('p', String(description).replaceAll('_', ' ')));
      }
      if (!incident.resolved_at) {
        const buttons = element('div', undefined, 'row');
        for (const [label, operation] of [['Acknowledge', 'acknowledge'], ['Resolve', 'resolve'], ['False positive', 'false_positive']]) {
          if (operation === 'acknowledge' && incident.acknowledged_at) continue;
          buttons.append(action(label, async () => {
            await request('alerts', {id: incident.id, action: operation});
            await Promise.all([load(), refreshAlertCount()]);
          }));
        }
        card.append(buttons);
      }
      list.append(card);
    }
  }

  state.addEventListener('change', () => { void load().catch((error) => message(error.message)); });
  filter.append(action('Refresh alerts', load));
  const [{rules, kinds, detector_labels: detectorLabels}, {windows}, {cameras: registry}] = await Promise.all([
    request('alert-rules'), request('alert-windows'), request('cameras'), load(),
  ]);
  if (!current(id)) return;
  const cameras = [['', 'All eligible cameras'], ...registry.map((camera) => [camera.id, camera.name])];
  const names = new Map(cameras);
  settings.append(element('h2', 'Rules'));
  const ruleOptions = (preferences) => {
    const form = element('section', undefined, 'setting');
    const label = input(form, 'Rule label', preferences?.label || '');
    const observations = kinds.filter((value) => {
      if (preferences?.kind === value) return true;
      if (value === 'object') return detectorLabels.length > 0;
      if (value === 'package') return detectorLabels.includes('package') || detectorLabels.includes('parcel');
      return true;
    });
    const kind = selectControl(form, 'Observation', observations.map((value) => [value, alertKinds[value]]));
    const camera = selectControl(form, 'Rule camera', cameras);
    const selector = input(form, 'Exact category, zone, finding or storage key', preferences?.selector || '');
    const severity = selectControl(form, 'Severity', [['info', 'Info'], ['warning', 'Warning'], ['critical', 'Critical']]);
    const cooldown = numberControl(form, 'Cooldown in seconds', preferences?.cooldown_seconds ?? 300, 0, 86400);
    const from = numberControl(form, 'Start hour (UTC)', preferences?.start_hour ?? 0, 0, 23);
    const until = numberControl(form, 'End hour (UTC)', preferences?.end_hour ?? 24, 0, 24);
    const threshold = numberControl(form, 'Battery percent or thermal level', preferences?.threshold ?? 0, 0, 100);
    severity.value = preferences?.severity || 'warning';
    if (preferences) {
      kind.value = preferences.kind;
      camera.value = preferences.camera_id || '';
      for (const field of [kind, camera, selector]) field.disabled = true;
    }
    function fields(setThreshold) {
      const hasSelector = ['object', 'zone', 'finding', 'storage'].includes(kind.value);
      const hasThreshold = ['battery', 'thermal'].includes(kind.value);
      selector.parentElement.hidden = !hasSelector;
      threshold.parentElement.hidden = !hasThreshold;
      camera.parentElement.hidden = ['storage', 'summary'].includes(kind.value);
      if (setThreshold && hasThreshold) threshold.value = kind.value === 'battery' ? '20' : '3';
    }
    kind.addEventListener('change', () => fields(true));
    fields(false);
    form.append(action(preferences ? 'Save rule' : 'Create alert rule', async () => {
      await request('alert-rules', {
        action: preferences ? 'update' : 'create', ...(preferences ? {id: preferences.id} : {}),
        label: label.value, kind: kind.value, camera_id: camera.parentElement.hidden ? null : (camera.value || null),
        selector: selector.parentElement.hidden ? '' : selector.value, severity: severity.value,
        cooldown_seconds: Number(cooldown.value), start_hour: Number(from.value), end_hour: Number(until.value),
        ...(threshold.parentElement.hidden ? {} : {threshold: Number(threshold.value)}),
      });
      await reopenPolicies();
    }));
    return form;
  };

  async function reopenPolicies() {
    await openPanel('alerts');
    const policies = workspace.querySelector('details');
    if (panel === 'alerts' && policies) policies.open = true;
  }

  for (const rule of rules) {
    const row = element('details');
    row.append(element('summary', rule.label + ' · ' + alertKinds[rule.kind] + (rule.enabled ? '' : ' · Off')),
      ruleOptions(rule), action(rule.enabled ? 'Disable rule' : 'Enable rule', async () => {
        await request('alert-rules', {action: 'set_enabled', id: rule.id, enabled: rule.enabled ? 0 : 1});
        await reopenPolicies();
      }));
    settings.append(row);
  }
  const create = element('details');
  create.append(element('summary', 'New alert rule'), ruleOptions(null));
  settings.append(create, element('h2', 'Maintenance windows'));
  for (const window of windows) {
    const row = element('section', undefined, 'setting');
    row.append(element('strong', window.reason), element('p', (names.get(window.camera_id) || 'Station') + ' · ' +
      localTime(window.starts_at) + ' to ' + localTime(window.ends_at)), action('Remove window', async () => {
      await request('alert-windows', {action: 'remove', id: window.id});
      await reopenPolicies();
    }));
    settings.append(row);
  }
  const maintenance = element('details');
  maintenance.append(element('summary', 'New maintenance window'));
  const form = element('section', undefined, 'setting');
  const reason = input(form, 'Reason');
  const camera = selectControl(form, 'Window camera', [['', 'Entire station'], ...cameras.slice(1)]);
  const starts = input(form, 'Starts (local time)');
  const ends = input(form, 'Ends (local time)');
  starts.type = ends.type = 'datetime-local';
  form.append(action('Create maintenance window', async () => {
    await request('alert-windows', {reason: reason.value, camera_id: camera.value || null, starts_at: Date.parse(starts.value), ends_at: Date.parse(ends.value)});
    await reopenPolicies();
  }));
  maintenance.append(form);
  settings.append(maintenance);
  const refreshList = async () => {
    if (!current(id)) return;
    try { await load(); } catch (error) { if (current(id)) message(error.message); }
    if (current(id)) refreshTimer = setTimeout(refreshList, 10000);
  };
  refreshTimer = setTimeout(refreshList, 10000);
}

function downloadReport(blob, filename) {
  const url = URL.createObjectURL(blob);
  const link = element('a');
  link.href = url;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

const analystKinds = {
  motion: 'Motion',
  object: 'Object detection',
  camera_stale: 'Camera outage',
  camera_restored: 'Camera recovered',
  recording_write_failure: 'Recording write failure',
};
const analystErrors = {
  analyst_question_unsupported: 'Try an activity, movement, package, animal detection, camera outage, or recording interruption question.',
  analyst_camera_unavailable: 'Choose a camera you can review or use its exact registered name.',
  analyst_camera_ambiguous: 'More than one camera has that name. Select the intended camera.',
};

function analystEvidence(citation, id) {
  const item = element('li', undefined, 'setting');
  item.append(element('h3', citation.camera + ' · ' + analystKinds[citation.kind]),
    element('p', localTime(citation.time) + (citation.zone ? ' · ' + citation.zone : ''), 'muted'));
  if (citation.detection) {
    const {count, classes, model} = citation.detection;
    item.append(element('p', count + ' · ' + classes.join(', ') + (model ? ' · ' + model : '')));
  }
  if (citation.event_id) item.append(element('p', 'Event ' + citation.event_id, 'muted'));
  if (citation.alert_id) item.append(element('p', 'Alert ' + citation.alert_id, 'muted'));
  if (!citation.recording_id) {
    item.append(element('p', 'No retained recording is linked to this observation.', 'muted'));
    return item;
  }
  item.append(element('p', 'Recording ' + citation.recording_id + ' · ' + localTime(citation.recording_at), 'muted'));
  const preview = element('img');
  preview.alt = 'Recorded frame from ' + citation.camera;
  preview.hidden = true;
  const show = action('View cited frame', async () => {
    if (!preview.hidden) {
      clearImage(preview);
      preview.hidden = true;
      show.textContent = 'View cited frame';
      return;
    }
    const blob = await request('recordings/frame?id=' + encodeURIComponent(citation.recording_id), undefined, true);
    if (!current(id) || !item.isConnected) return;
    paint(preview, blob);
    preview.hidden = false;
    show.textContent = 'Hide cited frame';
  });
  const imageArea = element('div', undefined, 'command-preview');
  imageArea.append(preview);
  item.append(show, imageArea);
  return item;
}

async function analyst(id) {
  heading('Analyst');
  const {cameras: registry} = await request('cameras?brief=1');
  if (!current(id)) return;
  const form = element('form', undefined, 'setting');
  const camera = selectControl(form, 'Analyst camera', [['', 'All authorized cameras'], ...registry.map(row => [row.id, row.name])]);
  const question = input(form, 'Ask about activity');
  question.placeholder = 'Was a package delivered today?';
  question.maxLength = 250;
  question.required = true;
  const submit = element('button', 'Ask Analyst');
  form.append(submit);
  const examples = element('details');
  examples.append(element('summary', 'Example questions'));
  const list = element('ul');
  for (const example of ['When was movement detected in the garage?', 'How many animal detections occurred this week?', 'Which cameras experienced recording interruptions?', 'What about yesterday?']) {
    list.append(element('li', example));
  }
  examples.append(list);
  const history = element('div', undefined, 'stack');
  history.setAttribute('role', 'log');
  history.setAttribute('aria-label', 'Analyst conversation');
  workspace.append(form, examples, history);
  let context = null;
  camera.addEventListener('change', () => { context = null; });
  form.addEventListener('submit', async event => {
    event.preventDefault();
    const value = question.value.trim();
    if (!value || submit.disabled) return;
    submit.disabled = true;
    camera.disabled = true;
    message();
    try {
      const answer = await request('analyst', {question: value, camera_id: camera.value || null, context});
      if (!current(id)) return;
      context = answer.context;
      const turn = element('article', undefined, 'setting');
      const formatter = new Intl.DateTimeFormat(undefined, {dateStyle: 'medium', timeStyle: 'short', timeZone: 'UTC'});
      turn.append(element('h2', value),
        element('p', answer.count + ' · ' + answer.summary),
        element('p', formatter.format(answer.from) + ' to ' + formatter.format(answer.to) + ' UTC', 'muted'));
      const limits = element('ul');
      for (const line of answer.limitations) limits.append(element('li', line));
      turn.append(limits);
      if (answer.evidence.length) {
        const citations = element('details');
        const rows = element('ul', undefined, 'stack');
        citations.append(element('summary', 'Cited observations (' + answer.evidence.length + ')'), rows);
        for (const citation of answer.evidence) rows.append(analystEvidence(citation, id));
        turn.append(citations);
      }
      history.append(turn);
      if (history.children.length > 8) {
        for (const image of history.firstElementChild.querySelectorAll('img')) clearImage(image);
        history.firstElementChild.remove();
      }
      question.value = '';
      question.focus();
    } catch (error) {
      if (current(id)) message(analystErrors[error.code] || error.message);
    } finally {
      submit.disabled = false;
      camera.disabled = false;
    }
  });
}

function reportTable(rows) {
  const table = element('table', undefined, 'table');
  const columns = Object.keys(rows[0]).sort();
  const titles = element('tr');
  for (const key of columns) {
    const th = element('th', key.replaceAll('_', ' '));
    th.scope = 'col';
    titles.append(th);
  }
  const head = element('thead');
  head.append(titles);
  const body = element('tbody');
  for (const row of rows) {
    const values = element('tr');
    for (const key of columns) values.append(element('td', row[key] === null ? '—' : String(row[key])));
    body.append(values);
  }
  table.append(head, body);
  return table;
}

function renderWatchtowerReport(target, document) {
  target.replaceChildren(element('h2', document.title), element('p', localTime(document.from) + ' to ' + localTime(document.to)));
  const scope = document.camera_scope.map((camera) => camera.name).join(', ');
  target.append(element('p', scope ? 'Cameras · ' + scope : 'No camera records in scope.', 'muted'));
  for (const block of document.sections) {
    const section = element('section', undefined, 'setting');
    section.append(element('h3', block.name), element('small', 'Source · ' + block.source));
    section.append(block.rows.length ? reportTable(block.rows) : element('p', 'No retained observations.'));
    target.append(section);
  }
  for (const [title, entries] of [['Limitations', document.limitations], ['Recommendations', document.recommendations]]) {
    target.append(element('h3', title));
    const list = element('ul');
    for (const entry of entries) list.append(element('li', entry));
    target.append(list);
  }
}

async function reports(id) {
  heading('Reports');
  const [{types, schedules, cameras: registry}, {runs}] = await Promise.all([
    request('report-schedules'), request('report-runs'),
  ]);
  if (!current(id)) return;
  const allCameras = [['', 'All cameras'], ...registry.map((camera) => [camera.id, camera.name + (camera.state === 'revoked' ? ' (revoked)' : '')])];
  const reportTypes = types.map(({kind, title}) => [kind, title]);
  const formats = [['json', 'JSON'], ['markdown', 'Markdown'], ['csv', 'CSV'], ['html', 'Printable HTML'], ['packwrite', 'PackWrite brief (redacted)']];
  const controls = element('section', undefined, 'setting');
  const kind = selectControl(controls, 'Report type', reportTypes);
  const camera = selectControl(controls, 'Camera scope', allCameras);
  const from = input(controls, 'From (local time)');
  const to = input(controls, 'To (local time)');
  from.type = to.type = 'datetime-local';
  const format = selectControl(controls, 'Export format', formats);
  const redaction = selectControl(controls, 'Redaction', [['none', 'Original identifiers'], ['identifiers', 'Redact identifiers']]);
  const preview = element('section');
  function parameters() {
    return {kind: kind.value, camera_id: camera.value || null, redaction: redaction.value,
      ...(from.value ? {from: Date.parse(from.value)} : {}),
      ...(to.value ? {to: Date.parse(to.value)} : {})};
  }
  controls.append(action('Generate report', async () => {
    const document = await request('reports', parameters());
    if (current(id)) renderWatchtowerReport(preview, document);
  }), action('Download report', async () => {
    const selected = format.value;
    const query = {...parameters(), format: selected};
    const blob = await request('reports', query, true);
    const extension = selected === 'markdown' ? 'md' : selected;
    if (current(id)) downloadReport(blob, selected === 'packwrite' ? 'MEGA_PROMPT.md' : 'watchtower-' + query.kind + '.' + extension);
  }));
  workspace.append(controls, preview);

  const scheduler = element('details');
  const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
  scheduler.append(element('summary', 'Report schedules'), element('h2', 'Scheduled jobs'));
  for (const schedule of schedules) {
    const card = element('article', undefined, 'setting');
    const timing = schedule.cadence === 'weekly' ? weekdays[schedule.weekday] + 's' : 'Daily';
    card.append(element('strong', schedule.name),
      element('p', timing + ' · ' + schedule.hour + ':00 UTC · Last result ' + (schedule.last_status || 'pending')),
      action(schedule.enabled ? 'Disable schedule' : 'Enable schedule', async () => {
        await request('report-schedules', {action: 'set_enabled', id: schedule.id, enabled: schedule.enabled ? 0 : 1});
        await reopenScheduler();
      }));
    scheduler.append(card);
  }
  const form = element('section', undefined, 'setting');
  const name = input(form, 'Schedule name');
  const scheduledType = selectControl(form, 'Scheduled report type', reportTypes);
  const scheduledCamera = selectControl(form, 'Scheduled camera', allCameras);
  const cadence = selectControl(form, 'Frequency', [['daily', 'Daily'], ['weekly', 'Weekly']]);
  const weekday = selectControl(form, 'Weekday (UTC)', weekdays.map((day, index) => [String(index), day]));
  weekday.value = '1';
  weekday.parentElement.hidden = true;
  cadence.addEventListener('change', () => { weekday.parentElement.hidden = cadence.value !== 'weekly'; });
  const hour = numberControl(form, 'Hour (UTC)', 8, 0, 23);
  const newJob = element('details');
  newJob.append(element('summary', 'New report schedule'), form);
  form.append(action('Create report schedule', async () => {
    await request('report-schedules', {name: name.value, kind: scheduledType.value, camera_id: scheduledCamera.value || null, cadence: cadence.value, weekday: Number(weekday.value), hour: Number(hour.value)});
    await reopenScheduler();
  }));
  scheduler.append(newJob, action('Run due schedules', async () => {
    await request('report-maintenance', {});
    await reopenScheduler();
  }));
  scheduler.append(element('h2', 'Report history'));
  if (!runs.length) scheduler.append(element('p', 'No scheduled reports have run.'));
  for (const run of runs) {
    const card = element('article', undefined, 'setting');
    card.append(element('strong', run.name), element('p', run.status + ' · ' + localTime(run.generated_at)));
    if (run.status === 'complete') {
      const fileFormat = selectControl(card, 'Saved report format', formats);
      const privacy = selectControl(card, 'Saved report redaction', [['none', 'Original identifiers'], ['identifiers', 'Redact identifiers']]);
      card.append(action('Download saved report', async () => {
        const selected = fileFormat.value;
        const blob = await request('report-runs', {id: run.id, format: selected, redaction: privacy.value}, true);
        const extension = selected === 'markdown' ? 'md' : selected;
        if (current(id)) downloadReport(blob, selected === 'packwrite' ? 'MEGA_PROMPT.md' : 'watchtower-' + run.kind + '-' + run.id + '.' + extension);
      }));
    }
    scheduler.append(card);
  }
  workspace.append(scheduler);
  async function reopenScheduler() {
    await openPanel('reports');
    const refresh = workspace.querySelector('details');
    if (panel === 'reports' && refresh) refresh.open = true;
  }
}

const workflowLabels = {
  'recording-window': 'Recording window',
  'recording-pause': 'Recording pause',
  'camera-diagnostics': 'Camera diagnostics',
  'camera-health': 'Camera health check',
  'report': 'Report',
  'intelligence-briefing': 'Intelligence briefing',
  'retention': 'Recording retention',
  'storage-maintenance': 'Storage maintenance',
  'evidence-verification': 'Evidence verification',
  'notification-summary': 'Local notification summary',
  'backup': 'Private station backup',
};

async function workflows(id) {
  heading('Workflows');
  const [{workflows: plans, types}, {runs}, {cameras: registry}, {types: reports}] = await Promise.all([
    request('workflows'), request('workflow-runs'), request('cameras'), request('report-schedules'),
  ]);
  if (!current(id)) return;
  const names = new Map(registry.map(camera => [camera.id, camera.name]));
  const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
  const configuration = element('details');
  const form = element('section', undefined, 'setting');
  const name = input(form, 'Workflow name');
  const kind = selectControl(form, 'Workflow type', Object.keys(types).map(key => [key, workflowLabels[key]]));
  const camera = selectControl(form, 'Workflow camera', []);
  const cadence = selectControl(form, 'Workflow frequency', [['daily', 'Daily'], ['weekly', 'Weekly']]);
  const weekday = selectControl(form, 'Workflow weekday (UTC)', weekdays.map((day, index) => [String(index), day]));
  const hour = numberControl(form, 'Workflow hour (UTC)', 8, 0, 23);
  const minute = numberControl(form, 'Workflow minute (UTC)', 0, 0, 59);
  const duration = numberControl(form, 'Window length (minutes)', 60, 1, 1440);
  const limit = numberControl(form, 'Number of evidence frames', 12, 1, 24);
  const report = selectControl(form, 'Workflow report type', reports.map(({kind, title}) => [kind, title]));
  const redaction = selectControl(form, 'Workflow report identifiers', [['identifiers', 'Redact identifiers'], ['none', 'Use original identifiers']]);
  const destinationLabels = {
    'recorder': 'Camera recorder', 'history': 'Local run history',
    'recording-index': 'Local recording index', 'authorized-local-alerts': 'Local alert inbox',
    'private-station-backups': 'Private station backups',
  };
  const destination = element('p', undefined, 'muted');
  const approval = element('label', ' I approve this local workflow and its scope');
  const approved = element('input');
  approved.type = 'checkbox';
  approval.prepend(approved);
  const create = action('Create workflow', async () => {
    let options = {};
    if (kind.value.startsWith('recording-')) options = {duration_minutes: Number(duration.value)};
    if (kind.value === 'report') options = {report_kind: report.value, redaction: redaction.value};
    if (kind.value === 'evidence-verification') options = {limit: Number(limit.value)};
    await request('workflows', {action: 'create', name: name.value, kind: kind.value,
      camera_id: camera.value || null, cadence: cadence.value, weekday: Number(weekday.value),
      hour: Number(hour.value), minute: Number(minute.value), approved: approved.checked, options});
    if (current(id)) await openPanel('workflows');
  });
  const syncScope = () => {
    const {scope, destination: target} = types[kind.value];
    destination.textContent = destinationLabels[target];
    const choices = scope === 'camera' ? [['', 'Choose a camera']] : [['', 'Entire station']];
    if (scope !== 'station') choices.push(...registry.map(camera => [camera.id, camera.name]));
    camera.replaceChildren(...choices.map(([value, name]) => {
      const option = element('option', name);
      option.value = value;
      return option;
    }));
    camera.parentElement.hidden = scope === 'station';
    duration.parentElement.hidden = !kind.value.startsWith('recording-');
    report.parentElement.hidden = redaction.parentElement.hidden = kind.value !== 'report';
    limit.parentElement.hidden = kind.value !== 'evidence-verification';
    approved.checked = false;
  };
  kind.addEventListener('change', syncScope);
  const syncFrequency = () => { weekday.parentElement.hidden = cadence.value !== 'weekly'; };
  cadence.addEventListener('change', syncFrequency);
  syncScope();
  syncFrequency();
  form.append(destination, approval, create);
  configuration.append(element('summary', 'New workflow'), form);
  workspace.append(configuration);

  if (!plans.length) workspace.append(element('p', 'No workflows configured.'));
  for (const plan of plans) {
    const card = element('article', undefined, 'setting');
    const date = plan.cadence === 'weekly' ? weekdays[plan.weekday] : 'Daily';
    const time = [plan.hour, plan.minute].map(value => String(value).padStart(2, '0')).join(':');
    const scope = plan.camera_id ? (names.get(plan.camera_id) || 'Unavailable camera') : 'Entire station';
    card.append(element('strong', plan.name),
      element('p', [workflowLabels[plan.kind], scope, date + ' ' + time + ' UTC', plan.enabled ? 'Enabled' : 'Disabled'].join(' · ')),
      element('p', plan.last_status ? 'Last run ' + plan.last_status + ' · ' + localTime(plan.last_run) : 'No runs yet'));
    const detail = [destinationLabels[plan.destination]];
    if (plan.options.duration_minutes) detail.push(plan.options.duration_minutes + ' minutes');
    if (plan.options.report_kind) detail.push(reports.find(report => report.kind === plan.options.report_kind)?.title);
    if (plan.options.limit) detail.push('Up to ' + plan.options.limit + ' frames');
    card.append(element('p', detail.filter(Boolean).join(' · '), 'muted'));
    if (plan.active_window) card.append(element('p', 'Window active until ' + localTime(plan.active_window.to)));
    card.append(action(plan.enabled ? 'Disable workflow' : 'Approve and enable workflow', async () => {
      await request('workflows', {action: 'set_enabled', id: plan.id, enabled: plan.enabled ? 0 : 1, approved: !plan.enabled});
      if (current(id)) await openPanel('workflows');
    }));
    workspace.append(card);
  }

  workspace.append(element('h2', 'Recent runs'));
  if (!runs.length) workspace.append(element('p', 'No workflows have run.'));
  for (const run of runs) {
    const card = element('article', undefined, 'setting');
    const result = element('pre');
    result.hidden = true;
    card.append(element('strong', run.name), element('p', run.status + ' · ' + localTime(run.started_at)),
      action('Show run result', async () => {
        const record = await request('workflow-runs?id=' + run.id);
        if (current(id)) {
          result.textContent = JSON.stringify(record.result ?? record.error ?? record.status, null, 2);
          result.hidden = false;
        }
      }), result);
    workspace.append(card);
  }
}
