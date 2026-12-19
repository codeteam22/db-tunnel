// Dasbor kesehatan server, perintah ke banyak server, impor host, cadangan.
import { $, api, state, loadState, h, esc, icon, toast, modal, field, fmtBytes, hostById, hostUser, copyText, TOKEN, shellHosts } from "../core.js";

// ---------------------------------------------------------------- pilihan host

/** host bawaan dasbor: yang punya kunci, satu per alamat (akun tunnel tak bisa menjalankan perintah) */
function defaultDash() {
  const seen = new Set(), out = [];
  for (const x of shellHosts()) {
    const k = `${x.address}:${x.port}`;
    if ((x.keyId || x.identityId) && !seen.has(k)) { seen.add(k); out.push(x.id); }
  }
  return out;
}
const dashIds = () => (state.settings.dashHosts?.length ? state.settings.dashHosts : defaultDash()).filter(hostById);

function hostChecklist(selected, oneCol = false) {
  const groups = {};
  for (const x of shellHosts()) (groups[x.group || "Tanpa grup"] ||= []).push(x);
  return Object.keys(groups).sort().map((g) => `<div class="mb-3"><div class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">${esc(g)}</div>
    <div class="grid gap-1 ${oneCol ? "" : "sm:grid-cols-2"}">${groups[g].map((x) => `<label class="flex items-center gap-2 rounded-lg px-2 py-1.5 text-sm text-zinc-300 hover:bg-zinc-800/60">
      <input type="checkbox" name="h" value="${esc(x.id)}" class="accent-emerald-500" ${selected.includes(x.id) ? "checked" : ""}>
      <span class="truncate">${esc(x.name)}</span><span class="ml-auto truncate font-mono text-[11px] text-zinc-500">${esc(hostUser(x))}@${esc(x.address)}</span></label>`).join("")}</div></div>`).join("");
}

// ---------------------------------------------------------------- Dasbor

let dashTimer = null;
const dashCache = {};

export function renderDashboard(root) {
  root.innerHTML = `
  <div class="mx-auto max-w-6xl px-8 py-7">
    <div class="flex flex-wrap items-center gap-3">
      <div><h1 class="text-xl font-semibold text-white">Dasbor Server</h1>
        <p class="text-sm text-zinc-500">CPU, memori, disk, update keamanan & Docker — diperbarui tiap menit selama halaman ini terbuka.</p></div>
      <div class="ml-auto flex gap-2">
        <button id="dPick" class="tbtn">${icon("server", "size-3.5")}Pilih server</button>
        <button id="dRef" class="btn-primary !py-1.5 text-xs">${icon("refresh", "size-3.5")}Perbarui</button>
      </div>
    </div>
    <div id="dGrid" class="mt-6 grid gap-4 md:grid-cols-2 xl:grid-cols-3"></div>
  </div>`;
  $("#dRef").onclick = () => loadAll(true);
  $("#dPick").onclick = pickDash;
  clearInterval(dashTimer);
  dashTimer = setInterval(() => { if (!$("#dGrid")) return clearInterval(dashTimer); if (document.visibilityState === "visible") loadAll(false); }, 60000);
  loadAll(false);
}

function pickDash() {
  modal({
    title: "Server di dasbor", wide: true,
    body: `<p class="mb-3 text-sm text-zinc-500">Pilih host yang dipantau. Akun khusus tunnel (mis. <code>sqlyog</code>) tidak bisa menjalankan perintah — pilih host root/admin-nya.</p>` + hostChecklist(dashIds()),
    onSubmit: async (f) => {
      const ids = [...f.querySelectorAll("input[name=h]:checked")].map((c) => c.value);
      await api("POST", "/api/settings", { ...state.settings, dashHosts: ids });
      await loadState();
      renderDashboard($("#home"));
    },
  });
}

