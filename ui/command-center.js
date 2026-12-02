'use strict';

const workspacePresets = {
  operations: ['Operations', 'commandCenter', ['live', 'alerts', 'storage']],
  surveillance: ['Live Surveillance', 'live', ['cameras', 'properties']],
  playback: ['Playback', 'syncPlayback', ['recordings', 'events', 'evidenceIndex']],
  intelligence: ['Intelligence', 'intelligenceView', ['events', 'reports', 'evidenceIndex']],
  property: ['Property', 'properties', ['zones', 'cameras', 'live']],
  administration: ['Administration', 'cameras', ['storage', 'zones', 'viewers', 'workflows']],
  minimal: ['Minimal', 'live', []],
};
const workspaceLabels = {
  live: 'Live view', cameras: 'Cameras', alerts: 'Alerts', storage: 'Storage and diagnostics', recordings: 'Timeline',
  events: 'Events', evidenceIndex: 'Evidence', reports: 'Reports', workflows: 'Workflows', properties: 'Properties', zones: 'Zones', viewers: 'Viewer sessions',
};
const commandPanelNames = {
  status: 'Camera and network status', 'camera-health': 'Camera health', 'live-preview': 'Live preview',
  'event-feed': 'Recent events', alerts: 'Active alerts', findings: 'Intelligence findings', coverage: 'Availability and recording coverage',
  activity: 'Observed activity', ingest: 'Ingest performance', storage: 'Storage utilization', correlation: 'Linked incidents and evidence',
};
let savedCommandLayouts = [];
let selectedWorkspace = 'operations';

function resetCommandWorkspace() {
  savedCommandLayouts = [];
  selectedWorkspace = 'operations';
  openEvidenceId = '';
  $('#workspace-controls').replaceChildren();
  delete $('#command').dataset.workspace;
}

async function loadWorkspaceOptions() {
  if (isAdministrator()) {
    try {
      const {layouts} = await request('command/layouts');
      if (!isAdministrator()) return;
      savedCommandLayouts = layouts;
      selectedWorkspace = 'operations';
    } catch (error) {
      if (!isAdministrator()) return;
      message(error.message);
    }
  } else {
    selectedWorkspace = profile?.recordings ? 'playback' : 'minimal';
  }
  renderWorkspaceOptions();
}

function renderWorkspaceOptions() {
  const host = $('#workspace-controls');
  host.replaceChildren();
  const choices = Object.entries(workspacePresets)
    .filter(([key, preset]) => canOpen(preset[1]) && (isAdministrator() || ['surveillance', 'playback', 'minimal'].includes(key)))
    .map(([key, preset]) => [key, preset[0]]);
  if (isAdministrator()) choices.push(...savedCommandLayouts.map(layout => [layout.id, layout.name]));
  const picker = selectControl(host, 'Workspace layout', choices);
  picker.value = selectedWorkspace;
  picker.addEventListener('change', () => { void activateWorkspace(picker.value); });
  $('#command').dataset.workspace = selectedWorkspace;
  const shortcuts = workspacePresets[selectedWorkspace]?.[2] || [];
  for (const page of shortcuts.filter(canOpen)) {
    const button = action('Open ' + workspaceLabels[page], () => openPanel(page));
    button.classList.add('workspace-shortcut');
    host.append(button);
  }
}

async function activateWorkspace(key) {
  const selected = workspacePresets[key];
  const view = selected?.[1] || 'commandCenter';
  if (!canOpen(view)) return;
  selectedWorkspace = key;
  renderWorkspaceOptions();
  $('#workspace-controls select').focus({preventScroll: true});
  await openPanel(view, {focusContent: false});
}

