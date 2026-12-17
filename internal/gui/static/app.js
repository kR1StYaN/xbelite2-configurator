'use strict';
const token = location.hash.slice(1);
const $ = id => document.getElementById(id);

// In the order of protocol.Inputs. live = name in the controller's input report.
const INPUTS = [
  { name: 'Paddle oben rechts', live: 'P1' }, { name: 'Paddle unten rechts', live: 'P2' },
  { name: 'Paddle oben links', live: 'P3' }, { name: 'Paddle unten links', live: 'P4' },
  { name: 'A-Taste', live: 'A', at: [462, 174] }, { name: 'B-Taste', live: 'B', at: [496, 140] },
  { name: 'X-Taste', live: 'X', at: [428, 140] }, { name: 'Y-Taste', live: 'Y', at: [462, 106] },
  { name: 'D-Pad hoch', live: 'Up', arm: [0, -1] }, { name: 'D-Pad runter', live: 'Down', arm: [0, 1] },
  { name: 'D-Pad links', live: 'Left', arm: [-1, 0] }, { name: 'D-Pad rechts', live: 'Right', arm: [1, 0] },
  { name: 'LB', live: 'LB', bumper: 'M128 76C142 46 182 38 244 50L240 64C196 58 158 60 128 76Z', label: [188, 53] },
  { name: 'RB', live: 'RB', bumper: 'M512 76C498 46 458 38 396 50L400 64C444 58 482 60 512 76Z', label: [452, 53] },
  { name: 'Linker Stick (Klick)', live: 'LS', stick: [178, 140] },
  { name: 'Rechter Stick (Klick)', live: 'RS', stick: [390, 222] },
];
const PADDLE_ORDER = [2, 0, 3, 1]; // upper left, upper right, lower left, lower right
const OUT = {
  0x00: ['Aus', 'Keine Funktion'], 0x04: ['A', 'A'], 0x05: ['B', 'B'], 0x06: ['X', 'X'], 0x07: ['Y', 'Y'],
  0x08: ['↑', 'D-Pad hoch'], 0x09: ['↓', 'D-Pad runter'], 0x0a: ['←', 'D-Pad links'], 0x0b: ['→', 'D-Pad rechts'],
  0x0c: ['LB', 'LB'], 0x0d: ['RB', 'RB'], 0x0e: ['LS', 'L-Stick Klick'], 0x0f: ['RS', 'R-Stick Klick'],
  0x10: ['LT', 'LT'], 0x11: ['RT', 'RT'],
  0x12: ['L↑', 'L-Stick hoch'], 0x13: ['L↓', 'L-Stick runter'], 0x14: ['L←', 'L-Stick links'], 0x15: ['L→', 'L-Stick rechts'],
  0x16: ['R↑', 'R-Stick hoch'], 0x17: ['R↓', 'R-Stick runter'], 0x18: ['R←', 'R-Stick links'], 0x19: ['R→', 'R-Stick rechts'],
};
const out = code => OUT[code] || ['?', 'Unbekannt (0x' + code.toString(16).padStart(2, '0') + ')'];
const OUTPUT_LAYOUT = [ // [row label, codes]
  ['', [0x04, 0x05, 0x06, 0x07]],
  ['', [0x0c, 0x0d, 0x10, 0x11]],
  ['D-Pad', [0x0a, 0x08, 0x09, 0x0b]],
  ['L-Stick', [0x14, 0x12, 0x13, 0x15, 0x0e]],
  ['R-Stick', [0x18, 0x16, 0x17, 0x19, 0x0f]],
  ['', [0x00]],
];
const DPAD_PRESET = [0x0b, 0x09, 0x0a, 0x08];
const COLORS = { '#ff0000': 'Rot', '#ff7a00': 'Orange', '#ffe000': 'Gelb', '#00d43a': 'Grün', '#00c8ff': 'Türkis', '#0050ff': 'Blau', '#a000ff': 'Violett', '#ff00a0': 'Pink' };
const MOTORS = { leftGrip: 'Griff links', rightGrip: 'Griff rechts', leftTrigger: 'Trigger links', rightTrigger: 'Trigger rechts' };

let meta, status = '', demo = false, busy = false, message = null;
let stored = {}, draft = {}; // by profile ID
let cur = 1, mode = 'normal', sel = 2;

async function api(path, body) {
  const r = await fetch('/api/' + path, {
    method: body === undefined ? 'GET' : 'POST',
    headers: { 'X-Token': token },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const v = await r.json().catch(() => ({ error: 'Keine gültige Antwort vom Programm.' }));
  if (!r.ok) throw new Error(v.error || r.statusText);
  return v;
}

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) k.startsWith('aria-') ? e.setAttribute(k, v) : e[k] = v;
  e.append(...kids);
  return e;
}
function svg(tag, attrs, ...kids) {
  const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  e.append(...kids);
  return e;
}

