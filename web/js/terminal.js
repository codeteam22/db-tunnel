// Tab terminal: 1–4 panel (split), tiap panel = satu sesi SSH lewat WebSocket.
import { $, $$, api, state, h, esc, icon, toast, hostById, hostUser, TOKEN, pickHost } from "./core.js";
import { addTab, closeTab, setTitle, setBadge } from "./tabs.js";

export const THEMES = {
  budut: { background: "#0b0b0d", foreground: "#e4e4e7", cursor: "#34d399", cursorAccent: "#0b0b0d", selectionBackground: "#34d39944",
    black: "#27272a", red: "#f87171", green: "#34d399", yellow: "#fbbf24", blue: "#60a5fa", magenta: "#c084fc", cyan: "#22d3ee", white: "#e4e4e7",
    brightBlack: "#52525b", brightRed: "#fca5a5", brightGreen: "#6ee7b7", brightYellow: "#fcd34d", brightBlue: "#93c5fd", brightMagenta: "#d8b4fe", brightCyan: "#67e8f9", brightWhite: "#fafafa" },
  malam: { background: "#0f172a", foreground: "#cbd5e1", cursor: "#38bdf8", selectionBackground: "#38bdf844",
    black: "#1e293b", red: "#fb7185", green: "#4ade80", yellow: "#facc15", blue: "#60a5fa", magenta: "#e879f9", cyan: "#2dd4bf", white: "#cbd5e1",
    brightBlack: "#475569", brightRed: "#fda4af", brightGreen: "#86efac", brightYellow: "#fde047", brightBlue: "#93c5fd", brightMagenta: "#f0abfc", brightCyan: "#5eead4", brightWhite: "#f8fafc" },
  solar: { background: "#002b36", foreground: "#93a1a1", cursor: "#b58900", selectionBackground: "#586e7566",
    black: "#073642", red: "#dc322f", green: "#859900", yellow: "#b58900", blue: "#268bd2", magenta: "#d33682", cyan: "#2aa198", white: "#eee8d5",
    brightBlack: "#586e75", brightRed: "#cb4b16", brightGreen: "#93a1a1", brightYellow: "#657b83", brightBlue: "#839496", brightMagenta: "#6c71c4", brightCyan: "#93a1a1", brightWhite: "#fdf6e3" },
  terang: { background: "#fafafa", foreground: "#27272a", cursor: "#059669", selectionBackground: "#05966933",
    black: "#27272a", red: "#dc2626", green: "#059669", yellow: "#b45309", blue: "#2563eb", magenta: "#9333ea", cyan: "#0891b2", white: "#d4d4d8",
    brightBlack: "#71717a", brightRed: "#ef4444", brightGreen: "#10b981", brightYellow: "#d97706", brightBlue: "#3b82f6", brightMagenta: "#a855f7", brightCyan: "#06b6d4", brightWhite: "#ffffff" },
};

const enc = new TextEncoder();
const termTabs = new Set();
let seq = 0;

function termOptions() {
  const s = state.settings || {};
  return {
    fontFamily: s.fontFamily || "Consolas, monospace", fontSize: s.fontSize || 14,
    cursorBlink: s.cursorBlink !== false, cursorStyle: s.cursorStyle || "block",
    scrollback: s.scrollback || 10000, theme: THEMES[s.theme] || THEMES.budut,
    allowProposedApi: true, macOptionIsMeta: true, rightClickSelectsWord: false,
  };
}

/** terapkan setelan baru ke semua terminal yang terbuka */
export function applySettings() {
  const o = termOptions();
  for (const tab of termTabs) for (const p of tab.panes) {
    Object.assign(p.term.options, { fontFamily: o.fontFamily, fontSize: o.fontSize, cursorBlink: o.cursorBlink, cursorStyle: o.cursorStyle, scrollback: o.scrollback, theme: o.theme });
    p.host.style.background = o.theme.background;
    try { p.fit.fit(); } catch {}
  }
}

