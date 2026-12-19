// Tab SFTP dua panel. Sumber tiap panel: "local" (laptop) atau ID host.
import { $, $$, api, state, h, esc, icon, toast, modal, field, fmtBytes, fmtTime, hostById, TOKEN, shellHosts } from "./core.js";
import { addTab, closeTab, setTitle } from "./tabs.js";

let seq = 0;
const srcName = (src) => src === "local" ? "Laptop ini" : hostById(src)?.name || "?";

export function openSftp(left = "local", right) {
  right = right || shellHosts()[0]?.id || "local";
  const id = "s" + ++seq;
  const el = h(`<div class="flex h-full flex-col bg-zinc-950">
    <div class="panes grid min-h-0 flex-1 grid-cols-2 gap-1.5 p-1.5"></div>
    <div class="xfers shrink-0 border-t border-zinc-800 bg-zinc-950"></div>
  </div>`);
  const tab = { id, el, panes: [], timer: null };
  tab.panes = [makePane(tab, left, 0), makePane(tab, right, 1)];
  tab.panes.forEach((p) => $(".panes", el).append(p.el));
  addTab({
    id, el, title: "SFTP", icon: "folder",
    onShow: () => {},
    onClose: () => clearInterval(tab.timer),
  });
  tab.panes.forEach((p) => p.load());
  updateTitle(tab);
  pollTransfers(tab);
  return tab;
}

function updateTitle(tab) {
  setTitle(tab.id, `SFTP · ${srcName(tab.panes[0].src)} ⇄ ${srcName(tab.panes[1].src)}`);
}

