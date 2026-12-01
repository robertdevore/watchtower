'use strict';

let activeProperty = '';
const cartographerKinds = {
  area: 'Area', room: 'Room', entrance: 'Entrance', zone: 'Monitoring zone', camera: 'Camera', sensor: 'Sensor',
};
const cartographerLayers = [
  ['floor', 'Floor plan'], ['coverage', 'Camera coverage'], ['blind', 'Estimated blind spots'],
  ['activity', 'Zone motion'], ['equipment', 'Equipment'],
];

function mapNode(tag, attributes, text) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [name, value] of Object.entries(attributes)) node.setAttribute(name, value);
  if (text !== undefined) node.textContent = text;
  return node;
}

function shapePoints(feature) {
  if (feature.points) return feature.points;
  const [left, top, right, bottom] = feature.rect;
  return [[left, top], [right, top], [right, bottom], [left, bottom]];
}

function insideMapPolygon(x, y, polygon) {
  let inside = false;
  for (let i = 0, j = polygon.length - 1; i < polygon.length; j = i++) {
    const [ax, ay] = polygon[i], [bx, by] = polygon[j];
    if ((ay > y) !== (by > y) && x < (bx - ax) * (y - ay) / (by - ay) + ax) inside = !inside;
  }
  return inside;
}

function cameraObserved(health, time) {
  return health?.state === 'active' && time - health.last_at <= 4000;
}

function sectorPolygon(camera, aspect) {
  if (camera.calibration) return camera.calibration.points;
  const points = [camera.position];
  const [x, y] = camera.position;
  const first = camera.direction - camera.field_degrees / 2;
  for (let step = 0; step <= 24; step++) {
    const radians = (first + camera.field_degrees * step / 24) * Math.PI / 180;
    points.push([x + camera.reach * Math.sin(radians), y - camera.reach * Math.cos(radians) / aspect]);
  }
  return points;
}

function mapFigure(title, draft, layers, aspect, floorUrl, observed) {
  const map = mapNode('svg', {class: 'map cartographer-map', viewBox: '0 0 1000 ' + 1000 * aspect, role: 'img', 'aria-label': title});
  const state = new Map(observed.cameras.map(camera => [camera.id, camera]));
  const coords = points => points.map(([x, y]) => x + ',' + y * aspect).join(' ');
  if (floorUrl && layers.floor) {
    map.append(mapNode('image', {href: floorUrl, width: 1000, height: 1000 * aspect}));
  }
  const sectors = draft.cameras.map(camera => sectorPolygon(camera, aspect));
  if (layers.blind && sectors.length) {
    const rooms = draft.geometry.filter(feature => ['room', 'area'].includes(feature.kind)).map(shapePoints);
    for (let y = 25; y < 1000; y += 50) {
      for (let x = 25; x < 1000; x += 50) {
        if (rooms.some(shape => insideMapPolygon(x, y, shape)) && !sectors.some(shape => insideMapPolygon(x, y, shape))) {
          map.append(mapNode('circle', {cx: x, cy: y * aspect, r: 5, class: 'map-blind'}));
        }
      }
    }
  }
  const heat = new Map(observed.zone_motion.map(row => [JSON.stringify([row.camera_id, row.zone]), row.observations]));
  const maximum = Math.max(1, ...heat.values());
  for (const feature of draft.geometry) {
    const outline = shapePoints(feature);
    const score = layers.activity && feature.camera_id ? heat.get(JSON.stringify([feature.camera_id, feature.camera_zone])) || 0 : 0;
    const node = mapNode('polygon', {points: coords(outline), class: 'map-' + feature.kind});
    if (score) {
      node.classList.add('map-activity');
      node.classList.add(score / maximum >= .67 ? 'map-heat-high' : score / maximum >= .33 ? 'map-heat-medium' : 'map-heat-low');
    }
    node.append(mapNode('title', {}, score ? feature.label + ' · ' + score + ' motion observations' : feature.label));
    const minX = Math.min(...outline.map(point => point[0]));
    const minY = Math.min(...outline.map(point => point[1]));
    map.append(node, mapNode('text', {x: minX + 8, y: minY * aspect + 23}, feature.label));
  }
  if (layers.coverage) {
    draft.cameras.forEach((camera, index) => {
      const polygon = mapNode('polygon', {points: coords(sectors[index]), class: camera.calibration ? 'map-calibrated' : 'map-estimate'});
      const description = camera.calibration ? 'Operator-calibrated · ' + localTime(camera.calibration.checked_at) : 'Operator estimate';
      polygon.append(mapNode('title', {}, [state.get(camera.camera_id)?.name || 'Camera', description].join(' · ')));
      map.append(polygon);
    });
  }
  if (layers.equipment) {
    for (const camera of draft.cameras) {
      const datum = state.get(camera.camera_id);
      const [x, y] = camera.position;
      const fresh = cameraObserved(datum, observed.to);
      const marker = mapNode('circle', {cx: x, cy: y * aspect, r: 10, class: fresh ? 'map-online' : 'map-unavailable'});
      marker.append(mapNode('title', {}, fresh ? 'Camera available' : 'Camera unavailable'));
      map.append(marker, mapNode('text', {x: x + 16, y: y * aspect + 6}, datum?.name || 'Camera'));
    }
    for (const sensor of draft.sensors) {
      const [x, y] = sensor.position;
      map.append(mapNode('rect', {x: x - 8, y: y * aspect - 8, width: 16, height: 16, class: 'map-sensor'}),
        mapNode('text', {x: x + 14, y: y * aspect + 6}, sensor.label));
    }
  }
  return map;
}