/** buka terminal baru ke host. opts.command = dijalankan setelah tersambung */
export function openTerminal(hostId, opts = {}) {
  const host = hostById(hostId);
  if (!host) return toast("Host tidak ditemukan");
  const id = "t" + ++seq;
  const el = h(`<div class="flex h-full flex-col">
    <div class="flex h-10 shrink-0 items-center gap-1 border-b border-zinc-800 bg-zinc-950 px-2 text-xs">
      <span class="ttl mr-2 truncate px-1.5 font-medium text-zinc-300"></span>
      <button data-a="splitR" class="tbtn" title="Belah ke kanan (Ctrl+Shift+D)">${icon("split", "size-3.5")}Belah</button>
      <button data-a="splitD" class="tbtn" title="Belah ke bawah">${icon("splitv", "size-3.5")}</button>
      <button data-a="broadcast" class="tbtn" title="Kirim ketikan ke SEMUA panel di tab ini">${icon("radio", "size-3.5")}Siarkan</button>
      <div class="relative"><button data-a="snip" class="tbtn">${icon("code", "size-3.5")}Snippet</button></div>
      <button data-a="find" class="tbtn" title="Cari (Ctrl+F)">${icon("search", "size-3.5")}</button>
      <button data-a="sftp" class="tbtn" title="Buka SFTP host ini">${icon("folder", "size-3.5")}SFTP</button>
      <div class="ml-auto flex items-center gap-1">
        <button data-a="zoomOut" class="tbtn" title="Perkecil (Ctrl+-)">${icon("minus", "size-3.5")}</button>
        <button data-a="zoomIn" class="tbtn" title="Perbesar (Ctrl+=)">${icon("plus", "size-3.5")}</button>
      </div>
    </div>
    <div class="grid min-h-0 flex-1 gap-1.5 bg-zinc-950 p-1.5"></div>
  </div>`);
  const tab = { id, el, panes: [], dir: "row", broadcast: false, active: null, grid: $(".grid", el) };
  termTabs.add(tab);

  const act = (a) => $(`[data-a="${a}"]`, el);
  act("splitR").onclick = () => split(tab, "row");
  act("splitD").onclick = () => split(tab, "col");
  act("broadcast").onclick = () => {
    tab.broadcast = !tab.broadcast;
    act("broadcast").classList.toggle("tbtn-on", tab.broadcast);
    toast(tab.broadcast ? "Siaran AKTIF — ketikan dikirim ke semua panel di tab ini" : "Siaran mati");
    layout(tab);
  };
  act("snip").onclick = (e) => snippetMenu(e.currentTarget, tab);
  act("find").onclick = () => tab.active && toggleSearch(tab.active);
  act("sftp").onclick = () => import("./sftp.js").then((m) => m.openSftp("local", (tab.active || tab.panes[0]).hostId));
  act("zoomIn").onclick = () => zoom(tab, +1);
  act("zoomOut").onclick = () => zoom(tab, -1);

  addTab({
    id, el, title: host.name, icon: "terminal",
    onShow: () => { tab.panes.forEach((p) => { try { p.fit.fit(); } catch {} }); tab.active && tab.active.term.focus(); },
    onClose: () => { tab.panes.forEach((p) => p.dispose()); termTabs.delete(tab); },
  });
  addPane(tab, hostId, opts);
  return tab;
}

async function split(tab, dir) {
  if (tab.panes.length >= 4) return toast("Maksimal 4 panel per tab");
  tab.dir = tab.panes.length === 1 ? dir : tab.dir;
  const base = (tab.active || tab.panes[0]).hostId;
  addPane(tab, base);
}

function layout(tab) {
  const n = tab.panes.length;
  const g = tab.grid;
  if (n === 1) g.style.gridTemplate = "1fr / 1fr";
  else if (n === 2) g.style.gridTemplate = tab.dir === "row" ? "1fr / 1fr 1fr" : "1fr 1fr / 1fr";
  else g.style.gridTemplate = "1fr 1fr / 1fr 1fr";
  tab.panes.forEach((p, i) => {
    p.el.style.gridColumn = n === 3 && i === 2 ? "1 / span 2" : "";
    p.el.classList.toggle("ring-1", n > 1 && p === tab.active);
    p.el.classList.toggle("ring-emerald-500/50", n > 1 && p === tab.active);
    $(".bc", p.el).classList.toggle("hidden", !tab.broadcast);
    $(".closePane", p.el).classList.toggle("hidden", n < 2);
  });
  requestAnimationFrame(() => tab.panes.forEach((p) => { try { p.fit.fit(); } catch {} }));
  const st = tab.panes.map((p) => p.status);
  setBadge(tab.id, st.includes("error") || st.includes("closed") ? "bg-red-400" : st.includes("connecting") ? "bg-amber-400 animate-pulse" : "bg-emerald-400");
  const names = [...new Set(tab.panes.map((p) => hostById(p.hostId)?.name || "?"))];
  setTitle(tab.id, names.join(" + "));
  $(".ttl", tab.el).textContent = tab.active ? `${hostUser(hostById(tab.active.hostId))}@${hostById(tab.active.hostId)?.address || ""}` : "";
}

