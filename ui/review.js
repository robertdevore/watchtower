'use strict';

async function syncPlayback(id) {
  heading('Synchronized playback');
  const {cameras} = await request('cameras');
  if (!current(id)) return;
  const filters = element('section', undefined, 'setting');
  const choices = element('fieldset', undefined, 'row');
  choices.append(element('legend', 'Playback cameras (up to four)'));
  for (const camera of cameras.filter(row => row.state !== 'pending')) {
    const control = element('input');
    control.type = 'checkbox';
    control.value = camera.id;
    labeled(choices, camera.name, control);
  }
  const from = input(filters, 'Playback from (local time)');
  from.type = 'datetime-local';
  const before = input(filters, 'Playback before (local time)');
  before.type = 'datetime-local';
  filters.append(choices);
  const summary = element('p', 'Choose two or more cameras to compare recordings.', 'muted');
  const playback = element('section');
  playback.hidden = true;
  const playableTime = element('output');
  const slider = element('input');
  slider.type = 'range';
  slider.min = 0;
  slider.setAttribute('aria-label', 'Shared recording timestamp');
  const controls = element('div', undefined, 'row');
  const grid = element('div', undefined, 'grid command-sync-grid');
  let tracks = [];
  let moments = [];
  let loadSerial = 0;
  let imageSerial = 0;
  let playing = 0;

  function pause() {
    playing++;
    clearTimeout(playbackTimer);
  }
  async function render(index) {
    const at = moments[index];
    if (at === undefined) return;
    const serial = ++imageSerial;
    slider.value = index;
    playableTime.textContent = new Date(at).toISOString() + ' · ' + (index + 1) + ' of ' + moments.length + ' receipt times';
    await Promise.all(tracks.map(async track => {
      const candidate = latestAtOrBefore(track.frames, at);
      if (!candidate || at - candidate.received_at > 2000) {
        clearImage(track.image);
        track.imageId = '';
        track.caption.textContent = 'No retained frame within the preceding 2 seconds.';
        return;
      }
      const caption = 'Frame ' + new Date(candidate.received_at).toISOString() + ' · ' + (at - candidate.received_at) + ' ms before cursor';
      if (track.imageId === candidate.id) { track.caption.textContent = caption; return; }
      clearImage(track.image);
      track.imageId = '';
      track.caption.textContent = 'Loading retained frame';
      try {
        const blob = await request('recordings/frame?id=' + candidate.id, undefined, true);
        if (!current(id) || serial !== imageSerial) return;
        paint(track.image, blob);
        track.caption.textContent = caption;
        track.imageId = candidate.id;
      } catch (error) {
        if (current(id) && serial === imageSerial) track.caption.textContent = 'Frame unavailable · ' + error.message;
      }
    }));
  }
  function play(index, run) {
    if (!current(id) || playing !== run || index >= moments.length - 1) return;
    const interval = moments[index + 1] - moments[index];
    if (interval > 5000) {
      message('Playback reached a recording gap. Move the shared cursor to continue.');
      return;
    }
    playbackTimer = setTimeout(async () => {
      if (!current(id) || playing !== run) return;
      await render(index + 1);
      play(index + 1, run);
    }, Math.max(125, interval));
  }
  slider.addEventListener('input', () => { pause(); message(); void render(Number(slider.value)); });
  controls.append(action('Play shared timeline', () => { pause(); message(); return play(Number(slider.value), playing); }),
    action('Pause shared timeline', pause), slider, playableTime);
  playback.append(controls, grid);
  filters.append(action('Load synchronized recordings', async () => {
    const selected = [...choices.querySelectorAll('input:checked')].map(control => control.value);
    if (selected.length < 2 || selected.length > 4) throw new Error('Choose two to four cameras.');
    const since = from.value ? Date.parse(from.value) : null;
    const end = before.value ? Date.parse(before.value) : null;
    if (since !== null && end !== null && since >= end) throw new Error('Choose an end time after the start time.');
    pause();
    imageSerial++;
    const serial = ++loadSerial;
    playback.hidden = true;
    for (const track of tracks) clearImage(track.image);
    grid.replaceChildren();
    const loads = await Promise.all(selected.map(async camera => {
      const query = new URLSearchParams({camera});
      if (since !== null) query.set('since', since);
      if (end !== null) query.set('before', end);
      const data = await request('recordings?' + query);
      return {name: cameras.find(row => row.id === camera).name, frames: data.frames.reverse(), bounded: data.frames.length >= 250};
    }));
    if (!current(id) || serial !== loadSerial) return;
    tracks = loads.map(track => {
      const card = element('article', undefined, 'setting');
      const image = element('img');
      image.alt = 'Retained footage from ' + track.name;
      image.hidden = true;
      const caption = element('p', '', 'muted');
      const feed = element('div', undefined, 'command-preview');
      feed.append(image, caption);
      card.append(element('h2', track.name), feed);
      grid.append(card);
      return {...track, image, caption, imageId: ''};
    });
    moments = [...new Set(tracks.flatMap(track => track.frames.map(frame => frame.received_at)))].sort((a, b) => a - b);
    if (!moments.length) { summary.textContent = 'No retained recordings for the selected cameras and range.'; return; }
    summary.textContent = tracks.map(track => track.name + ' · ' + track.frames.length + ' retained frames').join(' · ') +
      (tracks.some(track => track.bounded) ? ' · Refine the time range to review older frames.' : '');
    slider.max = moments.length - 1;
    slider.value = 0;
    playback.hidden = false;
    message();
    await render(0);
  }));
  workspace.append(filters, summary, playback,
    element('p', 'Synchronization uses Watchtower server receipt time. Preview labels show each frame’s actual receipt time and offset from the cursor.', 'muted'));
}

