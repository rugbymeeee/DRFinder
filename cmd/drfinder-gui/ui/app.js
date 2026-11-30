// Interface DRFinder. Les fonctions Go (pickFile, startScan...) sont injectées
// par WebView2 ; Go rappelle window.drf.* pour pousser les événements.
"use strict";
const $ = (id) => document.getElementById(id);

// --- icônes
function icon(name) {
  const s = document.createElement("span");
  s.className = "ico";
  s.innerHTML = ICONS[name] || "";
  return s;
}
document.querySelectorAll("[data-ico]").forEach((el) => { el.innerHTML = ICONS[el.dataset.ico] || ""; });

// --- réglages (enregistrés par le programme dans %LOCALAPPDATA%\DRFinder\settings.json)
const THEMES = ["system", "light", "dark", "siemens"];
const PERFS = ["eco", "balanced", "fast"];
const settings = Object.assign({ theme: "system", perf: "balanced", ocr: true, always: false, dr: false }, window.__SETTINGS || {});
if (!THEMES.includes(settings.theme)) settings.theme = "system";
if (!PERFS.includes(settings.perf)) settings.perf = "balanced";
const darkQuery = matchMedia("(prefers-color-scheme: dark)");

function applyTheme() {
  const t = settings.theme === "system" ? (darkQuery.matches ? "dark" : "light") : settings.theme;
  document.documentElement.dataset.theme = t;
  if (window.setDarkTitleBar) window.setDarkTitleBar(t !== "light"); // barre de titre Windows assortie
}
darkQuery.addEventListener("change", () => { if (settings.theme === "system") applyTheme(); });

let saveTimer = null;
function saveSettings() {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => { if (window.saveSettings) window.saveSettings(settings); }, 200);
}

// --- gravité des marquages (couleur des badges)
const SEV = {
  "TRES SECRET": 3, "TOP SECRET": 3, "SECRET DEFENSE": 3, "SECRET": 3,
  "CONFIDENTIEL DEFENSE": 2, "CONFIDENTIEL": 2, "CONFIDENTIAL": 2, "NATO/UE RESTRICTED": 2,
  "DIFFUSION RESTREINTE": 1, "RESTRICTED": 1, "DR": 1, "OFFICIAL SENSITIVE": 1, "FOUO": 1, "SPECIAL FRANCE": 1,
};
const sev = (l) => SEV[l] ?? 0;
const badge = (l) => { const b = document.createElement("span"); b.className = "badge sev-" + sev(l); b.textContent = l; return b; };

// --- état
const state = { running: false, total: 0, done: 0, marked: new Map(), errors: [], clean: 0, tab: "marked", t0: 0, timer: null };

function splitPath(p) {
  const i = Math.max(p.lastIndexOf("\\"), p.lastIndexOf("/"));
  return i < 0 ? ["", p] : [p.slice(0, i), p.slice(i + 1)];
}

function toast(msg, isErr) {
  const t = $("toast");
  t.textContent = msg;
  t.classList.toggle("err", !!isErr);
  t.classList.add("show");
  clearTimeout(toast._t);
  toast._t = setTimeout(() => t.classList.remove("show"), 3500);
}

function fmtTime(ms) {
  const s = Math.floor(ms / 1000);
  return String(Math.floor(s / 60)).padStart(2, "0") + ":" + String(s % 60).padStart(2, "0");
}

// --- rendu
function updateStats() {
  $("sTotal").textContent = state.done;
  $("sMarked").textContent = state.marked.size;
  $("sClean").textContent = state.clean;
  $("sErr").textContent = state.errors.length;
  $("cMarked").textContent = state.marked.size;
  $("cErr").textContent = state.errors.length;
  const pct = state.total ? Math.round((state.done / state.total) * 100) : 0;
  $("bar").style.width = (state.running && !state.total ? 0 : pct) + "%";
  if (state.running) {
    $("statusText").textContent = state.total
      ? `${state.done} / ${state.total} fichiers (${pct} %)`
      : "Recherche des fichiers…";
  }
  const has = state.marked.size > 0 || state.errors.length > 0;
  $("exportCSV").disabled = !has || state.running;
  $("exportJSON").disabled = !has || state.running;
}