function defaultDashboardPanels(mode) {
  const enabled = mode === 'intelligence'
    ? ['findings', 'activity', 'correlation', 'event-feed', 'coverage']
    : ['status', 'camera-health', 'live-preview', 'event-feed', 'alerts', 'findings', 'coverage', 'activity', 'ingest', 'storage', 'correlation'];
  const order = [...enabled, ...Object.keys(commandPanelNames).filter(key => !enabled.includes(key))];
  return order.map(id => ({id, enabled: enabled.includes(id), width: ['coverage', 'activity', 'ingest'].includes(id) ? 'wide' : 'standard'}));
}

function panelLayoutEditor(container, panels, active, view, generationId, update) {
  const controls = element('details', undefined, 'setting command-layout-editor');
  controls.append(element('summary', 'Customize dashboard panels'));
  const name = input(controls, 'Custom layout name', active?.name || '');
  const list = element('ol', undefined, 'layout-panel-list');
  controls.append(list);
  function render() {
    list.replaceChildren();
    panels.forEach((panel, index) => {
      const row = element('li', undefined, 'row');
      const panelName = commandPanelNames[panel.id];
      const enabled = element('input');
      enabled.type = 'checkbox';
      enabled.checked = panel.enabled;
      labeled(row, panelName, enabled);
      enabled.addEventListener('change', () => {
        panel.enabled = enabled.checked;
        update();
      });
      const width = selectControl(row, panelName + ' width', [['standard', 'Standard'], ['wide', 'Wide']]);
      width.value = panel.width;
      width.addEventListener('change', () => { panel.width = width.value; update(); });
      const alterOrder = (label, offset) => {
        const move = action(label, () => {
          const target = index + offset;
          [panels[index], panels[target]] = [panels[target], panels[index]];
          render();
          list.children[target].querySelector('input').focus();
          update();
        });
        move.setAttribute('aria-label', label + ' ' + panelName);
        move.hidden = index + offset < 0 || index + offset >= panels.length;
        return move;
      };
      row.append(alterOrder('Move up', -1), alterOrder('Move down', 1));
      list.append(row);
    });
  }
  const buttons = element('div', undefined, 'row');
  const save = async (replace) => {
    if (!name.value.trim()) throw new Error('Enter a name for this custom layout.');
    if (!panels.some(panel => panel.enabled)) throw new Error('Enable at least one panel.');
    const data = {name: name.value, panels, ...(replace ? {id: active.id, revision: active.revision} : {})};
    const result = await request('command/layouts', data);
    if (!current(generationId)) return;
    const {layouts} = await request('command/layouts');
    if (!current(generationId)) return;
    savedCommandLayouts = layouts;
    await activateWorkspace(result.id);
  };
  if (active) {
    buttons.append(action('Save layout changes', () => save(true)), action('Delete custom layout', async () => {
      if (!confirm('Delete “' + active.name + '”?')) return;
      await request('command/layouts', {action: 'delete', approved: true, id: active.id, revision: active.revision});
      if (!current(generationId)) return;
      savedCommandLayouts = savedCommandLayouts.filter(layout => layout.id !== active.id);
      await activateWorkspace(view);
    }));
  }
  buttons.append(action('Save as custom layout', () => save(false)));
  controls.append(buttons);
  render();
  container.append(controls);
}

function commandCenter(id) { return dashboardView(id, 'operations'); }
function intelligenceView(id) { return dashboardView(id, 'intelligence'); }

function motionFindingCard(finding, names, titleTag) {
  const card = element('article', undefined, 'setting');
  const {baseline, support} = finding;
  const subject = [names.get(finding.camera_id) || finding.camera_id, finding.zone].filter(Boolean).join(' · ');
  card.append(element(titleTag, 'Elevated motion · ' + subject),
    element('p', 'Inference · ' + baseline.similar_window_events + ' motion events against a comparable-hour median of ' + baseline.median + ' across ' + baseline.sample_count + ' observed days.'),
    element('p', finding.limitation + ' ' + finding.suggested_verification));
  const recorded = support.find(row => row.recording_id);
  if (recorded) card.append(action('Inspect supporting recording', () => {
    openEvidenceId = recorded.recording_id;
    return openPanel('evidenceIndex');
  }));
  return card;
}