function loadAll(force) {
  const grid = $("#dGrid");
  if (!grid) return;
  const ids = dashIds();
  if (!ids.length) {
    grid.innerHTML = `<div class="col-span-full rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-sm text-zinc-500">Belum ada server dipilih. Klik "Pilih server".</div>`;
    return;
  }
  [...grid.children].forEach((c) => { if (!ids.includes(c.dataset.id)) c.remove(); });
  ids.forEach((id, i) => {
    let el = grid.querySelector(`[data-id="${id}"]`);
    if (!el) { el = h(`<article data-id="${id}" class="rounded-2xl border border-zinc-800 bg-zinc-900/60 p-5"></article>`); }
    if (grid.children[i] !== el) grid.insertBefore(el, grid.children[i] || null);
    paintStat(el, id, dashCache[id], true);
    api("POST", "/api/stats", { hostId: id }).then((j) => { dashCache[id] = j.stats; paintStat(el, id, j.stats, false); })
      .catch((e) => paintStat(el, id, { error: e.message }, false));
  });
}

const bar = (pct, warn = 75, bad = 90) => {
  const c = pct >= bad ? "bg-red-400" : pct >= warn ? "bg-amber-400" : "bg-emerald-400";
  return `<div class="h-1.5 overflow-hidden rounded-full bg-zinc-800"><div class="h-full ${c}" style="width:${Math.max(2, Math.min(100, pct))}%"></div></div>`;
};
const dur = (s) => { const d = Math.floor(s / 86400), hh = Math.floor((s % 86400) / 3600); return d ? `${d} hari ${hh} jam` : `${hh} jam ${Math.floor((s % 3600) / 60)} mnt`; };

function paintStat(el, id, s, loading) {
  const x = hostById(id);
  if (!x) return;
  const head = `<div class="flex items-start gap-3">
      <div class="min-w-0 flex-1"><h3 class="truncate text-base font-semibold text-white">${esc(x.name)}</h3>
        <p class="truncate font-mono text-[11px] text-zinc-500">${s && s.host ? esc(s.host) + " · " : ""}${esc(x.address)}</p></div>
      ${loading ? `<span class="text-[11px] text-zinc-500">memuat…</span>` : s && !s.error ? `<span class="text-[11px] text-zinc-600">${s.ms} ms</span>` : ""}
      <button class="term tbtn" title="Terminal">${icon("terminal", "size-3.5")}</button>
    </div>`;
  if (!s) { el.innerHTML = head + `<div class="mt-5 h-24 animate-pulse rounded-xl bg-zinc-800/40"></div>`; bind(el, id); return; }
  if (s.error) {
    el.innerHTML = head + `<p class="mt-4 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-300">${esc(s.error)}</p>`;
    bind(el, id); return;
  }
  const memPct = s.memTotal ? (100 * s.memUsed) / s.memTotal : 0;
  const diskPct = s.diskTotal ? (100 * s.diskUsed) / s.diskTotal : 0;
  const swapPct = s.swapTotal ? (100 * s.swapUsed) / s.swapTotal : 0;
  const load1 = parseFloat(s.load) || 0;
  const flags = [];
  if (s.security > 0) flags.push(`<span class="rounded-full bg-red-500/15 px-2 py-0.5 text-red-300">${s.security} update keamanan</span>`);
  else if (s.updates > 0) flags.push(`<span class="rounded-full bg-amber-500/15 px-2 py-0.5 text-amber-300">${s.updates} update</span>`);
  if (s.reboot) flags.push(`<span class="rounded-full bg-amber-500/15 px-2 py-0.5 text-amber-300">perlu restart</span>`);
  if (s.failed?.length) flags.push(`<span class="rounded-full bg-red-500/15 px-2 py-0.5 text-red-300" title="${esc(s.failed.join(", "))}">${s.failed.length} layanan gagal</span>`);
  if (!flags.length) flags.push(`<span class="rounded-full bg-emerald-500/10 px-2 py-0.5 text-emerald-300">sehat</span>`);
  el.innerHTML = head + `
    <div class="mt-4 space-y-3 text-xs">
      <div><div class="mb-1 flex justify-between text-zinc-400"><span>CPU · ${s.cpus} inti</span><span class="tabular-nums">${s.cpu.toFixed(0)}% · load ${esc(s.load)}</span></div>${bar(Math.max(s.cpu, (100 * load1) / Math.max(1, s.cpus)))}</div>
      <div><div class="mb-1 flex justify-between text-zinc-400"><span>Memori</span><span class="tabular-nums">${fmtBytes(s.memUsed)} / ${fmtBytes(s.memTotal)}</span></div>${bar(memPct, 80, 92)}</div>
      ${s.swapTotal ? `<div><div class="mb-1 flex justify-between text-zinc-400"><span>Swap</span><span class="tabular-nums">${fmtBytes(s.swapUsed)} / ${fmtBytes(s.swapTotal)}</span></div>${bar(swapPct, 60, 85)}</div>` : ""}
      <div><div class="mb-1 flex justify-between text-zinc-400"><span>Disk /</span><span class="tabular-nums">${fmtBytes(s.diskUsed)} / ${fmtBytes(s.diskTotal)}</span></div>${bar(diskPct, 80, 92)}</div>
    </div>
    <div class="mt-4 flex flex-wrap gap-1.5 text-[11px]">${flags.join("")}</div>
    <div class="mt-3 grid grid-cols-2 gap-x-3 gap-y-1 border-t border-zinc-800/80 pt-3 text-[11px] text-zinc-500">
      <span>Nyala ${dur(s.uptime)}</span><span class="truncate text-right">${s.docker ? `Docker ${s.docker[0]}/${s.docker[1]} jalan` : ""}</span>
      <span class="col-span-2 truncate" title="${esc(s.kernel)}">${esc(s.os)} · ${esc(s.kernel)}</span>
    </div>`;
  bind(el, id);
}