function refreshLabelFilter() {
  const sel = $("labelFilter"), cur = sel.value;
  const labels = new Set();
  state.marked.forEach((f) => f.forEach((x) => labels.add(x.label)));
  const sorted = [...labels].sort((a, b) => sev(b) - sev(a) || a.localeCompare(b));
  if (sorted.join("|") === sel.dataset.k) return;
  sel.dataset.k = sorted.join("|");
  sel.replaceChildren(new Option("Tous les marquages", ""));
  sorted.forEach((l) => sel.add(new Option(l, l)));
  sel.value = sorted.includes(cur) ? cur : "";
}

function fileRow(path, finds) {
  const [dir, name] = splitPath(path);
  const row = document.createElement("div");
  row.className = "row";
  row.setAttribute("role", "listitem");
  row.tabIndex = 0;

  const labels = [...new Set(finds.map((f) => f.label))].sort((a, b) => sev(b) - sev(a));
  const b = document.createElement("div"); b.className = "badges"; labels.forEach((l) => b.append(badge(l)));

  const f = document.createElement("div"); f.style.minWidth = "0";
  const n = document.createElement("div"); n.className = "fname"; n.textContent = name; n.title = path;
  const d = document.createElement("div"); d.className = "fdir path"; d.textContent = dir;
  f.append(n, d);

  const w = document.createElement("div"); w.className = "where";
  const viaImg = finds.some((x) => x.source !== "texte");
  w.append(icon(viaImg ? "eye" : "search"));
  const ws = document.createElement("span");
  ws.textContent = [...new Set(finds.map((x) => x.where))].join(", ");
  ws.title = viaImg ? "Trouvé dans une image (lecture OCR)" : "Trouvé dans le texte";
  w.append(ws);

  const a = document.createElement("div"); a.className = "actions";
  const open = document.createElement("button"); open.className = "iconbtn"; open.title = "Ouvrir le fichier"; open.append(icon("next"));
  open.onclick = (e) => { e.stopPropagation(); window.openFile(path); };
  const rev = document.createElement("button"); rev.className = "iconbtn"; rev.title = "Afficher dans l'explorateur"; rev.append(icon("monitor"));
  rev.onclick = (e) => { e.stopPropagation(); window.revealFile(path); };
  a.append(open, rev);

  const det = document.createElement("div"); det.className = "detail";
  finds.forEach((x) => {
    const h = document.createElement("div"); h.className = "hit";
    const c1 = document.createElement("div"); c1.append(badge(x.label));
    const c2 = document.createElement("div"); c2.className = "src"; c2.textContent = `${x.where} · ${x.source === "texte" ? "texte" : "image (OCR)"}`;
    const c3 = document.createElement("div"); c3.className = "excerpt"; c3.textContent = "« " + x.excerpt + " »";
    h.append(c1, c2, c3); det.append(h);
  });

  row.append(b, f, w, a, det);
  row.onclick = () => row.classList.toggle("open");
  row.ondblclick = () => window.openFile(path);
  row.onkeydown = (e) => { if (e.key === "Enter") row.classList.toggle("open"); };
  row.dataset.sev = Math.max(...labels.map(sev));
  return row;
}

function errRow(e) {
  const [dir, name] = splitPath(e.file);
  const row = document.createElement("div"); row.className = "row errrow"; row.setAttribute("role", "listitem");
  const f = document.createElement("div"); f.style.minWidth = "0";
  const n = document.createElement("div"); n.className = "fname"; n.textContent = name || e.file; n.title = e.file;
  const d = document.createElement("div"); d.className = "fdir path"; d.textContent = dir;
  f.append(n, d);
  const m = document.createElement("div"); m.className = "msg"; m.textContent = e.error;
  const a = document.createElement("div"); a.className = "actions";
  const rev = document.createElement("button"); rev.className = "iconbtn"; rev.title = "Afficher dans l'explorateur"; rev.append(icon("monitor"));
  rev.onclick = () => window.revealFile(e.file);
  a.append(rev);
  row.append(f, m, a);
  return row;
}

function emptyState(title, text, ico) {
  const e = document.createElement("div"); e.className = "empty";
  const inner = document.createElement("div");
  inner.append(icon(ico));
  const s = document.createElement("strong"); s.textContent = title;
  const t = document.createElement("div"); t.textContent = text;
  inner.append(s, t); e.append(inner);
  return e;
}