function motionBaselineControls(cameras, generation, refresh) {
  const panel = element('details', undefined, 'setting');
  panel.append(element('summary', 'Motion baselines'));
  const eligible = cameras.filter(camera => camera.source !== 'fixture');
  if (!eligible.length) {
    panel.append(element('p', 'Add an authorized camera to collect motion baselines.'));
    return panel;
  }
  const camera = selectControl(panel, 'Baseline camera', [['', 'Choose a camera'], ...eligible.map(row => [row.id, row.name])]);
  const scope = selectControl(panel, 'Baseline scope', []);
  const period = selectControl(panel, 'Reference period', [['hour', 'Same UTC hour'], ['weekday_hour', 'Same weekday and UTC hour']]);
  const detail = element('output');
  const controls = element('div', undefined, 'row');
  let scopes = [];
  let serial = 0;
  const show = () => {
    const state = scopes.find(row => row.zone === scope.value);
    scope.disabled = !scopes.length;
    period.disabled = !state;
    controls.replaceChildren();
    detail.textContent = '';
    if (!state) return;
    period.value = state.period;
    const summary = state.sample_count >= 7 ? 'Mature' : 'Collecting';
    detail.textContent = [summary, state.frozen ? 'Frozen' : 'Adapting', state.sample_count + ' reference hours',
      state.frames + ' measured frames this hour', state.comparison?.state === 'mature' ? 'Threshold ' + state.comparison.threshold + ' motion observations' : ''].filter(Boolean).join(' · ');
    const change = async (actionName, changes = {}) => {
      await request('motion-baselines', {camera_id: camera.value, zone: state.zone, action: actionName, ...changes});
      if (!current(generation)) return;
      await load();
      await refresh();
    };
    controls.append(action(state.frozen ? 'Resume adaptation' : 'Freeze baseline', () => change(state.frozen ? 'adapt' : 'freeze')),
      action('Reset baseline', async () => {
        if (!confirm('Reset the selected motion baseline and start collecting again next UTC hour?')) return;
        await change('reset', {period: period.value, confirm: true});
      }));
  };
  const load = async () => {
    const call = ++serial;
    const selection = scope.value;
    const id = camera.value;
    scopes = [];
    show();
    if (!id) return;
    const reply = await request('motion-baselines?camera=' + encodeURIComponent(id));
    if (!current(generation) || call !== serial) return;
    scopes = reply.baselines;
    scope.replaceChildren(...scopes.map(row => new Option(row.zone || 'Whole camera', row.zone)));
    if (scopes.some(row => row.zone === selection)) scope.value = selection;
    show();
  };
  camera.addEventListener('change', () => { void load().catch(error => { if (current(generation)) message(error.message); }); });
  scope.addEventListener('change', show);
  panel.append(detail, controls);
  show();
  return panel;
}

