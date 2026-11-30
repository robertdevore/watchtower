'use strict';

const perimeterNames = {zones: 'Monitoring zone', masks: 'Privacy mask', exclusions: 'Exclusion zone'};

async function zones(id) {
  heading('Zones');
  const {cameras} = await request('cameras');
  if (!current(id)) return;
  const choices = cameras.filter(camera => camera.state !== 'pending');
  const filters = element('div', undefined, 'row');
  const selected = selectControl(filters, 'Camera zones', choices.map(camera => [camera.id, camera.name]));
  const content = element('div', undefined, 'stack');
  workspace.append(filters, content);
  const show = () => {
    content.replaceChildren();
    const camera = choices.find(row => row.id === selected.value);
    if (camera) editPerimeter(content, camera, id);
    else content.append(element('p', 'Approve a camera to configure its monitoring regions.'));
  };
  selected.addEventListener('change', show);
  show();
}

function editPerimeter(host, camera, generationId) {
  const entries = Object.fromEntries(Object.keys(perimeterNames).map(key => [key, JSON.parse(camera[key] || '[]')]));
  const diagram = element('article', undefined, 'property');
  const metrics = element('div', undefined, 'setting');
  const graphic = mapNode('svg', {viewBox: '0 0 1000 1000', class: 'map cartographer-map',
    role: 'img', 'aria-label': camera.name + ' region diagram'});
  const messageLine = element('p', '', 'muted');
  let clipping = null;
  graphic.addEventListener('click', event => {
    if (!clipping) return;
    const point = graphic.createSVGPoint();
    point.x = event.clientX;
    point.y = event.clientY;
    const map = point.matrixTransform(graphic.getScreenCTM().inverse());
    clipping([Math.round(Math.min(1000, Math.max(0, map.x))), Math.round(Math.min(1000, Math.max(0, map.y)))]);
  });
  const hooks = {
    pick(callback) {
      clipping = callback;
      messageLine.textContent = callback ? 'Select coordinates in the region diagram.' : '';
      graphic.classList.toggle('map-picking', Boolean(callback));
    },
  };
  const controls = element('div', undefined, 'setting');
  const forms = element('div');
  const editRows = Object.fromEntries(Object.keys(perimeterNames).map(key => [key, []]));
  function draw() {
    graphic.replaceChildren();
    for (const key of ['zones', 'exclusions', 'masks']) {
      editRows[key].forEach((row, index) => {
        let shape;
        try { shape = row.shape(); } catch { return; }
        const points = shapePoints(shape);
        const [left, top] = points[0];
        const rendered = mapNode('polygon', {points: points.map(p => p.join(',')).join(' '),
          class: {zones: 'map-zone', exclusions: 'map-exclusion', masks: 'map-entrance'}[key]});
        const label = row.label() || perimeterNames[key] + ' ' + (index + 1);
        graphic.append(rendered, mapNode('text', {x: left + 10, y: Math.max(26, top + 26)}, label));
      });
    }
  }
  function add(key, value, focus) {
    if (editRows[key].length >= 16) throw new Error('The camera supports up to 16 regions of each type.');
    const card = element('details');
    const summary = element('summary', value.name || perimeterNames[key]);
    const box = element('fieldset');
    card.open = focus;
    card.append(summary, box);
    const geometry = Array.isArray(value) ? {rect: value} : value;
    const shape = perimeterGeometry(box, geometry, hooks, draw);
    const policy = key === 'zones' ? perimeterPolicy(box, value) : null;
    const exclusion = key === 'exclusions' ? selectControl(box, 'Exclusion effect', [
      ['analytics', 'Exclude from motion and object analysis'], ['pixels', 'Black out pixels before recording and analysis'],
    ]) : null;
    if (exclusion) exclusion.value = value.mode || 'analytics';
    const row = {shape, label: () => policy?.label.value || '', read: () => {
      const location = shape();
      if (policy) return {...location, ...policy.read()};
      if (exclusion) return {...location, mode: exclusion.value};
      return location.rect || location;
    }};
    if (policy) policy.label.addEventListener('input', () => {
      summary.textContent = policy.label.value || perimeterNames[key];
      draw();
    });
    box.append(action('Remove ' + perimeterNames[key].toLowerCase(), () => {
      editRows[key].splice(editRows[key].indexOf(row), 1);
      hooks.pick(null);
      card.remove();
      draw();
    }));
    editRows[key].push(row);
    forms.append(card);
    if (focus) box.querySelector('input, select')?.focus();
  }
  const newRect = [250, 250, 750, 750];
  controls.append(
    action('Add monitoring zone', () => add('zones', {name: '', rect: newRect, threshold: 25, minimum: .08}, true)),
    action('Add privacy mask', () => add('masks', newRect, true)),
    action('Add exclusion zone', () => add('exclusions', {mode: 'analytics', rect: newRect}, true)),
    forms,
    action('Save camera regions', async () => {
      const data = Object.fromEntries(Object.keys(editRows).map(key => [key, editRows[key].map(row => row.read())]));
      await request('cameras', {id: camera.id, ...data});
      if (!current(generationId)) return;
      Object.keys(data).forEach(key => { camera[key] = JSON.stringify(data[key]); });
      hooks.pick(null);
      message('Saved camera regions.');
    }));
  diagram.append(graphic, messageLine, element('p',
    'Image coordinates run from 0 to 1,000. Blue is a monitoring zone, amber is a privacy mask, and gray is an exclusion.', 'muted'));
  metrics.append(element('h2', 'Zone measurements'), action('Read latest zone measurements', async () => {
    const sample = await request('zones?camera=' + camera.id);
    if (!current(generationId) || !metrics.isConnected) return;
    const old = metrics.querySelector('div');
    if (old) old.remove();
    const detail = element('div');
    const active = sample.scheduled_zones.join(', ') || 'None';
    detail.append(element('p', 'Scheduled now: ' + active),
      element('p', 'Latest object sample ' + localTime(sample.last_successful_object_sample)));
    if (!sample.motion_samples.length) detail.append(element('p', 'No recent motion measurements. A difference needs two comparable frames.', 'muted'));
    else {
      detail.append(element('p', 'Latest frame at ' + localTime(sample.frame_at) + ' · 16 × 12 luminance grid', 'muted'));
      for (const row of sample.motion_samples) {
        const result = row.exposure_like ? 'Exposure-like shift' : row.qualifies ? 'Frame difference qualified' : 'Below sample threshold';
        detail.append(element('p', [row.zone, (row.changed_fraction * 100).toFixed(1) + '% changed',
          row.samples + ' eligible cells', 'luminance threshold ' + row.threshold, result].join(' · ')));
      }
    }
    metrics.append(detail);
  }));
  diagram.append(metrics);
  const layout = element('div', undefined, 'cartographer');
  layout.append(diagram, controls);
  host.append(layout);
  Object.entries(entries).forEach(([key, values]) => values.forEach(value => add(key, value, false)));
  draw();
}