// --- unsaved changes ---------------------------------------------------------

function diff(id) {
  const a = stored[id], b = draft[id];
  if (!a || !b) return 0;
  let n = 0;
  for (const m of ['normal', 'shift']) b[m].forEach((c, i) => n += c !== a[m][i]);
  n += a.color !== b.color;
  for (const k in MOTORS) n += a.vibration[k] !== b.vibration[k];
  return n;
}
const dirty = () => Object.keys(draft).map(Number).filter(diff);

function accept(p) { stored[p.id] = p; draft[p.id] = structuredClone(p); }

// --- building the static parts -------------------------------------------------

function build() {
  for (const id of [1, 2, 3]) {
    const b = el('button', { onclick: () => { cur = id; preview(''); render(); } }, el('span', { className: 'dot' }), 'Profil ' + id);
    b.setAttribute('role', 'tab');
    $('profiles').append(b);
  }
  for (const b of document.querySelectorAll('[data-mode]')) b.onclick = () => { mode = b.dataset.mode; render(); };

  INPUTS.forEach((inp, i) => {
    if (i < 4) return;
    const g = svg('g', { class: 'ctl', tabindex: 0, role: 'button' });
    const label = (x, y) => svg('text', { x, y });
    if (inp.at) g.append(svg('circle', { class: 'key', cx: inp.at[0], cy: inp.at[1], r: 17 }), label(...inp.at));
    if (inp.stick) {
      $('pad').append(svg('circle', { class: 'well', cx: inp.stick[0], cy: inp.stick[1], r: 38 }));
      g.append(svg('circle', { class: 'key', cx: inp.stick[0], cy: inp.stick[1], r: 25 }), label(...inp.stick));
    }
    if (inp.bumper) g.append(svg('path', { class: 'key', d: inp.bumper }), label(...inp.label));
    if (inp.arm) {
      const [x, y] = [250 + inp.arm[0] * 27, 222 + inp.arm[1] * 27];
      g.append(svg('rect', { class: 'key', x: x - 13, y: y - 13, width: 26, height: 26, rx: 5 }), label(x, y));
    }
    g.addEventListener('click', () => select(i));
    g.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); select(i); } });
    inp.el = g;
    $('pad').append(g);
  });
  // Triggers cannot be remapped here, so they only show how far they are pulled.
  for (const [id, x] of [['LT', 160], ['RT', 424]]) {
    const clip = svg('clipPath', { id: 'clip-' + id }, svg('rect', { x, y: -12, width: 56, height: 44, rx: 12 }));
    const text = svg('text', { x: x + 28, y: 10 }, id);
    $('pad').append(clip, svg('g', { class: 'trigger', id: 'trigger-' + id },
      svg('rect', { class: 'deco', x, y: -12, width: 56, height: 44, rx: 12 }),
      svg('rect', { class: 'fill', x, y: -12, width: 56, height: 0, 'clip-path': `url(#clip-${id})` }), text));
  }
  for (const i of PADDLE_ORDER) {
    const b = el('button', { className: 'paddle', onclick: () => select(i) }, el('small', {}, INPUTS[i].name.replace('Paddle ', '')), el('b'));
    INPUTS[i].el = b;
    $('paddles').append(b);
  }

  for (const [label, codes] of OUTPUT_LAYOUT) {
    const row = el('div', { className: 'row' });
    if (label) row.append(el('span', {}, label));
    for (const code of codes) {
      const [short, long] = out(code);
      const text = code === 0 ? long : label && (code === 0x0e || code === 0x0f) ? 'Klick' : label ? short.slice(-1) : short;
      const b = el('button', { title: long, 'aria-label': long, onclick: () => assign(sel, code) }, text);
      b.dataset.code = code;
      row.append(b);
    }
    $('outputs').append(row);
  }
  $('default').onclick = () => assign(sel, meta.defaults[sel]);
  $('preset').onclick = () => { DPAD_PRESET.forEach((c, i) => draft[cur][mode][i] = c); message = null; render(); };

  const setColor = c => { draft[cur].color = c; message = null; preview(c); render(); };
  for (const [c, name] of Object.entries(COLORS)) {
    const b = el('button', { className: 'swatch', title: name, 'aria-label': name, onclick: () => setColor(c) });
    b.style.background = c;
    b.dataset.color = c;
    $('colors').append(b);
  }
  $('colors').append(
    el('input', { type: 'color', id: 'pick', title: 'Eigene Farbe', 'aria-label': 'Eigene Farbe', oninput: e => setColor(e.target.value) }),
    el('button', { id: 'nocolor', onclick: () => setColor('') }, 'Standard'));

  for (const [k, name] of Object.entries(MOTORS)) {
    const range = el('input', { type: 'range', min: 0, max: 100, step: 5, id: 'v-' + k });
    range.oninput = () => { draft[cur].vibration[k] = +range.value; message = null; render(); };
    $('vibration').append(el('label', { htmlFor: 'v-' + k }, name), range, el('output', { id: 'o-' + k }));
  }
  $('rumble').onclick = () => api('rumble', {}).catch(fail);
  $('discard').onclick = () => { draft[cur] = structuredClone(stored[cur]); message = null; preview(''); render(); };
  $('save').onclick = save;
  $('backups').ontoggle = () => { if ($('backups').open) loadBackups(); };
}

