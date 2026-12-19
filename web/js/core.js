// Utilitas bersama: API, state, toast, modal, ikon.
export const TOKEN = window.TOKEN;
export const $ = (s, el = document) => el.querySelector(s);
export const $$ = (s, el = document) => [...el.querySelectorAll(s)];

export async function api(method, path, body) {
  const r = await fetch(path, {
    method,
    headers: { "X-Token": TOKEN, "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let j = {};
  try { j = await r.json(); } catch {}
  if (r.status === 423) { emit("locked"); throw new Error(j.error || "Aplikasi terkunci"); }
  if (!r.ok || j.ok === false) throw new Error(j.error || "HTTP " + r.status);
  return j;
}

export const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

export function h(html) {
  const t = document.createElement("template");
  t.innerHTML = html.trim();
  return t.content.firstElementChild;
}

export function toast(msg, ms = 2600) {
  const t = $("#toast");
  t.textContent = msg;
  t.classList.remove("opacity-0");
  clearTimeout(toast._t);
  toast._t = setTimeout(() => t.classList.add("opacity-0"), ms);
}

export async function copyText(v, label) {
  try { await navigator.clipboard.writeText(v); toast(`${label || "Teks"} disalin`); }
  catch { toast("Gagal menyalin"); }
}

export const fmtBytes = (n) => {
  if (n == null) return "";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i ? n.toFixed(n < 10 ? 1 : 0) : n) + " " + u[i];
};

export const fmtTime = (ts) => ts ? new Date(ts * 1000).toLocaleString("id-ID", { day: "2-digit", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" }) : "";

export function since(ts) {
  if (!ts) return "";
  const s = Math.max(0, Math.floor(Date.now() / 1000 - ts));
  if (s < 60) return s + " dtk";
  if (s < 3600) return Math.floor(s / 60) + " mnt";
  return Math.floor(s / 3600) + " jam " + Math.floor((s % 3600) / 60) + " mnt";
}

// ---------------------------------------------------------------- state

export const state = { hosts: [], keys: [], identities: [], forwards: [], snippets: [], known: [], settings: {}, status: {} };
export const bus = new EventTarget();
export const emit = (name) => bus.dispatchEvent(new Event(name));
export const on = (name, fn) => bus.addEventListener(name, fn);

export async function loadState() {
  const j = await api("GET", "/api/state");
  Object.assign(state, j.state);
  state.status = j.status || {};
  emit("state");
}

export const hostById = (id) => state.hosts.find((x) => x.id === id);
/** host yang bisa membuka shell (bukan "khusus tunnel") — untuk Terminal, SFTP, Dasbor, Multi-Eksekusi */
export const shellHosts = () => state.hosts.filter((x) => !x.tunnelOnly);
export const keyById = (id) => state.keys.find((x) => x.id === id);
export const identityById = (id) => state.identities.find((x) => x.id === id);
export function hostUser(hst) {
  if (!hst) return "";
  const idn = hst.identityId && identityById(hst.identityId);
  return (idn && idn.user) || hst.user;
}

export const COLORS = {
  emerald: "bg-emerald-400", sky: "bg-sky-400", violet: "bg-violet-400", amber: "bg-amber-400",
  rose: "bg-rose-400", zinc: "bg-zinc-400",
};

// ---------------------------------------------------------------- ikon (garis, 24px)

const P = {
  server: '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>',
  terminal: '<path d="m5 8 4 4-4 4"/><path d="M12 17h7"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
  file: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/>',
  forward: '<path d="M4 12h12"/><path d="m12 6 6 6-6 6"/><path d="M20 5v14"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9"/><path d="m17 6 3 3"/><path d="m15 8 2 2"/>',
  code: '<path d="m8 8-4 4 4 4"/><path d="m16 8 4 4-4 4"/><path d="m14 4-4 16"/>',
  shield: '<path d="M12 3 4 6v6c0 5 3.5 8 8 9 4.5-1 8-4 8-9V6z"/><path d="m9 12 2 2 4-4"/>',
  list: '<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>',
  book: '<path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20V3H6.5A2.5 2.5 0 0 0 4 5.5z"/><path d="M4 19.5A2.5 2.5 0 0 0 6.5 22H20v-5"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  x: '<path d="M6 6l12 12M18 6 6 18"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  upload: '<path d="M12 15V3"/><path d="m7 8 5-5 5 5"/><path d="M5 21h14"/>',
  download: '<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/>',
  trash: '<path d="M4 7h16"/><path d="M10 11v6M14 11v6"/><path d="M6 7l1 13h10l1-13"/><path d="M9 7V4h6v3"/>',
  edit: '<path d="M4 20h4L19 9l-4-4L4 16z"/>',
  copy: '<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>',
  play: '<path d="M7 4v16l13-8z"/>',
  refresh: '<path d="M20 11A8 8 0 1 0 18 16.5"/><path d="M20 4v7h-7"/>',
  up: '<path d="m6 15 6-6 6 6"/>',
  home: '<path d="M3 11 12 4l9 7"/><path d="M5 10v10h14V10"/>',
  split: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M12 4v16"/>',
  splitv: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 12h18"/>',
  radio: '<circle cx="12" cy="12" r="2"/><path d="M16.2 7.8a6 6 0 0 1 0 8.4M7.8 16.2a6 6 0 0 1 0-8.4M19 5a10 10 0 0 1 0 14M5 19A10 10 0 0 1 5 5"/>',
  more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  power: '<path d="M12 3v9"/><path d="M6.3 6.3a8 8 0 1 0 11.4 0"/>',
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',
  lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
  user: '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  minus: '<path d="M5 12h14"/>',
  swap: '<path d="M7 7h13l-3-3M17 17H4l3 3"/>',
  arrowR: '<path d="M5 12h14"/><path d="m13 6 6 6-6 6"/>',
  arrowL: '<path d="M19 12H5"/><path d="m11 6-6 6 6 6"/>',
  check: '<path d="m5 12 5 5L20 7"/>',
  activity: '<path d="M3 12h4l3-8 4 16 3-8h4"/>',
  zap: '<path d="M13 2 4 14h7l-1 8 9-12h-7z"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',
};

export function icon(name, cls = "size-4") {
  return `<svg viewBox="0 0 24 24" class="${cls} shrink-0" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${P[name] || ""}</svg>`;
}

export function hydrateIcons(root = document) {
  $$("[data-icon]", root).forEach((el) => { el.outerHTML = icon(el.dataset.icon, el.getAttribute("class") || "size-4"); });
}

// ---------------------------------------------------------------- modal

let modalStack = [];

/** modal({title, body, submit, onSubmit(form), wide, danger}) → elemen form. onSubmit boleh async; galat ditampilkan. */
export function modal({ title, body, submit = "Simpan", onSubmit, wide = false, danger = false, footer = "" }) {
  const el = h(`
    <div class="fixed inset-0 z-[60]">
      <div data-close class="absolute inset-0 bg-black/70 backdrop-blur-sm"></div>
      <form class="relative mx-auto mt-[6vh] flex max-h-[88vh] ${wide ? "w-[min(920px,94vw)]" : "w-[min(560px,94vw)]"} flex-col rounded-2xl border border-zinc-800 bg-zinc-900 shadow-2xl" autocomplete="off">
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h3 class="text-base font-semibold text-white">${esc(title)}</h3>
          <button type="button" data-close class="rounded-md p-1 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200">${icon("x", "size-5")}</button>
        </div>
        <div class="body min-h-0 flex-1 overflow-y-auto px-5 py-4"></div>
        <p class="err mx-5 mb-3 hidden rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-sm text-red-300"></p>
        <div class="flex items-center gap-3 border-t border-zinc-800 px-5 py-3">
          <div class="mr-auto flex items-center gap-2">${footer}</div>
          <button type="button" data-close class="rounded-lg px-4 py-2 text-sm text-zinc-400 hover:text-zinc-200">Batal</button>
          ${submit ? `<button class="submit rounded-lg ${danger ? "bg-red-500 hover:bg-red-400" : "bg-emerald-500 hover:bg-emerald-400"} px-5 py-2 text-sm font-semibold text-zinc-950 disabled:opacity-50">${esc(submit)}</button>` : ""}
        </div>
      </form>
    </div>`);
  const form = $("form", el);
  const bodyEl = $(".body", el);
  if (typeof body === "string") bodyEl.innerHTML = body; else if (body) bodyEl.append(body);
  const close = () => { el.remove(); modalStack = modalStack.filter((m) => m !== el); };
  el.close = close;
  $$("[data-close]", el).forEach((b) => b.addEventListener("click", close));
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!onSubmit) return close();
    const btn = $(".submit", el);
    const err = $(".err", el);
    err.classList.add("hidden");
    if (btn) btn.disabled = true;
    try {
      const keep = await onSubmit(form, el);
      if (keep !== true) close();
    } catch (ex) {
      err.textContent = ex.message;
      err.classList.remove("hidden");
    } finally {
      if (btn) btn.disabled = false;
    }
  });
  $("#modalRoot").append(el);
  modalStack.push(el);
  setTimeout(() => { const f = $("input:not([type=hidden]):not([readonly]),select,textarea", bodyEl); f && f.focus(); }, 30);
  return el;
}

export function closeTopModal() {
  const m = modalStack[modalStack.length - 1];
  if (m) { m.close(); return true; }
  return false;
}

export const field = (label, input, hint = "", cls = "") =>
  `<label class="block ${cls}"><span class="lbl">${label}</span>${input}${hint ? `<span class="mt-1 block text-xs text-zinc-500">${hint}</span>` : ""}</label>`;

export function options(list, selected, empty) {
  return (empty !== undefined ? `<option value="">${esc(empty)}</option>` : "") +
    list.map(([v, t]) => `<option value="${esc(v)}" ${v === selected ? "selected" : ""}>${esc(t)}</option>`).join("");
}

/** pilih host lewat modal kecil → Promise<hostId|null> */
export function pickHost(title = "Pilih host", filter = () => true) {
  return new Promise((resolve) => {
    const list = shellHosts().filter(filter);
    if (!list.length) { toast("Belum ada host"); return resolve(null); }
    let done = false;
    const m = modal({
      title, submit: "Pilih",
      body: field("Host", `<select name="host" class="inp">${options(list.map((x) => [x.id, `${x.name} — ${hostUser(x)}@${x.address}`]))}</select>`),
      onSubmit: (f) => { done = true; resolve(f.host.value); },
    });
    const obs = new MutationObserver(() => { if (!m.isConnected) { obs.disconnect(); if (!done) resolve(null); } });
    obs.observe($("#modalRoot"), { childList: true });
  });
}

// laporkan galat JS ke log aplikasi (mudah dilacak)
window.addEventListener("error", (e) => api("POST", "/api/clientlog", { msg: `${e.message} @ ${e.filename}:${e.lineno}` }).catch(() => {}));
window.addEventListener("unhandledrejection", (e) => api("POST", "/api/clientlog", { msg: "promise: " + (e.reason && (e.reason.stack || e.reason.message) || e.reason) }).catch(() => {}));