async function properties(id) {
  heading('Properties');
  const [{properties: catalog}, {cameras: registry}] = await Promise.all([request('properties?summary=1'), request('cameras')]);
  if (!current(id)) return;
  const selected = catalog.find(property => property.id === activeProperty) || catalog[0];
  const toolbar = element('section', undefined, 'row');
  let hasUnsavedLayout = () => false;
  if (selected) {
    const choose = selectControl(toolbar, 'Property layout', catalog.map(property => [property.id, property.name]));
    choose.value = selected.id;
    choose.addEventListener('change', () => {
      if (hasUnsavedLayout() && !confirm('Discard the unsaved changes to this layout?')) {
        choose.value = selected.id;
        return;
      }
      activeProperty = choose.value;
      void openPanel('properties');
    });
  }
  const create = element('details');
  create.append(element('summary', 'Create property'));
  const name = input(create, 'New property name');
  create.append(action('Create layout', async () => {
    if (hasUnsavedLayout() && !confirm('Discard the unsaved changes to this layout?')) return;
    const created = await request('properties', {name: name.value, geometry: []});
    if (!current(id)) return;
    activeProperty = created.id;
    await openPanel('properties');
  }));
  toolbar.append(create);
  workspace.append(toolbar);
  if (!selected) return;

  const layout = await request('properties?id=' + selected.id);
  if (!current(id)) return;
  let floorUrl = '';
  if (layout.floor_plan) {
    try {
      const blob = await request('properties/floor-plan?id=' + layout.id, undefined, true);
      if (!current(id)) return;
      floorUrl = URL.createObjectURL(blob);
      urls.add(floorUrl);
    } catch (error) {
      if (!current(id)) return;
      message('Floor plan: ' + error.message);
    }
  }
  const aspect = layout.floor_plan ? layout.floor_plan.height / layout.floor_plan.width : 1;
  const draft = {geometry: layout.geometry, cameras: layout.cameras, sensors: layout.sensors, correlation_groups: layout.correlation_groups ?? []};
  const layers = Object.fromEntries(cartographerLayers.map(([key]) => [key, !['blind', 'activity'].includes(key)]));
  let observed = layout.observations;
  const surface = element('article', undefined, 'property map-surface');
  const mapHost = element('div');
  const toggles = element('fieldset', undefined, 'map-layers row');
  toggles.append(element('legend', 'Map layers'));
  for (const [key, label] of cartographerLayers) {
    const control = element('input');
    control.type = 'checkbox';
    control.checked = layers[key];
    labeled(toggles, label, control);
    control.addEventListener('change', () => { layers[key] = control.checked; draw(); });
  }
  const edit = element('section', undefined, 'setting cartographer-editor');
  const title = input(edit, 'Property name', layout.name);
  const status = element('p', '', 'muted');
  let dirty = false;
  let mapClick = null;

  function draw() {
    const display = mapFigure(title.value || layout.name, draft, layers, aspect, floorUrl, observed);
    display.classList.toggle('map-picking', Boolean(mapClick));
    if (mapClick) {
      display.addEventListener('click', event => {
        const point = display.createSVGPoint();
        point.x = event.clientX;
        point.y = event.clientY;
        const location = point.matrixTransform(display.getScreenCTM().inverse());
        mapClick([Math.max(0, Math.min(1000, Math.round(location.x))),
          Math.max(0, Math.min(1000, Math.round(location.y / aspect)))]);
      });
    }
    mapHost.replaceChildren(display);
  }
  function changed() { dirty = true; status.textContent = 'Unsaved layout changes'; draw(); }

  const equipment = new Map(registry.map(camera => [camera.id, camera]));
  for (const camera of observed.cameras) if (!equipment.has(camera.id)) equipment.set(camera.id, camera);
  const assets = cartographerEditor(edit, draft, equipment, {
    change: changed,
    pick(callback) { mapClick = callback; draw(); },
  });
  const associations = correlationEditor(draft, equipment, changed);
  const awaitingApply = () => assets.awaitingApply() || associations.awaitingApply();
  hasUnsavedLayout = () => dirty || awaitingApply();
  title.addEventListener('input', changed);
  edit.append(status, action('Save property', async () => {
    if (awaitingApply()) throw new Error('Apply the item or cancel editing before saving.');
    await request('properties', {id: layout.id, revision: layout.revision, name: title.value, ...draft});
    if (current(id)) { activeProperty = layout.id; await openPanel('properties'); }
  }));

  const floorTools = element('details');
  floorTools.append(element('summary', 'Manage floor plan'));
  const file = input(floorTools, 'Floor plan image');
  file.type = 'file';
  file.accept = 'image/jpeg,image/png';
  floorTools.append(action('Upload floor plan', async () => {
    if (dirty || awaitingApply()) throw new Error('Save the layout before uploading a floor plan.');
    if (!file.files[0]) throw new Error('Choose a JPEG or PNG floor plan.');
    await request('properties/floor-plan?id=' + layout.id + '&revision=' + layout.revision, file.files[0]);
    if (current(id)) { activeProperty = layout.id; await openPanel('properties'); }
  }));
  if (layout.floor_plan) floorTools.append(action('Remove floor plan', async () => {
    if (dirty || awaitingApply()) throw new Error('Save the layout before removing its floor plan.');
    if (!confirm('Remove the floor plan image from this layout?')) return;
    await request('properties', {action: 'remove-floor-plan', approved: true, id: layout.id, revision: layout.revision});
    if (current(id)) { activeProperty = layout.id; await openPanel('properties'); }
  }));
  floorTools.append(element('small', 'JPEG or PNG, up to 1 MiB. Uploads are normalized and stored on this station.'));
  const remove = element('details');
  remove.append(element('summary', 'Remove property'), action('Delete this layout', async () => {
    if (!confirm('Delete “' + layout.name + '” and its floor plan?')) return;
    await request('properties', {action: 'delete', approved: true, id: layout.id, revision: layout.revision});
    if (current(id)) { activeProperty = ''; await openPanel('properties'); }
  }));
  edit.append(associations.panel, floorTools, remove);
  const observations = element('div');
  const refreshObservations = () => observations.replaceChildren(cartographerObservations(layout, observed, equipment));
  surface.append(element('h2', layout.name), toggles, mapHost,
    element('p', 'Dashed sectors are operator estimates. Solid sectors are operator-calibrated. Dots mark room samples outside configured sectors. Walls and obstructions are not modeled.', 'muted'),
    action('Refresh observed activity', async () => {
      const fresh = await request('properties?id=' + layout.id);
      if (!current(id)) return;
      if (fresh.revision !== layout.revision) throw new Error('The saved map changed. Reopen this layout to refresh its data.');
      observed = fresh.observations;
      refreshObservations();
      draw();
    }), observations, propertyCorrelations(layout.id, id));
  refreshObservations();
  const arrangement = element('div', undefined, 'cartographer');
  arrangement.append(surface, edit);
  workspace.append(arrangement);
  draw();
}