function addPane(tab, hostId, opts = {}) {
  const o = termOptions();
  const el = h(`<div class="pane relative flex min-h-0 min-w-0 flex-col overflow-hidden rounded-lg border border-zinc-800">
    <div class="phead flex h-7 shrink-0 items-center gap-2 border-b border-zinc-800/80 bg-zinc-900/80 px-2 text-[11px] text-zinc-400">
      <span class="dot size-1.5 shrink-0 rounded-full bg-amber-400"></span><span class="pname truncate"></span>
      <span class="bc hidden rounded bg-amber-500/20 px-1 text-[10px] font-semibold text-amber-300">SIARAN</span>
      <span class="rec hidden items-center gap-1 rounded bg-red-500/15 px-1 text-[10px] font-semibold text-red-300"><span class="size-1.5 animate-pulse rounded-full bg-red-400"></span>REKAM</span>
      <button class="closePane ml-auto hidden rounded p-0.5 text-zinc-500 hover:bg-zinc-700 hover:text-white" title="Tutup panel">${icon("x", "size-3")}</button>
    </div>
    <div class="host min-h-0 flex-1 px-1.5 pt-1"></div>
    <div class="search absolute right-3 top-9 z-10 hidden items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-900 p-1 shadow-lg">
      <input class="h-7 w-48 rounded bg-zinc-950 px-2 text-xs text-white outline-none" placeholder="Cari…">
      <button data-s="prev" class="tbtn">${icon("up", "size-3.5")}</button>
      <button data-s="next" class="tbtn">${icon("up", "size-3.5 rotate-180")}</button>
      <button data-s="close" class="tbtn">${icon("x", "size-3.5")}</button>
    </div>
    <div class="overlay absolute inset-0 top-7 z-10 hidden place-items-center bg-black/70 p-6">
      <div class="max-w-md text-center"><p class="msg text-sm text-zinc-200"></p>
        <button class="reconnect mt-4 rounded-lg bg-emerald-500 px-4 py-2 text-sm font-semibold text-zinc-950 hover:bg-emerald-400">Sambung ulang</button></div>
    </div>
  </div>`);
  const hostEl = $(".host", el);
  hostEl.style.background = o.theme.background;
  el.style.background = o.theme.background;
  const term = new window.Terminal(o);
  const fit = new window.FitAddon.FitAddon();
  const search = new window.SearchAddon.SearchAddon();
  term.loadAddon(fit);
  term.loadAddon(search);
  term.loadAddon(new window.WebLinksAddon.WebLinksAddon((e, uri) => { e.preventDefault(); api("POST", "/api/open", { url: uri }).catch(() => {}); }));
  term.open(hostEl);

  const p = { el, host: hostEl, term, fit, search, hostId, ws: null, status: "connecting", opts, ro: null };
  tab.panes.push(p);
  tab.active = p;
  tab.grid.append(el);
  $(".pname", el).textContent = hostById(hostId)?.name || "?";

  const sendRaw = (data) => { if (p.ws && p.ws.readyState === 1) p.ws.send(typeof data === "string" ? enc.encode(data) : data); };
  p.send = (data) => {
    if (tab.broadcast) tab.panes.forEach((q) => q.sendRaw(data));
    else sendRaw(data);
  };
  p.sendRaw = sendRaw;

  term.onData((d) => p.send(d));
  term.onBinary((d) => { const b = new Uint8Array(d.length); for (let i = 0; i < d.length; i++) b[i] = d.charCodeAt(i) & 255; p.send(b); });
  term.onResize(({ cols, rows }) => { if (p.ws && p.ws.readyState === 1) p.ws.send(JSON.stringify({ type: "resize", cols, rows })); });
  term.onSelectionChange(() => { if (state.settings.copyOnSelect && term.hasSelection()) navigator.clipboard.writeText(term.getSelection()).catch(() => {}); });
  term.textarea && term.textarea.addEventListener("focus", () => { tab.active = p; layout(tab); });

  term.attachCustomKeyEventHandler((e) => {
    if (e.type !== "keydown") return true;
    const k = e.key.toLowerCase();
    if (e.ctrlKey && k === "c" && (e.shiftKey || term.hasSelection())) { navigator.clipboard.writeText(term.getSelection()).catch(() => {}); term.clearSelection(); return false; }
    if (e.ctrlKey && k === "v") return false; // biarkan browser menempel → xterm menangkap event paste
    if (e.ctrlKey && k === "f") { toggleSearch(p); return false; }
    if (e.ctrlKey && e.shiftKey && k === "d") { split(tab, "row"); return false; }
    if (e.ctrlKey && (k === "=" || k === "+")) { zoom(tab, +1); return false; }
    if (e.ctrlKey && k === "-") { zoom(tab, -1); return false; }
    if (e.ctrlKey && k === "w") { closeTab(tab.id); return false; }
    return true;
  });

  el.addEventListener("contextmenu", async (e) => {
    if (!state.settings.rightClickPaste) return;
    e.preventDefault();
    if (term.hasSelection()) { await navigator.clipboard.writeText(term.getSelection()).catch(() => {}); term.clearSelection(); toast("Disalin"); return; }
    try { const t = await navigator.clipboard.readText(); if (t) p.send(t); } catch { toast("Tekan Ctrl+V untuk menempel"); }
  });

  // pencarian
  const sBox = $(".search", el), sIn = $("input", sBox);
  const sOpt = { decorations: { matchOverviewRuler: "#fbbf24", activeMatchColorOverviewRuler: "#34d399", matchBackground: "#fbbf2455", activeMatchBackground: "#34d39988" } };
  sIn.addEventListener("keydown", (e) => {
    if (e.key === "Enter") e.shiftKey ? search.findPrevious(sIn.value, sOpt) : search.findNext(sIn.value, sOpt);
    if (e.key === "Escape") toggleSearch(p, false);
  });
  sIn.addEventListener("input", () => search.findNext(sIn.value, { ...sOpt, incremental: true }));
  $('[data-s="next"]', sBox).onclick = () => search.findNext(sIn.value, sOpt);
  $('[data-s="prev"]', sBox).onclick = () => search.findPrevious(sIn.value, sOpt);
  $('[data-s="close"]', sBox).onclick = () => toggleSearch(p, false);

  $(".closePane", el).onclick = () => removePane(tab, p);
  $(".reconnect", el).onclick = () => connect(tab, p);
  el.addEventListener("mousedown", () => { if (tab.active !== p) { tab.active = p; layout(tab); } });

  p.ro = new ResizeObserver(() => { try { fit.fit(); } catch {} });
  p.ro.observe(hostEl);
  p.dispose = () => { p.closing = true; try { p.ws && p.ws.close(); } catch {} p.ro.disconnect(); term.dispose(); };

  layout(tab);
  requestAnimationFrame(() => { try { fit.fit(); } catch {} connect(tab, p); term.focus(); });
  return p;
}