function bind(el, id) {
  const t = el.querySelector(".term");
  if (t) t.onclick = () => import("../terminal.js").then((m) => m.openTerminal(id));
}

// ---------------------------------------------------------------- Multi-eksekusi

let lastSel = null;

export function renderExec(root) {
  const sel = lastSel || dashIds();
  root.innerHTML = `
  <div class="mx-auto max-w-6xl px-8 py-7">
    <div><h1 class="text-xl font-semibold text-white">Jalankan di Banyak Server</h1>
      <p class="text-sm text-zinc-500">Satu perintah dijalankan bersamaan di server terpilih (tanpa terminal interaktif). Hasil tiap server tampil berdampingan.</p></div>
    <form id="exForm" class="mt-6 grid gap-5 lg:grid-cols-[1fr_340px]">
      <div>
        <div class="flex items-center gap-2"><span class="lbl !mb-0">Perintah</span>
          <select id="exSnip" class="inp ml-auto h-8 w-56 py-0 text-xs"><option value="">— ambil dari snippet —</option>${state.snippets.map((s) => `<option value="${esc(s.id)}">${esc(s.label)}</option>`).join("")}</select></div>
        <textarea name="cmd" rows="5" spellcheck="false" class="inp mt-1.5 font-mono text-[13px]" placeholder="mis. df -h / && docker ps --format '{{.Names}}: {{.Status}}'"></textarea>
        <div class="mt-3 flex items-center gap-3">
          <label class="flex items-center gap-2 text-xs text-zinc-400">Batas waktu <input name="to" type="number" min="5" max="900" value="120" class="inp h-8 w-20 py-0 text-xs"> detik</label>
          <button class="btn-primary ml-auto">${icon("play", "size-3.5")}Jalankan</button>
        </div>
      </div>
      <div class="max-h-72 overflow-y-auto rounded-xl border border-zinc-800 bg-zinc-900/40 p-3">${hostChecklist(sel, true)}</div>
    </form>
    <div id="exOut" class="mt-6 grid gap-4 xl:grid-cols-2"></div>
  </div>`;
  const f = $("#exForm");
  $("#exSnip").onchange = (e) => { const s = state.snippets.find((x) => x.id === e.target.value); if (s) f.cmd.value = s.command; };
  f.onsubmit = async (e) => {
    e.preventDefault();
    const ids = [...f.querySelectorAll("input[name=h]:checked")].map((c) => c.value);
    const cmd = f.cmd.value.trim();
    if (!cmd) return toast("Tulis perintahnya dulu");
    if (!ids.length) return toast("Pilih minimal satu server");
    lastSel = ids;
    if (!confirm(`Jalankan di ${ids.length} server?\n\n${ids.map((i) => "• " + hostById(i)?.name).join("\n")}\n\n$ ${cmd}`)) return;
    const out = $("#exOut");
    out.innerHTML = ids.map((i) => `<div class="rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-sm text-zinc-400"><b class="text-zinc-200">${esc(hostById(i)?.name)}</b> — menjalankan…</div>`).join("");
    const btn = f.querySelector("button.btn-primary");
    btn.disabled = true;
    try {
      const j = await api("POST", "/api/exec", { hostIds: ids, command: cmd, timeout: +f.to.value });
      out.innerHTML = "";
      for (const r of j.results) {
        const x = hostById(r.hostId);
        const okRun = !r.error && r.code === 0;
        const el = h(`<div class="flex min-w-0 flex-col overflow-hidden rounded-xl border ${okRun ? "border-zinc-800" : "border-red-500/40"} bg-zinc-950">
          <div class="flex items-center gap-2 border-b border-zinc-800 bg-zinc-900 px-3 py-2 text-xs">
            <span class="size-2 rounded-full ${okRun ? "bg-emerald-400" : "bg-red-400"}"></span><b class="text-zinc-100">${esc(x?.name || r.hostId)}</b>
            <span class="text-zinc-500">${r.error ? "gagal" : "kode " + r.code} · ${(r.ms / 1000).toFixed(1)} dtk${r.cut ? " · dipotong 512 KB" : ""}</span>
            <button class="cp tbtn ml-auto">${icon("copy", "size-3")}Salin</button></div>
          <pre class="max-h-96 overflow-auto whitespace-pre-wrap break-all p-3 font-mono text-xs leading-relaxed text-zinc-300">${esc(r.error ? r.error + (r.output ? "\n\n" + r.output : "") : r.output || "(tanpa keluaran)")}</pre></div>`);
        el.querySelector(".cp").onclick = () => copyText(r.output || r.error, "Keluaran");
        out.append(el);
      }
    } catch (ex) { out.innerHTML = `<p class="text-sm text-red-300">${esc(ex.message)}</p>`; }
    btn.disabled = false;
  };
}