function makePane(tab, src, idx) {
  const el = h(`<div class="flex min-h-0 min-w-0 flex-col overflow-hidden rounded-lg border border-zinc-800 bg-zinc-900/40">
    <div class="flex items-center gap-2 border-b border-zinc-800 bg-zinc-900 px-2 py-1.5">
      <select class="srcSel inp h-8 w-44 py-0 text-xs"></select>
      <button class="tbtn" data-a="up" title="Folder induk (Backspace)">${icon("up", "size-3.5")}</button>
      <button class="tbtn" data-a="home" title="Folder rumah">${icon("home", "size-3.5")}</button>
      <form class="pathForm min-w-0 flex-1"><input class="path h-8 w-full rounded-md border border-zinc-800 bg-zinc-950 px-2 font-mono text-xs text-zinc-200 outline-none focus:border-emerald-500/60"></form>
      <button class="tbtn" data-a="refresh" title="Muat ulang (F5)">${icon("refresh", "size-3.5")}</button>
    </div>
    <div class="flex items-center gap-1 border-b border-zinc-800/80 px-2 py-1 text-xs">
      <button class="tbtn" data-a="mkdir">${icon("plus", "size-3.5")}Folder</button>
      <button class="tbtn upl" data-a="upload">${icon("upload", "size-3.5")}Unggah</button>
      <button class="tbtn" data-a="copy" title="Salin pilihan ke panel sebelah (F5)">${icon(idx === 0 ? "arrowR" : "arrowL", "size-3.5")}Salin ke ${idx === 0 ? "kanan" : "kiri"}</button>
      <button class="tbtn" data-a="rename" title="Ubah nama (F2)">${icon("edit", "size-3.5")}</button>
      <button class="tbtn" data-a="delete" title="Hapus (Delete)">${icon("trash", "size-3.5")}</button>
      <label class="ml-auto flex items-center gap-1.5 text-zinc-500"><input type="checkbox" class="hid accent-emerald-500">tersembunyi</label>
      <input type="file" class="fileIn hidden" multiple>
    </div>
    <div class="list relative min-h-0 flex-1 overflow-auto outline-none" tabindex="0"></div>
    <div class="foot border-t border-zinc-800/80 px-3 py-1 text-[11px] text-zinc-500"></div>
  </div>`);
  const p = { tab, el, src, idx, path: "", entries: [], sel: new Set(), last: null, showHidden: false };
  p.other = () => tab.panes[1 - idx];

  const sel = $(".srcSel", el);
  sel.innerHTML = `<option value="local">💻 Laptop ini</option>` + state.hosts.filter((x) => !x.tunnelOnly || x.id === src).map((x) => `<option value="${esc(x.id)}">${esc(x.name)}</option>`).join("");
  sel.value = src;
  sel.onchange = () => { p.src = sel.value; p.path = ""; p.sel.clear(); p.load(); updateTitle(tab); };

  const a = (n) => $(`[data-a="${n}"]`, el);
  a("up").onclick = () => p.go(p.parent);
  a("home").onclick = () => p.go("");
  a("refresh").onclick = () => p.load();
  a("mkdir").onclick = () => mkdir(p);
  a("upload").onclick = () => $(".fileIn", el).click();
  a("copy").onclick = () => copySel(p);
  a("rename").onclick = () => rename(p);
  a("delete").onclick = () => del(p);
  $(".hid", el).onchange = (e) => { p.showHidden = e.target.checked; draw(p); };
  $(".fileIn", el).onchange = (e) => { uploadFiles(p, [...e.target.files]); e.target.value = ""; };
  $(".pathForm", el).onsubmit = (e) => { e.preventDefault(); p.go($(".path", el).value.trim()); };

  const list = $(".list", el);
  list.addEventListener("keydown", (e) => {
    if (e.key === "Backspace") { e.preventDefault(); p.go(p.parent); }
    else if (e.key === "Delete") del(p);
    else if (e.key === "F2") rename(p);
    else if (e.key === "F5") { e.preventDefault(); p.sel.size ? copySel(p) : p.load(); }
    else if (e.ctrlKey && e.key.toLowerCase() === "a") { e.preventDefault(); visible(p).forEach((x) => p.sel.add(x.name)); draw(p); }
    else if (e.key === "Enter" && p.sel.size === 1) open(p, p.entries.find((x) => p.sel.has(x.name)));
  });
  // seret dari panel sebelah / dari Windows Explorer
  list.addEventListener("dragover", (e) => { e.preventDefault(); list.classList.add("ring-2", "ring-inset", "ring-emerald-500/50"); });
  list.addEventListener("dragleave", () => list.classList.remove("ring-2", "ring-inset", "ring-emerald-500/50"));
  list.addEventListener("drop", (e) => {
    e.preventDefault();
    list.classList.remove("ring-2", "ring-inset", "ring-emerald-500/50");
    const intern = e.dataTransfer.getData("application/x-dbtunnel");
    if (intern) {
      const d = JSON.parse(intern);
      if (d.tab === tab.id && d.idx !== idx) copySel(p.other());
      return;
    }
    if (e.dataTransfer.files.length) uploadFiles(p, [...e.dataTransfer.files]);
  });

  p.go = (path) => { p.path = path; p.sel.clear(); p.load(); };
  p.load = async () => {
    list.innerHTML = `<div class="p-6 text-center text-xs text-zinc-500">Memuat…</div>`;
    $(".upl", el).classList.toggle("hidden", p.src === "local");
    try {
      const j = await api("GET", `/api/fs/ls?src=${encodeURIComponent(p.src)}&path=${encodeURIComponent(p.path)}`);
      p.path = j.path; p.parent = j.parent; p.sep = j.sep; p.entries = j.entries;
      $(".path", el).value = p.path;
      [...p.sel].forEach((n) => { if (!p.entries.some((x) => x.name === n)) p.sel.delete(n); });
      draw(p);
    } catch (e) {
      list.innerHTML = `<div class="m-4 rounded-lg border border-red-500/30 bg-red-500/10 p-3 text-xs text-red-300">${esc(e.message)}</div>`;
    }
  };
  return p;
}

const visible = (p) => p.entries.filter((x) => p.showHidden || !x.name.startsWith("."));
const join = (p, name) => p.path === "/" && p.sep === "\\" ? name : (p.path.endsWith(p.sep) ? p.path + name : p.path + p.sep + name);
const selPaths = (p) => [...p.sel].map((n) => join(p, n));

