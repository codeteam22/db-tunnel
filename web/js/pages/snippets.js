// Snippet: perintah yang sering dipakai, bisa dijalankan di host mana pun.
import { $, api, state, loadState, h, esc, icon, toast, modal, field, copyText } from "../core.js";
import { runSnippetOn } from "../terminal.js";

const CONTOH = [
  ["Pakai disk & memori", "df -h && free -h"],
  ["Status layanan web", "systemctl status nginx --no-pager | head -20"],
  ["10 proses teratas (CPU)", "ps aux --sort=-%cpu | head -11"],
  ["Log nginx terakhir", "tail -n 100 /var/log/nginx/error.log"],
  ["Kontainer Docker", "docker ps --format 'table {{.Names}}\\t{{.Status}}\\t{{.Ports}}'"],
];

export function renderSnippets(root) {
  root.innerHTML = `
  <div class="mx-auto max-w-5xl px-8 py-7">
    <div class="flex flex-wrap items-center gap-3">
      <div><h1 class="text-xl font-semibold text-white">Snippet</h1>
        <p class="text-sm text-zinc-500">Simpan perintah yang sering dipakai. Jalankan di host pilihan, atau dari tombol Snippet di terminal.</p></div>
      <button id="btnNewSn" class="btn-primary ml-auto">${icon("plus")}Snippet baru</button>
    </div>
    <input id="snQ" class="inp mt-5 max-w-sm" placeholder="Cari snippet…">
    <div id="snList" class="mt-4 space-y-2"></div>
  </div>`;
  $("#btnNewSn").onclick = () => form();
  $("#snQ").oninput = draw;
  draw();
}

function draw() {
  const list = $("#snList");
  if (!list) return;
  const q = ($("#snQ")?.value || "").toLowerCase();
  const items = state.snippets.filter((s) => !q || (s.label + " " + s.command).toLowerCase().includes(q));
  list.innerHTML = "";
  if (!state.snippets.length) {
    list.innerHTML = `<div class="rounded-2xl border border-dashed border-zinc-800 p-8 text-center text-sm text-zinc-500">
      Belum ada snippet. <button class="ex text-emerald-300 hover:underline">Tambahkan beberapa contoh</button></div>`;
    list.querySelector(".ex").onclick = async () => {
      for (const [label, command] of CONTOH) await api("POST", "/api/snippets", { label, command });
      await loadState(); draw();
    };
    return;
  }
  for (const s of items) {
    const el = h(`<div class="group flex items-center gap-4 rounded-xl border border-zinc-800 bg-zinc-900/50 px-4 py-3 hover:border-zinc-700">
      ${icon("code", "size-4 text-violet-300")}
      <div class="min-w-0 flex-1">
        <div class="text-sm font-medium text-zinc-100">${esc(s.label)}</div>
        <pre class="mt-0.5 truncate font-mono text-xs text-zinc-500">${esc(s.command)}</pre>
      </div>
      <button class="run btn-primary !py-1.5 text-xs">${icon("play", "size-3.5")}Jalankan</button>
      <button class="cp tbtn" title="Salin perintah">${icon("copy", "size-3.5")}</button>
      <button class="ed tbtn" title="Ubah">${icon("edit", "size-3.5")}</button>
      <button class="del tbtn hover:!text-red-300" title="Hapus">${icon("trash", "size-3.5")}</button>
    </div>`);
    el.querySelector(".run").onclick = () => runSnippetOn(s);
    el.querySelector(".cp").onclick = () => copyText(s.command, "Perintah");
    el.querySelector(".ed").onclick = () => form(s);
    el.querySelector(".del").onclick = async () => {
      if (!confirm(`Hapus snippet "${s.label}"?`)) return;
      await api("DELETE", `/api/snippets/${s.id}`);
      await loadState(); draw();
    };
    list.append(el);
  }
  if (!items.length) list.innerHTML = `<p class="py-6 text-center text-sm text-zinc-500">Tidak ada yang cocok.</p>`;
}

function form(s = {}) {
  modal({
    title: s.id ? "Ubah snippet" : "Snippet baru",
    body: field("Nama", `<input name="label" class="inp" value="${esc(s.label || "")}" placeholder="mis. Restart PHP-FPM" required>`) +
      field("Perintah", `<textarea name="command" rows="6" class="inp font-mono text-[13px]" spellcheck="false" placeholder="sudo systemctl restart php8.4-fpm" required>${esc(s.command || "")}</textarea>`,
        "Beberapa baris = dijalankan berurutan. Perintah dikirim apa adanya ke terminal, jadi hati-hati dengan perintah berbahaya.", "mt-4"),
    onSubmit: async (f) => {
      await api("POST", "/api/snippets", { id: s.id || "", label: f.label.value.trim(), command: f.command.value.replace(/\s+$/, "") });
      await loadState(); draw(); toast("Snippet tersimpan");
    },
  });
}
