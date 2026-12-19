import { $, api, state, loadState, h, esc, icon, toast, modal, field, options, hostById, hostUser, since, copyText, on, emit } from "../core.js";

const openGuide = new Set();
const busy = new Set();

const TYPES = {
  local: { label: "Lokal", desc: "Port di laptop → layanan di server (mis. MariaDB untuk SQLyog)." },
  remote: { label: "Remote", desc: "Port di server → layanan di laptop (mis. pamerkan web lokal ke server)." },
  dynamic: { label: "Dinamis (SOCKS5)", desc: "Proxy SOCKS5 di laptop — semua koneksi aplikasi lewat server." },
};

const ST = {
  on: { text: "Aktif", badge: "bg-emerald-500/15 text-emerald-300", dot: "bg-emerald-400", bar: "bg-emerald-500" },
  connecting: { text: "Menyambung…", badge: "bg-amber-500/15 text-amber-300", dot: "bg-amber-400 animate-pulse", bar: "bg-amber-400" },
  error: { text: "Gangguan", badge: "bg-red-500/15 text-red-300", dot: "bg-red-400", bar: "bg-red-400" },
  off: { text: "Mati", badge: "bg-zinc-800 text-zinc-400", dot: "bg-zinc-500", bar: "bg-zinc-700" },
};

export function renderForwards(root) {
  root.innerHTML = `
  <div class="mx-auto max-w-6xl px-8 py-7">
    <div class="flex flex-wrap items-center gap-3">
      <div><h1 class="text-xl font-semibold text-white">Port Forwarding</h1>
        <p class="text-sm text-zinc-500">Nyalakan sakelar, lalu sambungkan aplikasi (SQLyog, browser…) ke port lokalnya.</p></div>
      <button id="btnNewFwd" class="btn-primary ml-auto">${icon("plus")}Forward baru</button>
    </div>
    <div id="fwdSummary" class="mt-4 flex flex-wrap gap-x-6 text-sm text-zinc-400"></div>
    <div id="fwdList" class="mt-4 grid items-start gap-4 lg:grid-cols-2"></div>
  </div>`;
  $("#btnNewFwd").onclick = () => fwdForm();
  draw();
}

window.newForwardFor = (hostId) => fwdForm({ hostId });

function draw() {
  const list = $("#fwdList");
  if (!list) return;
  const fw = state.forwards;
  const act = fw.filter((f) => (state.status[f.id]?.state || "off") !== "off").length;
  const conns = fw.reduce((n, f) => n + (state.status[f.id]?.conns || 0), 0);
  $("#fwdSummary").innerHTML = fw.length ? `<span><b class="text-zinc-200">${fw.length}</b> forward</span><span><b class="text-emerald-300">${act}</b> aktif</span><span><b class="text-zinc-200">${conns}</b> koneksi berjalan</span>` : "";
  if (!fw.length) {
    list.innerHTML = `<div class="col-span-full rounded-2xl border border-dashed border-zinc-800 p-12 text-center text-sm text-zinc-500">Belum ada port forward.</div>`;
    return;
  }
  const keep = new Set(fw.map((f) => f.id));
  [...list.children].forEach((c) => { if (!keep.has(c.dataset.id)) c.remove(); });
  [...fw].sort((a, b) => (a.bindPort || 0) - (b.bindPort || 0)).forEach((f, i) => {
    let el = list.querySelector(`[data-id="${f.id}"]`);
    if (!el) { el = h(`<article data-id="${f.id}"></article>`); }
    if (list.children[i] !== el) list.insertBefore(el, list.children[i] || null);
    fill(el, f);
  });
}

function endpoint(f) {
  if (f.type === "local") return { left: "127.0.0.1:", right: f.bindPort, caption: "Aplikasi → host : port" };
  if (f.type === "dynamic") return { left: "SOCKS5 127.0.0.1:", right: f.bindPort, caption: "Proxy di laptop" };
  return { left: `server ${f.bindHost}:`, right: f.bindPort, caption: `Di server → laptop ${f.targetHost}:${f.targetPort}` };
}

