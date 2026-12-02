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
    lineage.setAttribute('aria-label', 'Evidence relationships');
    lineage.setAttribute('role', 'list');
    const captureNode = element('li', undefined, 'lineage-node');
    captureNode.append(element('h3', 'Camera capture'), element('p', row.camera_name),
      element('p', row.captured_at ? 'Device-reported capture time ' + localTime(row.captured_at) : 'Device capture time unreported'));
    const provenance = element('details');
    provenance.append(element('summary', 'Capture provenance'));
    if (report.provenance) {
      const {configuration, capture, configuration_sha256: profileDigest} = report.provenance;
      const {recording, detection, privacy} = configuration;
      const disposition = capture.retained_at_capture ? 'Retained at capture' : 'Promoted from the pre-event buffer';
      provenance.append(element('p', disposition + ' · ' + recording.mode + ' mode · ' + recording.segment_seconds + ' second segment'),
        element('p', 'Normalized JPEG · ' + capture.width + ' × ' + capture.height + ' · Rotation ' + capture.rotation_degrees + '°'),
        element('p', privacy.pixel_masks.length + ' pixel masks · ' + privacy.analytics_exclusions.length + ' analytics exclusions'),
        element('p', 'Object sample · ' + capture.object_sample.replaceAll('_', ' ')));
      if (detection.model) {
        const {id: model, version, runtime_os_version: runtime} = detection.model;
        provenance.append(element('p', [model, version, runtime].filter(Boolean).join(' · ')));
      }
      const zoneDetails = element('ul');
      for (const zone of detection.active_zones) {
        zoneDetails.append(element('li', zone.name + ' · Motion threshold ' + zone.threshold + ' · Minimum affected area ' +
          Math.round(zone.minimum * 100) + '% · Object confidence ' + Math.round(zone.confidence * 100) + '%'));
      }
      provenance.append(zoneDetails, element('p', 'Configuration SHA-256'), element('code', profileDigest));
    } else {
      provenance.append(element('p', 'Capture provenance is unavailable for this recording.'));
    }
    captureNode.append(provenance);

    const recording = element('li', undefined, 'lineage-node lineage-recording');
    const verification = element('output');
    recording.append(element('h3', 'Retained JPEG'), element('p', 'Station receipt ' + localTime(row.received_at)),
      element('p', 'SHA-256 · ' + row.bytes.toLocaleString() + ' bytes'), element('code', row.digest),
      element('p', row.protected ? 'Protected from retention' : 'Normal retention'),
      action('Verify selected evidence', async () => {
        const verified = await request('evidence?id=' + key);
        if (current(id) && order === serial) verification.textContent = verified.verified ? 'SHA-256 verified' : 'Stored recording differs from its recorded digest';
      }), verification);

    const relationships = element('li', undefined, 'lineage-relationships');
    const events = element('section', undefined, 'lineage-node');
    events.append(element('h3', 'Linked events'));
    if (report.events.length) {
      const list = element('ul');
      for (const entry of report.events) {
        list.append(element('li', entry.kind.replaceAll('_', ' ') + ' · ' + localTime(entry.time)));
      }
      events.append(list);
    } else {
      events.append(element('p', 'No linked events'));
    }
    relationships.append(events);
    if (report.exports?.length) {
      const exports = element('details', undefined, 'lineage-node');
      exports.append(element('summary', 'Prepared exports'));
      const list = element('ul');
      for (const receipt of report.exports) {
        const item = element('li', (receipt.kind === 'normalized_jpeg' ? 'Normalized JPEG' : 'MP4 clip endpoint') + ' · ' + localTime(receipt.time));
        item.append(element('code', receipt.sha256));
        list.append(item);
      }
      exports.append(list);
      relationships.append(exports);
    }
    lineage.append(captureNode, recording, relationships);
    details.append(element('h2', 'Evidence lineage'), lineage, element('small', report.source));
  };
  pick.addEventListener('change', () => { void show().catch(error => { if (current(id)) message(error.message); }); });
  summary.textContent = frames.length ? 'Showing the 50 most recent retained frames at most.' : 'No retained evidence is available.';
  workspace.append(summary, details);
  await show();
}