async function dashboardView(id, mode) {
  heading(mode === 'operations' ? 'Command Center' : 'Intelligence');
  const active = mode === 'operations' ? savedCommandLayouts.find(layout => layout.id === selectedWorkspace) : null;
  const panels = active ? active.panels.map(panel => ({...panel})) : defaultDashboardPanels(mode);
  const controls = element('div', undefined, 'row');
  const updated = element('output', '', 'muted');
  const grid = element('div', undefined, 'command-grid');
  let snapshot = await request('command');
  if (!current(id)) return;
  let history;
  let historyRequest = 0;
  let lastHistory = 0;
  let previewCamera = snapshot.cameras.find(camera => camera.state === 'active')?.id || '';
  const choiceRows = [['', 'All cameras'], ...snapshot.cameras.map(camera => [camera.id, camera.name])];
  const camera = selectControl(controls, 'History camera', choiceRows);
  const range = selectControl(controls, 'History window', [['24', '24 UTC hourly buckets'], ['72', '72 UTC hourly buckets']]);
  const preview = selectControl(controls, 'Preview camera', [['', 'No preview'], ...choiceRows.slice(1)]);
  preview.value = previewCamera;
  const startPreview = () => {
    if (!current(id)) return;
    const frame = grid.querySelector('.command-preview-image');
    if (!frame || !previewCamera) return;
    const selected = previewCamera;
    const source = snapshot.cameras.find(camera => camera.id === selected);
    const caption = frame.parentElement.querySelector('small');
    const concealPreview = () => {
      clearImage(frame);
      caption.textContent = 'No fresh footage available for the selected camera.';
    };
    if (source?.state !== 'active' || snapshot.at - source.last_at >= 4000) {
      concealPreview();
      return;
    }
    requestLiveFrame(selected).then(reply => {
      if (!current(id) || !frame.isConnected || selected !== previewCamera) return;
      if (!paintLiveFrame(frame, reply, concealPreview)) return;
      caption.textContent = (source?.source === 'fixture' ? 'Synthetic fixture · ' : 'Fresh frame · ') + (source?.name || 'Camera');
    }).catch(() => {
      if (current(id) && frame.isConnected && selected === previewCamera) concealPreview();
    });
  };
  const redraw = () => {
    for (const image of grid.querySelectorAll('img')) clearImage(image);
    grid.replaceChildren(...panels.filter(config => config.enabled).map(config => renderCommandPanel(config, snapshot, history)));
    if (!grid.children.length) grid.append(element('p', 'Enable a dashboard panel to preview it.'));
    updated.textContent = 'Last checked ' + localTime(snapshot.at);
    startPreview();
  };
  const loadHistory = async () => {
    const serial = ++historyRequest;
    const query = new URLSearchParams({hours: range.value});
    if (camera.value) query.set('camera', camera.value);
    const reply = await request('command/history?' + query);
    if (current(id) && serial === historyRequest) { history = reply; lastHistory = Date.now(); redraw(); }
  };
  const refresh = async (includeHistory = true) => {
    const data = await request('command');
    if (!current(id)) return;
    snapshot = data;
    if (includeHistory) await loadHistory();
    else redraw();
  };
  camera.addEventListener('change', () => { void loadHistory().catch(error => { if (current(id)) message(error.message); }); });
  range.addEventListener('change', () => { void loadHistory().catch(error => { if (current(id)) message(error.message); }); });
  preview.addEventListener('change', () => { previewCamera = preview.value; redraw(); });
  controls.append(action('Refresh dashboard', refresh), updated);
  workspace.append(controls);
  if (mode === 'intelligence') workspace.append(motionBaselineControls(snapshot.cameras, id, refresh));
  panelLayoutEditor(workspace, panels, active, mode, id, redraw);
  workspace.append(grid);
  await loadHistory();
  const poll = async () => {
    if (!current(id)) return;
    try {
      if (!grid.contains(document.activeElement)) await refresh(Date.now() - lastHistory >= 60000);
      else startPreview();
    } catch (error) { if (current(id)) message(error.message); }
    finally { if (current(id)) refreshTimer = setTimeout(poll, 5000); }
  };
  if (current(id)) refreshTimer = setTimeout(poll, 5000);
}

function commandList(rows, labels, empty) {
  if (!rows.length) return element('p', empty, 'muted');
  const list = element('ul', undefined, 'command-list');
  for (const row of rows) list.append(element('li', labels(row)));
  return list;
}

function metric(summary, value) {
  const item = element('div');
  item.append(element('dt', summary), element('dd', value.toLocaleString()));
  return item;
}

