import { $, $$, api, state, loadState, on, emit, h, esc, icon, hydrateIcons, toast, closeTopModal, hostUser, shellHosts } from "./core.js";
import { activate, activeTab } from "./tabs.js";
import { renderHosts } from "./pages/hosts.js";
import { renderForwards } from "./pages/forwards.js";
import { renderSnippets } from "./pages/snippets.js";
import { renderKeychain } from "./pages/keychain.js";
import { renderKnown, renderLogs, renderSettings, renderGuide } from "./pages/misc.js";
import { openTerminal } from "./terminal.js";
import { openSftp } from "./sftp.js";
import { renderDashboard, renderExec } from "./pages/tools.js";
import { showLock, lockStatus, setOnUnlock } from "./lock.js";
import { checkUpdate, applyUpdate, upd } from "./update.js";

const PAGES = [
  { id: "hosts", label: "Host", icon: "server", render: renderHosts },
  { id: "dash", label: "Dasbor", icon: "activity", render: renderDashboard },
  { id: "sftp", label: "SFTP", icon: "folder", action: () => openSftp() },
  { id: "forwards", label: "Port Forwarding", icon: "forward", render: renderForwards },
  { id: "exec", label: "Multi-Eksekusi", icon: "zap", render: renderExec },
  { id: "snippets", label: "Snippet", icon: "code", render: renderSnippets },
  { id: "keychain", label: "Keychain", icon: "key", render: renderKeychain },
  { id: "known", label: "Known Hosts", icon: "shield", render: renderKnown },
  { id: "logs", label: "Log", icon: "list", render: renderLogs },
  { id: "settings", label: "Setelan", icon: "settings", render: renderSettings },
  { id: "guide", label: "Panduan SQLyog", icon: "book", render: renderGuide },
];

let page = "hosts";

export function showPage(id) {
  const p = PAGES.find((x) => x.id === id);
  if (!p) return;
  if (p.action) return p.action();
  page = id;
  activate("home");
  renderSidebar();
  const root = $("#home");
  root.innerHTML = "";
  root.scrollTop = 0;
  p.render(root);
}
window.showPage = showPage;

function renderSidebar() {
  const nav = $("#sidebar");
  const running = Object.values(state.status).filter((s) => s.state !== "off").length;
  nav.innerHTML = "";
  for (const p of PAGES) {
    const onp = p.id === page && !activeTab();
    const badge = p.id === "forwards" && running ? `<span class="ml-auto rounded-full bg-emerald-500/15 px-1.5 text-[11px] font-semibold text-emerald-300">${running}</span>`
      : p.id === "hosts" ? `<span class="ml-auto text-[11px] text-zinc-600">${state.hosts.length}</span>` : "";
    const b = h(`<button class="flex items-center gap-2.5 rounded-lg px-3 py-2 text-left text-[13px] ${onp ? "bg-zinc-800/80 font-medium text-white" : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"}">
      ${icon(p.icon, "size-4 " + (onp ? "text-emerald-300" : ""))}${esc(p.label)}${badge}</button>`);
    b.onclick = () => showPage(p.id);
    nav.append(b);
    if (p.id === "sftp" || p.id === "keychain") nav.append(h(`<div class="my-1.5 border-t border-zinc-800/70"></div>`));
  }
  nav.append(h(`<div class="flex-1"></div>`));
  if (upd.info?.newer) {
    const u = h(`<button class="mb-1 flex items-center gap-2.5 rounded-lg bg-emerald-500/10 px-3 py-2 text-left text-[13px] font-medium text-emerald-300 hover:bg-emerald-500/20">${icon("download")}Pembaruan ${esc(upd.info.latest)}</button>`);
    u.onclick = applyUpdate;
    nav.append(u);
  }
  if (state.hasPin) {
    const lk = h(`<button class="flex items-center gap-2.5 rounded-lg px-3 py-2 text-left text-[13px] text-zinc-500 hover:bg-zinc-900 hover:text-zinc-200">${icon("lock")}Kunci</button>`);
    lk.onclick = () => api("POST", "/api/lock/now").then(showLock).catch((e) => toast(e.message));
    nav.append(lk);
  }
  const quit = h(`<button class="flex items-center gap-2.5 rounded-lg px-3 py-2 text-left text-[13px] text-zinc-500 hover:bg-red-500/10 hover:text-red-300">${icon("power")}Keluar</button>`);
  quit.onclick = async () => {
    if (!confirm("Tutup DB Tunnel? Semua terminal, SFTP & port forward akan dimatikan.")) return;
    try { await api("POST", "/api/quit"); } catch {}
    document.body.innerHTML = `<div class="grid h-full place-items-center text-zinc-400">DB Tunnel sudah ditutup.</div>`;
  };
  nav.append(quit);
}

// ---------------------------------------------------------------- Ctrl+K