function latestAtOrBefore(frames, time) {
  let low = 0;
  let high = frames.length;
  while (low < high) {
    const middle = Math.floor((low + high) / 2);
    if (frames[middle].received_at <= time) low = middle + 1;
    else high = middle;
  }
  return frames[low - 1];
}

let openEvidenceId = '';

async function evidenceIndex(id) {
  heading('Evidence');
  const {frames} = await request('command/evidence');
  if (!current(id)) return;
  const details = element('section', undefined, 'setting');
  const summary = element('p');
  const pick = selectControl(workspace, 'Retained evidence', [
    ['', 'Choose a retained frame'], ...frames.map(frame => [frame.id, frame.camera_name + ' · ' + localTime(frame.received_at)]),
  ]);
  let selected = openEvidenceId;
  openEvidenceId = '';
  if (selected && !frames.some(frame => frame.id === selected)) {
    const older = element('option', 'Linked retained frame');
    older.value = selected;
    pick.append(older);
  }
  if (!selected) selected = frames[0]?.id || '';
  pick.value = selected;
  let serial = 0;
  const show = async () => {
    const key = pick.value;
    const order = ++serial;
    details.replaceChildren();
    if (!key) return;
    const report = await request('command/evidence?id=' + key);
    if (!current(id) || order !== serial) return;
    const row = report.normalized_jpeg;
    const lineage = element('ol', undefined, 'command-lineage');
    lineage.append(element('li', (report.events.length ? report.events.map(entry => entry.kind.replaceAll('_', ' ') + ' · ' + localTime(entry.time)).join(', ') : 'No linked event'), 'setting'),
      element('li', 'Normalized JPEG · ' + row.camera_name + ' · Station receipt ' + localTime(row.received_at), 'setting'));
    if (row.captured_at) lineage.append(element('li', 'Device-reported capture time ' + localTime(row.captured_at), 'setting'));
    const verification = element('output');
    const digest = element('code', row.digest);
    const checksum = element('li', undefined, 'setting');
    checksum.append(element('p', 'SHA-256 · ' + row.bytes.toLocaleString() + ' bytes'), digest, element('p', row.protected ? 'Protected from retention' : 'Normal retention'));
    lineage.append(checksum);
    details.append(element('h2', 'Evidence lineage'), lineage, element('small', report.source),
      element('div', undefined, 'row'));
    details.lastElementChild.append(action('Verify selected evidence', async () => {
      const verified = await request('evidence?id=' + key);
      if (current(id) && order === serial) verification.textContent = verified.verified ? 'SHA-256 verified' : 'Stored recording differs from its recorded digest';
    }), verification);
  };
  pick.addEventListener('change', () => { void show().catch(error => { if (current(id)) message(error.message); }); });
  summary.textContent = frames.length ? 'Showing the 50 most recent retained frames at most.' : 'No retained evidence is available.';
  workspace.append(summary, details);
  await show();
}