function matches(path, finds) {
  const q = $("filter").value.trim().toLowerCase();
  const lab = $("labelFilter").value;
  if (q && !path.toLowerCase().includes(q)) return false;
  if (lab && finds && !finds.some((f) => f.label === lab)) return false;
  return true;
}

let renderQueued = false;
function render() {
  if (renderQueued) return;
  renderQueued = true;
  requestAnimationFrame(() => {
    renderQueued = false;
    const list = $("list");
    const open = new Set([...list.querySelectorAll(".row.open .fname")].map((n) => n.title));
    const frag = document.createDocumentFragment();
    if (state.tab === "marked") {
      const entries = [...state.marked.entries()].filter(([p, f]) => matches(p, f));
      entries.sort((a, b) => Math.max(...b[1].map((x) => sev(x.label))) - Math.max(...a[1].map((x) => sev(x.label))) || a[0].localeCompare(b[0]));
      entries.slice(0, 2000).forEach(([p, f]) => { const r = fileRow(p, f); if (open.has(p)) r.classList.add("open"); frag.append(r); });
      if (!entries.length) {
        frag.append(state.done && !state.running
          ? emptyState("Aucun marquage trouvé", "Aucun fichier analysé ne porte de mention de classification.", "success")
          : emptyState("Aucun résultat pour l'instant", "Les fichiers marqués apparaîtront ici au fil de l'analyse.", "shield-check"));
      }
    } else {
      const errs = state.errors.filter((e) => matches(e.file, null));
      errs.slice(0, 2000).forEach((e) => frag.append(errRow(e)));
      if (!errs.length) frag.append(emptyState("Aucune erreur", "Tous les fichiers ont pu être lus.", "success"));
    }
    list.replaceChildren(frag);
  });
}

// --- événements venant de Go
window.drf = {
  init(info) {
    $("version").textContent = "DRFinder " + info.version;
    if (info.path) $("path").value = info.path;
    applyTheme();
    render();
  },
  ocr(ok, msg) {
    const pill = $("ocrPill");
    pill.classList.toggle("ok", ok);
    pill.classList.toggle("ko", !ok);
    $("ocrText").textContent = ok ? "Lecture d'images : prête" : "Lecture d'images : indisponible";
    pill.title = ok ? "Moteur OCR de Windows" : msg;
  },
  events(list) {
    let changedLabels = false;
    for (const ev of list) {
      if (ev.type === "total") {
        state.total = ev.n;
        $("progress").classList.remove("indeterminate");
      } else if (ev.type === "result") {
        state.done++;
        $("current").textContent = ev.path;
        if (ev.error) state.errors.push({ file: ev.path, error: ev.error });
        else if (ev.findings && ev.findings.length) { state.marked.set(ev.path, ev.findings); changedLabels = true; }
        else state.clean++;
      } else if (ev.type === "done") {
        finish(ev);
      } else if (ev.type === "ocr") {
        drf.ocr(ev.ok, ev.msg);
      } else if (ev.type === "toast") {
        toast(ev.msg, ev.err);
      } else if (ev.type === "picked" && ev.path) {
        $("path").value = ev.path;
        $("path").focus();
      }
    }
    if (changedLabels) refreshLabelFilter();
    updateStats();
    render();
  },
};

// Relève les événements du programme : souvent pendant une analyse, rarement sinon.
async function pump() {
  try {
    const evs = await window.poll();
    if (evs && evs.length) drf.events(evs);
  } catch (e) { /* programme occupé : on réessaie au tour suivant */ }
  setTimeout(pump, state.running ? 150 : 400);
}

function setRunning(r) {
  state.running = r;
  $("start").hidden = r;
  $("stop").hidden = !r;
  ["pickFile", "pickFolder", "path", "optOCR", "optAlways", "optDR"].forEach((id) => { $(id).disabled = r; });
  if (!r) $("optAlways").disabled = !$("optOCR").checked;
  $("progress").classList.toggle("indeterminate", r && !state.total);
}