function select(i) { sel = i; render(); }
function assign(i, code) { draft[cur][mode][i] = code; message = null; render(); }
function fail(e) { message = { text: e.message, error: true }; render(); }

// Only the newest wanted color is sent; dragging in the picker fires far more often.
let wantColor = '', sentColor = '', sending = false;
async function preview(color) {
  wantColor = color;
  if (sending) return;
  sending = true;
  while (wantColor !== sentColor) {
    const c = wantColor;
    try { await api('preview', { color: c }); } catch { /* the light is only a preview */ }
    sentColor = c;
  }
  sending = false;
}

async function save() {
  busy = true; message = { text: 'Wird gespeichert. Kabel bitte nicht abziehen.' }; render();
  try {
    accept(await api('save', draft[cur]));
    wantColor = sentColor = '';
    message = { text: `Profil ${cur} ist auf dem Controller gespeichert und geprüft.` };
    if ($('backups').open) loadBackups();
  } catch (e) { await failedWrite(e); }
  busy = false; render();
}

// Read the controller again: it may not hold what we last saw. Edits are kept.
async function failedWrite(e) {
  try { await connect(); } catch { /* watch() reports a dead program */ }
  message = { text: e.message, error: true };
}

async function loadBackups() {
  try {
    const list = await api('backups');
    const fmt = new Intl.DateTimeFormat('de-DE', { dateStyle: 'medium', timeStyle: 'medium' });
    $('backups').querySelector('ul').replaceChildren(...(list.length ? list.map(b => {
      const when = `Profil ${b.profile}, ${fmt.format(new Date(b.time))}`;
      return el('li', {}, when, el('button', { className: 'link', 'aria-label': when + ' laden', onclick: () => restore(b, when) }, 'Laden'));
    }) : [el('li', { className: 'empty' }, 'Vor jedem Speichern wird hier automatisch der alte Stand abgelegt.')]));
  } catch (e) { fail(e); }
}

function restore(b, when) {
  const d = $('confirm');
  d.querySelector('p').textContent = `Diesen Stand auf den Controller schreiben? ${when}. Der jetzige Stand von Profil ${b.profile} wird vorher gesichert.` + (diff(b.profile) ? ' Deine ungespeicherten Änderungen an diesem Profil gehen verloren.' : '');
  d.returnValue = 'no';
  d.onclose = async () => {
    if (d.returnValue !== 'yes') return;
    busy = true; message = { text: 'Wird wiederhergestellt. Kabel bitte nicht abziehen.' }; render();
    try {
      accept(await api('restore', { id: b.id }));
      cur = b.profile;
      message = { text: `Profil ${b.profile} ist wiederhergestellt.` };
      loadBackups();
    } catch (e) { await failedWrite(e); }
    busy = false; render();
  };
  d.showModal();
}

// --- rendering ------------------------------------------------------------------

const NOTICES = {
  '': ['Verbindung wird aufgebaut', 'Einen Moment bitte.'],
  unplugged: ['Schließ den Controller per USB-Kabel an', 'Es muss ein Datenkabel sein. Über Bluetooth lassen sich die Profile nicht ändern, danach gelten sie aber auch dort.'],
  noaccess: ['Zugriff einmalig einrichten', 'Linux erlaubt normalen Programmen noch nicht, diesen Controller am Kabel zu ändern. Dafür wird eine Systemregel angelegt, dein System fragt dabei nach deinem Passwort. Das ist nur beim ersten Mal nötig.', 'Zugriff einrichten'],
  error: ['Der Controller antwortet nicht', '', 'Erneut versuchen'],
};