function renderCommandPanel(config, snapshot, history) {
  const section = element('article', undefined, 'setting command-card' + (config.width === 'wide' ? ' command-card-wide' : ''));
  section.dataset.panelId = config.id;
  section.append(element('h2', commandPanelNames[config.id]));
  const names = new Map(snapshot.cameras.map(camera => [camera.id, camera.name]));
  if (config.id === 'status') {
    const counts = element('dl', undefined, 'command-counts');
    const labels = {registered: 'Registered', online: 'Receiving frames', offline: 'Offline active', recording: 'Retaining latest frame', pending: 'Pending', disabled: 'Disabled'};
    for (const key of Object.keys(labels)) counts.append(metric(labels[key], snapshot.camera_counts[key]));
    const network = snapshot.network;
    section.append(counts, element('p', 'Management on loopback · ' + (network.device_tls_configured ? 'LAN TLS gateway configured' : 'Loopback capture only')),
      element('p', network.current_hour_accepted_frames.toLocaleString() + ' accepted frames this UTC hour', 'metrics'),
      element('small', network.last_maintenance ? 'Last maintenance ' + localTime(network.last_maintenance.last_run) : 'No maintenance sample yet'));
  } else if (config.id === 'camera-health') {
    section.append(commandList(snapshot.cameras, camera => {
      const health = JSON.parse(camera.health);
      const state = camera.state === 'active' ? (snapshot.at - camera.last_at <= 4000 ? 'Receiving frames' : 'No recent accepted frames') : camera.state;
      let label = camera.name + ' · ' + state + ' · ' + camera.mode;
      if (camera.recording_failure_at) label += ' · Recording write recovery pending since ' + localTime(camera.recording_failure_at);
      if (camera.source === 'fixture') label += ' · Synthetic fixture';
      if (health.battery_percent >= 0) label += ' · Battery ' + health.battery_percent + '%';
      if (health.thermal >= 0) label += ' · Thermal ' + health.thermal + '/6';
      if (health.charging === 1) label += ' · Charging';
      if (camera.last_at) label += ' · ' + localTime(camera.last_at);
      return label;
    }, 'No registered cameras.'));
  } else if (config.id === 'live-preview') {
    const body = element('div', undefined, 'command-preview');
    const image = element('img', undefined, 'command-preview-image');
    image.alt = 'Current frame from the selected camera';
    image.hidden = true;
    body.append(image, element('small', 'Choose a preview camera.'));
    section.append(body, action('Open Live view', () => openPanel('live')));
  } else if (config.id === 'event-feed') {
    section.append(commandList(snapshot.events, row => [localTime(row.time), row.camera_name, row.kind.replaceAll('_', ' ')].join(' · '), 'No events retained.'));
  } else if (config.id === 'alerts') {
    section.append(element('p', snapshot.open_alerts + ' open alerts', 'metrics'),
      commandList(snapshot.alerts, row => [row.severity, row.label, row.camera_name || 'Station', localTime(row.last_seen)].join(' · '), 'No open alerts.'));
  } else if (config.id === 'findings') {
    for (const finding of snapshot.findings) section.append(motionFindingCard(finding, names, 'h3'));
    if (!snapshot.findings.length) section.append(element('p', 'No evaluated camera reached its baseline threshold in the current UTC hour.'));
    if (history) section.append(baselineChart(history));
  } else if (config.id === 'correlation') {
    section.append(commandList(snapshot.links, row => [row.label, row.camera_name, row.kind.replaceAll('_', ' '),
      localTime(row.time), row.frame_id ? 'Recorded evidence available' : 'No retained linked frame'].join(' · '), 'No alerts with an explicit linked event.'));
    section.append(element('small', 'Source: stored alert references and recording index.'),
      action('Review property event associations', () => openPanel('properties')));
    const linked = snapshot.links.filter(row => row.frame_id).slice(0, 3);
    linked.forEach(row => section.append(action('Inspect linked evidence · ' + row.label, () => {
      openEvidenceId = row.frame_id;
      return openPanel('evidenceIndex');
    })));
  } else if (config.id === 'storage') {
    const {bytes, quota_bytes} = snapshot.storage;
    const meter = element('meter');
    meter.max = Math.max(bytes, quota_bytes);
    meter.value = bytes;
    meter.setAttribute('aria-label', 'Indexed media usage');
    section.append(element('p', formatBytes(bytes) + ' used of ' + formatBytes(quota_bytes)), meter);
    if (history) section.append(timeChart('Indexed media and quota', 'MiB', history, [
      chartSeries('Indexed media', history.storage, 'bytes', (value) => value / 1048576),
      chartSeries('Configured quota', history.storage, 'quota_bytes', (value) => value / 1048576),
    ], 'Station maintenance sample, last available per UTC hour.'));
  } else if (history && config.id === 'coverage') {
    section.append(timeChart('Observed camera availability', '% fresh samples', history, [
      chartSeries('Available', history.availability, 'fresh_samples', (value, row) => value * 100 / row.samples),
    ], 'Station maintenance freshness samples. Missing hours contain no samples.', 100),
    timeChart('Retained recording coverage', 'retained frames/hour', history, [
      chartSeries('Frames', history.recording, 'retained_frames'),
    ], 'SQLite recording index. Frame counts do not establish continuous coverage.'));
  } else if (history && config.id === 'activity') {
    const activity = history.activity.map(row => ({...row, time: row.bucket}));
    section.append(timeChart('Motion and object counts', 'observations or detections/hour', history, [
      chartSeries('Motion observations', activity, 'motion_events'),
      chartSeries('Object detections', activity, 'object_detections'),
    ], 'Retained motion events and the detections stored in sampled object events.'));
    section.append(element('h3', 'Observed motion by zone'), zoneBars(history.zones));
  } else if (history && config.id === 'ingest') {
    const seconds = row => Math.max(1, Math.min(3600, (history.to - row.time) / 1000));
    section.append(timeChart('Accepted JPEG payload throughput', 'kbit/s', history, [
      chartSeries('Payload rate', history.ingest, 'jpeg_payload_bytes', (value, row) => 8 * value / seconds(row) / 1000),
    ], 'Accepted request bodies divided by the elapsed UTC bucket time. Excludes transport overhead and rejected requests.'),
    timeChart('Accepted frame rate', 'frames/s', history, [
      chartSeries('Accepted rate', history.ingest, 'accepted_frames', (value, row) => value / seconds(row)),
    ], 'Station ingress counts per UTC bucket.'),
    timeChart('Station ingest processing', 'ms/frame', history, [
      chartSeries('Mean local processing', history.ingest, 'mean_processing_ms'),
    ], 'Station work after the upload reaches the ingest handler. Camera-to-station transit time is unavailable.'));
    if (history.camera_id) section.append(
      timeChart('Reported camera battery', '%', history, [chartSeries('Battery', history.device_health, 'battery_percent')], 'Latest device-reported level in each hour with telemetry.', 100),
      timeChart('Reported camera thermal level', 'level 0–6', history, [chartSeries('Thermal', history.device_health, 'thermal_level')], 'Latest device-reported thermal level in each hour with telemetry.', 6),
      timeChart('Reported charging state', '0 idle · 1 charging or full', history, [chartSeries('Charging', history.device_health, 'charging')], 'Latest known device-reported charging state in each UTC hour.', 1),
      timeChart('Camera upload acknowledgment', 'ms', history, [
        chartSeries('Mean', history.device_health, 'mean_upload_ack_ms'),
        chartSeries('Maximum', history.device_health, 'ack_max_ms'),
      ], 'Camera-reported elapsed upload and response time. The series includes station handling and successful responses only. Each acknowledgment arrives with the next accepted upload.'));
    else section.append(element('p', 'Choose a history camera for device and upload telemetry.', 'muted'));
  }
  return section;
}

