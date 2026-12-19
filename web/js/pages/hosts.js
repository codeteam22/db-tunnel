import { $, $$, api, state, loadState, h, esc, icon, toast, modal, field, options, hostUser, keyById, identityById, COLORS, on } from "../core.js";
import { openTerminal } from "../terminal.js";
import { openSftp } from "../sftp.js";
import { importHosts } from "./tools.js";

let query = "";

export function renderHosts(root) {
  root.innerHTML = `
  <div class="mx-auto max-w-6xl px-8 py-7">
    <div class="flex flex-wrap items-center gap-3">
      <div>
        <h1 class="text-xl font-semibold text-white">Host</h1>
        <p class="text-sm text-zinc-500">Klik dua kali untuk membuka terminal.</p>
      </div>
      <div class="ml-auto flex items-center gap-2">
        <div class="relative">${icon("search", "pointer-events-none absolute left-3 top-2.5 size-4 text-zinc-500")}
          <input id="hq" class="inp w-64 pl-9" placeholder="Cari nama, IP, grup…" value="${esc(query)}"></div>
        <button id="btnImport" class="tbtn !py-2 !text-sm" title="Impor dari ~/.ssh/config, PuTTY, SQLyog">${icon("download", "size-4")}Impor</button>
        <button id="btnNewHost" class="btn-primary">${icon("plus")}Host baru</button>
      </div>
    </div>
    <form id="quick" class="mt-5 flex items-center gap-2 rounded-xl border border-zinc-800 bg-zinc-950/60 p-1.5 pl-4">
      ${icon("terminal", "size-4 text-emerald-400")}
      <input name="q" class="h-9 flex-1 bg-transparent font-mono text-sm text-white outline-none placeholder:font-sans placeholder:text-zinc-600" placeholder="Sambung cepat: user@alamat:port">
      <button class="rounded-lg bg-zinc-800 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700">Simpan & sambung</button>
    </form>
    <div id="hostGroups" class="mt-6 space-y-8"></div>
  </div>`;
  $("#btnNewHost").onclick = () => hostForm();
  $("#btnImport").onclick = () => importHosts();
  $("#hq").addEventListener("input", (e) => { query = e.target.value; drawGroups(); });
  $("#quick").addEventListener("submit", (e) => {
    e.preventDefault();
    const m = e.target.q.value.trim().match(/^(?:([^@\s]+)@)?([^:\s]+)(?::(\d+))?$/);
    if (!m) return toast("Format: user@alamat:port");
    hostForm({ user: m[1] || "root", address: m[2], port: +(m[3] || 22), name: m[2] }, true);
  });
  drawGroups();
}

function drawGroups() {
  const wrap = $("#hostGroups");
  if (!wrap) return;
  const t = query.toLowerCase();
  const list = state.hosts.filter((x) => !t || [x.name, x.address, x.group, hostUser(x), x.notes].join(" ").toLowerCase().includes(t));
  if (!state.hosts.length) {
    wrap.innerHTML = `<div class="rounded-2xl border border-dashed border-zinc-800 p-14 text-center">
      <p class="text-lg font-medium text-zinc-300">Belum ada host</p>
      <p class="mt-1 text-sm text-zinc-500">Tambahkan server SSH untuk membuka terminal, SFTP, dan port forwarding.</p></div>`;
    return;
  }
  const groups = {};
  for (const x of list) (groups[x.group || "Tanpa grup"] ||= []).push(x);
  wrap.innerHTML = "";
  for (const g of Object.keys(groups).sort((a, b) => a.localeCompare(b))) {
    const sec = h(`<section><div class="mb-3 flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-zinc-500">
      ${icon("folder", "size-3.5")}${esc(g)}<span class="font-normal normal-case text-zinc-600">${groups[g].length}</span></div>
      <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3"></div></section>`);
    const grid = sec.querySelector(".grid");
    for (const x of groups[g].sort((a, b) => a.name.localeCompare(b.name))) grid.append(card(x));
    wrap.append(sec);
  }
  if (!list.length) wrap.innerHTML = `<p class="py-10 text-center text-sm text-zinc-500">Tidak ada host yang cocok.</p>`;
}

