// Halaman kecil: Known Hosts, Log, Setelan, Panduan SQLyog.
import { $, api, state, loadState, h, esc, icon, toast, field, options, fmtTime, copyText } from "../core.js";
import { THEMES, applySettings } from "../terminal.js";
import { pinSection } from "../lock.js";
import { exportBackup, importBackup } from "./tools.js";
import { updateSection } from "../update.js";

const page = (title, sub, inner, act = "") => `
  <div class="mx-auto max-w-5xl px-8 py-7">
    <div class="flex flex-wrap items-center gap-3">
      <div><h1 class="text-xl font-semibold text-white">${title}</h1><p class="text-sm text-zinc-500">${sub}</p></div>
      <div class="ml-auto flex gap-2">${act}</div>
    </div>
    ${inner}
  </div>`;

// ---------------------------------------------------------------- Known Hosts

export function renderKnown(root) {
  root.innerHTML = page("Known Hosts",
    "Sidik jari kunci server yang sudah dipercaya. Bila server dipasang ulang, kuncinya berubah dan koneksi ditolak — hapus barisnya di sini supaya dipercaya ulang.",
    `<div id="knList" class="mt-5"></div>`);
  const draw = () => {
    const list = $("#knList");
    if (!state.known.length) {
      list.innerHTML = `<div class="rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-sm text-zinc-500">Belum ada. Kunci server dicatat otomatis saat pertama kali tersambung.</div>`;
      return;
    }
    const hostName = (addr) => state.hosts.filter((x) => `${x.address}:${x.port}` === addr).map((x) => x.name).join(", ");
    list.innerHTML = `<div class="overflow-hidden rounded-xl border border-zinc-800"><table class="w-full text-sm">
      <thead class="bg-zinc-900 text-left text-xs text-zinc-500"><tr><th class="px-4 py-2 font-medium">Server</th><th class="px-4 font-medium">Jenis</th><th class="px-4 font-medium">Sidik jari</th><th class="px-4 font-medium">Dicatat</th><th></th></tr></thead>
      <tbody class="divide-y divide-zinc-800/80"></tbody></table></div>`;
    const tb = list.querySelector("tbody");
    for (const k of state.known) {
      const tr = h(`<tr class="hover:bg-zinc-900/60">
        <td class="px-4 py-2.5"><div class="font-mono text-zinc-200">${esc(k.addr)}</div><div class="text-xs text-zinc-500">${esc(hostName(k.addr))}</div></td>
        <td class="px-4 text-xs text-zinc-400">${esc(k.type)}</td>
        <td class="max-w-0 px-4"><button class="fp block w-full truncate text-left font-mono text-xs text-zinc-400 hover:text-zinc-200" title="Klik untuk menyalin">${esc(k.fingerprint)}</button></td>
        <td class="whitespace-nowrap px-4 text-xs text-zinc-500">${fmtTime(k.addedAt)}</td>
        <td class="px-3 text-right"><button class="del tbtn hover:!text-red-300" title="Hapus (percayai ulang saat sambung berikutnya)">${icon("trash", "size-3.5")}</button></td>
      </tr>`);
      tr.querySelector(".fp").onclick = () => copyText(k.fingerprint, "Sidik jari");
      tr.querySelector(".del").onclick = async () => {
        if (!confirm(`Hapus kunci tepercaya untuk ${k.addr}?\n\nSaat tersambung berikutnya, kunci yang dikirim server akan langsung dipercaya. Lakukan hanya bila Anda YAKIN server itu baru dipasang ulang — kunci yang berubah tanpa sebab bisa berarti penyadapan.`)) return;
        await api("DELETE", `/api/known?addr=${encodeURIComponent(k.addr)}`);
        await loadState(); draw(); toast("Dihapus");
      };
      tb.append(tr);
    }
  };
  draw();
}

// ---------------------------------------------------------------- Log