const correlationMethodLabels = {
  shared_zone: 'Shared property zone', shared_infrastructure: 'Shared infrastructure',
  dependency: 'Camera dependency', equipment: 'Registered equipment', shared_environment: 'Shared exposure change',
};

function correlationEditor(draft, registry, changed) {
  const panel = element('details', undefined, 'setting');
  const entries = element('div', undefined, 'stack');
  const editor = element('div');
  panel.append(element('summary', 'Event correlation groups'), entries,
    action('Add correlation group', () => edit(-1)), editor);
  function list() {
    entries.replaceChildren();
    for (const [index, group] of draft.correlation_groups.entries()) {
      entries.append(action('Edit ' + group.name, () => edit(index)));
    }
    if (!draft.correlation_groups.length) entries.append(element('p', 'No correlation groups configured.'));
  }
  function edit(index) {
    const original = draft.correlation_groups[index];
    const form = element('fieldset');
    const name = input(form, 'Group name', original?.name || '');
    const kind = selectControl(form, 'Association type', Object.entries(correlationMethodLabels));
    kind.value = original?.kind || 'shared_zone';
    const seconds = input(form, 'Maximum separation in seconds', original?.window_seconds || 10);
    seconds.type = 'number';
    seconds.min = '1';
    seconds.max = '60';
    const participants = element('div');
    form.append(participants);
    let selectedMembers;
    let category;
    function members() {
      participants.replaceChildren();
      const spatial = ['shared_zone', 'equipment', 'shared_environment'].includes(kind.value);
      const cameraOptions = draft.cameras.map(row => [row.camera_id, registry.get(row.camera_id)?.name || 'Unavailable camera']);
      const names = new Map(cameraOptions);
      const previous = original?.members || [];
      category = null;
      if (kind.value === 'dependency') {
        const choices = [['', 'Choose a mapped camera'], ...cameraOptions];
        const upstream = selectControl(participants, 'Upstream camera', choices);
        const downstream = selectControl(participants, 'Dependent camera', choices);
        upstream.value = previous[0]?.camera_id || '';
        downstream.value = previous[1]?.camera_id || '';
        selectedMembers = () => [upstream.value, downstream.value].filter(Boolean).map(camera_id => ({camera_id}));
        return;
      }
      if (kind.value === 'equipment') category = input(participants, 'Configured equipment class', original?.equipment_class || '');
      const options = new Map();
      for (const [camera, label] of cameraOptions) {
        if (!spatial) options.set(JSON.stringify([camera, '']), label);
      }
      if (spatial) {
        for (const region of draft.geometry) {
          if (names.has(region.camera_id) && region.camera_zone) {
            options.set(JSON.stringify([region.camera_id, region.camera_zone]), names.get(region.camera_id) + ' · ' + region.camera_zone);
          }
        }
      }
      const checks = [];
      for (const [key, label] of options) {
        const [camera_id, zone] = JSON.parse(key);
        const check = element('input');
        check.type = 'checkbox';
        check.checked = previous.some(row => row.camera_id === camera_id && (row.zone || '') === zone);
        labeled(participants, label, check);
        checks.push({check, camera_id, zone});
      }
      if (!checks.length) participants.append(element('p', spatial ? 'Link camera zones to the property first.' : 'Map approved cameras first.'));
      selectedMembers = () => checks.filter(row => row.check.checked).map(({camera_id, zone}) => ({camera_id, zone}));
    }
    kind.addEventListener('change', members);
    members();
    form.append(action('Apply correlation group', () => {
      const group = {name: name.value.trim(), kind: kind.value, window_seconds: Number(seconds.value), members: selectedMembers()};
      if (category) group.equipment_class = category.value.trim();
      const cameras = new Set(group.members.map(row => row.camera_id));
      if (!group.name || !Number.isInteger(group.window_seconds) || group.window_seconds < 1 || group.window_seconds > 60 ||
          cameras.size !== group.members.length || cameras.size < 2 || cameras.size > 8) {
        throw new Error('Enter a group name, a window of 1–60 seconds, and distinct cameras.');
      }
      if (index < 0) draft.correlation_groups.push(group);
      else draft.correlation_groups[index] = group;
      editor.replaceChildren();
      list();
      changed();
    }), action('Cancel group edit', () => editor.replaceChildren()));
    if (original) form.append(action('Remove group', () => {
      draft.correlation_groups.splice(index, 1);
      editor.replaceChildren();
      list();
      changed();
    }));
    editor.replaceChildren(form);
  }
  list();
  return {panel, awaitingApply: () => editor.childElementCount > 0};
}