function card(x) {
  const jump = x.jumpHostId && state.hosts.find((j) => j.id === x.jumpHostId);
  const auth = x.identityId ? `identitas ${identityById(x.identityId)?.label || "?"}` : x.keyId ? `kunci ${keyById(x.keyId)?.label || "?"}` : x.hasPassword ? "password" : "—";
  const hasTun = state.forwards.some((f) => f.hostId === x.id);
  const el = h(`<div data-hid="${x.id}" class="hcard group relative cursor-default select-none rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 transition hover:border-zinc-700 hover:bg-zinc-900">
    <div class="flex items-start gap-3">
      <div class="grid size-10 shrink-0 place-items-center rounded-lg bg-zinc-800 text-zinc-300">${icon("server", "size-5")}</div>
      <div class="min-w-0 flex-1">
        <div class="flex items-center gap-2"><span class="cdot size-2 shrink-0 rounded-full ${COLORS[x.color] || COLORS.zinc}"></span>
          <h3 class="truncate text-sm font-semibold text-white">${esc(x.name)}</h3></div>
        <p class="mt-0.5 truncate font-mono text-xs text-zinc-500">${esc(hostUser(x))}@${esc(x.address)}:${x.port}</p>
        <p class="mt-1 flex flex-wrap items-center gap-x-2 text-[11px] text-zinc-600">${icon("lock", "size-3")}${esc(auth)}${jump ? `<span class="text-sky-400/80">via ${esc(jump.name)}</span>` : ""}</p>
      </div>
      <button class="more rounded-md p-1 text-zinc-500 opacity-0 hover:bg-zinc-800 hover:text-zinc-200 group-hover:opacity-100">${icon("more")}</button>
    </div>
    ${hasTun ? `<div class="tun mt-3 flex flex-wrap gap-1.5"></div>` : ""}
    ${x.tunnelOnly ? "" : `<div class="mt-3 flex gap-2">
      <button class="term flex flex-1 items-center justify-center gap-1.5 rounded-lg bg-emerald-500/10 py-1.5 text-xs font-medium text-emerald-300 hover:bg-emerald-500/20">${icon("terminal", "size-3.5")}Terminal</button>
      <button class="sftp flex flex-1 items-center justify-center gap-1.5 rounded-lg bg-zinc-800/70 py-1.5 text-xs font-medium text-zinc-300 hover:bg-zinc-800">${icon("folder", "size-3.5")}SFTP</button>
    </div>`}
  </div>`);
  // host khusus tunnel: tanpa Terminal/SFTP — klik dua kali membuka Edit
  el.addEventListener("dblclick", (e) => { if (!e.target.closest("button")) x.tunnelOnly ? hostForm(x) : openTerminal(x.id); });
  if (!x.tunnelOnly) {
    $(".term", el).onclick = () => openTerminal(x.id);
    $(".sftp", el).onclick = () => openSftp("local", x.id);
  }
  $(".more", el).onclick = (e) => menu(e.currentTarget, x);
  paintTunnels(el);
  return el;
}

function menu(anchor, x) {
  document.querySelector("#ctxmenu")?.remove();
  const r = anchor.getBoundingClientRect();
  const m = h(`<div id="ctxmenu" class="fixed z-[65] w-44 overflow-hidden rounded-lg border border-zinc-700 bg-zinc-900 py-1 text-sm shadow-xl" style="top:${r.bottom + 4}px;left:${Math.max(8, r.right - 176)}px"></div>`);
  const item = (label, ic, fn, danger) => {
    const b = h(`<button class="flex w-full items-center gap-2 px-3 py-1.5 text-left ${danger ? "text-red-300 hover:bg-red-500/10" : "text-zinc-300 hover:bg-zinc-800"}">${icon(ic, "size-3.5")}${label}</button>`);
    b.onclick = () => { m.remove(); fn(); };
    m.append(b);
  };
  item("Edit", "edit", () => hostForm(x));
  item("Duplikat", "copy", async () => { await api("POST", `/api/hosts/${x.id}/duplicate`); await loadState(); drawGroups(); toast("Host diduplikat"); });
  item("Port forward baru", "forward", () => window.showPage && (window.showPage("forwards"), setTimeout(() => window.newForwardFor && window.newForwardFor(x.id), 50)));
  item("Hapus", "trash", async () => {
    if (!confirm(`Hapus host "${x.name}"?`)) return;
    try { await api("DELETE", `/api/hosts/${x.id}`); await loadState(); drawGroups(); toast("Host dihapus"); } catch (e) { toast(e.message); }
  }, true);
  document.body.append(m);
  setTimeout(() => document.addEventListener("click", () => m.remove(), { once: true }), 0);
}