export function renderLogs(root) {
  root.innerHTML = page("Log", "Catatan aktivitas aplikasi (sambung, putus, galat). 400 baris terakhir.",
    `<pre id="logBox" class="mt-5 h-[calc(100vh-200px)] overflow-auto rounded-xl border border-zinc-800 bg-zinc-950 p-4 font-mono text-xs leading-relaxed text-zinc-400"></pre>`,
    `<label class="flex items-center gap-2 text-xs text-zinc-400"><input id="logAuto" type="checkbox" checked class="accent-emerald-500">Perbarui otomatis</label>
     <button id="logCopy" class="tbtn">${icon("copy", "size-3.5")}Salin</button><button id="logRef" class="tbtn">${icon("refresh", "size-3.5")}Muat ulang</button>`);
  const box = $("#logBox");
  let text = "";
  const load = async () => {
    if (!box.isConnected) return clearInterval(t);
    try {
      const lines = (await api("GET", "/api/log")).lines || [];
      const nt = lines.join("\n");
      if (nt === text) return;
      text = nt;
      const atEnd = box.scrollTop + box.clientHeight >= box.scrollHeight - 20;
      box.innerHTML = lines.map((l) => {
        const cls = /gagal|galat|error|ditolak|putus|\[ui\]/i.test(l) ? "text-red-300" : /aktif|tersambung|dibuat|dipasang/i.test(l) ? "text-emerald-300/90" : "";
        return `<span class="${cls}">${esc(l)}</span>`;
      }).join("\n");
      if (atEnd) box.scrollTop = box.scrollHeight;
    } catch {}
  };
  const t = setInterval(() => { if ($("#logAuto")?.checked) load(); }, 2000);
  $("#logRef").onclick = load;
  $("#logCopy").onclick = () => copyText(text, "Log");
  load().then(() => (box.scrollTop = box.scrollHeight));
}

// ---------------------------------------------------------------- Setelan

const FONTS = [
  ['"Cascadia Mono", Consolas, monospace', "Cascadia Mono"],
  ["Consolas, monospace", "Consolas"],
  ['"JetBrains Mono", Consolas, monospace', "JetBrains Mono (bila terpasang)"],
  ['"Fira Code", Consolas, monospace', "Fira Code (bila terpasang)"],
  ['"Courier New", monospace', "Courier New"],
];