function finish(ev) {
  clearInterval(state.timer);
  setRunning(false);
  $("current").textContent = "";
  $("bar").style.width = "100%";
  const t = fmtTime(Date.now() - state.t0);
  $("elapsed").textContent = t;
  if (ev.error) {
    $("statusText").textContent = ev.cancelled ? `Analyse arrêtée — ${state.done} fichier(s) traité(s).` : "Erreur : " + ev.error;
    if (!ev.cancelled) toast(ev.error, true);
  } else {
    $("statusText").textContent = `Terminé : ${state.done} fichier(s) analysé(s) en ${t}.`;
    toast(state.marked.size ? `${state.marked.size} fichier(s) marqué(s) trouvé(s)` : "Aucun marquage trouvé", false);
  }
  updateStats();
  render();
}

// --- actions
async function start() {
  const path = $("path").value.trim().replace(/^"(.*)"$/, "$1");
  if (!path) { toast("Indiquez un fichier ou un dossier à analyser.", true); $("path").focus(); return; }
  Object.assign(state, { total: 0, done: 0, marked: new Map(), errors: [], clean: 0, t0: Date.now() });
  $("labelFilter").dataset.k = ""; refreshLabelFilter();
  setRunning(true);
  updateStats(); render();
  $("elapsed").textContent = "00:00";
  state.timer = setInterval(() => { $("elapsed").textContent = fmtTime(Date.now() - state.t0); }, 1000);
  try {
    await window.startScan(path, { ocr: $("optOCR").checked, always: $("optAlways").checked, dr: $("optDR").checked, perf: settings.perf });
  } catch (e) {
    finish({ error: String(e) });
  }
}

$("start").onclick = start;
$("stop").onclick = () => { window.stopScan(); $("statusText").textContent = "Arrêt en cours…"; };
$("path").onkeydown = (e) => { if (e.key === "Enter" && !state.running) start(); };
$("pickFile").onclick = () => window.pickFile();
$("pickFolder").onclick = () => window.pickFolder();
// Options d'analyse : restaurées et mémorisées.
$("optOCR").checked = !!settings.ocr;
$("optAlways").checked = !!settings.always;
$("optDR").checked = !!settings.dr;
$("optAlways").disabled = !settings.ocr;
$("optOCR").onchange = () => { $("optAlways").disabled = !$("optOCR").checked; settings.ocr = $("optOCR").checked; saveSettings(); };
$("optAlways").onchange = () => { settings.always = $("optAlways").checked; saveSettings(); };
$("optDR").onchange = () => { settings.dr = $("optDR").checked; saveSettings(); };

// Fenêtre des paramètres : chaque choix s'applique tout de suite.
const dlg = $("settings");
$("openSettings").onclick = () => {
  document.querySelector(`input[name="theme"][value="${settings.theme}"]`).checked = true;
  document.querySelector(`input[name="perf"][value="${settings.perf}"]`).checked = true;
  dlg.showModal();
};
$("closeSettings").onclick = () => dlg.close();
$("doneSettings").onclick = () => dlg.close();
dlg.addEventListener("click", (e) => { if (e.target === dlg) dlg.close(); }); // clic sur le fond
document.querySelectorAll('input[name="theme"]').forEach((r) => {
  r.onchange = () => { settings.theme = r.value; applyTheme(); saveSettings(); };
});
document.querySelectorAll('input[name="perf"]').forEach((r) => {
  r.onchange = () => { settings.perf = r.value; saveSettings(); };
});
$("filter").oninput = render;
$("labelFilter").onchange = render;
$("exportCSV").onclick = () => window.exportReport("csv");
$("exportJSON").onclick = () => window.exportReport("json");
document.querySelectorAll(".tab").forEach((t) => {
  t.onclick = () => {
    state.tab = t.dataset.tab;
    document.querySelectorAll(".tab").forEach((x) => x.setAttribute("aria-selected", String(x === t)));
    render();
  };
});
// Désactive le menu contextuel et le zoom du navigateur (application, pas page web).
document.addEventListener("contextmenu", (e) => { if (!e.target.closest("input")) e.preventDefault(); });
document.addEventListener("keydown", (e) => {
  if (e.ctrlKey && ["+", "-", "=", "0", "p", "f", "r"].includes(e.key)) e.preventDefault();
  if (e.key === "F5") e.preventDefault();
  if (e.ctrlKey && e.key === ",") { e.preventDefault(); $("openSettings").click(); }
});

window.ready().then((info) => { drf.init(info); pump(); });