function palette() {
  if ($("#palette")) return;
  const items = [
    ...shellHosts().map((x) => ({ label: x.name, sub: `${hostUser(x)}@${x.address}:${x.port}`, icon: "terminal", hint: "Terminal", run: () => openTerminal(x.id) })),
    ...shellHosts().map((x) => ({ label: x.name, sub: "SFTP", icon: "folder", hint: "SFTP", run: () => openSftp("local", x.id) })),
    ...state.forwards.map((f) => {
      const st = state.status[f.id];
      const onf = st && st.state !== "off";
      return { label: f.label, sub: `port forward · ${onf ? "matikan" : "nyalakan"}`, icon: "forward", hint: onf ? "Matikan" : "Nyalakan",
        run: async () => { try { await api("POST", `/api/forwards/${f.id}/${onf ? "stop" : "start"}`); toast(`${f.label} ${onf ? "dimatikan" : "dinyalakan"}`); refreshStatus(); } catch (e) { toast(e.message); } } };
    }),
    ...PAGES.map((p) => ({ label: p.label, sub: "halaman", icon: p.icon, hint: "Buka", run: () => showPage(p.id) })),
  ];
  const el = h(`<div id="palette" class="fixed inset-0 z-[70]">
    <div class="absolute inset-0 bg-black/60" data-x></div>
    <div class="relative mx-auto mt-[12vh] w-[min(620px,92vw)] overflow-hidden rounded-xl border border-zinc-700 bg-zinc-900 shadow-2xl">
      <div class="flex items-center gap-3 border-b border-zinc-800 px-4">${icon("search", "size-4 text-zinc-500")}
        <input class="q h-12 flex-1 bg-transparent text-sm text-white outline-none placeholder:text-zinc-500" placeholder="Cari host, port forward, halaman…"></div>
      <div class="list max-h-[50vh] overflow-y-auto p-1.5"></div>
    </div></div>`);
  document.body.append(el);
  const q = $(".q", el), list = $(".list", el);
  let sel = 0, shown = [];
  const close = () => el.remove();
  const draw = () => {
    const t = q.value.toLowerCase().trim();
    shown = items.filter((it) => !t || (it.label + " " + it.sub).toLowerCase().includes(t)).slice(0, 40);
    sel = Math.min(sel, Math.max(0, shown.length - 1));
    list.innerHTML = shown.length ? "" : `<div class="px-3 py-6 text-center text-sm text-zinc-500">Tidak ada hasil</div>`;
    shown.forEach((it, i) => {
      const r = h(`<div class="flex cursor-pointer items-center gap-3 rounded-lg px-3 py-2 ${i === sel ? "bg-emerald-500/15" : "hover:bg-zinc-800"}">
        ${icon(it.icon, "size-4 " + (i === sel ? "text-emerald-300" : "text-zinc-500"))}
        <div class="min-w-0 flex-1"><div class="truncate text-sm text-zinc-100">${esc(it.label)}</div><div class="truncate text-xs text-zinc-500">${esc(it.sub)}</div></div>
        <span class="text-[11px] text-zinc-500">${esc(it.hint)}</span></div>`);
      r.onclick = () => { close(); it.run(); };
      list.append(r);
    });
  };
  q.addEventListener("input", () => { sel = 0; draw(); });
  q.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") { sel = Math.min(sel + 1, shown.length - 1); draw(); e.preventDefault(); }
    else if (e.key === "ArrowUp") { sel = Math.max(sel - 1, 0); draw(); e.preventDefault(); }
    else if (e.key === "Enter" && shown[sel]) { close(); shown[sel].run(); }
    else if (e.key === "Escape") close();
  });
  $("[data-x]", el).onclick = close;
  draw();
  q.focus();
}

document.addEventListener("keydown", (e) => {
  if (e.ctrlKey && e.key.toLowerCase() === "k") { e.preventDefault(); e.stopPropagation(); palette(); }
  else if (e.key === "Escape") { if ($("#palette")) $("#palette").remove(); else closeTopModal(); }
}, true);

// ---------------------------------------------------------------- polling status forward

export async function refreshStatus() {
  try {
    const j = await api("GET", "/api/forwards/status");
    state.status = j.status || {};
    emit("status");
  } catch {}
}

on("state", () => { renderSidebar(); });
on("status", () => renderSidebar());
on("navigate", () => renderSidebar());
on("rerender", () => { if (!activeTab()) showPage(page); });
on("update", () => renderSidebar());

hydrateIcons();
$("#btnPalette").onclick = palette;
setInterval(() => { if (document.visibilityState === "visible") refreshStatus(); }, 1500);

async function boot() {
  await loadState();
  showPage(page);
  if (state.settings.autoUpdateCheck) checkUpdate();
}
setOnUnlock(() => boot().catch((e) => toast(e.message)));
lockStatus().then((s) => (s.locked ? showLock() : boot())).catch((e) => toast(e.message));
