// Keychain: kunci SSH (buat / impor / pasang ke server) + identitas (user + kunci/sandi).
import { $, api, state, loadState, h, esc, icon, toast, modal, field, options, copyText, fmtTime, keyById, pickHost, TOKEN } from "../core.js";

let tab = "keys";

export function renderKeychain(root) {
  root.innerHTML = `
  <div class="mx-auto max-w-5xl px-8 py-7">
    <div class="flex flex-wrap items-center gap-3">
      <div><h1 class="text-xl font-semibold text-white">Keychain</h1>
        <p class="text-sm text-zinc-500">Kunci privat disimpan terenkripsi (Windows DPAPI) — hanya akun Windows ini yang bisa membukanya.</p></div>
    </div>
    <div class="mt-5 flex items-center gap-1 border-b border-zinc-800">
      <button data-t="keys" class="kt -mb-px border-b-2 px-4 py-2 text-sm">Kunci SSH</button>
      <button data-t="ids" class="kt -mb-px border-b-2 px-4 py-2 text-sm">Identitas</button>
      <div class="ml-auto flex gap-2 pb-2" id="kcAct"></div>
    </div>
    <div id="kcBody" class="mt-5"></div>
  </div>`;
  root.querySelectorAll(".kt").forEach((b) => (b.onclick = () => { tab = b.dataset.t; draw(); }));
  draw();
}

function draw() {
  const body = $("#kcBody");
  if (!body) return;
  document.querySelectorAll(".kt").forEach((b) => {
    const on = b.dataset.t === tab;
    b.className = `kt -mb-px border-b-2 px-4 py-2 text-sm ${on ? "border-emerald-400 font-medium text-white" : "border-transparent text-zinc-400 hover:text-zinc-200"}`;
  });
  const act = $("#kcAct");
  if (tab === "keys") {
    act.innerHTML = `<button class="imp tbtn">${icon("download", "size-3.5")}Impor</button><button class="gen btn-primary !py-1.5 text-xs">${icon("plus", "size-3.5")}Buat kunci</button>`;
    act.querySelector(".gen").onclick = genForm;
    act.querySelector(".imp").onclick = importForm;
    drawKeys(body);
  } else {
    act.innerHTML = `<button class="add btn-primary !py-1.5 text-xs">${icon("plus", "size-3.5")}Identitas baru</button>`;
    act.querySelector(".add").onclick = () => idForm();
    drawIds(body);
  }
}

const usedBy = (keyId) => [
  ...state.hosts.filter((x) => x.keyId === keyId).map((x) => x.name),
  ...state.identities.filter((x) => x.keyId === keyId).map((x) => "identitas " + x.label),
];