function propertyCorrelations(property, generation) {
  const details = element('details');
  details.append(element('summary', 'Inferred event associations'));
  const results = element('div', undefined, 'stack');
  let serial = 0;
  const load = async () => {
    const requestId = ++serial;
    const reply = await request('event-correlations?property=' + encodeURIComponent(property));
    if (!current(generation) || requestId !== serial) return;
    results.replaceChildren();
    for (const group of reply.groups) {
      const block = element('article', undefined, 'setting');
      block.append(element('h3', group.name), element('p', correlationMethodLabels[group.method]));
      if (group.state === 'mapping_unavailable') block.append(element('p', 'One or more saved camera or zone mappings are unavailable.'));
      else if (!group.pairs.length) block.append(element('p', 'No matching events in the review window.'));
      for (const pair of group.pairs) {
        const row = element('div', undefined, 'setting');
        row.append(element('p', [pair.kind.replaceAll('_', ' '), pair.gap_ms + ' ms apart', pair.transition].filter(Boolean).join(' · ')));
        for (const event of pair.support) {
          row.append(element('p', [event.camera_name, event.zone, localTime(event.time)].filter(Boolean).join(' · ')));
          if (event.recording_id) {
            row.append(action('Inspect recording · ' + event.camera_name, () => {
              openEvidenceId = event.recording_id;
              return openPanel('evidenceIndex');
            }));
          }
        }
        block.append(row);
      }
      results.append(block);
    }
    if (!reply.groups.length) results.append(element('p', 'Configure a correlation group for this property.'));
  };
  details.append(element('p', 'Compare linked observations and review independent explanations.'), action('Refresh event associations', load), results);
  details.addEventListener('toggle', () => {
    if (details.open) void load().catch(error => { if (current(generation)) message(error.message); });
  });
  return details;
}