// ---------------------------------------------------------------- impor host

export async function importHosts() {
  let items = [];
  try { items = (await api("GET", "/api/import/scan")).items; } catch (e) { return toast(e.message); }
  if (!items.length) return toast("Tidak ditemukan host di ~/.ssh/config, PuTTY, maupun koneksi SSH SQLyog", 5000);
  modal({
    title: "Impor host", wide: true, submit: "Impor yang dicentang",
    body: `<p class="mb-3 text-sm text-zinc-500">Ditemukan ${items.length} host. Yang sudah ada tidak dicentang. Sandi tidak ikut diimpor — kunci (IdentityFile) diimpor bila tanpa passphrase.</p>
      <div class="overflow-hidden rounded-xl border border-zinc-800"><table class="w-full text-sm">
      <thead class="bg-zinc-900 text-left text-xs text-zinc-500"><tr><th class="w-8 px-3 py-2"></th><th class="px-2 font-medium">Nama</th><th class="px-2 font-medium">Alamat</th><th class="px-2 font-medium">Sumber</th></tr></thead>
      <tbody class="divide-y divide-zinc-800/80">${items.map((it, i) => `<tr class="${it.exists ? "text-zinc-500" : "text-zinc-200"}">
        <td class="px-3 py-1.5"><input type="checkbox" name="i" value="${i}" class="accent-emerald-500" ${it.exists ? "" : "checked"}></td>
        <td class="px-2">${esc(it.name)}${it.exists ? ` <span class="text-[10px]">(sudah ada)</span>` : ""}</td>
        <td class="px-2 font-mono text-xs">${esc(it.user || "?")}@${esc(it.address)}:${it.port}${it.keyPath ? ` <span title="${esc(it.keyPath)}">🔑</span>` : ""}</td>
        <td class="px-2 text-xs text-zinc-500">${esc(it.src)}</td></tr>`).join("")}</tbody></table></div>`,
    onSubmit: async (f) => {
      const pick = [...f.querySelectorAll("input[name=i]:checked")].map((c) => items[+c.value]);
      if (!pick.length) throw new Error("Belum ada yang dicentang");
      const j = await api("POST", "/api/import/hosts", { items: pick });
      await loadState();
      toast(`${j.count} host diimpor${j.keyNotes?.length ? " · kunci dilewati: " + j.keyNotes.join("; ") : ""}`, 6000);
    },
  });
}