function drawKeys(body) {
  if (!state.keys.length) {
    body.innerHTML = `<div class="rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-sm text-zinc-500">
      Belum ada kunci. Buat kunci baru (disarankan Ed25519) atau impor dari folder <code class="text-zinc-300">~/.ssh</code>.</div>`;
    return;
  }
  body.innerHTML = `<div class="space-y-3"></div>`;
  for (const k of state.keys) {
    const used = usedBy(k.id);
    const el = h(`<div class="rounded-xl border border-zinc-800 bg-zinc-900/50 p-4">
      <div class="flex items-center gap-3">
        <span class="grid size-9 place-items-center rounded-lg bg-amber-500/10 text-amber-300">${icon("key")}</span>
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2 text-sm font-medium text-zinc-100">${esc(k.label)}
            <span class="rounded bg-zinc-800 px-1.5 text-[10px] font-normal uppercase text-zinc-400">${esc(k.type)}</span>
            ${k.hasPassphrase ? `<span class="rounded bg-zinc-800 px-1.5 text-[10px] font-normal text-zinc-400" title="Kunci ber-passphrase; passphrase ikut disimpan terenkripsi">passphrase</span>` : ""}</div>
          <div class="truncate font-mono text-[11px] text-zinc-500">${esc(k.fingerprint)}</div>
        </div>
        <button class="pub tbtn" title="Salin kunci publik">${icon("copy", "size-3.5")}Kunci publik</button>
        <button class="ins tbtn" title="Pasang kunci publik ke ~/.ssh/authorized_keys server">${icon("upload", "size-3.5")}Pasang ke server</button>
        <button class="more tbtn">${icon("more", "size-3.5")}</button>
      </div>
      <div class="mt-2 pl-12 text-xs text-zinc-500">${used.length ? "Dipakai: " + used.map(esc).join(", ") : "Belum dipakai host mana pun"} · dibuat ${fmtTime(k.createdAt)}</div>
    </div>`);
    el.querySelector(".pub").onclick = () => copyText(k.public, "Kunci publik");
    el.querySelector(".ins").onclick = () => install(k);
    el.querySelector(".more").onclick = (e) => menu(e, [
      ["Ubah nama", "edit", async () => {
        const label = prompt("Nama kunci:", k.label);
        if (!label) return;
        try { await api("POST", `/api/keys/${k.id}/rename`, { label }); await loadState(); draw(); } catch (ex) { toast(ex.message); }
      }],
      ["Lihat kunci publik", "key", () => modal({ title: "Kunci publik — " + k.label, submit: "", wide: true,
        body: `<textarea readonly rows="4" class="inp font-mono text-xs">${esc(k.public)}</textarea>
          <p class="mt-2 text-xs text-zinc-500">Tempel baris ini ke <code>~/.ssh/authorized_keys</code> di server, atau pakai tombol "Pasang ke server".</p>` })],
      ["Ekspor kunci privat…", "download", () => {
        if (!confirm("Ekspor KUNCI PRIVAT ke berkas? Siapa pun yang memegang berkas itu bisa masuk ke server yang memakai kunci ini. Simpan baik-baik.")) return;
        const a = document.createElement("a");
        a.href = `/api/keys/export?id=${encodeURIComponent(k.id)}&t=${TOKEN}`;
        document.body.append(a); a.click(); a.remove();
      }],
      ["Hapus", "trash", async () => {
        if (!confirm(`Hapus kunci "${k.label}"? Kunci yang dihapus tidak bisa dikembalikan.`)) return;
        try { await api("DELETE", `/api/keys/${k.id}`); await loadState(); draw(); toast("Kunci dihapus"); } catch (ex) { toast(ex.message, 4000); }
      }, true],
    ]);
    body.firstElementChild.append(el);
  }
}

function menu(e, items) {
  document.querySelector("#ctxmenu")?.remove();
  const r = e.currentTarget.getBoundingClientRect();
  const m = h(`<div id="ctxmenu" class="fixed z-[65] w-52 overflow-hidden rounded-lg border border-zinc-700 bg-zinc-900 py-1 text-xs shadow-xl" style="top:${r.bottom + 4}px;left:${r.right - 208}px"></div>`);
  for (const [label, ic, fn, danger] of items) {
    const b = h(`<button class="flex w-full items-center gap-2 px-3 py-1.5 text-left ${danger ? "text-red-300 hover:bg-red-500/10" : "text-zinc-300 hover:bg-zinc-800"}">${icon(ic, "size-3.5")}${esc(label)}</button>`);
    b.onclick = () => { m.remove(); fn(); };
    m.append(b);
  }
  document.body.append(m);
  setTimeout(() => document.addEventListener("click", () => m.remove(), { once: true }), 0);
}

async function install(k) {
  const hostId = await pickHost(`Pasang "${k.label}" ke server…`);
  if (!hostId) return;
  toast("Memasang kunci…", 10000);
  try {
    const j = await api("POST", `/api/keys/${k.id}/install`, { hostId });
    toast(j.result === "SUDAH_ADA" ? "Kunci sudah terpasang sebelumnya" : "Kunci terpasang ✓ — sekarang host bisa pakai kunci ini", 4000);
  } catch (e) { toast(e.message, 6000); }
}

function genForm() {
  modal({
    title: "Buat kunci SSH baru",
    body: field("Nama", `<input name="label" class="inp" placeholder="mis. laptop-kantor" required>`) +
      field("Jenis", `<select name="kind" class="inp">${options([["ed25519", "Ed25519 (disarankan — pendek & kuat)"], ["rsa", "RSA 4096 (untuk server lama)"]], "ed25519")}</select>`, "", "mt-4"),
    submit: "Buat",
    onSubmit: async (f) => {
      await api("POST", "/api/keys/generate", { label: f.label.value.trim(), kind: f.kind.value });
      await loadState(); draw(); toast("Kunci dibuat — pasang ke server lewat tombol \"Pasang ke server\"", 4000);
    },
  });
}