function cartographerEditor(edit, draft, equipment, hooks) {
  const items = element('div', undefined, 'stack');
  const available = element('details');
  available.append(element('summary', 'Map items'), items);
  const forms = element('div');
  edit.append(available);
  const buildOptions = [['', 'Choose item type'], ...Object.entries(cartographerKinds)];
  const create = selectControl(edit, 'Add map item', buildOptions);
  edit.append(forms);
  const mappedCameras = () => draft.cameras.map(camera => camera.camera_id);
  let itemOpen = false;

  function formatName(group, item) {
    if (group === 'cameras') return equipment.get(item.camera_id)?.name || 'Unavailable camera';
    return item.label;
  }
  function list() {
    items.replaceChildren();
    for (const group of ['geometry', 'cameras', 'sensors']) {
      draft[group].forEach((item, index) => {
        let kind = item.kind;
        if (group === 'cameras') kind = 'camera';
        if (group === 'sensors') kind = 'sensor';
        items.append(action('Edit ' + formatName(group, item), () => form(kind, group, index)));
      });
    }
    if (!items.children.length) items.append(element('p', 'No map items.'));
  }
  function clear() {
    itemOpen = false;
    hooks.pick(null);
    create.value = '';
    forms.replaceChildren();
  }
  function form(kind, group, index) {
    if (itemOpen && !confirm('Discard changes to the open map item?')) { create.value = ''; return; }
    clear();
    itemOpen = true;
    const original = draft[group][index];
    const box = element('fieldset');
    box.append(element('legend', (original ? 'Edit ' : 'Add ') + cartographerKinds[kind]));
    const label = kind === 'camera' ? null : input(box, 'Map item label', original?.label || '');
    let read;
    if (group === 'geometry') read = cartographerShapeForm(box, kind, original, label, hooks, equipment, mappedCameras());
    if (group === 'cameras') read = cartographerCameraForm(box, original, hooks, equipment, mappedCameras());
    if (group === 'sensors') {
      const value = selectControl(box, 'Sensor type', ['contact', 'environmental', 'power', 'network', 'other'].map(key => [key, key]));
      value.value = original?.kind || 'contact';
      const position = cartographerPosition(box, original?.position || ['', ''], hooks);
      const authorized = element('input');
      authorized.type = 'checkbox';
      authorized.checked = Boolean(original?.authorized);
      labeled(box, 'I am authorized to map this sensor', authorized);
      read = () => {
        if (!authorized.checked) throw new Error('Confirm that you are authorized to map this sensor.');
        return {kind: value.value, label: label.value, position: position(), authorized: true};
      };
    }
    box.append(action('Apply map item', () => {
      const item = read();
      if (group !== 'cameras' && !item.label.trim()) throw new Error('Enter a map item label.');
      if (index < 0) draft[group].push(item);
      else draft[group][index] = item;
      clear(); list(); hooks.change();
    }), action('Cancel map item', clear));
    if (index >= 0) box.append(action('Remove map item', () => {
      if (group === 'cameras' && draft.geometry.some(feature => feature.camera_id === original.camera_id)) {
        throw new Error('Unlink its monitoring zones before removing this camera.');
      }
      draft[group].splice(index, 1);
      clear(); list(); hooks.change();
    }));
    forms.append(box);
    box.querySelector('input, select')?.focus();
  }
  create.addEventListener('change', () => {
    const kind = create.value;
    if (kind) form(kind, kind === 'camera' ? 'cameras' : kind === 'sensor' ? 'sensors' : 'geometry', -1);
  });
  list();
  return {awaitingApply: () => itemOpen};
}