function fill(el, f) {
  const s = state.status[f.id] || { state: "off" };
  const st = ST[s.state] || ST.off;
  const running = s.state !== "off";
  const host = hostById(f.hostId);
  const ep = endpoint(f);
  el.className = `relative overflow-hidden rounded-2xl border ${s.state === "on" ? "border-emerald-500/40" : "border-zinc-800"} bg-zinc-900/60 p-5`;
  el.innerHTML = `
    <div class="absolute inset-y-0 left-0 w-1 ${st.bar}"></div>
    <div class="flex items-start gap-4">
      <div class="min-w-0 flex-1">
        <div class="flex items-center gap-2">
          <h3 class="truncate text-base font-semibold text-white">${esc(f.label)}</h3>
          <span class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-semibold ${st.badge}"><span class="size-1.5 rounded-full ${st.dot}"></span>${busy.has(f.id) ? "…" : st.text}</span>
          <span class="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] uppercase tracking-wide text-zinc-400">${TYPES[f.type]?.label || f.type}</span>
        </div>
        <p class="mt-0.5 truncate font-mono text-xs text-zinc-500">${host ? `${esc(hostUser(host))}@${esc(host.address)}:${host.port}` : "host hilang"}</p>
      </div>
      <button class="toggle relative h-7 w-12 shrink-0 rounded-full transition-colors ${running ? "bg-emerald-500" : "bg-zinc-700"}" role="switch" aria-checked="${running}" ${busy.has(f.id) ? "disabled" : ""} title="${running ? "Matikan" : "Nyalakan"}">
        <span class="absolute top-1 left-1 size-5 rounded-full bg-white shadow transition-transform ${running ? "translate-x-5" : ""}"></span></button>
    </div>
    <div class="mt-4 flex items-end justify-between gap-3 rounded-xl border border-zinc-800 bg-zinc-950/70 px-4 py-3">
      <div class="min-w-0"><div class="text-[11px] uppercase tracking-wider text-zinc-500">${esc(ep.caption)}</div>
        <div class="mt-0.5 truncate font-mono text-2xl font-semibold tracking-tight ${s.state === "on" ? "text-white" : "text-zinc-500"}"><span class="text-zinc-500">${esc(ep.left)}</span>${ep.right}</div></div>
      <button class="copy shrink-0 rounded-md border border-zinc-700 px-2.5 py-1 text-xs text-zinc-300 hover:border-emerald-500/60 hover:text-emerald-300">Salin port</button>
    </div>
    <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-zinc-500">
      ${s.state === "on" ? `${s.info ? `<span class="${s.info.startsWith("⚠") ? "text-amber-300" : "text-emerald-300"}">${esc(s.info)}</span>` : ""}<span>tersambung ${since(s.since)}</span><span>${s.conns} koneksi aktif · ${s.total} total</span>` : f.autoStart ? "<span>auto-aktif saat aplikasi dibuka</span>" : ""}
    </div>
    ${s.error ? `<p class="mt-3 rounded-lg border px-3 py-2 text-xs leading-relaxed ${s.state === "off" ? "border-red-500/30 bg-red-500/10 text-red-300" : "border-amber-500/30 bg-amber-500/10 text-amber-200"}">${esc(s.error)}</p>` : ""}
    <div class="mt-4 flex gap-2 border-t border-zinc-800/80 pt-3">
      ${f.type === "local" ? `<button class="guide inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2.5 py-1 text-xs font-medium text-emerald-300 hover:bg-emerald-500/10">${icon("arrowR", "size-3.5 transition-transform " + (openGuide.has(f.id) ? "rotate-90" : ""))}Isian SQLyog</button>` : ""}
${f.type === "local" ? `<button class="yog inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2.5 py-1 text-xs text-zinc-300 hover:bg-zinc-800 hover:text-white" title="Tambahkan koneksi 127.0.0.1:${f.bindPort} ke SQLyog lalu buka SQLyog">${icon("play", "size-3")}Buka di SQLyog</button>` : ""}
      <button class="edit shrink-0 rounded-md px-2.5 py-1 text-xs text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100">Edit</button>
      <button class="del shrink-0 rounded-md px-2.5 py-1 text-xs text-zinc-500 hover:bg-red-500/10 hover:text-red-300">Hapus</button>
      <span class="ml-auto min-w-0 self-center truncate font-mono text-[11px] text-zinc-600">${f.type === "local" ? `→ ${esc(f.targetHost)}:${f.targetPort} di server` : f.type === "remote" ? `← laptop ${esc(f.targetHost)}:${f.targetPort}` : "SOCKS5"}</span>
    </div>
    ${openGuide.has(f.id) ? guidePanel(f, s, host) : ""}`;
  $(".toggle", el).onclick = () => toggle(f);
  $(".copy", el).onclick = () => copyText(String(f.bindPort), `Port ${f.bindPort}`);
  $(".edit", el).onclick = () => fwdForm(f);
  const yog = $(".yog", el);
  if (yog) yog.onclick = () => openSqlyog(f);
  $(".del", el).onclick = async () => {
    if (!confirm(`Hapus port forward "${f.label}"?`)) return;
    await api("DELETE", `/api/forwards/${f.id}`);
    await loadState(); draw(); toast("Dihapus");
  };
  const g = $(".guide", el);
  if (g) g.onclick = () => { openGuide.has(f.id) ? openGuide.delete(f.id) : openGuide.add(f.id); fill(el, f); };
  el.querySelectorAll("[data-copy]").forEach((b) => (b.onclick = () => copyText(b.dataset.copy, `"${b.dataset.copy}"`)));
}