export function renderSettings(root) {
  const s = state.settings;
  const fonts = FONTS.some(([v]) => v === s.fontFamily) ? FONTS : [[s.fontFamily, s.fontFamily], ...FONTS];
  root.innerHTML = page("Setelan", "Tampilan terminal & koneksi. Berlaku langsung ke terminal yang terbuka.", `
    <form id="setForm" class="mt-6 space-y-6">
      <section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h2 class="mb-4 text-sm font-semibold text-zinc-200">Terminal</h2>
        <div class="grid gap-4 sm:grid-cols-2">
          ${field("Tema warna", `<select name="theme" class="inp">${options(Object.keys(THEMES).map((k) => [k, { budut: "Budut (gelap)", malam: "Malam", solar: "Solar", terang: "Terang" }[k] || k]), s.theme)}</select>`)}
          ${field("Huruf", `<select name="fontFamily" class="inp">${options(fonts, s.fontFamily)}</select>`)}
          ${field("Ukuran huruf", `<input name="fontSize" type="number" min="9" max="32" class="inp" value="${s.fontSize}">`, "Bisa juga Ctrl + / Ctrl − di terminal.")}
          ${field("Bentuk kursor", `<select name="cursorStyle" class="inp">${options([["block", "Kotak"], ["bar", "Garis"], ["underline", "Garis bawah"]], s.cursorStyle)}</select>`)}
          ${field("Riwayat layar (baris)", `<input name="scrollback" type="number" min="500" max="200000" step="500" class="inp" value="${s.scrollback}">`)}
        </div>
        <div class="mt-4 space-y-2 text-sm text-zinc-300">
          <label class="flex items-center gap-2.5"><input type="checkbox" name="cursorBlink" class="accent-emerald-500" ${s.cursorBlink ? "checked" : ""}>Kursor berkedip</label>
          <label class="flex items-center gap-2.5"><input type="checkbox" name="copyOnSelect" class="accent-emerald-500" ${s.copyOnSelect ? "checked" : ""}>Salin otomatis saat teks diblok</label>
          <label class="flex items-center gap-2.5"><input type="checkbox" name="rightClickPaste" class="accent-emerald-500" ${s.rightClickPaste ? "checked" : ""}>Klik kanan = salin (bila ada blok) / tempel</label>
        </div>
        <div id="prev" class="mt-5 rounded-lg border border-zinc-800 p-4 font-mono leading-relaxed"></div>
      </section>
      <section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h2 class="mb-4 text-sm font-semibold text-zinc-200">Aplikasi</h2>
        <div class="space-y-2.5 text-sm text-zinc-300">
          ${[
            ["closeToTray", "Tombol ✕ hanya menyembunyikan ke tray", "Port forward tetap jalan. Keluar sungguhan lewat klik kanan ikon tray → Keluar."],
            ["startWithWindows", "Jalankan otomatis saat Windows menyala", "Mulai tersembunyi di tray; forward yang aktif langsung tersambung."],
            ["rememberActive", "Ingat forward yang terakhir aktif", "Saat aplikasi dibuka lagi, forward yang terakhir Anda nyalakan ikut menyala."],
            ["notifyDrop", "Notifikasi Windows saat forward putus / gagal / tersambung lagi", ""],
            ["autoUpdateCheck", "Cek pembaruan otomatis (GitHub Releases)", ""],
          ].map(([k, t, d]) => `<label class="flex items-start gap-2.5"><input type="checkbox" name="${k}" class="mt-0.5 accent-emerald-500" ${s[k] ? "checked" : ""}><span>${t}${d ? `<span class="block text-xs text-zinc-500">${d}</span>` : ""}</span></label>`).join("")}
        </div>
      </section>
      <section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h2 class="mb-1 text-sm font-semibold text-zinc-200">Rekam sesi terminal</h2>
        <p class="mb-4 text-xs text-zinc-500">Keluaran terminal (tanpa kode warna) disimpan per server & per sesi — untuk jejak audit saat memperbaiki server. Ketikan sandi tidak terekam karena server tidak menampilkannya.</p>
        <label class="flex items-center gap-2.5 text-sm text-zinc-300"><input type="checkbox" name="sessionLog" class="accent-emerald-500" ${s.sessionLog ? "checked" : ""}>Rekam semua sesi terminal baru</label>
        <div class="mt-3 flex items-end gap-2">
          ${field("Folder", `<input name="sessionLogDir" class="inp font-mono text-xs" value="${esc(s.sessionLogDir || "")}" placeholder="${esc(state.sessionLogDefault || "")}">`, "", "flex-1")}
          <button type="button" id="openSess" class="tbtn mb-0.5 !py-2">${icon("folder", "size-3.5")}Buka folder</button>
        </div>
      </section>
      <section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h2 class="mb-4 text-sm font-semibold text-zinc-200">Koneksi</h2>
        ${field("Keepalive (detik)", `<input name="keepAlive" type="number" min="5" max="300" class="inp max-w-40" value="${s.keepAlive}">`, "Sinyal kecil berkala agar koneksi tidak diputus router/firewall saat diam. Koneksi dianggap putus setelah 3× tak dijawab.")}
      </section>
      <div class="flex items-center gap-3"><button class="btn-primary">Simpan setelan</button>
        <span class="text-xs text-zinc-500">Data: <span class="font-mono">${esc(state.dataPath || "")}</span></span></div>
    </form>
    <div id="setMore" class="mt-6 space-y-6 pb-10"></div>`);
  const more = $("#setMore");
  more.append(pinSection(state));
  const bk = h(`<section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
    <h2 class="mb-1 text-sm font-semibold text-zinc-200">Cadangan & pindah laptop</h2>
    <p class="mb-4 text-xs text-zinc-500">Data tersimpan terenkripsi khusus akun Windows ini. Untuk pindah laptop / jaga-jaga, buat berkas cadangan bersandi.</p>
    <div class="flex flex-wrap gap-2"><button class="ex btn-primary !py-1.5 text-xs">${icon("download", "size-3.5")}Buat cadangan</button>
      <button class="im tbtn">${icon("upload", "size-3.5")}Pulihkan dari cadangan</button>
      <button class="dir tbtn">${icon("folder", "size-3.5")}Buka folder data</button></div></section>`);
  bk.querySelector(".ex").onclick = exportBackup;
  bk.querySelector(".im").onclick = importBackup;
  bk.querySelector(".dir").onclick = () => api("POST", "/api/open-folder", { which: "data" });
  more.append(bk);
  more.append(updateSection());
  $("#openSess").onclick = () => api("POST", "/api/open-folder", { which: "sessions" });
  const f = $("#setForm");
  const read = () => ({
    ...state.settings,
    closeToTray: f.closeToTray.checked, startWithWindows: f.startWithWindows.checked, rememberActive: f.rememberActive.checked,
    notifyDrop: f.notifyDrop.checked, autoUpdateCheck: f.autoUpdateCheck.checked, sessionLog: f.sessionLog.checked, sessionLogDir: f.sessionLogDir.value.trim(),
    theme: f.theme.value, fontFamily: f.fontFamily.value, fontSize: +f.fontSize.value, cursorStyle: f.cursorStyle.value,
    scrollback: +f.scrollback.value, cursorBlink: f.cursorBlink.checked, copyOnSelect: f.copyOnSelect.checked,
    rightClickPaste: f.rightClickPaste.checked, keepAlive: +f.keepAlive.value,
  });
  const preview = () => {
    const v = read(), t = THEMES[v.theme] || THEMES.budut;
    const p = $("#prev");
    Object.assign(p.style, { background: t.background, color: t.foreground, fontFamily: v.fontFamily, fontSize: v.fontSize + "px" });
    p.innerHTML = `<span style="color:${t.green}">root@server</span>:<span style="color:${t.blue}">~</span># ls -la<br>` +
      `<span style="color:${t.blue}">drwxr-xr-x</span> 4 root root 4096 www<br><span style="color:${t.red}">error.log</span>  <span style="color:${t.yellow}">backup.sql</span>  <span style="color:${t.cyan}">deploy.sh</span><br>` +
      `<span style="color:${t.green}">root@server</span>:~# <span style="background:${t.cursor}">&nbsp;</span>`;
  };
  f.addEventListener("input", preview);
  f.addEventListener("change", preview);
  preview();
  f.onsubmit = async (e) => {
    e.preventDefault();
    try {
      await api("POST", "/api/settings", read());
      await loadState();
      applySettings();
      toast("Setelan tersimpan");
    } catch (ex) { toast(ex.message); }
  };
}