function mapNumber(control) {
  if (control.value === '' || !control.validity.valid || !Number.isInteger(Number(control.value))) {
    throw new Error('Enter a valid value for ' + control.parentElement.textContent.trim() + '.');
  }
  return Number(control.value);
}

function cartographerPosition(box, position, hooks) {
  const x = numberControl(box, 'Map X (0–1000)', position[0], 0, 1000);
  const y = numberControl(box, 'Map Y (0–1000)', position[1], 0, 1000);
  box.append(action('Pick position on map', () => {
    hooks.pick(point => {
      [x.value, y.value] = point;
      x.dispatchEvent(new Event('input', {bubbles: true}));
      hooks.pick(null);
    });
  }));
  return () => [mapNumber(x), mapNumber(y)];
}

function cartographerPolygon(box, points, hooks) {
  const values = input(box, 'Points (one X, Y pair per line)', points.map(point => point.join(', ')).join('\n'), 'textarea');
  box.append(action('Pick points on map', () => {
    values.value = '';
    values.dispatchEvent(new Event('input', {bubbles: true}));
    hooks.pick(point => {
      values.value += (values.value ? '\n' : '') + point.join(', ');
      values.dispatchEvent(new Event('input', {bubbles: true}));
    });
  }), action('Finish picking points', () => hooks.pick(null)));
  return () => {
    const coordinates = values.value.trim().split('\n').filter(line => line.trim()).map(line => {
      const parts = line.split(',').map(value => value.trim());
      if (parts.length !== 2 || !parts.every(value => /^\d{1,4}$/.test(value) && Number(value) <= 1000)) {
        throw new Error('Enter coordinate pairs with each value from 0 to 1,000.');
      }
      return parts.map(Number);
    });
    if (coordinates.length < 3 || coordinates.length > 12) throw new Error('Use 3 to 12 polygon vertices.');
    return coordinates;
  };
}

