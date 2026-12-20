import { html, render, useState, useEffect, useRef, useCallback } from './vendor/preact-htm.js';

// ---------- api helpers ----------
async function req(method, path, body) {
  const r = await fetch(path, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : {},
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  let data = null;
  try { data = await r.json(); } catch (_) {}
  if (!r.ok) throw new Error((data && data.error) || r.statusText);
  return data;
}
const get = (p) => req('GET', p);
const post = (p, b = {}) => req('POST', p, b);

let toastFn = () => {};
const toast = (msg, kind = 'error') => toastFn({ msg, kind });
const run = (p) => p.catch((e) => toast(e.message));

function usePoll(path, ms, deps = []) {
  const [data, setData] = useState(null);
  const refresh = useCallback(() => get(path).then(setData).catch(() => {}), [path]);
  useEffect(() => {
    refresh();
    if (!ms) return;
    const t = setInterval(refresh, ms);
    return () => clearInterval(t);
  }, [path, ms, ...deps]);
  return [data, refresh];
}

function useLocal(key, init) {
  const [v, setV] = useState(() => {
    const s = localStorage.getItem(key);
    return s === null ? init : JSON.parse(s);
  });
  return [v, (x) => { localStorage.setItem(key, JSON.stringify(x)); setV(x); }];
}

const fmtDur = (s) => {
  s = Math.floor(s || 0);
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m ${s % 60}s`;
};

const CORNERS = ['TL', 'TR', 'BR', 'BL'];
const CORNER_NAMES = { TL: 'top-left (red)', TR: 'top-right (green)', BR: 'bottom-right (blue)', BL: 'bottom-left (yellow)' };

// ---------- shared components ----------
function Stream({ src, alt, children, aspect = '16/9' }) {
  const [err, setErr] = useState(false);
  useEffect(() => {
    if (!err) return;
    const retry = setTimeout(() => setErr(false), 2000);
    return () => clearTimeout(retry);
  }, [err]);
  // re-mount the <img> when src changes to restart the MJPEG stream
  return html`<div class="viewer" style=${err ? `aspect-ratio:${aspect}` : ''}>
    ${err ? html`<div class="viewer ph" style="position:absolute;inset:0">${alt} unavailable</div>`
          : html`<img key=${src} src=${src} alt=${alt} onError=${() => setErr(true)} />`}
    ${children}
  </div>`;
}

function Slider({ label, hint, value, min, max, step, onInput, fmt = (v) => v }) {
  return html`<div class="slider">
    <label>${label}<span>${fmt(value)}</span></label>
    <input type="range" min=${min} max=${max} step=${step} value=${value}
      onInput=${(e) => onInput(parseFloat(e.target.value))} />
    ${hint && html`<small>${hint}</small>`}
  </div>`;
}

function Toggle({ label, checked, onChange, hint }) {
  return html`<label class="switch"><div><div>${label}</div>${hint && html`<small class="muted">${hint}</small>`}</div>
    <input type="checkbox" checked=${checked} onChange=${(e) => onChange(e.target.checked)} /></label>`;
}

// ---------- Play ----------
function PlayTab({ st }) {
  const [list] = usePoll('/api/games', 0);
  const [preview, setPreview] = useLocal('fp.preview', true);
  const eng = st.engine;
  return html`
    <div class="card">
      <div class="row spread" style="margin-bottom:10px">
        <h2 style="margin:0">Projector</h2>
        <label class="row muted" style="font-size:13px;gap:6px">
          <input type="checkbox" checked=${preview} onChange=${(e) => setPreview(e.target.checked)} /> live preview
        </label>
      </div>
      ${preview ? html`<${Stream} src="/stream/projector.mjpg" alt="Projector preview" />`
                : html`<div class="viewer ph">Preview off (saves CPU on the Pi)</div>`}
      ${eng.override && html`<div class="banner warn mt">Calibration screen is showing (${eng.override}).
        <button class="btn sm" style="margin-left:8px" onClick=${() => run(post('/api/override', { mode: '' }))}>Back to game</button></div>`}
      <div class="row mt">
        <button class=${'btn big ' + (eng.blackout ? 'on' : '')} onClick=${() => run(post('/api/blackout', { on: !eng.blackout }))}>
          ${eng.blackout ? '◼ Blackout on: tap to resume' : '◼ Blackout'}
        </button>
      </div>
      <div class="mt">
        <div class="row spread muted" style="font-size:13px"><span>Floor activity</span><span>${Math.round(eng.stats.level * 100)}%</span></div>
        <div class="meter"><div style=${`width:${Math.min(100, eng.stats.level * 400)}%`}></div></div>
      </div>
    </div>
    <div class="card">
      <h2>Games</h2>
      <div class="games">
        ${(list || []).map((g) => html`
          <button class=${'game ' + (eng.game === g.id ? 'on' : '')} onClick=${() => run(post('/api/game', { id: g.id }))}>
            <b>${g.name}</b><small>${g.description}</small>
          </button>`)}
      </div>
    </div>`;
}

// ---------- Calibrate ----------
function QuadEditor({ corners, setCorners, tapIndex, onTap, dots }) {
  const ref = useRef();
  const drag = useRef(-1);
  const toNorm = (e) => {
    const r = ref.current.getBoundingClientRect();
    return [Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)), Math.min(1, Math.max(0, (e.clientY - r.top) / r.height))];
  };
  const down = (i) => (e) => { e.preventDefault(); e.stopPropagation(); drag.current = i; e.target.setPointerCapture(e.pointerId); };
  const move = (e) => {
    if (drag.current < 0) return;
    const c = corners.map((p) => [...p]);
    c[drag.current] = toNorm(e);
    setCorners(c);
  };
  const up = () => { drag.current = -1; };
  const click = (e) => { if (tapIndex >= 0) onTap(toNorm(e)); };
  const pts = corners.map((p) => `${p[0]},${p[1]}`).join(' ');
  return html`<div ref=${ref} style="position:absolute;inset:0" onPointerMove=${move} onPointerUp=${up} onClick=${click}>
    <svg viewBox="0 0 1 1" preserveAspectRatio="none">
      <polygon points=${pts} fill="rgba(58,209,184,.12)" stroke="#3ad1b8" stroke-width="2" vector-effect="non-scaling-stroke" />
    </svg>
    ${(dots || []).map((d) => html`<div class="dotmark" style=${`left:${d[0] * 100}%;top:${d[1] * 100}%`}></div>`)}
    ${tapIndex < 0 && corners.map((p, i) => html`
      <div class=${'handle ' + CORNERS[i]} style=${`left:${p[0] * 100}%;top:${p[1] * 100}%`} onPointerDown=${down(i)}>${CORNERS[i]}</div>`)}
  </div>`;
}

function MaskEditor({ settings, onSaved }) {
  const W = settings.maskW, H = settings.maskH;
  const [cells, setCells] = useState(() => new Set(settings.mask || []));
  const [dirty, setDirty] = useState(false);
  const cv = useRef();
  const paint = useRef(null);
  const draw = () => {
    const c = cv.current; if (!c) return;
    const r = c.getBoundingClientRect();
    c.width = r.width * devicePixelRatio; c.height = r.height * devicePixelRatio;
    const g = c.getContext('2d');
    const cw = c.width / W, ch = c.height / H;
    g.clearRect(0, 0, c.width, c.height);
    g.fillStyle = 'rgba(231,111,81,.55)';
    cells.forEach((i) => g.fillRect((i % W) * cw, Math.floor(i / W) * ch, cw, ch));
    g.strokeStyle = 'rgba(255,255,255,.12)'; g.lineWidth = 1;
    for (let x = 1; x < W; x++) { g.beginPath(); g.moveTo(x * cw, 0); g.lineTo(x * cw, c.height); g.stroke(); }
    for (let y = 1; y < H; y++) { g.beginPath(); g.moveTo(0, y * ch); g.lineTo(c.width, y * ch); g.stroke(); }
  };
  useEffect(draw);
  useEffect(() => { addEventListener('resize', draw); return () => removeEventListener('resize', draw); });
  const cellAt = (e) => {
    const r = cv.current.getBoundingClientRect();
    const x = Math.floor(((e.clientX - r.left) / r.width) * W), y = Math.floor(((e.clientY - r.top) / r.height) * H);
    return x >= 0 && y >= 0 && x < W && y < H ? y * W + x : -1;
  };
  const apply = (i) => {
    if (i < 0) return;
    const n = new Set(cells);
    paint.current ? n.add(i) : n.delete(i);
    setCells(n); setDirty(true);
  };
  return html`
    <${Stream} src="/stream/projector.mjpg" alt="Projector preview">
      <canvas class="overlay" ref=${cv}
        onPointerDown=${(e) => { e.preventDefault(); e.target.setPointerCapture(e.pointerId); const i = cellAt(e); paint.current = !cells.has(i); apply(i); }}
        onPointerMove=${(e) => { if (paint.current !== null) apply(cellAt(e)); }}
        onPointerUp=${() => { paint.current = null; }} />
    <//>
    <div class="row mt">
      <button class="btn primary" disabled=${!dirty} onClick=${() => run(post('/api/mask', { cells: [...cells] }).then(() => { setDirty(false); toast('Mask saved', 'info'); onSaved(); }))}>Save mask</button>
      <button class="btn" onClick=${() => { setCells(new Set()); setDirty(true); }}>Clear</button>
      <span class="muted" style="font-size:13px">${cells.size} cells ignored</span>
    </div>`;
}

function MotionSettings({ settings, onSaved }) {
  const [p, setP] = useState(settings.motion);
  const timer = useRef();
  const set = (k) => (v) => {
    const n = { ...p, [k]: v };
    setP(n);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => run(post('/api/motion', n).then(onSaved)), 250);
  };
  return html`
    <${Slider} label="Threshold" hint="Brightness change that counts as a person. Raise if the floor flickers; lower if people are missed."
      value=${p.threshold} min="5" max="90" step="1" onInput=${set('threshold')} />
    <${Slider} label="Sensitivity (gain)" hint="How strongly a partly-covered cell reacts."
      value=${p.gain} min="0.5" max="8" step="0.1" onInput=${set('gain')} fmt=${(v) => v.toFixed(1)} />
    <${Slider} label="Fade out" hint="How quickly activity dies away after someone leaves (per second)."
      value=${p.release} min="0.3" max="8" step="0.1" onInput=${set('release')} fmt=${(v) => v.toFixed(1)} />
    <${Slider} label="Background learning" hint="How fast lighting changes are absorbed. Too high and people who stand still vanish."
      value=${p.learnRate} min="0.002" max="0.2" step="0.002" onInput=${set('learnRate')} fmt=${(v) => v.toFixed(3)} />
    <${Slider} label="Ignore own animation" hint="Stops the camera mistaking the game's own animation for visitors. 0 = off. With the projector light learned (step 3) any value above 0 uses the accurate model; without it, higher values are more tolerant but less sensitive."
      value=${p.suppression} min="0" max="1" step="0.05" onInput=${set('suppression')} fmt=${(v) => Math.round(v * 100) + '%'} />
    <button class="btn sm" onClick=${() => { setP(settings.defaults); run(post('/api/motion', settings.defaults).then(onSaved)); }}>Reset to defaults</button>`;
}

function CalibrateTab({ st }) {
  const eng = st.engine;
  const [settings, refreshSettings] = usePoll('/api/settings', 0);
  const saved = eng.calibration.corners;
  const [corners, setCorners] = useState(saved);
  const [dirty, setDirty] = useState(false);
  const [tap, setTap] = useState(-1);
  const [overlay, setOverlay] = useState(false);
  const cal = eng.calibrating;

  useEffect(() => { if (!dirty && tap < 0) setCorners(saved); }, [JSON.stringify(saved)]);

  const mode = eng.override;
  const setMode = (m) => run(post('/api/override', { mode: mode === m ? '' : m }));
  const startTap = () => { setTap(0); setCorners(saved); if (mode !== 'pattern') post('/api/override', { mode: 'pattern' }); };
  const onTap = (pt) => {
    const c = corners.map((p) => [...p]);
    c[tap] = pt;
    setCorners(c); setDirty(true);
    setTap(tap < 3 ? tap + 1 : -1);
  };
  const save = () => run(post('/api/calibration', { corners }).then(() => { setDirty(false); toast('Calibration saved', 'info'); }));

  return html`
    <div class="card">
      <h2><span class="step">1</span>Position the projector</h2>
      <p class="hint">Show the test pattern, then aim, zoom and focus the projector until the grid is sharp and covers the play area.</p>
      <button class=${'btn ' + (mode === 'pattern' ? 'on' : '')} onClick=${() => setMode('pattern')}>
        ${mode === 'pattern' ? 'Hide test pattern' : 'Show test pattern'}</button>
    </div>

    <div class="card">
      <h2><span class="step">2</span>Map camera to projection</h2>
      <p class="hint">The outline shows where the camera thinks the picture is. Use <b>Auto</b> in a dim room, or tap the four coloured corners yourself. You can drag the handles to fine-tune.</p>
      ${cal.running && html`<div class="banner">${cal.message}
        <div class="progress"><div style=${`width:${(cal.step / cal.total) * 100}%`}></div></div></div>`}
      ${!cal.running && cal.error && html`<div class="banner bad">Auto-calibration failed: ${cal.error}</div>`}
      ${!cal.running && !cal.error && cal.message && html`<div class="banner ok">${cal.message}</div>`}
      ${tap >= 0 && html`<div class="banner warn">Tap the <b>${CORNER_NAMES[CORNERS[tap]]}</b> corner of the projected picture.
        <button class="btn sm" style="margin-left:8px" onClick=${() => { setTap(-1); setCorners(saved); setDirty(false); }}>Cancel</button></div>`}
      <${Stream} src=${'/stream/camera.mjpg' + (overlay ? '?overlay=1' : '')} alt="Camera" aspect="4/3">
        <${QuadEditor} corners=${corners} setCorners=${(c) => { setCorners(c); setDirty(true); }}
          tapIndex=${tap} onTap=${onTap} dots=${cal.found} />
      <//>
      <div class="row mt">
        <button class="btn primary" disabled=${cal.running} onClick=${() => run(post('/api/calibration/auto'))}>✨ Auto-calibrate</button>
        <button class="btn" disabled=${cal.running} onClick=${startTap}>Tap corners</button>
        <button class="btn primary" disabled=${!dirty} onClick=${save}>Save</button>
        <button class="btn sm" onClick=${() => run(post('/api/calibration', { reset: true }))}>Reset</button>
      </div>
      <label class="row muted mt" style="font-size:13px;gap:6px">
        <input type="checkbox" checked=${overlay} onChange=${(e) => setOverlay(e.target.checked)} /> show detected motion in red
      </label>
      <p class="muted" style="font-size:12.5px;margin:8px 0 0">
        ${eng.calibration.valid ? `Saved: ${eng.calibration.method}${eng.calibration.when ? ' · ' + new Date(eng.calibration.when).toLocaleString() : ''}` : 'Not calibrated yet (using a rough default).'}
        · camera covers ${Math.round(eng.stats.coverage * 100)}% of the picture</p>
    </div>

    <div class="card">
      <h2><span class="step">3</span>Learn the empty floor</h2>
      <p class="hint">Make sure nobody is in the play area, then tap. The projector flashes a few shades of grey so the camera
        learns how the projected light looks on this floor. That lets it tell visitors apart from the game's own animation.
        Do this again if the room lighting or camera settings change. (Auto-calibrate does it too.)</p>
      <div class="row">
        <button class="btn primary" disabled=${cal.running} onClick=${() => run(post('/api/calibration/floor'))}>Learn empty floor</button>
        <button class="btn sm" onClick=${() => run(post('/api/background').then(() => toast('Background reset', 'info')))}>Quick reset (no flash)</button>
      </div>
      <p class="muted" style="font-size:12.5px;margin:8px 0 0">${eng.lightModel ? '✓ Projector light learned.' : '⚠ Projector light not learned yet: the game may react to its own animation.'}</p>
    </div>

    <div class="card">
      <h2><span class="step">4</span>Check it</h2>
      <p class="hint">Projects a green glow wherever the camera sees movement. Walk around: it should sit right under your feet.</p>
      <button class=${'btn ' + (mode === 'motion' ? 'on' : '')} onClick=${() => setMode('motion')}>
        ${mode === 'motion' ? 'Stop motion check' : 'Start motion check'}</button>
    </div>

    ${settings && html`
      <div class="card">
        <h2><span class="step">5</span>Ignore areas</h2>
        <p class="hint">Paint over spots that should never react: a doorway, a wall, a flickering screen.</p>
        <${MaskEditor} settings=${settings} onSaved=${refreshSettings} />
      </div>
      <div class="card">
        <h2><span class="step">6</span>Sensitivity</h2>
        <${MotionSettings} settings=${settings} onSaved=${refreshSettings} />
      </div>`}`;
}

// ---------- Camera ----------
function CameraTab({ st }) {
  const cam = st.engine.camera;
  const [overlay, setOverlay] = useState(true);
  const [devices] = usePoll('/api/camera/devices', 0, [cam.ok, cam.device]);
  const [controls, refreshControls] = usePoll('/api/camera/controls', 0, [cam.ok, cam.device]);
  const [dev, setDev] = useState('');
  const [size, setSize] = useState('');
  const selected = (devices || []).find((d) => d.path === (dev || cam.device));
  const sizes = selected ? [...new Set((selected.formats || []).filter((f) => !f.startsWith('MJPG')).map((f) => f.split(' ')[1]))] : [];

  const setCtrl = (c, v) => run(post('/api/camera/control', { id: c.id, value: v }).then(refreshControls));
  const applyDevice = () => {
    const [w, h] = (size || '').split('x').map(Number);
    run(post('/api/camera/device', { device: dev || cam.device, width: w || 0, height: h || 0 }).then(() => toast('Camera switching…', 'info')));
  };

  return html`
    <div class="card">
      <h2>Live camera</h2>
      ${!cam.ok && html`<div class="banner bad">Camera problem: ${cam.error || 'not connected'}</div>`}
      <${Stream} src=${'/stream/camera.mjpg' + (overlay ? '?overlay=1' : '')} alt="Camera" aspect="4/3" />
      <label class="row muted mt" style="font-size:13px;gap:6px">
        <input type="checkbox" checked=${overlay} onChange=${(e) => setOverlay(e.target.checked)} /> highlight detected motion
      </label>
      <dl class="kv mt">
        <dt>Device</dt><dd>${cam.name || '-'} <span class="muted">${cam.device}</span></dd>
        <dt>Frames</dt><dd>${cam.w}×${cam.h} ${cam.format} · ${cam.fps ? cam.fps.toFixed(1) : 0} fps</dd>
      </dl>
    </div>

    ${!cam.sim && html`
    <div class="card">
      <h2>Device</h2>
      <p class="hint">Small frames are best: the Pi Zero only needs about 320×240. A Logitech Brio may also show its infrared camera as a separate device. It may reduce projector interference, but you’ll need to map the corners manually if the dots aren’t visible.</p>
      <div class="row">
        <select aria-label="Camera device" class="grow device-select" value=${dev || cam.device} onChange=${(e) => { setDev(e.target.value); setSize(''); }}>
          <option value="auto">Auto (first camera)</option>
          ${(devices || []).map((d) => html`<option value=${d.path}>${d.name} (${d.path.replace('/dev/v4l/by-id/', '')})</option>`)}
        </select>
        <select aria-label="Frame size" style="width:auto" value=${size} onChange=${(e) => setSize(e.target.value)}>
          <option value="">${cam.w}×${cam.h}</option>
          ${sizes.map((s) => html`<option value=${s}>${s.replace('x', '×')}</option>`)}
        </select>
        <button class="btn primary" onClick=${applyDevice}>Apply</button>
      </div>
    </div>

    <div class="card">
      <h2>Image settings</h2>
      <p class="hint">Automatic exposure fights the projector: the camera brightens and darkens as the picture changes, which looks like motion. Point the camera at the floor with the game running, then lock.</p>
      <div class="row" style="margin-bottom:8px">
        <button class="btn primary" onClick=${() => run(post('/api/camera/lock').then((r) => { toast('Locked: ' + (r.locked.join(', ') || 'nothing to lock'), 'info'); refreshControls(); }))}>🔒 Lock auto settings</button>
        <button class="btn" onClick=${() => run(post('/api/camera/defaults').then(refreshControls))}>Reset to defaults</button>
      </div>
      ${(controls || []).length === 0 && html`<p class="muted">No adjustable controls.</p>`}
      ${(controls || []).map((c) => html`<div class=${'ctrl ' + (c.inactive ? 'inactive' : '')}>
        ${c.type === 'bool' ? html`<${Toggle} label=${c.name} checked=${!!c.value} onChange=${(v) => setCtrl(c, v ? 1 : 0)} />`
        : c.type === 'menu' ? html`<label>${c.name}<select value=${c.value} onChange=${(e) => setCtrl(c, +e.target.value)}>
            ${(c.menu || []).map((m, i) => m && html`<option value=${i}>${m}</option>`)}</select></label>`
        : html`<${Slider} label=${c.name} value=${c.value} min=${c.min} max=${c.max} step=${c.step || 1} onInput=${(v) => setCtrl(c, v)} />`}
      </div>`)}
    </div>`}`;
}

// ---------- System ----------
function UpdateCard({ st }) {
  const [file, setFile] = useState(null);
  const [pct, setPct] = useState(-1);
  const [msg, setMsg] = useState('');
  const upload = () => {
    const fd = new FormData();
    fd.append('binary', file);
    const x = new XMLHttpRequest();
    x.open('POST', '/api/system/update');
    x.upload.onprogress = (e) => setPct(Math.round((e.loaded / e.total) * 100));
    x.onload = () => {
      let r = {};
      try { r = JSON.parse(x.responseText); } catch (_) {}
      if (x.status !== 200) { setPct(-1); setMsg(''); toast(r.error || 'Upload failed'); return; }
      setMsg(`Installed ${r.version}. Restarting…`);
      waitForVersion(r.version, setMsg);
    };
    x.onerror = () => { setPct(-1); toast('Upload failed'); };
    setMsg('Uploading…');
    setPct(0);
    x.send(fd);
  };
  return html`<div class="card">
    <h2>Update software</h2>
    <p class="hint">Upload a new <code>floorplay</code> build (from <code>make pi</code>). Use only builds you trust. The Pi runs the upload to check its version. Repeated early crashes trigger rollback.</p>
    <div class="row">
      <input type="file" class="grow" onChange=${(e) => setFile(e.target.files[0])} />
      <button class="btn primary" disabled=${!file || pct >= 0} onClick=${upload}>Upload & install</button>
    </div>
    ${pct >= 0 && html`<div class="progress"><div style=${`width:${pct}%`}></div></div>`}
    ${msg && html`<div class="banner mt">${msg}</div>`}
    ${st.hasPrevious && html`<div class="row mt">
      <button class="btn danger" onClick=${() => confirm('Switch back to the previous version?') && run(post('/api/system/rollback').then(() => waitForVersion(null, setMsg)))}>↩ Roll back to previous version</button>
    </div>`}
  </div>`;
}

function waitForVersion(want, setMsg) {
  const start = Date.now();
  const before = window.__fpStarted;
  const t = setInterval(async () => {
    try {
      const s = await get('/api/state');
      if (s.started !== before && (!want || s.version === want)) {
        clearInterval(t); setMsg(`Now running ${s.version}`); setTimeout(() => location.reload(), 1200);
      }
    } catch (_) {}
    if (Date.now() - start > 60000) { clearInterval(t); setMsg('Device has not come back yet. Check power / network.'); }
  }, 1500);
}

function SystemTab({ st }) {
  const [info] = usePoll('/api/system', 5000);
  const [logs, refreshLogs] = usePoll('/api/logs', 0);
  const [pw, setPw] = useState('');
  const logRef = useRef();
  useEffect(() => { if (logRef.current) logRef.current.scrollTop = 1e9; }, [logs]);
  const confirmPost = (q, p) => confirm(q) && run(post(p).then(() => toast('OK', 'info')));
  return html`
    ${info && info.powerWarnings && info.powerWarnings.length > 0 && html`<div class="banner bad">⚡ Power problem: ${info.powerWarnings.join(', ')}. Use a better power supply (5V 2.5A) and a short cable.</div>`}
    ${st.sim && html`<div class="card"><h2>Simulator</h2><p class="hint">No real camera: open the simulator to walk on the virtual floor with your mouse or finger.</p>
      <a class="btn primary" href="/sim" target="_blank" style="display:inline-block;text-decoration:none">Open simulator ↗</a></div>`}
    <div class="card">
      <h2>Device</h2>
      ${info ? html`<dl class="kv">
        <dt>Version</dt><dd>${info.version}${info.previousVersion && html` <span class="muted">(previous: ${info.previousVersion})</span>`}</dd>
        <dt>Device</dt><dd>${info.model || info.arch}</dd>
        <dt>Hostname</dt><dd>${info.hostname}</dd>
        <dt>Network</dt><dd>${(info.ips || []).join(', ')}</dd>
        <dt>Running</dt><dd>${fmtDur(st.uptime)} <span class="muted">(system ${fmtDur(info.systemUptime)})</span></dd>
        <dt>Load</dt><dd>${info.load} · ${st.engine.stats.fps.toFixed(0)} fps · frame ${st.engine.stats.frameMs.toFixed(1)}ms, draw ${st.engine.stats.presentMs.toFixed(1)}ms</dd>
        ${info.tempC && html`<dt>Temperature</dt><dd>${info.tempC.toFixed(1)}°C</dd>`}
        <dt>Memory</dt><dd>${info.MemAvailableMB} MB free of ${info.MemTotalMB} MB</dd>
        <dt>Disk free</dt><dd>${info.diskFreeMB} MB</dd>
        <dt>Display</dt><dd>${st.engine.display}</dd>
      </dl>` : 'Loading…'}
    </div>
    ${st.appliance && html`
    <${UpdateCard} st=${st} />
    <div class="card">
      <h2>Power</h2>
      <div class="row">
        <button class="btn" onClick=${() => confirmPost('Restart the Floor Play app?', '/api/system/restart')}>Restart app</button>
        <button class="btn" onClick=${() => confirmPost('Reboot the Pi?', '/api/system/reboot')}>Reboot</button>
        <button class="btn danger" onClick=${() => confirmPost('Shut down? You will need to unplug and replug the power to start it again.', '/api/system/shutdown')}>Shut down</button>
      </div>
    </div>
    <div class="card">
      <h2>Password</h2>
      <p class="hint">Use at least 12 characters. Sign back in with the new password and any username. Keep this device on a private network.</p>
      <div class="row">
        <input type="password" class="grow" placeholder="New password" value=${pw} onInput=${(e) => setPw(e.target.value)} />
        <button class="btn" disabled=${pw.length < 12} onClick=${() => run(post('/api/system/password', { password: pw }).then(() => { setPw(''); toast('Password updated', 'info'); }))}>Set</button>
      </div>
    </div>`}
    <div class="card">
      <div class="row spread"><h2 style="margin:0">Log</h2><button class="btn sm" onClick=${refreshLogs}>Refresh</button></div>
      <pre class="logs mt" ref=${logRef}>${(logs || []).join('\n')}</pre>
    </div>`;
}

// ---------- shell ----------
const TABS = [
  { id: 'play', label: 'Play', ico: '▶', C: PlayTab },
  { id: 'calibrate', label: 'Calibrate', ico: '◎', C: CalibrateTab },
  { id: 'camera', label: 'Camera', ico: '◉', C: CameraTab },
  { id: 'system', label: 'System', ico: '⚙', C: SystemTab },
];

function App() {
  const [tab, setTab] = useState(() => location.hash.slice(1) || 'play');
  const [st, setSt] = useState(null);
  const [offline, setOffline] = useState(false);
  const [t, setT] = useState(null);
  toastFn = (x) => { setT(x); clearTimeout(window.__toastT); window.__toastT = setTimeout(() => setT(null), 3500); };

  useEffect(() => {
    let alive = true, timer;
    const tick = async () => {
      try {
        const s = await get('/api/state');
        if (!alive) return;
        window.__fpStarted = s.started;
        setSt(s); setOffline(false);
        timer = setTimeout(tick, s.engine.calibrating.running ? 400 : 1000);
      } catch (_) {
        if (!alive) return;
        setOffline(true);
        timer = setTimeout(tick, 2000);
      }
    };
    tick();
    return () => { alive = false; clearTimeout(timer); };
  }, []);
  useEffect(() => {
    const f = () => { setTab(location.hash.slice(1) || 'play'); window.scrollTo(0, 0); };
    addEventListener('hashchange', f);
    return () => removeEventListener('hashchange', f);
  }, []);

  const Cur = (TABS.find((x) => x.id === tab) || TABS[0]).C;
  const eng = st && st.engine;
  return html`
    <header>
      <h1>Floor <span>Play</span></h1>
      <div class="pills">
        ${offline && html`<span class="pill bad">offline</span>`}
        ${eng && html`
          <span class=${'pill ' + (eng.camera.ok ? 'ok' : 'bad')}>${eng.camera.sim ? 'sim cam' : eng.camera.ok ? 'camera' : 'no camera'}</span>
          <span class=${'pill ' + (eng.stats.fps > 20 ? 'ok' : 'warn')}>${eng.stats.fps.toFixed(0)} fps</span>
          ${!eng.calibration.valid && html`<span class="pill warn">uncalibrated</span>`}`}
      </div>
    </header>
    <main>${st ? html`<${Cur} st=${st} />` : html`<div class="card">Connecting…</div>`}</main>
    <nav class="tabs">
      ${TABS.map((x) => html`<button class=${tab === x.id ? 'on' : ''} onClick=${() => { location.hash = x.id; }}>
        <span class="ico">${x.ico}</span>${x.label}</button>`)}
    </nav>
    ${t && html`<div class=${'toast ' + (t.kind === 'info' ? 'info' : '')}>${t.msg}</div>`}`;
}

render(html`<${App} />`, document.getElementById('app'));
