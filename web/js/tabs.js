// Bilah tab atas: "Beranda" (halaman sidebar) + tab sesi (terminal / SFTP).
import { $, esc, h, icon, emit } from "./core.js";

const tabs = []; // {id, title, icon, el, color, onShow, onClose}
let active = "home";

export function addTab(t) {
  tabs.push(t);
  $("#sessions").append(t.el);
  t.el.classList.add("hidden");
  activate(t.id);
  return t;
}

export function activeTab() { return tabs.find((t) => t.id === active) || null; }
export const allTabs = () => tabs;

export function activate(id) {
  active = id;
  const home = id === "home";
  $("#home").classList.toggle("hidden", !home);
  $("#sessions").classList.toggle("hidden", home);
  for (const t of tabs) {
    t.el.classList.toggle("hidden", t.id !== id);
    if (t.id === id && t.onShow) requestAnimationFrame(() => t.onShow());
  }
  render();
  emit("navigate");
}

export function closeTab(id) {
  const i = tabs.findIndex((t) => t.id === id);
  if (i < 0) return;
  const [t] = tabs.splice(i, 1);
  t.onClose && t.onClose();
  t.el.remove();
  if (active === id) activate(tabs[i]?.id || tabs[i - 1]?.id || "home");
  else render();
}

export function setTitle(id, title) {
  const t = tabs.find((x) => x.id === id);
  if (t) { t.title = title; render(); }
}

export function setBadge(id, badge) {
  const t = tabs.find((x) => x.id === id);
  if (t && t.badge !== badge) { t.badge = badge; render(); }
}

function render() {
  const bar = $("#tabbar");
  bar.innerHTML = "";
  const mk = (id, title, ic, closable, extra = "") => {
    const on = id === active;
    const el = h(`<div class="group flex shrink-0 cursor-pointer select-none items-center gap-2 border-r border-zinc-800/80 px-3.5 text-[13px] ${on ? "bg-zinc-900 text-white shadow-[inset_0_-2px_0_0_#34d399]" : "text-zinc-400 hover:bg-zinc-900/60 hover:text-zinc-200"}" title="${esc(title)}">
      ${icon(ic, "size-3.5 " + (on ? "text-emerald-300" : ""))}${extra}<span class="max-w-44 truncate">${esc(title)}</span>
      ${closable ? `<button class="close -mr-1 rounded p-0.5 text-zinc-500 opacity-0 hover:bg-zinc-700 hover:text-white group-hover:opacity-100 ${on ? "opacity-100" : ""}">${icon("x", "size-3.5")}</button>` : ""}
    </div>`);
    el.addEventListener("click", () => activate(id));
    el.addEventListener("auxclick", (e) => { if (e.button === 1 && closable) closeTab(id); });
    const c = el.querySelector(".close");
    if (c) c.addEventListener("click", (e) => { e.stopPropagation(); closeTab(id); });
    bar.append(el);
  };
  mk("home", "Beranda", "home", false);
  for (const t of tabs) {
    const dot = t.badge ? `<span class="size-1.5 rounded-full ${t.badge}"></span>` : "";
    mk(t.id, t.title, t.icon, true, dot);
  }
}

document.addEventListener("keydown", (e) => {
  if (e.ctrlKey && e.key === "Tab") {
    e.preventDefault();
    const ids = ["home", ...tabs.map((t) => t.id)];
    const i = ids.indexOf(active);
    activate(ids[(i + (e.shiftKey ? ids.length - 1 : 1)) % ids.length]);
  }
}, true);

render();