function cartographerShapeForm(box, kind, current, label, hooks, equipment, mapped) {
  const mode = selectControl(box, 'Shape', ['room', 'zone'].includes(kind) ? [['rect', 'Rectangle'], ['polygon', 'Polygon']] : [['rect', 'Rectangle']]);
  mode.value = current?.points ? 'polygon' : 'rect';
  const rectangle = element('div');
  const polygon = element('div');
  const values = current?.rect || [100, 100, 400, 300];
  const boundaries = ['Left', 'Top', 'Right', 'Bottom'].map((name, index) => numberControl(rectangle, name + ' (0–1000)', values[index], 0, 1000));
  const guidance = element('p', '', 'muted');
  rectangle.append(guidance, action('Draw rectangle on map', () => {
    let first;
    guidance.textContent = 'Choose the first corner on the map.';
    hooks.pick(point => {
      if (!first) { first = point; guidance.textContent = 'Choose the opposite corner.'; return; }
      const edges = [Math.min(point[0], first[0]), Math.min(point[1], first[1]), Math.max(point[0], first[0]), Math.max(point[1], first[1])];
      boundaries.forEach((control, index) => { control.value = edges[index]; });
      guidance.textContent = '';
      hooks.pick(null);
    });
  }));
  const points = cartographerPolygon(polygon, current?.points || [], hooks);
  const change = () => { rectangle.hidden = mode.value !== 'rect'; polygon.hidden = !rectangle.hidden; hooks.pick(null); };
  mode.addEventListener('change', change);
  box.append(rectangle, polygon);
  change();
  let camera, zone;
  if (kind === 'zone') {
    camera = selectControl(box, 'Linked camera', [['', 'Unlinked'], ...mapped.map(id => [id, equipment.get(id)?.name || 'Unavailable camera'])]);
    camera.value = current?.camera_id || '';
    zone = selectControl(box, 'Linked camera zone', []);
    const setZones = () => {
      const regions = JSON.parse(equipment.get(camera.value)?.zones || '[]');
      if (camera.value === current?.camera_id && !regions.some(item => item.name === current.camera_zone)) regions.push({name: current.camera_zone});
      zone.replaceChildren(...[...new Set(regions.map(region => region.name))].map(name => {
        const option = element('option', name);
        option.value = name;
        return option;
      }));
      if (camera.value === current?.camera_id) zone.value = current.camera_zone;
      zone.parentElement.hidden = !camera.value;
    };
    camera.addEventListener('change', setZones);
    setZones();
  }
  return () => ({
    kind, label: label.value,
    ...(mode.value === 'rect' ? {rect: boundaries.map(mapNumber)} : {points: points()}),
    ...(camera?.value ? {camera_id: camera.value, camera_zone: zone.value} : {}),
  });
}