function guidePanel(f, s, host) {
  const cp = (v) => `<button type="button" data-copy="${esc(v)}" class="rounded border border-zinc-700 px-1.5 py-0.5 text-[10px] text-zinc-400 hover:border-emerald-500/60 hover:text-emerald-300">salin</button>`;
  const rows = [
    ["MySQL Host Address", `<span class="font-mono text-white">127.0.0.1</span>`, cp("127.0.0.1")],
    ["Username", f.note ? `<span class="font-mono text-white">${esc(f.note)}</span>` : `<span class="text-zinc-400">user MariaDB server (mis. <span class="font-mono">root</span>)</span>`, f.note ? cp(f.note) : ""],
    ["Password", `<span class="text-zinc-400">password MariaDB user tersebut</span>`, ""],
    ["Port", `<span class="font-mono text-white">${f.bindPort}</span>`, cp(String(f.bindPort))],
    ["Database(s)", `<span class="text-zinc-400">boleh dikosongkan</span>`, ""],
    ["Tab <b>SSH</b>", `<span class="font-semibold text-amber-300">jangan dicentang</span>`, ""],
  ];
  return `<div class="mt-3">
    <div class="overflow-hidden rounded-xl border border-zinc-800">
      <div class="bg-zinc-950/80 px-4 py-2 text-xs font-semibold text-zinc-300">Isian di SQLyog untuk ${esc(f.label)}</div>
      <table class="w-full text-sm"><tbody class="divide-y divide-zinc-800/80">${rows.map(([k, v, c]) => `<tr><td class="w-40 bg-zinc-950/40 px-4 py-2 text-xs text-zinc-500">${k}</td><td class="px-4 py-2">${v}</td><td class="w-14 px-3 py-2 text-right">${c}</td></tr>`).join("")}</tbody></table>
    </div>
    <div class="mt-3 rounded-xl border border-zinc-800 bg-zinc-950/60 px-4 py-3 font-mono text-[11px] text-zinc-400">SQLyog ──► <span class="text-emerald-300">127.0.0.1:${f.bindPort}</span> <span class="text-zinc-600">(laptop)</span> ══SSH══► ${esc(host?.address || "?")} ──► MariaDB <span class="text-zinc-300">:${f.targetPort}</span></div>
    <p class="mt-2 text-xs text-zinc-500">${s.state === "on" ? `Sakelar sudah <b class="text-emerald-300">Aktif</b> — SQLyog bisa langsung tersambung.` : `<b class="text-amber-300">Sakelar masih mati.</b> Nyalakan dulu sampai Aktif, baru Connect di SQLyog.`}</p>
  </div>`;
}

async function toggle(f) {
  const s = state.status[f.id];
  const running = s && s.state !== "off";
  busy.add(f.id); draw();
  try { await api("POST", `/api/forwards/${f.id}/${running ? "stop" : "start"}`); }
  catch (e) { toast(e.message, 5000); }
  finally {
    busy.delete(f.id);
    const j = await api("GET", "/api/forwards/status");
    state.status = j.status || {};
    emit("status");
  }
}