// ---------------------------------------------------------------- Panduan SQLyog

export function renderGuide(root) {
  const local = state.forwards.filter((f) => f.type === "local");
  root.innerHTML = page("Panduan SQLyog", "Cara menyambungkan SQLyog (atau HeidiSQL, DBeaver, dsb.) ke database server lewat DB Tunnel.", `
    <ol class="mt-6 grid gap-4 text-sm text-zinc-300 md:grid-cols-3">
      ${[
        `Buka <b>Port Forwarding</b>, nyalakan sakelar server sampai statusnya <b class="text-emerald-300">Aktif</b>.`,
        `Di SQLyog: <b>MySQL Host</b> <span class="font-mono">127.0.0.1</span>, <b>Port</b> = port lokal pada kartu, user &amp; password <b>MariaDB</b> server.`,
        `Tab <b>SSH</b> di SQLyog <b class="text-amber-300">jangan dicentang</b> — terowongannya sudah dibuat aplikasi ini.`,
      ].map((t, i) => `<li class="flex gap-3 rounded-xl border border-zinc-800 bg-zinc-900/40 p-4"><span class="grid size-6 shrink-0 place-items-center rounded-full bg-zinc-800 font-mono text-xs text-emerald-300">${i + 1}</span><span class="leading-relaxed">${t}</span></li>`).join("")}
    </ol>

    ${local.length ? `<h2 class="mt-8 text-sm font-semibold text-zinc-200">Port lokal Anda saat ini</h2>
    <div class="mt-3 overflow-hidden rounded-xl border border-zinc-800"><table class="w-full text-sm">
      <thead class="bg-zinc-900 text-left text-xs text-zinc-500"><tr><th class="px-4 py-2 font-medium">Forward</th><th class="px-4 font-medium">MySQL Host</th><th class="px-4 font-medium">Port</th><th class="px-4 font-medium">Tujuan di server</th><th class="px-4 font-medium">User DB</th></tr></thead>
      <tbody class="divide-y divide-zinc-800/80">${local.map((f) => `<tr>
        <td class="px-4 py-2.5 text-zinc-200">${esc(f.label)}</td><td class="px-4 font-mono text-emerald-300">127.0.0.1</td>
        <td class="px-4 font-mono font-semibold text-emerald-300">${f.bindPort}</td><td class="px-4 font-mono text-xs text-zinc-400">${esc(f.targetHost)}:${f.targetPort}</td>
        <td class="px-4 font-mono text-xs text-zinc-400">${esc(f.note || "—")}</td></tr>`).join("")}</tbody></table></div>` : ""}

    <div class="mt-8 grid gap-6 text-sm text-zinc-400 md:grid-cols-2">
      <div class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h3 class="font-semibold text-zinc-200">Apa arti <span class="font-mono text-emerald-300">127.0.0.1:3307</span>?</h3>
        <p class="mt-2 leading-relaxed"><span class="font-mono text-zinc-300">127.0.0.1</span> = komputer Anda sendiri (localhost), bukan IP server. <span class="font-mono text-zinc-300">3307</span> = "pintu" yang dibuka DB Tunnel di laptop. Semua yang masuk ke pintu itu diteruskan lewat SSH (terenkripsi) ke MariaDB di server. SQLyog merasa konek ke database lokal, padahal datanya dari server.</p>
      </div>
      <div class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h3 class="font-semibold text-zinc-200">Kenapa 3307, bukan 3306?</h3>
        <p class="mt-2 leading-relaxed">Port 3306 di laptop sudah dipakai MySQL/MariaDB lokal (database dev), dan satu port hanya bisa dipakai satu program. Jadi tunnel memakai nomor berikutnya: forward pertama 3307, kedua 3308, dst. Di <b>server</b>-nya MariaDB tetap di 3306. Port ini hanya terbuka untuk laptop ini sendiri — komputer lain di jaringan tidak bisa masuk. Nomor bisa diganti lewat <b>Edit</b> pada kartu forward.</p>
      </div>
      <div class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h3 class="font-semibold text-zinc-200">Apakah ini VPN?</h3>
        <p class="mt-2 leading-relaxed">Bukan. Internet laptop tetap lewat jalur biasa. Hanya koneksi ke port lokal yang Anda buat (mis. 3307) yang lewat SSH. Pengecualian: forward jenis <b>Dinamis (SOCKS5)</b> — itu hanya berlaku untuk aplikasi yang Anda setel memakai proxy tersebut.</p>
      </div>
      <div class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
        <h3 class="font-semibold text-zinc-200">Menutup jendela</h3>
        <p class="mt-2 leading-relaxed"><b>Menutup jendela = semua forward, terminal & SFTP dimatikan</b> dan SQLyog terputus. Cukup <b>minimize</b> bila ingin tetap tersambung. Membuka DbTunnel.exe lagi akan memunculkan jendela yang sudah ada. Sandi & kunci disimpan terenkripsi (DPAPI) dan hanya bisa dibuka akun Windows ini.</p>
      </div>
    </div>`);
}