function setStatus(tab, p, status, msg) {
  p.status = status;
  const dot = $(".dot", p.el);
  dot.className = "dot size-1.5 shrink-0 rounded-full " + ({ connecting: "bg-amber-400 animate-pulse", ready: "bg-emerald-400", error: "bg-red-400", closed: "bg-zinc-500" }[status] || "bg-zinc-500");
  const ov = $(".overlay", p.el);
  if (status === "error" || status === "closed") {
    $(".msg", ov).textContent = msg || "Sesi berakhir.";
    ov.classList.remove("hidden"); ov.classList.add("grid");
  } else { ov.classList.add("hidden"); ov.classList.remove("grid"); }
  layout(tab);
}

function connect(tab, p) {
  const host = hostById(p.hostId);
  if (!host) return setStatus(tab, p, "error", "Host sudah dihapus.");
  setStatus(tab, p, "connecting");
  $(".rec", p.el).classList.add("hidden");
  p.term.write(`\x1b[2m→ menyambung ke ${hostUser(host)}@${host.address}:${host.port}${host.jumpHostId ? " lewat " + (hostById(host.jumpHostId)?.name || "jump host") : ""}…\x1b[0m\r\n`);
  const ws = new WebSocket(`ws://${location.host}/api/term?host=${encodeURIComponent(p.hostId)}&cols=${p.term.cols}&rows=${p.term.rows}&t=${TOKEN}`);
  ws.binaryType = "arraybuffer";
  p.ws = ws;
  let gotError = false;
  ws.onmessage = (ev) => {
    if (typeof ev.data !== "string") { p.term.write(new Uint8Array(ev.data)); return; }
    let m; try { m = JSON.parse(ev.data); } catch { return; }
    if (m.type === "ready") {
      setStatus(tab, p, "ready");
      ws.send(JSON.stringify({ type: "resize", cols: p.term.cols, rows: p.term.rows }));
      if (p.opts.command) { const c = p.opts.command; p.opts.command = null; setTimeout(() => p.sendRaw(c + "\r"), 400); }
    } else if (m.type === "error") {
      gotError = true;
      p.term.write(`\r\n\x1b[31m✖ ${m.msg}\x1b[0m\r\n`);
      setStatus(tab, p, "error", m.msg);
    } else if (m.type === "recording") {
      const r = $(".rec", p.el);
      r.classList.remove("hidden"); r.classList.add("inline-flex");
      r.title = "Keluaran sesi direkam ke " + m.path;
    } else if (m.type === "exit") {
      p.term.write(`\r\n\x1b[2m[sesi selesai, kode ${m.code}]\x1b[0m\r\n`);
    }
  };
  ws.onclose = () => {
    if (p.closing || gotError || p.ws !== ws) return;
    setStatus(tab, p, "closed", "Sesi SSH berakhir atau koneksi terputus.");
  };
}