export function fwdForm(f = {}) {
  const isNew = !f.id;
  const type = f.type || "local";
  const body = `
  <div class="grid gap-4 sm:grid-cols-6">
    ${field("Nama", `<input name="label" class="inp" value="${esc(f.label || "")}" placeholder="mis. MariaDB produksi" required>`, "", "sm:col-span-3")}
    ${field("Host SSH", `<select name="hostId" class="inp" required>${options(state.hosts.map((x) => [x.id, `${x.name} — ${hostUser(x)}@${x.address}`]), f.hostId || "", "— pilih host —")}</select>`, "", "sm:col-span-3")}
    <div class="sm:col-span-6"><span class="lbl">Jenis</span>
      <div class="grid gap-2 sm:grid-cols-3">${Object.entries(TYPES).map(([k, t]) => `
        <label class="flex cursor-pointer flex-col gap-1 rounded-lg border border-zinc-800 bg-zinc-950/60 p-3 text-sm has-[:checked]:border-emerald-500/60 has-[:checked]:bg-emerald-500/5">
          <span class="flex items-center gap-2 font-medium text-zinc-200"><input type="radio" name="type" value="${k}" ${k === type ? "checked" : ""} class="accent-emerald-500">${t.label}</span>
          <span class="text-xs text-zinc-500">${t.desc}</span></label>`).join("")}</div></div>
    <div class="bind sm:col-span-6 grid gap-4 sm:grid-cols-6"></div>
    ${field("Catatan user DB (opsional)", `<input name="note" class="inp font-mono" value="${esc(f.note || "")}" placeholder="mis. root">`, "Tampil di tabel Isian SQLyog. Password DB tidak disimpan.", "sm:col-span-4")}
    <label class="sm:col-span-2 mt-6 flex items-center gap-2 text-sm text-zinc-300"><input type="checkbox" name="autoStart" ${f.autoStart ? "checked" : ""} class="size-4 accent-emerald-500">Auto aktif</label>
  </div>`;
  const m = modal({
    title: isNew ? "Port forward baru" : `Edit ${f.label}`, body, wide: true,
    onSubmit: async (form) => {
      await api("POST", "/api/forwards", {
        id: f.id || "", label: form.label.value, hostId: form.hostId.value, type: form.type.value,
        bindHost: form.bindHost?.value || "127.0.0.1", bindPort: +(form.bindPort?.value || 0),
        targetHost: form.targetHost?.value || "", targetPort: +(form.targetPort?.value || 0),
        note: form.note.value, autoStart: form.autoStart.checked,
      });
      await loadState(); draw(); toast("Tersimpan");
    },
  });
  const form = m.querySelector("form");
  const drawBind = () => {
    const t = form.type.value;
    const local = t !== "remote";
    form.querySelector(".bind").innerHTML = `
      ${field(local ? "Alamat di laptop" : "Alamat di server", `<input name="bindHost" class="inp font-mono" value="${esc(f.bindHost || "127.0.0.1")}">`, local ? "127.0.0.1 = hanya laptop ini." : "127.0.0.1 = hanya dari server itu sendiri.", "sm:col-span-3")}
      ${field(local ? "Port di laptop" : "Port di server", `<input name="bindPort" type="number" min="1" max="65535" class="inp font-mono" value="${f.bindPort || ""}" placeholder="${local ? "otomatis (3307…)" : "mis. 8080"}">`, "", "sm:col-span-3")}
      ${t === "dynamic" ? "" : `
      ${field(t === "local" ? "Tujuan (dilihat dari server)" : "Tujuan (dilihat dari laptop)", `<input name="targetHost" class="inp font-mono" value="${esc(f.targetHost || "127.0.0.1")}">`, "", "sm:col-span-3")}
      ${field("Port tujuan", `<input name="targetPort" type="number" min="1" max="65535" class="inp font-mono" value="${f.targetPort || (t === "local" ? 3306 : 80)}">`, "", "sm:col-span-3")}`}`;
  };
  form.querySelectorAll("[name=type]").forEach((r) => r.addEventListener("change", drawBind));
  drawBind();
}

on("status", draw);
on("state", draw);

export async function openSqlyog(f) {
  try {
    toast("Menyiapkan SQLyog…", 8000);
    const j = await api("POST", "/api/sqlyog/open", { forwardId: f.id });
    const how = { ditambah: "Koneksi baru ditambahkan", diperbarui: "Koneksi diperbarui", ada: "Koneksi sudah ada" }[j.result] || "";
    toast(`${how}: pilih "${j.name}" di SQLyog (Ctrl+N bila belum muncul), lalu isi password DB.`, 9000);
  } catch (e) { toast(e.message, 7000); }
}