function draw(p) {
  const list = $(".list", p.el);
  const rows = visible(p);
  list.innerHTML = `<table class="w-full text-xs">
    <thead class="sticky top-0 z-[1] bg-zinc-900 text-left text-[11px] text-zinc-500"><tr>
      <th class="px-3 py-1.5 font-medium">Nama</th><th class="w-20 px-2 font-medium text-right">Ukuran</th>
      <th class="w-36 px-2 font-medium">Diubah</th><th class="w-24 px-2 font-medium">Izin</th></tr></thead>
    <tbody></tbody></table>`;
  const tb = $("tbody", list);
  if (p.path !== p.parent) {
    const up = h(`<tr class="cursor-pointer text-zinc-400 hover:bg-zinc-800/60"><td class="px-3 py-1" colspan="4"><span class="inline-flex items-center gap-2">${icon("up", "size-3.5")}..</span></td></tr>`);
    up.ondblclick = () => p.go(p.parent);
    tb.append(up);
  }
  rows.forEach((x, i) => {
    const on = p.sel.has(x.name);
    const tr = h(`<tr draggable="true" class="cursor-default select-none ${on ? "bg-emerald-500/15 text-white" : "text-zinc-300 hover:bg-zinc-800/60"}">
      <td class="max-w-0 truncate px-3 py-1"><span class="inline-flex items-center gap-2">${icon(x.dir ? "folder" : "file", "size-3.5 " + (x.dir ? "text-sky-400" : "text-zinc-500"))}<span class="truncate">${esc(x.name)}</span>${x.link ? `<span class="text-[10px] text-violet-400">↪</span>` : ""}</span></td>
      <td class="px-2 text-right tabular-nums text-zinc-500">${x.dir ? "" : fmtBytes(x.size)}</td>
      <td class="px-2 text-zinc-500">${fmtTime(x.mtime)}</td>
      <td class="px-2 font-mono text-zinc-500">${p.src === "local" ? "" : esc(x.mode)}</td></tr>`);
    tr.onclick = (e) => {
      if (e.shiftKey && p.last != null) {
        const a = Math.min(p.last, i), b = Math.max(p.last, i);
        if (!e.ctrlKey) p.sel.clear();
        rows.slice(a, b + 1).forEach((r) => p.sel.add(r.name));
      } else if (e.ctrlKey) { on ? p.sel.delete(x.name) : p.sel.add(x.name); p.last = i; }
      else { p.sel.clear(); p.sel.add(x.name); p.last = i; }
      draw(p); $(".list", p.el).focus();
    };
    tr.ondblclick = () => open(p, x);
    tr.oncontextmenu = (e) => { e.preventDefault(); if (!p.sel.has(x.name)) { p.sel.clear(); p.sel.add(x.name); draw(p); } ctx(e, p, x); };
    tr.ondragstart = (e) => {
      if (!p.sel.has(x.name)) { p.sel.clear(); p.sel.add(x.name); draw(p); }
      e.dataTransfer.setData("application/x-dbtunnel", JSON.stringify({ tab: p.tab.id, idx: p.idx }));
      e.dataTransfer.effectAllowed = "copy";
    };
    tb.append(tr);
  });
  if (!rows.length) tb.append(h(`<tr><td colspan="4" class="px-3 py-8 text-center text-zinc-600">Folder kosong — seret berkas ke sini untuk mengunggah</td></tr>`));
  const n = rows.length, s = p.sel.size;
  const size = rows.filter((x) => p.sel.has(x.name) && !x.dir).reduce((t, x) => t + x.size, 0);
  $(".foot", p.el).textContent = `${srcName(p.src)} · ${n} item${s ? ` · ${s} dipilih${size ? " (" + fmtBytes(size) + ")" : ""}` : ""}`;
}

function open(p, x) {
  if (!x) return;
  if (x.dir) return p.go(join(p, x.name));
  if (x.size <= 2 * 1024 * 1024) return edit(p, x);
  download(p, x);
}

function download(p, x) {
  if (p.src === "local") return toast("Berkas sudah ada di laptop");
  const a = document.createElement("a");
  a.href = `/api/fs/download?src=${encodeURIComponent(p.src)}&path=${encodeURIComponent(join(p, x.name))}&t=${TOKEN}`;
  a.download = x.name;
  document.body.append(a); a.click(); a.remove();
}

function ctx(e, p, x) {
  document.querySelector("#ctxmenu")?.remove();
  const m = h(`<div id="ctxmenu" class="fixed z-[65] w-52 overflow-hidden rounded-lg border border-zinc-700 bg-zinc-900 py-1 text-xs shadow-xl" style="top:${e.clientY}px;left:${e.clientX}px"></div>`);
  const item = (label, ic, fn, danger) => {
    const b = h(`<button class="flex w-full items-center gap-2 px-3 py-1.5 text-left ${danger ? "text-red-300 hover:bg-red-500/10" : "text-zinc-300 hover:bg-zinc-800"}">${icon(ic, "size-3.5")}${label}</button>`);
    b.onclick = () => { m.remove(); fn(); };
    m.append(b);
  };
  if (x.dir) item("Buka", "folder", () => open(p, x));
  else item("Edit sebagai teks", "edit", () => edit(p, x));
  item(`Salin ke panel ${p.idx === 0 ? "kanan" : "kiri"}`, p.idx === 0 ? "arrowR" : "arrowL", () => copySel(p));
  if (!x.dir && p.src !== "local") item("Unduh ke folder Unduhan", "download", () => download(p, x));
  item("Ubah nama", "edit", () => rename(p));
  if (p.src !== "local") item("Ubah izin (chmod)", "lock", () => chmod(p, x));
  item("Salin path", "copy", () => navigator.clipboard.writeText(join(p, x.name)).then(() => toast("Path disalin")));
  item("Hapus", "trash", () => del(p), true);
  document.body.append(m);
  const r = m.getBoundingClientRect();
  if (r.bottom > innerHeight) m.style.top = innerHeight - r.height - 8 + "px";
  if (r.right > innerWidth) m.style.left = innerWidth - r.width - 8 + "px";
  setTimeout(() => document.addEventListener("click", () => m.remove(), { once: true }), 0);
}