function perimeterGeometry(box, geometry, hooks, redraw) {
  const type = selectControl(box, 'Region shape', [['rect', 'Rectangle'], ['polygon', 'Polygon']]);
  type.value = geometry.points ? 'polygon' : 'rect';
  const rectangle = element('div');
  const polygon = element('div');
  const values = geometry.rect || [250, 250, 750, 750];
  const bounds = ['Left', 'Top', 'Right', 'Bottom'].map((name, index) => numberControl(rectangle, name + ' (0–1000)', values[index], 0, 1000));
  rectangle.append(action('Pick opposite corners', () => {
    let anchor;
    hooks.pick(point => {
      if (!anchor) { anchor = point; return; }
      const extent = [Math.min(anchor[0], point[0]), Math.min(anchor[1], point[1]),
        Math.max(anchor[0], point[0]), Math.max(anchor[1], point[1])];
      bounds.forEach((control, index) => { control.value = extent[index]; });
      hooks.pick(null);
      redraw();
    });
  }));
  const points = cartographerPolygon(polygon, geometry.points || [], hooks);
  const setShape = () => {
    rectangle.hidden = type.value !== 'rect';
    polygon.hidden = !rectangle.hidden;
  };
  type.addEventListener('change', () => { hooks.pick(null); setShape(); redraw(); });
  rectangle.addEventListener('input', redraw);
  polygon.addEventListener('input', redraw);
  setShape();
  box.append(rectangle, polygon);
  return () => {
    if (type.value === 'polygon') return {points: points()};
    const rect = bounds.map(mapNumber);
    if (rect[0] >= rect[2] || rect[1] >= rect[3]) throw new Error('Draw a rectangle with distinct left, right, top, and bottom edges.');
    return {rect};
  };
}

