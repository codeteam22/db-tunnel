// Layar kunci PIN. Server menolak semua API (423) saat terkunci; layar ini menutupi seluruh UI.
import { $, api, on, h, icon, emit, loadState } from "./core.js";

let shown = false;
let onUnlock = () => {};

export function setOnUnlock(fn) { onUnlock = fn; }

export async function lockStatus() {
  try { return await api("GET", "/api/lock/status"); } catch { return { locked: false }; }
}

export function showLock() {
  if (shown) return;
  shown = true;
  document.querySelector("#ctxmenu")?.remove();
  document.querySelector("#palette")?.remove();
  const el = h(`<div id="lockScreen" class="fixed inset-0 z-[100] grid place-items-center bg-zinc-950">
    <form class="w-[min(360px,90vw)] text-center" autocomplete="off">
      <div class="mx-auto grid size-14 place-items-center rounded-2xl bg-emerald-500/10 text-emerald-300">${icon("lock", "size-7")}</div>
      <h1 class="mt-4 text-lg font-semibold text-white">DB Tunnel terkunci</h1>
      <p class="mt-1 text-sm text-zinc-500">Port forward tetap berjalan. Masukkan PIN untuk membuka.</p>
      <input name="pin" type="password" inputmode="numeric" class="inp mt-6 h-12 text-center font-mono text-lg tracking-[0.4em]" placeholder="PIN" autofocus>
      <p class="err mt-3 h-5 text-sm text-red-300"></p>
      <button class="btn-primary mt-2 w-full justify-center !py-2.5">Buka kunci</button>
    </form></div>`);
  document.body.append(el);
  const f = $("form", el), err = $(".err", el), btn = $("button", el);
  let timer = null;
  const wait = (s) => {
    clearInterval(timer);
    btn.disabled = true;
    const tick = () => {
      if (s <= 0) { clearInterval(timer); btn.disabled = false; err.textContent = ""; return; }
      err.textContent = `Terlalu banyak percobaan — tunggu ${s--} detik`;
    };
    tick(); timer = setInterval(tick, 1000);
  };
  lockStatus().then((s) => { if (s.wait > 0) wait(s.wait); });
  f.onsubmit = async (e) => {
    e.preventDefault();
    btn.disabled = true;
    err.textContent = "";
    const r = await fetch("/api/lock/unlock", { method: "POST", headers: { "X-Token": window.TOKEN, "Content-Type": "application/json" }, body: JSON.stringify({ pin: f.pin.value }) });
    const j = await r.json().catch(() => ({}));
    if (r.ok && j.ok) {
      el.remove(); shown = false; clearInterval(timer);
      onUnlock();
      return;
    }
    f.pin.value = "";
    f.pin.focus();
    if (j.wait) return wait(j.wait);
    btn.disabled = false;
    err.textContent = j.error || "PIN salah";
  };
  setTimeout(() => f.pin.focus(), 50);
}

on("locked", showLock);

// aktivitas pengguna → server tahu kapan terakhir dipakai (kunci otomatis saat diam)
let lastPing = 0;
const ping = () => {
  if (shown || Date.now() - lastPing < 30000) return;
  lastPing = Date.now();
  api("POST", "/api/lock/ping").catch(() => {});
};
["keydown", "mousedown", "wheel"].forEach((ev) => document.addEventListener(ev, ping, { passive: true, capture: true }));

// ---------------------------------------------------------------- bagian Setelan: PIN

export function pinSection(st) {
  const box = h(`<section class="rounded-xl border border-zinc-800 bg-zinc-900/40 p-5">
    <h2 class="mb-1 text-sm font-semibold text-zinc-200">Kunci PIN</h2>
    <p class="mb-4 text-xs text-zinc-500">Saat terkunci terminal, SFTP & keychain tidak bisa dibuka; port forward tetap jalan. ${st.hasPin ? `<b class="text-emerald-300">PIN aktif.</b>` : "Belum ada PIN."}</p>
    <div class="grid gap-4 sm:grid-cols-3">
      ${st.hasPin ? `<label class="block"><span class="lbl">PIN sekarang</span><input name="cur" type="password" class="inp" autocomplete="off"></label>` : ""}
      <label class="block"><span class="lbl">${st.hasPin ? "PIN baru (kosong = tidak diganti)" : "PIN baru"}</span><input name="pin" type="password" class="inp" autocomplete="new-password"></label>
      <label class="block"><span class="lbl">Kunci otomatis setelah diam</span><select name="mins" class="inp">
        ${[[0, "Tidak"], [5, "5 menit"], [15, "15 menit"], [30, "30 menit"], [60, "1 jam"], [240, "4 jam"]].map(([v, t]) => `<option value="${v}" ${v === (st.lockMinutes || 0) ? "selected" : ""}>${t}</option>`).join("")}
      </select></label>
    </div>
    <div class="mt-4 flex flex-wrap gap-2">
      <button type="button" class="save btn-primary !py-1.5 text-xs">${st.hasPin ? "Simpan" : "Aktifkan PIN"}</button>
      ${st.hasPin ? `<button type="button" class="now tbtn">${icon("lock", "size-3.5")}Kunci sekarang</button><button type="button" class="rm tbtn hover:!text-red-300">Hapus PIN</button>` : ""}
      <span class="msg self-center text-xs"></span>
    </div></section>`);
  const v = (n) => box.querySelector(`[name=${n}]`)?.value || "";
  const msg = (t, bad) => { const m = box.querySelector(".msg"); m.textContent = t; m.className = "msg self-center text-xs " + (bad ? "text-red-300" : "text-emerald-300"); };
  box.querySelector(".save").onclick = async () => {
    if (!st.hasPin && v("pin").length < 4) return msg("PIN minimal 4 karakter", true);
    try {
      await api("POST", "/api/lock/set", { current: v("cur"), pin: v("pin"), minutes: +v("mins") });
      msg("Tersimpan"); await loadState(); emit("rerender");
    } catch (e) { msg(e.message, true); }
  };
  const now = box.querySelector(".now");
  if (now) now.onclick = () => api("POST", "/api/lock/now").then(showLock).catch((e) => msg(e.message, true));
  const rm = box.querySelector(".rm");
  if (rm) rm.onclick = async () => {
    if (!confirm("Hapus PIN? Aplikasi tidak akan terkunci lagi.")) return;
    try { await api("POST", "/api/lock/set", { current: v("cur"), remove: true }); msg("PIN dihapus"); await loadState(); emit("rerender"); }
    catch (e) { msg(e.message, true); }
  };
  return box;
}