async function mkdir(p) {
  const name = prompt("Nama folder baru:");
  if (!name) return;
  try { await api("POST", "/api/fs/mkdir", { src: p.src, path: join(p, name) }); p.load(); } catch (e) { toast(e.message); }
}

async function rename(p) {
  if (p.sel.size !== 1) return toast("Pilih satu item");
  const old = [...p.sel][0];
  const name = prompt("Nama baru:", old);
  if (!name || name === old) return;
  try { await api("POST", "/api/fs/rename", { src: p.src, from: join(p, old), to: join(p, name) }); p.sel.clear(); p.load(); } catch (e) { toast(e.message, 4000); }
}

async function del(p) {
  if (!p.sel.size) return toast("Belum ada yang dipilih");
  const items = p.entries.filter((x) => p.sel.has(x.name));
  const dirs = items.filter((x) => x.dir && !x.link);
  const where = srcName(p.src);
  let recursive = false;
  if (dirs.length) {
    const ans = prompt(`Hapus ${items.length} item di ${where}, termasuk folder "${dirs[0].name}"${dirs.length > 1 ? ` dan ${dirs.length - 1} folder lain` : ""} BESERTA SELURUH ISINYA?\n\nKetik HAPUS untuk melanjutkan.`);
    if (ans !== "HAPUS") return;
    recursive = true;
  } else if (!confirm(`Hapus ${items.length} berkas di ${where}?\n${items.slice(0, 8).map((x) => "• " + x.name).join("\n")}`)) return;
  try { await api("POST", "/api/fs/delete", { src: p.src, paths: selPaths(p), recursive }); toast("Dihapus"); p.sel.clear(); p.load(); }
  catch (e) { toast(e.message, 5000); }
}

async function chmod(p, x) {
  const mode = prompt(`Izin baru untuk ${x.name} (oktal, mis. 644 / 755):`, x.perm || "");
  if (!mode) return;
  try { await api("POST", "/api/fs/chmod", { src: p.src, path: join(p, x.name), mode }); p.load(); } catch (e) { toast(e.message); }
}

async function copySel(p) {
  if (!p.sel.size) return toast("Pilih berkas/folder dulu");
  const o = p.other();
  const names = [...p.sel];
  const clash = names.filter((n) => o.entries.some((x) => x.name === n));
  if (clash.length && !confirm(`${clash.length} item sudah ada di tujuan (${clash.slice(0, 3).join(", ")}${clash.length > 3 ? "…" : ""}) dan akan DITIMPA. Lanjutkan?`)) return;
  try {
    await api("POST", "/api/fs/copy", { from: p.src, paths: selPaths(p), to: o.src, toDir: o.path });
    toast(`Menyalin ${names.length} item ke ${srcName(o.src)}…`);
    pollTransfers(p.tab, true);
  } catch (e) { toast(e.message, 5000); }
}

async function uploadFiles(p, files) {
  if (!files.length) return;
  if (p.src === "local") return toast("Seret ke panel server untuk mengunggah");
  const clash = files.filter((f) => p.entries.some((x) => x.name === f.name));
  if (clash.length && !confirm(`${clash.length} berkas sudah ada dan akan ditimpa. Lanjutkan?`)) return;
  const fd = new FormData();
  files.forEach((f) => fd.append("file", f, f.name));
  const total = files.reduce((t, f) => t + f.size, 0);
  toast(`Mengunggah ${files.length} berkas (${fmtBytes(total)})…`, 60000);
  try {
    const r = await fetch(`/api/fs/upload?src=${encodeURIComponent(p.src)}&dir=${encodeURIComponent(p.path)}`, { method: "POST", headers: { "X-Token": TOKEN }, body: fd });
    const j = await r.json();
    if (!r.ok || !j.ok) throw new Error(j.error || "gagal");
    toast(`${j.count} berkas terunggah`);
    p.load();
  } catch (e) { toast("Unggah gagal: " + e.message, 5000); }
}