export function hostForm(x = null, connectAfter = false) {
  const isNew = !x || !x.id;
  x = x || {};
  const groups = [...new Set(state.hosts.map((y) => y.group).filter(Boolean))];
  const body = `
  <div class="grid gap-4 sm:grid-cols-6">
    ${field("Nama", `<input name="name" class="inp" value="${esc(x.name || "")}" required>`, "", "sm:col-span-4")}
    ${field("Grup", `<input name="group" class="inp" list="grouplist" value="${esc(x.group || "")}" placeholder="mis. Produksi"><datalist id="grouplist">${groups.map((g) => `<option value="${esc(g)}">`).join("")}</datalist>`, "", "sm:col-span-2")}
    ${field("Alamat (IP / domain)", `<input name="address" class="inp font-mono" value="${esc(x.address || "")}" placeholder="203.0.113.10" required>`, "", "sm:col-span-4")}
    ${field("Port SSH", `<input name="port" type="number" min="1" max="65535" class="inp font-mono" value="${x.port || 22}" required>`, "", "sm:col-span-2")}
    <div class="sm:col-span-6 -mb-1 mt-1 text-xs font-semibold uppercase tracking-wider text-emerald-400/80">Login</div>
    ${field("Identitas tersimpan", `<select name="identityId" class="inp">${options(state.identities.map((i) => [i.id, `${i.label} (${i.user})`]), x.identityId || "", "— tidak memakai identitas —")}</select>`, "Bila dipilih, user/password/kunci identitas yang dipakai.", "sm:col-span-6")}
    ${field("User", `<input name="user" class="inp font-mono" value="${esc(x.user || "")}" placeholder="root">`, "", "sm:col-span-3")}
    ${field("Password", `<input name="password" type="password" class="inp font-mono" autocomplete="new-password" placeholder="${x.hasPassword ? "••••••••  (kosong = tetap)" : ""}">`, "", "sm:col-span-3")}
    ${field("Kunci SSH (Keychain)", `<select name="keyId" class="inp">${options(state.keys.map((k) => [k.id, `${k.label} · ${k.type}`]), x.keyId || "", "— tanpa kunci —")}</select>`, "", "sm:col-span-6")}
    <div class="sm:col-span-6 -mb-1 mt-1 text-xs font-semibold uppercase tracking-wider text-emerald-400/80">Lainnya</div>
    ${field("Jump host (lompat lewat server lain)", `<select name="jumpHostId" class="inp">${options(state.hosts.filter((y) => y.id !== x.id).map((y) => [y.id, y.name]), x.jumpHostId || "", "— langsung —")}</select>`, "Dipakai saat server tujuan tak bisa dihubungi langsung (mis. IP Anda diblokir).", "sm:col-span-4")}
    ${field("Warna", `<select name="color" class="inp">${options(Object.keys(COLORS).map((c) => [c, c]), x.color || "emerald")}</select>`, "", "sm:col-span-2")}
    ${field("Catatan", `<textarea name="notes" rows="2" class="inp">${esc(x.notes || "")}</textarea>`, "", "sm:col-span-6")}
    <label class="sm:col-span-6 flex items-start gap-2 text-xs text-zinc-400"><input type="checkbox" name="tunnelOnly" class="mt-0.5 accent-emerald-500" ${x.tunnelOnly ? "checked" : ""}><span><span class="text-zinc-200">Khusus tunnel</span> — hanya untuk port forward (mis. akun SSH terbatas untuk SQLyog). Tombol Terminal & SFTP disembunyikan, dan host tidak muncul di Dasbor maupun Multi-Eksekusi.</span></label>
    ${x.hasPassword ? `<label class="sm:col-span-6 flex items-center gap-2 text-xs text-zinc-400"><input type="checkbox" name="clearPassword" class="accent-red-500">Hapus password tersimpan</label>` : ""}
  </div>`;
  modal({
    title: isNew ? "Host baru" : `Edit ${x.name}`, body, wide: true, submit: connectAfter ? "Simpan & sambung" : "Simpan",
    onSubmit: async (f) => {
      const j = await api("POST", "/api/hosts", {
        id: x.id || "", name: f.name.value, group: f.group.value, address: f.address.value, port: +f.port.value,
        user: f.user.value, password: f.password.value, clearPassword: !!f.clearPassword?.checked,
        keyId: f.keyId.value, identityId: f.identityId.value, jumpHostId: f.jumpHostId.value, color: f.color.value, notes: f.notes.value, tunnelOnly: f.tunnelOnly.checked,
      });
      await loadState();
      drawGroups();
      toast("Host tersimpan");
      if (connectAfter) openTerminal(j.id);
    },
  });
}