// ---------------------------------------------------------------- cadangan

export function exportBackup() {
  modal({
    title: "Buat cadangan terenkripsi",
    body: `<p class="mb-4 text-sm text-zinc-400">Semua host, kunci privat, sandi, forward, snippet & setelan dikunci dengan sandi di bawah (AES-256 + scrypt). Berkas bisa dipulihkan di laptop lain. <b class="text-amber-300">Sandi tidak bisa dipulihkan bila lupa.</b></p>` +
      field("Sandi cadangan", `<input name="p1" type="password" class="inp" minlength="8" required autocomplete="new-password">`, "Minimal 8 karakter.") +
      field("Ulangi sandi", `<input name="p2" type="password" class="inp" required autocomplete="new-password">`, "", "mt-4"),
    submit: "Buat cadangan",
    onSubmit: async (f) => {
      if (f.p1.value !== f.p2.value) throw new Error("Sandi tidak sama");
      const j = await api("POST", "/api/backup/export", { password: f.p1.value });
      toast("Cadangan disimpan: " + j.path, 8000);
    },
  });
}

export function importBackup() {
  modal({
    title: "Pulihkan dari cadangan",
    body: field("Berkas cadangan (.dbtbak)", `<input name="file" type="file" accept=".dbtbak,.json" class="block w-full text-sm text-zinc-300 file:mr-3 file:rounded-md file:border-0 file:bg-zinc-800 file:px-3 file:py-1.5 file:text-zinc-200" required>`) +
      field("Sandi cadangan", `<input name="pw" type="password" class="inp" required>`, "", "mt-4") +
      `<div class="mt-4 space-y-2 text-sm text-zinc-300">
        <label class="flex items-start gap-2"><input type="radio" name="mode" value="merge" checked class="mt-1 accent-emerald-500"><span><b>Gabungkan</b> — tambahkan yang belum ada, data sekarang tetap.</span></label>
        <label class="flex items-start gap-2"><input type="radio" name="mode" value="replace" class="mt-1 accent-red-500"><span><b>Ganti semua</b> — data sekarang diganti isi cadangan (salinan data lama disimpan otomatis). PIN tidak berubah.</span></label></div>`,
    submit: "Pulihkan",
    onSubmit: async (f) => {
      const file = f.file.files[0];
      if (!file) throw new Error("Pilih berkasnya");
      const mode = f.querySelector("input[name=mode]:checked").value;
      if (mode === "replace" && !confirm("Ganti SEMUA data dengan isi cadangan? Forward yang jalan akan dimatikan & dinyalakan ulang.")) return true;
      const fd = new FormData();
      fd.append("file", file); fd.append("password", f.pw.value); fd.append("mode", mode);
      const r = await fetch("/api/backup/import", { method: "POST", headers: { "X-Token": TOKEN }, body: fd });
      const j = await r.json().catch(() => ({}));
      if (!r.ok || !j.ok) throw new Error(j.error || "gagal");
      await loadState();
      toast(j.message, 9000);
    },
  });
}