function perimeterPolicy(box, zone) {
  const label = input(box, 'Zone name', zone.name);
  const threshold = numberControl(box, 'Luminance threshold (1–255)', zone.threshold, 1, 255);
  const fraction = numberControl(box, 'Minimum changed samples (%)', zone.minimum * 100, 1, 100);
  fraction.step = 'any';
  const duration = numberControl(box, 'Minimum motion duration (ms)', zone.duration_ms ?? 0, 0, 10000);
  const cooldown = numberControl(box, 'Motion cooldown (ms)', zone.cooldown_ms ?? 3000, 0, 300000);
  const confidence = numberControl(box, 'Minimum object confidence (%)', (zone.confidence ?? .65) * 100, 30, 100);
  confidence.step = 'any';
  const classes = input(box, 'Allowed object classes (comma-separated)', (zone.object_classes || []).join(', '));
  const equipment = input(box, 'Registered equipment classes (comma-separated)', (zone.equipment_classes || []).join(', '));
  const policy = selectControl(box, 'Reactive recording trigger', [
    ['inherit', 'Use camera mode'], ['observe', 'Observe only'], ['motion', 'Motion'], ['object', 'Objects'], ['either', 'Motion or objects'],
  ]);
  policy.value = zone.recording || 'inherit';
  const schedule = perimeterSchedule(box, zone.schedule);
  const tokens = control => control.value.split(',').map(item => item.trim().toLowerCase()).filter(Boolean);
  const percent = (control) => {
    if (control.value === '' || !control.validity.valid) throw new Error('Enter a valid percentage.');
    return Number(control.value) / 100;
  };
  return {label, read() {
    if (!label.value.trim()) throw new Error('Name each monitoring zone.');
    return {name: label.value, threshold: mapNumber(threshold), minimum: percent(fraction),
      duration_ms: mapNumber(duration), cooldown_ms: mapNumber(cooldown), confidence: percent(confidence),
      object_classes: tokens(classes), equipment_classes: tokens(equipment), recording: policy.value, schedule: schedule()};
  }};
}

function perimeterSchedule(box, value) {
  const toggle = element('input');
  toggle.type = 'checkbox';
  toggle.checked = Boolean(value);
  labeled(box, 'Limit this zone to a UTC schedule', toggle);
  const window = element('fieldset');
  window.append(element('legend', 'Zone schedule'));
  const weekdays = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
  const checks = weekdays.map((label, day) => {
    const check = element('input');
    check.type = 'checkbox';
    check.checked = value ? value.days.includes(day) : true;
    return labeled(window, label, check);
  });
  const start = numberControl(window, 'Start minute after 00:00 UTC', value?.start_minute ?? 0, 0, 1439);
  const end = numberControl(window, 'End minute after 00:00 UTC', value?.end_minute ?? 1440, 0, 1440);
  const show = () => { window.hidden = !toggle.checked; };
  toggle.addEventListener('change', show);
  show();
  box.append(window);
  return () => {
    if (!toggle.checked) return null;
    const days = checks.flatMap((check, index) => check.checked ? [index] : []);
    if (!days.length) throw new Error('Select at least one weekday.');
    return {days, start_minute: mapNumber(start), end_minute: mapNumber(end)};
  };
}