function render() {
  const ready = status === 'ready', p = draft[cur];
  const changed = dirty();
  document.title = (changed.length ? '* ' : '') + 'Xbox Elite 2';
  $('editor').hidden = $('bar').hidden = !ready;
  $('editor').inert = busy; // edits made during a write would be lost
  $('notice').hidden = ready;
  $('profiles').hidden = !ready;
  $('status').textContent = ready ? (demo ? 'Demo mit Beispieldaten' : 'Per USB verbunden') : '';
  if (!ready) {
    const [title, text, action] = NOTICES[status];
    $('notice-title').textContent = title;
    $('notice-text').textContent = message ? message.text : text;
    $('notice-action').hidden = !action;
    $('notice-action').textContent = action || '';
    $('notice-action').disabled = busy;
    return;
  }

  [...$('profiles').children].forEach((b, i) => {
    const id = i + 1;
    b.setAttribute('aria-selected', id === cur);
    b.firstChild.style.background = draft[id].color || 'transparent';
    b.lastChild.textContent = 'Profil ' + id + (diff(id) ? ' •' : '');
    b.disabled = busy;
  });
  document.documentElement.style.setProperty('--profile', p.color || 'var(--text)');
  [...$('leds').children].forEach((c, i) => c.classList.toggle('on', i < cur));
  for (const b of document.querySelectorAll('[data-mode]')) b.setAttribute('aria-pressed', b.dataset.mode === mode);
  $('shift-hint').hidden = mode !== 'shift';

  INPUTS.forEach((inp, i) => {
    const code = p[mode][i], [short, long] = out(code);
    inp.el.classList.toggle('selected', i === sel);
    inp.el.setAttribute('aria-pressed', i === sel);
    inp.el.setAttribute('aria-label', `${inp.name}: ${long}`);
    if (i < 4) { inp.el.lastChild.textContent = long; return; }
    inp.el.classList.toggle('changed', code !== meta.defaults[i]);
    inp.el.querySelector('text').textContent = short;
  });

  $('target-title').textContent = INPUTS[sel].name;
  for (const b of $('outputs').querySelectorAll('button')) b.setAttribute('aria-pressed', +b.dataset.code === p[mode][sel]);
  const def = meta.defaults[sel];
  $('default').textContent = `Standard: ${out(def)[1]}`;
  $('default').hidden = p[mode][sel] === def;

  for (const b of document.querySelectorAll('.swatch')) b.setAttribute('aria-pressed', b.dataset.color === p.color);
  $('nocolor').setAttribute('aria-pressed', p.color === '');
  $('pick').value = p.color || '#ffffff';
  for (const k in MOTORS) { $('v-' + k).value = p.vibration[k]; $('o-' + k).textContent = p.vibration[k] + ' %'; }

  const n = diff(cur), others = changed.filter(id => id !== cur);
  $('changes').className = message && message.error ? 'error' : '';
  $('changes').textContent = message ? message.text
    : [n ? `${n} ${n === 1 ? 'Änderung' : 'Änderungen'} in Profil ${cur}` : `Keine Änderungen in Profil ${cur}`,
       others.length ? `noch nicht gespeichert: Profil ${others.join(' und ')}` : ''].filter(Boolean).join(', ');
  $('save').disabled = $('discard').disabled = busy || !n;
}

// --- connection -----------------------------------------------------------------

async function connect() {
  const st = await api('state');
  demo = st.demo;
  if (st.status === 'ready') {
    for (const p of st.profiles) {
      const keep = diff(p.id) ? draft[p.id] : null; // edits survive a loose cable
      accept(p);
      if (keep) draft[p.id] = keep;
    }
  }
  if (st.status !== status) message = null;
  if (st.status === 'error') message = { text: st.error, error: true };
  status = st.status;
  render();
}

$('notice-action').onclick = async () => {
  busy = true; render();
  try {
    if (status === 'noaccess') await api('setup', {});
    else { status = ''; message = null; render(); }
    await connect();
  } catch (e) { message = { text: e.message, error: true }; }
  busy = false; render();
};

const STICK_TRAVEL = 15;
function showLive(live) {
  const held = new Set(live.pressed || []);
  for (const inp of INPUTS) inp.el.classList.toggle('live', held.has(inp.live));
  for (const d of document.querySelectorAll('[data-live]')) d.classList.toggle('live', held.has(d.dataset.live));
  for (const [i, x, y] of [[14, live.lx, live.ly], [15, live.rx, live.ry]])
    INPUTS[i].el.setAttribute('transform', `translate(${x * STICK_TRAVEL} ${-y * STICK_TRAVEL})`);
  for (const [id, v] of [['LT', live.lt], ['RT', live.rt]]) {
    $('trigger-' + id).querySelector('.fill').setAttribute('height', 44 * v);
    $('trigger-' + id).classList.toggle('live', v > .5);
  }
}

const sleep = ms => new Promise(r => setTimeout(r, ms));
async function watch() {
  for (;;) {
    try {
      if (status === 'ready') {
        const live = await api('live');
        if (!live.connected && !busy) { await connect(); continue; }
        showLive(live);
        await sleep(document.hidden ? 1000 : 25);
      } else {
        if (!busy && status !== 'error') await connect();
        await sleep(1200);
      }
    } catch {
      $('status').textContent = 'Das Programm antwortet nicht mehr.';
      await sleep(2000);
    }
  }
}

(async () => {
  meta = await api('meta');
  build();
  render();
  watch();
})();
