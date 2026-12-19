// Pembaruan dari GitHub Releases.
import { api, state, h, esc, icon, toast, emit } from "./core.js";

export const upd = { info: null, current: "" };

export async function checkUpdate(force = false) {
  try {
    const j = await api("GET", "/api/update/check" + (force ? "?force=1" : ""));
    upd.info = j.release;
    upd.current = j.current;
    emit("update");
    return j;
  } catch (e) {
    if (force) throw e;
    return null;
  }
}

export async function applyUpdate() {
  if (!upd.info?.newer) return;
  if (!confirm(`Pasang DB Tunnel ${upd.info.latest}?\n\nAplikasi akan ditutup sebentar lalu terbuka lagi. Forward yang aktif dinyalakan ulang otomatis (SQLyog putus beberapa detik).`)) return;
  toast("Mengunduh pembaruan…", 60000);
  try {
    await api("POST", "/api/update/apply");
    document.body.innerHTML = `<div class="grid h-full place-items-center text-sm text-zinc-400">Memasang pembaruan — DB Tunnel akan terbuka lagi sebentar lagi…</div>`;
  } catch (e) { toast(e.message, 6000); }
}

export function updateSection() {
  const box = h(`<section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
    <h2 class="mb-1 text-sm font-semibold text-zinc-200">Tentang & pembaruan</h2>
    <p class="text-xs text-zinc-500">DB Tunnel versi <b class="text-zinc-300">${esc(state.version || "")}</b> · kode sumber: github.com/codeteam22/db-tunnel</p>
    <div class="st mt-3 text-sm text-zinc-400"></div>
    <div class="mt-3 flex gap-2"><button class="chk tbtn">${icon("refresh", "size-3.5")}Cek sekarang</button><button class="go btn-primary hidden !py-1.5 text-xs">${icon("download", "size-3.5")}Pasang pembaruan</button></div>
  </section>`);
  const paint = () => {
    const i = upd.info, st = box.querySelector(".st");
    box.querySelector(".go").classList.toggle("hidden", !i?.newer);
    if (!i) { st.textContent = ""; return; }
    st.innerHTML = i.newer
      ? `<span class="text-emerald-300">Versi ${esc(i.latest)} tersedia.</span>${i.notes ? `<pre class="mt-2 max-h-40 overflow-auto whitespace-pre-wrap rounded-lg bg-zinc-950 p-3 text-xs text-zinc-400">${esc(i.notes)}</pre>` : ""}`
      : `Sudah versi terbaru${i.latest ? ` (${esc(i.latest)})` : ""}.`;
  };
  box.querySelector(".chk").onclick = async () => {
    try { await checkUpdate(true); paint(); } catch (e) { box.querySelector(".st").textContent = "Gagal cek: " + e.message; }
  };
  box.querySelector(".go").onclick = applyUpdate;
  paint();
  return box;
}