async function zones(id) {
  heading('Zones');
  const {cameras} = await request('cameras');
  if (!current(id)) return;
  const choices = cameras.filter(camera => camera.state !== 'pending');
  const filter = element('div', undefined, 'row');
  const selected = selectControl(filter, 'Camera zones', choices.map(camera => [camera.id, camera.name]));
  const content = element('div', undefined, 'stack');
  workspace.append(filter, content);
  function editor() {
    content.replaceChildren();
    const camera = choices.find(row => row.id === selected.value);
    if (!camera) { content.append(element('p', 'Approve a camera to configure its monitoring regions.')); return; }
    const regions = JSON.parse(camera.zones);
    const masks = JSON.parse(camera.masks);
    const graphic = mapNode('svg', {viewBox: '0 0 1000 1000', class: 'map cartographer-map', role: 'img', 'aria-label': camera.name + ' region diagram'});
    const draw = () => {
      graphic.replaceChildren();
      for (const [set, privacy] of [[regions.map(region => region.rect), false], [masks, true]]) {
        set.forEach(([left, top, right, bottom], index) => {
          graphic.append(mapNode('polygon', {points: [[left, top], [right, top], [right, bottom], [left, bottom]].map(p => p.join(',')).join(' '),
            class: privacy ? 'map-entrance' : 'map-zone'}),
          mapNode('text', {x: left + 10, y: top + 26}, privacy ? 'Privacy mask ' + (index + 1) : regions[index].name));
        });
      }
    };
    const controls = element('div', undefined, 'setting');
    const shapeControls = element('div');
    function fieldsets() {
      shapeControls.replaceChildren();
      for (const [set, privacy] of [[regions, false], [masks, true]]) {
        set.forEach((item, index) => {
          const box = element('fieldset', undefined, 'row');
          const label = privacy ? 'Privacy mask ' : 'Motion zone ';
          box.append(element('legend', label + (index + 1)));
          if (!privacy) {
            const name = input(box, 'Zone name', item.name);
            name.addEventListener('input', () => { item.name = name.value; draw(); });
            const threshold = numberControl(box, 'Luminance threshold (1–255)', item.threshold, 1, 255);
            threshold.addEventListener('input', () => { item.threshold = Number(threshold.value); });
            const minimum = numberControl(box, 'Changed samples (%)', Math.round(item.minimum * 100), 1, 100);
            minimum.addEventListener('input', () => { item.minimum = Number(minimum.value) / 100; });
          }
          const rect = privacy ? item : item.rect;
          ['Left', 'Top', 'Right', 'Bottom'].forEach((name, axis) => {
            const number = numberControl(box, name + ' (0–1000)', rect[axis], 0, 1000);
            number.addEventListener('input', () => { rect[axis] = Number(number.value); draw(); });
          });
          box.append(action('Remove ' + label.trim().toLowerCase(), () => { set.splice(index, 1); fieldsets(); draw(); }));
          shapeControls.append(box);
        });
      }
    }
    const add = (privacy) => {
      const set = privacy ? masks : regions;
      if (set.length >= 16) throw new Error('The camera supports up to 16 regions of each type.');
      const rect = [250, 250, 750, 750];
      set.push(privacy ? rect : {name: '', rect, threshold: 25, minimum: .08});
      fieldsets();
      draw();
      shapeControls.lastElementChild?.querySelector('input')?.focus();
    };
    controls.append(action('Add motion zone', () => add(false)), action('Add privacy mask', () => add(true)), shapeControls,
      action('Save camera regions', async () => {
        const invalid = [...controls.querySelectorAll('input[type=number]')].some(input => input.value === '' || !input.validity.valid);
        if (invalid) throw new Error('Check the region values before saving.');
        await request('cameras', {id: camera.id, zones: regions, masks});
        if (current(id)) {
          camera.zones = JSON.stringify(regions);
          camera.masks = JSON.stringify(masks);
          message('Saved camera regions.');
        }
      }));
    const diagram = element('article', undefined, 'property');
    diagram.append(graphic, element('p', 'Camera image coordinates from 0 to 1,000. Blue outlines are motion zones. Amber outlines are privacy masks.', 'muted'));
    const layout = element('div', undefined, 'cartographer');
    layout.append(diagram, controls);
    content.append(layout);
    fieldsets();
    draw();
  }
  selected.addEventListener('change', editor);
  editor();
}