function removePane(tab, p) {
  if (tab.panes.length < 2) return closeTab(tab.id);
  p.dispose();
  p.el.remove();
  tab.panes = tab.panes.filter((q) => q !== p);
  tab.active = tab.panes[tab.panes.length - 1];
  layout(tab);
  tab.active.term.focus();
}

function toggleSearch(p, show) {
  const box = $(".search", p.el);
  const vis = show ?? box.classList.contains("hidden");
  box.classList.toggle("hidden", !vis);
  box.classList.toggle("flex", vis);
  if (vis) { const i = $("input", box); i.value = p.term.getSelection() || i.value; i.focus(); i.select(); }
  else { p.search.clearDecorations(); p.term.focus(); }
}

function zoom(tab, d) {
  for (const p of tab.panes) {
    p.term.options.fontSize = Math.max(9, Math.min(32, p.term.options.fontSize + d));
    try { p.fit.fit(); } catch {}
  }
}

function snippetMenu(anchor, tab) {
  document.querySelector("#ctxmenu")?.remove();
  const r = anchor.getBoundingClientRect();
  const m = h(`<div id="ctxmenu" class="fixed z-[65] max-h-80 w-72 overflow-y-auto rounded-lg border border-zinc-700 bg-zinc-900 py-1 text-sm shadow-xl" style="top:${r.bottom + 4}px;left:${r.left}px"></div>`);
  if (!state.snippets.length) m.innerHTML = `<p class="px-3 py-3 text-xs text-zinc-500">Belum ada snippet. Tambahkan di menu Snippet.</p>`;
  for (const s of state.snippets) {
    const b = h(`<button class="block w-full px-3 py-1.5 text-left hover:bg-zinc-800"><div class="text-zinc-200">${esc(s.label)}</div><div class="truncate font-mono text-[11px] text-zinc-500">${esc(s.command)}</div></button>`);
    b.onclick = () => { m.remove(); const p = tab.active || tab.panes[0]; p.send(s.command + "\r"); p.term.focus(); };
    m.append(b);
  }
  document.body.append(m);
  setTimeout(() => document.addEventListener("click", () => m.remove(), { once: true }), 0);
}

/** jalankan snippet di host (terminal baru) */
export async function runSnippetOn(snippet) {
  const hostId = await pickHost(`Jalankan "${snippet.label}" di…`);
  if (hostId) openTerminal(hostId, { command: snippet.command });
}