function formatBytes(size) {
  return new Intl.NumberFormat(undefined, {maximumFractionDigits: 1}).format(size / 1048576) + ' MiB';
}

function chartSeries(name, rows, key, convert = value => value) {
  return {name, points: rows.filter(row => row[key] !== null && row[key] !== undefined).map(row => [row.time, convert(row[key], row)])};
}

function baselineChart(history) {
  if (!history.camera_id) return element('p', 'Choose a history camera for baseline comparison.', 'muted');
  const baseline = history.baseline.filter(row => row.comparison.state === 'mature').map(row => ({...row, median: row.comparison.median, threshold: row.comparison.threshold}));
  return timeChart('Motion compared with baseline', 'observations/hour', history, [
    chartSeries('Observed', baseline, 'actual'), chartSeries('Comparable-hour median', baseline, 'median'),
    chartSeries('Elevation threshold', baseline, 'threshold'),
  ], 'A comparison requires 120 measured frames and seven reference hours for the selected period.');
}

function zoneBars(rows) {
  if (!rows.length) return element('p', 'No retained zone motion in the selected range.', 'muted');
  const list = element('ul', undefined, 'command-list');
  const maximum = Math.max(...rows.map(row => row.observations));
  for (const row of rows) {
    const label = row.name + ' · ' + row.zone;
    const item = element('li');
    const bar = element('meter');
    bar.max = maximum;
    bar.value = row.observations;
    bar.setAttribute('aria-label', label);
    item.append(element('span', label + ' · ' + row.observations + ' observations'), bar);
    list.append(item);
  }
  return list;
}