async function importForm() {
  let files = [];
  try { files = (await api("GET", "/api/keys/local-files")).files || []; } catch {}
  const m = modal({
    title: "Impor kunci privat", wide: true, submit: "Impor",
    body: (files.length ? field("Dari folder ~/.ssh", `<select name="path" class="inp">${options(files.map((p) => [p, p]), "", "— tempel isi kunci di bawah —")}</select>`) : "") +
      field("Atau tempel isi kunci privat", `<textarea name="pem" rows="7" class="inp font-mono text-xs" spellcheck="false" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"></textarea>`, "Format OpenSSH, PEM (RSA/EC) — PuTTY .ppk belum didukung.", "mt-4") +
      `<div class="mt-4 grid grid-cols-2 gap-4">` +
      field("Nama", `<input name="label" class="inp" placeholder="otomatis dari nama berkas">`) +
      field("Passphrase (bila ada)", `<input name="pass" type="password" class="inp">`) + `</div>`,
    onSubmit: async (f) => {
      const path = f.path ? f.path.value : "";
      const pem = f.pem.value.trim();
      if (!path && !pem) throw new Error("Pilih berkas atau tempel isi kunci");
      await api("POST", "/api/keys/import", { path: pem ? "" : path, pem, label: f.label.value.trim(), passphrase: f.pass.value });
      await loadState(); draw(); toast("Kunci diimpor");
    },
  });
  return m;
}

// ---------------------------------------------------------------- identitas

function drawIds(body) {
  body.innerHTML = `<p class="mb-4 text-sm text-zinc-500">Identitas = pasangan user + kunci/sandi yang bisa dipakai banyak host sekaligus. Ganti sandinya di satu tempat, semua host ikut.</p>
    <div class="space-y-2"></div>`;
  const wrap = body.lastElementChild;
  if (!state.identities.length) wrap.innerHTML = `<div class="rounded-2xl border border-dashed border-zinc-800 p-8 text-center text-sm text-zinc-500">Belum ada identitas.</div>`;
  for (const i of state.identities) {
    const hosts = state.hosts.filter((x) => x.identityId === i.id).map((x) => x.name);
    const el = h(`<div class="flex items-center gap-4 rounded-xl border border-zinc-800 bg-zinc-900/50 px-4 py-3">
      <span class="grid size-9 place-items-center rounded-lg bg-sky-500/10 text-sky-300">${icon("user")}</span>
      <div class="min-w-0 flex-1">
        <div class="text-sm font-medium text-zinc-100">${esc(i.label)}</div>
        <div class="text-xs text-zinc-500">user <b class="text-zinc-300">${esc(i.user)}</b>${i.keyId ? ` · kunci ${esc(keyById(i.keyId)?.label || "?")}` : ""}${i.hasPassword ? " · sandi tersimpan" : ""}${hosts.length ? " · dipakai " + hosts.map(esc).join(", ") : ""}</div>
      </div>
      <button class="ed tbtn">${icon("edit", "size-3.5")}Ubah</button>
      <button class="del tbtn hover:!text-red-300">${icon("trash", "size-3.5")}</button>
    </div>`);
    el.querySelector(".ed").onclick = () => idForm(i);
    el.querySelector(".del").onclick = async () => {
      if (!confirm(`Hapus identitas "${i.label}"?`)) return;
      try { await api("DELETE", `/api/identities/${i.id}`); await loadState(); draw(); } catch (e) { toast(e.message, 4000); }
    };
    wrap.append(el);
  }
}

function idForm(i = {}) {
  modal({
    title: i.id ? "Ubah identitas" : "Identitas baru",
    body: `<div class="grid grid-cols-2 gap-4">` +
      field("Nama", `<input name="label" class="inp" value="${esc(i.label || "")}" placeholder="mis. root-kunci-laptop" required>`) +
      field("User SSH", `<input name="user" class="inp" value="${esc(i.user || "")}" placeholder="root" required>`) + `</div>` +
      field("Kunci", `<select name="keyId" class="inp">${options(state.keys.map((k) => [k.id, k.label]), i.keyId || "", "— tanpa kunci —")}</select>`, "", "mt-4") +
      field("Sandi", `<input name="password" type="password" class="inp" placeholder="${i.hasPassword ? "•••••• (kosongkan = tidak diubah)" : "opsional"}">`, "Dipakai bila kunci ditolak / tidak ada.", "mt-4"),
    onSubmit: async (f) => {
      await api("POST", "/api/identities", { id: i.id || "", label: f.label.value.trim(), user: f.user.value.trim(), keyId: f.keyId.value, password: f.password.value });
      await loadState(); draw(); toast("Identitas tersimpan");
    },
  });
}