// Status tunnel di kartu host: hijau = tersambung, kuning = menyambung, merah = gangguan, abu-abu = off.
const TUN = {
  on: ["border-emerald-500/40 bg-emerald-500/15 text-emerald-300 hover:bg-emerald-500/25", "bg-emerald-400", "Terhubung"],
  connecting: ["border-amber-500/30 bg-amber-500/10 text-amber-300 hover:bg-amber-500/20", "bg-amber-400 animate-pulse", "Menyambung…"],
  error: ["border-red-500/30 bg-red-500/10 text-red-300 hover:bg-red-500/20", "bg-red-400", "Gangguan"],
  off: ["border-zinc-700 bg-zinc-800/60 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200", "bg-zinc-600", "Off"],
};
const busy = new Set();

function paintTunnels(card) {
  const box = card.querySelector(".tun");
  if (!box) return;
  const fx = state.forwards.filter((f) => f.hostId === card.dataset.hid).sort((a, b) => a.bindPort - b.bindPort);
  let anyOn = false;
  box.innerHTML = "";
  for (const f of fx) {
    const st = state.status[f.id]?.state || "off";
    anyOn ||= st === "on";
    const [cls, dot, text] = TUN[st] || TUN.off;
    const b = h(`<button class="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium ${cls}" title="${esc(state.status[f.id]?.error || (st === "off" ? "Klik untuk menyalakan" : "Klik untuk mematikan"))}">
      <span class="size-1.5 rounded-full ${dot}"></span>${busy.has(f.id) ? "…" : text}<span class="font-mono opacity-80">:${f.bindPort}</span></button>`);
    b.onclick = async (e) => {
      e.stopPropagation();
      if (busy.has(f.id)) return;
      busy.add(f.id); paintTunnels(card);
      try { await api("POST", `/api/forwards/${f.id}/${st === "off" ? "start" : "stop"}`); }
      catch (ex) { toast(ex.message, 5000); }
      busy.delete(f.id);
      const j = await api("GET", "/api/forwards/status").catch(() => null);
      if (j) { state.status = j.status || {}; paintTunnels(card); }
    };
    box.append(b);
  }
  card.classList.toggle("!border-emerald-500/40", anyOn);
  const dot = card.querySelector(".cdot");
  if (dot) dot.className = "cdot size-2 shrink-0 rounded-full " + (anyOn ? "bg-emerald-400 shadow-[0_0_0_3px_rgba(52,211,153,0.2)]" : "bg-zinc-600");
}

on("state", () => drawGroups());
on("status", () => document.querySelectorAll(".hcard").forEach(paintTunnels));