function timeChart(title, unit, history, series, source, fixedMax = null) {
  const figure = element('figure', undefined, 'command-chart');
  figure.append(element('figcaption', title), element('small', unit + ' · ' + source));
  const points = series.flatMap(item => item.points);
  if (!points.length) {
    figure.append(element('p', 'No samples in the selected range.', 'muted'));
    return figure;
  }
  const maximum = fixedMax ?? Math.max(1, ...points.map(point => point[1]));
  const last = Math.floor(history.to / history.bucket_ms) * history.bucket_ms;
  const span = Math.max(history.bucket_ms, last - history.from);
  const x = (time) => 54 + 436 * (time - history.from) / span;
  const y = (value) => 148 - 122 * value / maximum;
  const axis = mapNode('svg', {viewBox: '0 0 510 176', role: 'img', 'aria-label': title + ' in ' + unit});
  const colors = ['command-series-one', 'command-series-two', 'command-series-three'];
  for (const level of [0, maximum / 2, maximum]) {
    axis.append(mapNode('path', {d: 'M54 ' + y(level) + ' H490', class: 'command-chart-grid'}),
      mapNode('text', {x: 47, y: y(level) + 4, 'text-anchor': 'end'}, new Intl.NumberFormat(undefined, {maximumFractionDigits: 1}).format(level)));
  }
  const clock = new Intl.DateTimeFormat(undefined, {timeZone: 'UTC', month: 'short', day: 'numeric', hour: '2-digit'});
  for (const time of [history.from, last]) axis.append(mapNode('text', {x: x(time), y: 169, 'text-anchor': time === last ? 'end' : 'start'}, clock.format(time) + ' UTC'));
  const legend = element('ul', undefined, 'command-legend');
  const tableRows = [];
  series.forEach((item, index) => {
    legend.append(element('li', item.name, colors[index]));
    let path = '';
    let prior = null;
    for (const [time, value] of item.points) {
      path += (prior === null || time - prior > history.bucket_ms ? ' M' : ' L') + x(time) + ' ' + y(value);
      prior = time;
      axis.append(mapNode('circle', {cx: x(time), cy: y(value), r: 2.7, class: colors[index]}));
      tableRows.push({time, series: item.name, value});
    }
    axis.append(mapNode('path', {d: path, class: colors[index]}));
  });
  const table = element('details');
  table.append(element('summary', 'View measured values'));
  table.append(reportTable(tableRows.sort((a, b) => a.time - b.time).map(row => ({
    'UTC bucket': new Date(row.time).toISOString(), Series: row.series, Value: Number(row.value.toFixed(2)), Unit: unit,
  }))));
  figure.append(axis, legend, table);
  return figure;
}