function cartographerCameraForm(box, current, hooks, equipment, mapped) {
  const choices = [['', 'Choose registered camera']];
  for (const [id, camera] of equipment) {
    if ((!mapped.includes(id) && ['active', 'disabled'].includes(camera.state)) || current?.camera_id === id) choices.push([id, camera.name]);
  }
  const camera = selectControl(box, 'Registered camera', choices);
  camera.value = current?.camera_id || '';
  const position = cartographerPosition(box, current?.position || ['', ''], hooks);
  const direction = numberControl(box, 'Direction (degrees clockwise from map top)', current?.direction ?? '', 0, 359);
  const degrees = numberControl(box, 'Estimated viewing angle (degrees)', current?.field_degrees ?? '', 1, 179);
  const reach = numberControl(box, 'Estimated reach (map-width units)', current?.reach ?? '', 1, 1000);
  const calibration = element('details');
  calibration.append(element('summary', 'Operator-verified coverage'));
  const use = element('input');
  use.type = 'checkbox';
  use.checked = Boolean(current?.calibration);
  labeled(calibration, 'I verified these visible boundaries on site', use);
  const points = cartographerPolygon(calibration, current?.calibration?.points || [], hooks);
  box.append(calibration);
  box.addEventListener('input', event => { if (event.target !== use) use.checked = false; });
  return () => {
    if (!camera.value) throw new Error('Choose a registered camera.');
    const draft = {camera_id: camera.value, position: position(), direction: mapNumber(direction),
      field_degrees: mapNumber(degrees), reach: mapNumber(reach)};
    if (use.checked) {
      const polygon = points();
      const same = current?.camera_id === draft.camera_id && JSON.stringify(current.position) === JSON.stringify(draft.position) &&
        current.direction === draft.direction && current.field_degrees === draft.field_degrees && current.reach === draft.reach &&
        JSON.stringify(current?.calibration?.points) === JSON.stringify(polygon);
      draft.calibration = {points: polygon, checked_at: same ? current.calibration.checked_at : Date.now()};
    }
    return draft;
  };
}

function cartographerObservations(layout, observed, registry) {
  const section = element('section');
  section.append(element('h2', 'Equipment and observed activity'),
    element('p', observed.source + ' · ' + localTime(observed.from) + ' to ' + localTime(observed.to), 'muted'));
  for (const row of observed.cameras) {
    const counts = observed.activity.filter(entry => entry.camera_id === row.id);
    const health = [cameraObserved(row, observed.to) ? 'Available' : 'Unavailable', 'last frame ' + localTime(row.last_at)];
    if (row.battery_percent >= 0 && row.battery_percent !== null) health.push('battery ' + row.battery_percent + '%');
    if (row.thermal >= 0 && row.thermal !== null) health.push('thermal level ' + row.thermal + '/6');
    const activity = counts.map(entry => entry.observations + ' ' + entry.kind + ' observations');
    section.append(element('p', [row.name, ...health, ...(activity.length ? activity : ['No retained motion or object events in this period'])].join(' · ')));
  }
  if (layout.sensors.length) {
    section.append(element('p', layout.sensors.map(sensor => sensor.label + ' (' + sensor.kind + ')').join(', ') + ' · manually mapped, telemetry unavailable.'));
  }
  const zones = layout.geometry.filter(feature => feature.camera_id);
  if (zones.length) {
    const entries = new Map(observed.zone_motion.map(row => [JSON.stringify([row.camera_id, row.zone]), row.observations]));
    section.append(element('h3', 'Linked zone motion'));
    const list = element('ul');
    zones.forEach(zone => {
      const count = entries.get(JSON.stringify([zone.camera_id, zone.camera_zone]));
      list.append(element('li', zone.label + ' · ' + (count === undefined && entries.size >= observed.zone_limit ? 'Unavailable' : (count || 0) + ' retained observations')));
    });
    section.append(list);
  }
  if (observed.recent_events.length) {
    section.append(element('h3', 'Recent events'));
    const list = element('ul');
    for (const event of observed.recent_events) {
      list.append(element('li', [localTime(event.time), registry.get(event.camera_id)?.name || 'Camera', event.kind.replaceAll('_', ' ')].join(' · ')));
    }
    section.append(list);
  }
  return section;
}