async function edit(p, x) {
  let content;
  try { content = (await api("GET", `/api/fs/read?src=${encodeURIComponent(p.src)}&path=${encodeURIComponent(join(p, x.name))}`)).content; }
  catch (e) { toast(e.message, 4000); if (/biner|2 MB/.test(e.message)) download(p, x); return; }
  const path = join(p, x.name);
  const m = modal({
    title: `${x.name} — ${srcName(p.src)}`, wide: true, submit: "Simpan (Ctrl+S)",
    body: `<p class="mb-2 truncate font-mono text-[11px] text-zinc-500">${esc(path)}</p>
      <textarea name="c" spellcheck="false" class="h-[58vh] w-full resize-none rounded-lg border border-zinc-800 bg-zinc-950 p-3 font-mono text-[13px] leading-relaxed text-zinc-100 outline-none focus:border-emerald-500/60">${esc(content)}</textarea>`,
    onSubmit: async (f) => {
      await api("POST", "/api/fs/write", { src: p.src, path, content: f.c.value });
      toast("Tersimpan"); p.load();
    },
  });
  const ta = m.querySelector("textarea");
  ta.addEventListener("keydown", (e) => {
    if (e.ctrlKey && e.key.toLowerCase() === "s") { e.preventDefault(); m.querySelector("form").requestSubmit(); }
    if (e.key === "Tab") { e.preventDefault(); ta.setRangeText("\t", ta.selectionStart, ta.selectionEnd, "end"); }
  });
}

// ---------------------------------------------------------------- transfer

async function pollTransfers(tab, force) {
  const draw = async () => {
    let list = [];
    try { list = (await api("GET", "/api/transfers")).transfers; } catch { return; }
    const box = $(".xfers", tab.el);
    if (!box) return;
    const running = list.some((t) => t.state === "running");
    if (!list.length) { box.innerHTML = ""; return; }
    box.innerHTML = `<div class="flex items-center gap-3 px-3 py-1.5 text-[11px] text-zinc-500"><span class="font-semibold uppercase tracking-wider">Transfer</span>
      <button class="clr ml-auto hover:text-zinc-300">Bersihkan yang selesai</button></div>
      <div class="max-h-36 space-y-1 overflow-y-auto px-3 pb-2"></div>`;
    const wrap = box.lastElementChild;
    for (const t of [...list].reverse()) {
      const pct = t.total ? Math.min(100, Math.round((t.done / t.total) * 100)) : t.state === "done" ? 100 : 0;
      const color = { running: "bg-emerald-500", done: "bg-emerald-500/40", error: "bg-red-500", canceled: "bg-zinc-600" }[t.state];
      const r = h(`<div class="flex items-center gap-3 text-xs">
        <span class="w-56 truncate text-zinc-300" title="${esc(t.label)}">${esc(t.label)}</span>
        <span class="w-40 truncate text-zinc-500">${esc(srcName(t.from))} → ${esc(srcName(t.to))}</span>
        <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-zinc-800"><div class="h-full ${color}" style="width:${pct}%"></div></div>
        <span class="w-40 text-right tabular-nums text-zinc-500">${t.state === "error" ? `<span class="text-red-300" title="${esc(t.error)}">gagal: ${esc(t.error.slice(0, 40))}</span>` : t.state === "canceled" ? "dibatalkan" : `${fmtBytes(t.done)} / ${fmtBytes(t.total)}`}</span>
        ${t.state === "running" ? `<button class="cx text-zinc-500 hover:text-red-300" title="Batalkan">${icon("x", "size-3.5")}</button>` : `<span class="w-3.5">${t.state === "done" ? icon("check", "size-3.5 text-emerald-400") : ""}</span>`}
      </div>`);
      const cx = r.querySelector(".cx");
      if (cx) cx.onclick = () => api("POST", `/api/transfers/${t.id}/cancel`);
      wrap.append(r);
      if (t.state !== "running" && !tab.seen?.has(t.id)) {
        (tab.seen ||= new Set()).add(t.id);
        if (t.state === "done") tab.panes.forEach((p) => { if (p.src === t.to) p.load(); });
      }
    }
    box.querySelector(".clr").onclick = async () => { await api("POST", "/api/transfers/clear"); draw(); };
    if (!running && tab.timer) { clearInterval(tab.timer); tab.timer = null; }
  };
  if (force && !tab.timer) tab.timer = setInterval(draw, 700);
  draw();
}
