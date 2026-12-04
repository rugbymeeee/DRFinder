// Interface DRFinder. Les fonctions Go (ready, poll, startScan, pickFile...) sont
// injectées par WebView2 sous Windows, ou par une petite cale (fetch vers le
// serveur local 127.0.0.1) sous macOS et Linux. La page relève elle-même les
// événements du programme (poll).
"use strict";
const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};

// ---------- icônes (SVG intégrés, trait 1.5 px, grille 16 px) ----------
const ICONS = {
  shield: '<path d="M8 1.5l5.5 2v4.2c0 3.3-2.3 5.7-5.5 6.8-3.2-1.1-5.5-3.5-5.5-6.8V3.5z"/><path d="M5.6 8.1l1.7 1.7 3.2-3.3"/>',
  folder: '<path d="M1.8 4.2c0-.6.5-1 1-1h3.4l1.5 1.6h5.5c.6 0 1 .4 1 1v6.8c0 .6-.4 1-1 1H2.8c-.5 0-1-.4-1-1z"/>',
  file: '<path d="M4 1.8h5l3.2 3.2v9.2H4z"/><path d="M9 1.8V5h3.2"/>',
  play: '<path d="M5 3.2l7.5 4.8L5 12.8z" fill="currentColor"/>',
  stop: '<rect x="4" y="4" width="8" height="8" rx="1" fill="currentColor"/>',
  search: '<circle cx="7" cy="7" r="4.3"/><path d="M10.2 10.2l3.6 3.6"/>',
  chevron: '<path d="M4.5 6.2L8 9.7l3.5-3.5"/>',
  download: '<path d="M8 2.2v8"/><path d="M4.8 7.2L8 10.4l3.2-3.2"/><path d="M2.8 13.5h10.4"/>',
  open: '<path d="M9 2.5h4.5V7"/><path d="M13.5 2.5L7.5 8.5"/><path d="M12 9.8v3.7H2.5V4H6"/>',
  copy: '<rect x="5.2" y="5.2" width="8.3" height="8.3" rx="1"/><path d="M3.2 10.8H2.5V2.5h8.3v.7"/>',
  lock: '<rect x="3" y="7" width="10" height="7" rx="1"/><path d="M5.2 7V5a2.8 2.8 0 015.6 0v2"/>',
  image: '<rect x="2" y="3" width="12" height="10" rx="1"/><circle cx="5.8" cy="6.4" r="1.1"/><path d="M2.5 12l3.6-3.4 2.4 2.3 2-1.8 3 2.7"/>',
  text: '<path d="M3 3.5h10"/><path d="M8 3.5v9"/><path d="M6 12.5h4"/>',
  check: '<circle cx="8" cy="8" r="6"/><path d="M5.3 8.2l1.9 1.9 3.6-3.8"/>',
  alert: '<path d="M8 2.2l6.2 11H1.8z"/><path d="M8 6.6v3"/><path d="M8 11.4v.1"/>',
  info: '<circle cx="8" cy="8" r="6"/><path d="M8 7.3v4"/><path d="M8 5v.1"/>',
  drop: '<path d="M8 2.5v7"/><path d="M5.2 6.8L8 9.6l2.8-2.8"/><path d="M2.5 10v3.5h11V10"/>',
  close: '<path d="M4 4l8 8"/><path d="M12 4l-8 8"/>',
  erase: '<path d="M3 4.5h10"/><path d="M6.5 4.5V3h3v1.5"/><path d="M4.5 4.5l.7 9h5.6l.7-9"/>',
};
function ico(name) {
  const s = el("span", "ico");
  s.setAttribute("aria-hidden", "true");
  s.innerHTML = '<svg viewBox="0 0 16 16">' + (ICONS[name] || "") + "</svg>";
  return s;
}
document.querySelectorAll("[data-ico]").forEach((n) => {
  n.classList.add("ico");
  n.setAttribute("aria-hidden", "true");
  n.innerHTML = '<svg viewBox="0 0 16 16">' + (ICONS[n.dataset.ico] || "") + "</svg>";
});

// ---------- réglages (enregistrés par le programme) ----------
const THEMES = ["dark", "light", "system", "siemens"];
const PERFS = ["eco", "balanced", "fast"];
const settings = Object.assign({ theme: "dark", perf: "balanced", ocr: true, always: false, dr: false, indus: true, archives: true }, window.__SETTINGS || {});
if (!THEMES.includes(settings.theme)) settings.theme = "dark";
if (!PERFS.includes(settings.perf)) settings.perf = "balanced";
const darkQuery = matchMedia("(prefers-color-scheme: dark)");

function applyTheme() {
  const t = settings.theme === "system" ? (darkQuery.matches ? "dark" : "light") : settings.theme;
  document.documentElement.dataset.theme = t;
  if (window.setDarkTitleBar) window.setDarkTitleBar(t !== "light");
}
darkQuery.addEventListener("change", () => { if (settings.theme === "system") applyTheme(); });

let saveTimer = null;
function saveSettings() {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => { if (window.saveSettings) window.saveSettings(settings); }, 250);
  updateStatusbar();
}

// ---------- niveaux ----------
// Le programme fournit pour chaque marquage son niveau (rank) : la page ne fait
// que l'afficher. Défense nationale : Très Secret, Secret (classifications) et
// Diffusion Restreinte (mention de protection). Industriel : C3, C2, C1.
const LEVELS = {
  6: { name: "Très Secret", cls: "lv-ts" },
  5: { name: "Secret", cls: "lv-s" },
  4: { name: "Diffusion Restreinte", cls: "lv-dr" },
  3: { name: "C3", cls: "lv-c3" },
  2: { name: "C2", cls: "lv-c2" },
  1: { name: "C1", cls: "lv-c1" },
  0: { name: "Autre", cls: "lv-o" },
};
const GROUPS = [
  { title: "Défense nationale", ranks: [6, 5, 4] },
  { title: "Industriel", ranks: [3, 2, 1] },
];
const labelInfo = new Map(); // libellé -> { rank, legacy }
const rankOf = (l) => (labelInfo.get(l) || { rank: 0 }).rank;
function stamp(l) {
  const i = labelInfo.get(l) || { rank: 0 };
  const s = el("span", "stamp " + LEVELS[i.rank].cls, l);
  if (i.legacy) { s.append(el("span", "old", "ancienne")); s.title = "Mention antérieure à la réforme de 2021"; }
  return s;
}

// ---------- système ----------
let platform = "windows";
const mod = (e) => e.ctrlKey || e.metaKey; // Ctrl, ou Cmd sur Mac

// ---------- état ----------
const state = {
  running: false, total: 0, done: 0, t0: 0, timer: null,
  files: new Map(),               // chemin -> fiche fichier
  view: "marked", sort: { key: "sev", dir: -1 }, selected: null,
  exported: false, // résultats exportés depuis la dernière analyse
};

const splitPath = (p) => { const i = Math.max(p.lastIndexOf("\\"), p.lastIndexOf("/")); return i < 0 ? ["", p] : [p.slice(0, i), p.slice(i + 1)]; };
const fmtTime = (ms) => { const s = Math.floor(ms / 1000); return String(Math.floor(s / 60)).padStart(2, "0") + ":" + String(s % 60).padStart(2, "0"); };
const plural = (n, one, many) => `${n} ${n > 1 ? many : one}`;

// Document d'une archive : « archive › dossier/doc.pdf ». Le nom affiché est
// celui du document, le dossier indique l'archive ; Ouvrir et Explorateur
// agissent sur l'archive (seul fichier réel sur le disque).
const ARCH_SEP = " › ";
function addFile(ev) {
  let [dir, name] = splitPath(ev.path);
  if (ev.container) {
    const inner = ev.inner || "";
    const slash = inner.lastIndexOf("/"), sep = inner.lastIndexOf(ARCH_SEP);
    let innerDir = "";
    if (slash > sep) { name = inner.slice(slash + 1); innerDir = inner.slice(0, slash); }
    else if (sep >= 0) { name = inner.slice(sep + ARCH_SEP.length); innerDir = inner.slice(0, sep); }
    else name = inner;
    dir = ev.container + (innerDir ? ARCH_SEP + innerDir : "");
  }
  const f = { path: ev.path, name, dir, findings: ev.findings || [], error: ev.error || "", detail: ev.detail || "",
    container: ev.container || "", inner: ev.inner || "", disk: ev.container || ev.path };
  f.status = f.error ? "error" : f.findings.length ? "marked" : "clean";
  f.findings.forEach((x) => labelInfo.set(x.label, { rank: x.rank || 0, legacy: !!x.legacy }));
  f.sev = f.findings.length ? Math.max(...f.findings.map((x) => x.rank || 0)) : -1;
  f.labels = [...new Set(f.findings.map((x) => x.label))].sort((a, b) => rankOf(b) - rankOf(a) || a.localeCompare(b));
  f.where = [...new Set(f.findings.map((x) => x.where))].join(", ");
  const img = f.findings.some((x) => x.source !== "texte"), txt = f.findings.some((x) => x.source === "texte");
  f.src = img && txt ? "texte+ocr" : img ? "ocr" : txt ? "texte" : "";
  state.files.set(ev.path, f);
}

function counts() {
  const c = { marked: 0, clean: 0, error: 0, all: state.files.size, bySev: [0, 0, 0, 0, 0, 0, 0] };
  state.files.forEach((f) => { c[f.status]++; if (f.status === "marked") c.bySev[f.sev]++; });
  return c;
}

// ---------- notification ----------
// actions : boutons facultatifs [{ label, ico, fn }] ; la notification reste alors plus longtemps.
function toast(msg, isErr, actions) {
  const t = $("toast");
  const body = el("div", "toast-body"); body.append(el("span", null, msg));
  if (actions && actions.length) {
    const row = el("div", "toast-actions");
    actions.forEach((a) => row.append(btn(a.ico, a.label, "", () => { t.classList.remove("show"); a.fn(); })));
    body.append(row);
  }
  t.replaceChildren(ico(isErr ? "alert" : "check"), body);
  t.classList.toggle("err", !!isErr);
  t.classList.toggle("actionable", !!(actions && actions.length));
  t.classList.add("show");
  clearTimeout(toast._t);
  const ms = actions && actions.length ? 15000 : Math.min(9000, Math.max(3500, msg.length * 55));
  toast._t = setTimeout(() => t.classList.remove("show"), ms);
}

// ---------- synthèse ----------
function setMetric(id, v) { const n = $(id); n.textContent = v; n.classList.toggle("zero", !v); }

function updateSummary() {
  const c = counts();
  setMetric("mDone", state.done);
  $("mTotal").textContent = state.total ? `sur ${state.total}` : "";
  setMetric("mMarked", c.marked);
  setMetric("mClean", c.clean);
  setMetric("mErr", c.error);
  $("cMarked").textContent = c.marked; $("cErr").textContent = c.error;
  $("cClean").textContent = c.clean; $("cAll").textContent = c.all;

  // Répartition par niveau (barre + légende chiffrée : la couleur n'est jamais seule)
  const bar = $("distBar"), leg = $("distLegend");
  bar.replaceChildren(); leg.replaceChildren();
  // Chaque fichier compte une fois, à son niveau le plus élevé.
  const parts = [6, 5, 4, 3, 2, 1, 0].filter((s) => c.bySev[s]);
  parts.forEach((s) => {
    const seg = el("span", LEVELS[s].cls); seg.style.width = (c.bySev[s] / c.marked) * 100 + "%"; bar.append(seg);
  });
  const item = (s) => {
    const it = el("span", "lg-item " + LEVELS[s].cls);
    it.append(el("i"), document.createTextNode(LEVELS[s].name + " "), el("b", null, String(c.bySev[s])));
    return it;
  };
  GROUPS.forEach((g) => {
    const grp = el("span", "lg-group"); grp.append(el("span", "lg-title", g.title));
    g.ranks.forEach((s) => grp.append(item(s))); leg.append(grp);
  });
  if (c.bySev[0]) leg.append(item(0));
  bar.setAttribute("aria-label", parts.length ? parts.map((s) => `${LEVELS[s].name} : ${c.bySev[s]}`).join(", ") : "Aucun fichier marqué");

  $("exportBtn").disabled = state.running || state.done === 0;
  $("clear").hidden = state.running || c.all === 0;
  const pr = $("progress");
  pr.classList.toggle("on", state.running);
  pr.classList.toggle("indeterminate", state.running && !state.total);
  $("bar").style.width = state.running && state.total ? (state.done / state.total) * 100 + "%" : "0"; // visible seulement pendant l'analyse
  updateStatusbar();
}

function updateStatusbar() {
  const w = { eco: "¼", balanced: "½", fast: "tous les" }[settings.perf];
  $("stWorkers").textContent = `Processeur : ${w} cœurs · priorité basse`;
  const st = $("stState");
  st.classList.toggle("run", state.running);
  if (state.running) {
    const pct = state.total ? Math.round((state.done / state.total) * 100) : 0;
    st.textContent = state.total ? `Analyse ${state.done}/${state.total} · ${pct} %` : "Recherche des fichiers…";
  }
}

// ---------- tableau ----------
function matches(f) {
  if (state.view !== "all" && f.status !== state.view) return false;
  const q = $("filter").value.trim().toLowerCase();
  if (q && !f.path.toLowerCase().includes(q)) return false;
  const lab = $("labelFilter").value;
  if (lab && !f.labels.includes(lab)) return false;
  return true;
}

function sortFiles(list) {
  const { key, dir } = state.sort;
  const rank = { marked: 10, error: 1, clean: 0 };
  const val = (f) => ({
    sev: rank[f.status] + Math.max(f.sev, 0), name: f.name.toLowerCase(),
    labels: f.labels.join(" ") || f.error, where: f.where, src: f.src,
  }[key]);
  return list.sort((a, b) => {
    const x = val(a), y = val(b);
    const c = typeof x === "number" ? x - y : String(x).localeCompare(String(y), "fr");
    return c * dir || a.name.localeCompare(b.name, "fr");
  });
}

function sevCell(f) {
  if (f.status === "error") return el("span", "sevtag err", "Erreur");
  if (f.status === "clean") return el("span", "sevtag ok", "Aucun");
  return el("span", "sevtag " + LEVELS[f.sev].cls, LEVELS[f.sev].name);
}

function row(f) {
  const tr = el("tr");
  tr.dataset.path = f.path;
  if (state.selected === f.path) tr.classList.add("selected");
  const c1 = el("td", "c-sev"); c1.append(sevCell(f));
  const c2 = el("td", "c-labels");
  if (f.status === "error") c2.append(el("span", "errtext", f.error));
  else f.labels.forEach((l) => c2.append(stamp(l)));
  c2.title = f.status === "error" ? f.error : f.labels.join(", ");
  const c3 = el("td", "c-name"); c3.append(el("span", "fname", f.name), el("span", "fdir", f.dir)); c3.title = f.path;
  const c4 = el("td", "c-where", f.where); c4.title = f.where;
  const c5 = el("td", "c-src", f.src);
  tr.append(c1, c2, c3, c4, c5);
  return tr;
}

function emptyState() {
  const c = counts();
  if (state.running && !c.all) return ["search", "Analyse en cours", "Les fichiers apparaissent ici au fur et à mesure."];
  if (!c.all) return canDrop()
    ? ["drop", "Aucune analyse", "Glissez un dossier ou un fichier dans cette fenêtre, ou utilisez Dossier / Fichier."]
    : ["shield", "Aucune analyse", "Indiquez une cible (dossier ou fichier), puis lancez l'analyse."];
  if ($("filter").value || $("labelFilter").value) return ["search", "Aucun résultat", "Aucun fichier ne correspond aux filtres."];
  return {
    marked: ["check", "Aucun fichier marqué", state.running ? "Aucun marquage pour l'instant." : "Aucun document analysé ne porte de mention de classification."],
    error: ["check", "Aucune erreur", "Tous les fichiers ont pu être lus."],
    clean: ["info", "Aucun fichier sans marquage", ""],
    all: ["search", "Aucun fichier", ""],
  }[state.view];
}

// Pendant une analyse, le tableau est redessiné au plus deux fois par seconde :
// trier et reconstruire des milliers de lignes à chaque relevé (150 ms) ferait
// ramer l'interface. Les compteurs, eux, restent à jour en continu.
let renderQueued = false, lastRender = 0;
function render() {
  if (renderQueued) return;
  renderQueued = true;
  const wait = state.running ? Math.max(0, 500 - (performance.now() - lastRender)) : 0;
  setTimeout(() => requestAnimationFrame(() => {
    renderQueued = false;
    lastRender = performance.now();
    const list = sortFiles([...state.files.values()].filter(matches));
    const frag = document.createDocumentFragment();
    list.slice(0, 3000).forEach((f) => frag.append(row(f)));
    $("rows").replaceChildren(frag);
    const e = $("empty");
    if (list.length) e.hidden = true;
    else {
      const [g, t, m] = emptyState();
      const box = el("div"); box.append(ico(g), el("strong", null, t), el("div", null, m));
      e.replaceChildren(box); e.hidden = false;
      e.classList.toggle("idle", !state.running && !state.files.size);
    }
    document.querySelectorAll(".grid th").forEach((th) => {
      if (th.dataset.sort === state.sort.key) th.setAttribute("aria-sort", state.sort.dir > 0 ? "ascending" : "descending");
      else th.removeAttribute("aria-sort");
    });
  }), wait);
}

function refreshLabelFilter() {
  const sel = $("labelFilter"), cur = sel.value;
  const labels = new Set();
  state.files.forEach((f) => f.labels.forEach((l) => labels.add(l)));
  const sorted = [...labels].sort((a, b) => rankOf(b) - rankOf(a) || a.localeCompare(b));
  if (sorted.join("|") === sel.dataset.k) return;
  sel.dataset.k = sorted.join("|");
  sel.replaceChildren(new Option("Tous les marquages", ""));
  sorted.forEach((l) => sel.add(new Option(l, l)));
  sel.value = sorted.includes(cur) ? cur : "";
}

// ---------- détail ----------
function copyText(t) {
  const ta = el("textarea"); ta.value = t; ta.style.position = "fixed"; ta.style.opacity = "0";
  document.body.append(ta); ta.select();
  let ok = false; try { ok = document.execCommand("copy"); } catch (e) { /* ignoré */ }
  ta.remove();
  toast(ok ? "Chemin copié dans le presse-papiers" : "Copie impossible", !ok);
}

function excerptNode(text, label) {
  const p = el("div", "excerpt selectable");
  const words = label.toLowerCase().split(/[\s/]+/).filter(Boolean);
  text.split(/(\s+)/).forEach((tok) => {
    const bare = tok.toLowerCase().replace(/[^a-z0-9]/g, "");
    if (bare && words.includes(bare)) p.append(el("mark", null, tok));
    else p.append(document.createTextNode(tok));
  });
  return p;
}

function btn(icon, label, cls, onClick, title) {
  const b = el("button", "btn " + (cls || ""));
  b.append(ico(icon));
  if (label) b.append(document.createTextNode(label)); else b.setAttribute("aria-label", title);
  if (title) b.title = title;
  b.onclick = onClick;
  return b;
}

function renderDetails() {
  const d = $("details");
  const f = state.selected && state.files.get(state.selected);
  if (!f) {
    const ph = el("div", "d-empty"); ph.append(el("div", null, "Sélectionnez un fichier pour afficher les occurrences trouvées."));
    d.replaceChildren(ph); return;
  }
  const head = el("div", "d-head");
  const acts = el("div", "d-actions");
  const bOpen = btn("open", f.container ? "Ouvrir l'archive" : "Ouvrir", "primary", () => window.openFile(f.disk));
  if (f.status === "error") bOpen.disabled = true;
  acts.append(bOpen, btn("folder", REVEAL[platform] || "Dossier", "", () => window.revealFile(f.disk)),
    btn("copy", "", "ghost icon", () => copyText(f.path), "Copier le chemin"));
  if (f.container && f.status === "error") bOpen.disabled = false; // l'archive elle-même s'ouvre
  const close = btn("close", "", "ghost icon d-close", closeDetails, "Fermer le détail (Échap)");
  head.append(close, el("div", "d-name selectable", f.name), el("div", "d-path selectable", f.dir), acts);

  const parts = [head];
  const kv = el("dl", "kv");
  const add = (k, v) => kv.append(el("dt", null, k), el("dd", null, v));
  add("Statut", f.status === "marked" ? `Marqué — ${LEVELS[f.sev].name}` : f.status === "error" ? "Erreur de lecture" : "Aucun marquage");
  add("Type", /\.pdf$/i.test(f.path) ? "PDF" : /\.(docx|docm|dotx)$/i.test(f.path) ? "Document Word" : "Archive");
  if (f.container) { add("Archive", f.container); add("Dans l'archive", f.inner); }
  if (f.findings.some((x) => x.legacy)) add("Mention", "ancienne (avant la réforme de 2021)");
  if (f.findings.length) add("Détection", { texte: "texte", ocr: "lecture d'image (OCR)", "texte+ocr": "texte et image" }[f.src]);
  parts.push(el("div", "d-sec", "Fichier"), kv);

  if (f.status === "error") {
    parts.push(el("div", "d-sec", "Erreur"));
    const box = el("div", "d-error"); box.append(el("strong", null, f.error));
    if (f.detail) box.append(el("code", "selectable", f.detail));
    parts.push(box);
  } else if (f.findings.length) {
    parts.push(el("div", "d-sec", plural(f.findings.length, "occurrence", "occurrences")));
    [...f.findings].sort((a, b) => (b.rank || 0) - (a.rank || 0)).forEach((x) => {
      const h = el("div", "hit"); const hh = el("div", "hit-head");
      const s = el("span", "hit-src");
      s.append(ico(x.source === "texte" ? "text" : "image"), el("span", null, x.where + (x.source === "texte" ? "" : " · OCR")));
      hh.append(stamp(x.label), s);
      h.append(hh, excerptNode(x.excerpt, x.label));
      parts.push(h);
    });
  }
  d.replaceChildren(...parts);
}

function closeDetails() { $("split").classList.remove("show-details"); }

function select(path, scroll) {
  state.selected = path;
  $("split").classList.toggle("show-details", !!path);
  if (path) $("toast").classList.remove("show"); // la notification ne masque pas le détail
  document.querySelectorAll("#rows tr.selected").forEach((r) => r.classList.remove("selected"));
  const tr = path && document.querySelector(`#rows tr[data-path="${CSS.escape(path)}"]`);
  if (tr) { tr.classList.add("selected"); if (scroll) tr.scrollIntoView({ block: "nearest" }); }
  renderDetails();
}

// ---------- événements du programme ----------
function onEvents(list) {
  let labels = false;
  for (const ev of list) {
    switch (ev.type) {
      case "total": state.total = ev.n; break;
      case "result": state.done++; addFile(ev); if (ev.findings && ev.findings.length) labels = true; break;
      case "done": finish(ev); break;
      case "ocr": setOCR(ev.ok, ev.msg); break;
      case "toast": toast(ev.msg, ev.err); break;
      case "picked": if (ev.path) setTarget(ev.path); break;
      case "dropped": onDropped(ev); break;
      case "exported": state.exported = true; break;
    }
  }
  if (labels) refreshLabelFilter();
  updateSummary();
  render();
}

function setOCR(ok, msg) {
  ["ocrChip", "ocrState"].forEach((id) => { $(id).dataset.state = ok ? "ok" : "ko"; });
  $("ocrChipText").textContent = ok ? "prêt" : "indisponible";
  $("ocrStateText").textContent = ok ? "prêt" : "indisponible";
  $("ocrChip").title = ok ? "Moteur de lecture des images prêt" : msg;
  if (!ok && msg) $("ocrDesc").textContent = msg;
}

async function pump() {
  try {
    const evs = await window.poll();
    if (evs && evs.length) onEvents(evs);
  } catch (e) { /* programme occupé : on réessaie */ }
  setTimeout(pump, state.running ? 150 : 400);
}

// ---------- analyse ----------
function setRunning(r) {
  state.running = r;
  $("start").hidden = r;
  $("stop").hidden = !r;
  ["pickFile", "pickFolder", "path", "optOCR", "optAlways", "optDR", "optIndus", "setArchives"].forEach((id) => { $(id).disabled = r; });
  if (!r) $("optAlways").disabled = !$("optOCR").checked;
}

async function start() {
  const path = $("path").value.trim().replace(/^"(.*)"$/, "$1");
  if (!path) { toast("Indiquez une cible : dossier ou fichier.", true); $("path").focus(); return; }
  disarmClear();
  Object.assign(state, { total: 0, done: 0, files: new Map(), selected: null, t0: Date.now(), exported: false });
  $("stReport").hidden = true;
  closeDetails();
  $("labelFilter").dataset.k = ""; refreshLabelFilter();
  setRunning(true);
  $("elapsed").textContent = "00:00";
  clearInterval(state.timer);
  state.timer = setInterval(() => { $("elapsed").textContent = fmtTime(Date.now() - state.t0); }, 1000);
  updateSummary(); render(); renderDetails();
  try {
    await window.startScan(path, { ocr: $("optOCR").checked, always: $("optAlways").checked, dr: $("optDR").checked, indus: $("optIndus").checked, archives: settings.archives !== false, perf: settings.perf });
  } catch (e) {
    finish({ error: String(e) });
  }
}

function finish(ev) {
  clearInterval(state.timer);
  setRunning(false);
  const t = fmtTime(Date.now() - state.t0);
  $("elapsed").textContent = t;
  const c = counts();
  const st = $("stState");
  let msg = "", isErr = false;
  if (ev.error && !ev.cancelled) { st.textContent = "Échec : " + ev.error; msg = ev.error; isErr = true; }
  else if (ev.cancelled) { st.textContent = `Arrêtée · ${state.done} fichiers en ${t}`; msg = "Analyse arrêtée."; }
  else {
    st.textContent = `Terminée · ${state.done} fichiers en ${t}`;
    msg = c.marked ? `${plural(c.marked, "fichier marqué", "fichiers marqués")} sur ${state.done}.` : "Aucun marquage trouvé.";
  }
  // Rapport PDF écrit automatiquement à la fin de chaque analyse.
  const rep = $("stReport");
  rep.hidden = !ev.report;
  if (ev.report) {
    state.exported = true; // résultats conservés : Effacer ne demande pas de confirmation
    rep.title = ev.report;
    rep.onclick = () => window.openFile(ev.report);
    const name = ev.report.split(/[\\/]/).pop();
    toast(msg + " Rapport PDF enregistré : " + name, isErr, [
      { ico: "open", label: "Ouvrir le rapport", fn: () => window.openFile(ev.report) },
      { ico: "folder", label: REVEAL[platform] || "Dossier", fn: () => window.revealFile(ev.report) },
    ]);
  } else {
    toast(ev.reportError ? msg + " " + ev.reportError : msg, isErr || !!ev.reportError);
  }
  updateSummary();
  render();
}

// ---------- navigation ----------
function showPage(name) {
  document.querySelectorAll(".tab").forEach((b) => {
    if (b.dataset.page === name) b.setAttribute("aria-current", "page"); else b.removeAttribute("aria-current");
  });
  $("page-scan").hidden = name !== "scan";
  $("page-settings").hidden = name !== "settings";
}
document.querySelectorAll(".tab").forEach((b) => { b.onclick = () => showPage(b.dataset.page); });

// ---------- câblage ----------
$("start").onclick = start;
$("stop").onclick = () => { window.stopScan(); $("stState").textContent = "Arrêt en cours…"; };
$("path").onkeydown = (e) => { if (e.key === "Enter" && !state.running) start(); };
$("clear").onclick = onClear;
$("pickFile").onclick = () => window.pickFile();
$("pickFolder").onclick = () => window.pickFolder();

$("optOCR").checked = !!settings.ocr;
$("optAlways").checked = !!settings.always;
$("optDR").checked = !!settings.dr;
$("optIndus").checked = settings.indus !== false;
$("optAlways").disabled = !settings.ocr;
$("optOCR").onchange = () => { $("optAlways").disabled = !$("optOCR").checked; settings.ocr = $("optOCR").checked; saveSettings(); };
$("optAlways").onchange = () => { settings.always = $("optAlways").checked; saveSettings(); };
$("optDR").onchange = () => { settings.dr = $("optDR").checked; saveSettings(); };
$("optIndus").onchange = () => { settings.indus = $("optIndus").checked; saveSettings(); };

$("setArchives").checked = settings.archives !== false;
$("setArchives").onchange = () => { settings.archives = $("setArchives").checked; saveSettings(); };
$("setTheme").value = settings.theme;
$("setPerf").value = settings.perf;
$("setTheme").onchange = () => { settings.theme = $("setTheme").value; applyTheme(); saveSettings(); };
$("setPerf").onchange = () => { settings.perf = $("setPerf").value; saveSettings(); };

$("filter").oninput = render;
$("labelFilter").onchange = render;
document.querySelectorAll(".seg button").forEach((t) => {
  t.onclick = () => {
    state.view = t.dataset.view;
    document.querySelectorAll(".seg button").forEach((x) => x.setAttribute("aria-selected", String(x === t)));
    render();
  };
});
document.querySelectorAll(".grid th").forEach((th) => {
  th.onclick = () => {
    const k = th.dataset.sort;
    state.sort = state.sort.key === k ? { key: k, dir: -state.sort.dir } : { key: k, dir: k === "sev" ? -1 : 1 };
    render();
  };
});
$("rows").addEventListener("click", (e) => { const tr = e.target.closest("tr"); if (tr) select(tr.dataset.path); });
$("rows").addEventListener("dblclick", (e) => {
  const tr = e.target.closest("tr"); const f = tr && state.files.get(tr.dataset.path);
  if (f && (f.status !== "error" || f.container)) window.openFile(f.disk);
});

// ---------- plein écran (F11) ----------
// Windows : la fenêtre elle-même (Go) ; navigateur : API Fullscreen.
let fullOn = false;
async function toggleFull() {
  if (typeof window.toggleFullscreen === "function") { fullOn = !!(await window.toggleFullscreen()); return; }
  try {
    if (document.fullscreenElement) await document.exitFullscreen();
    else await document.documentElement.requestFullscreen();
  } catch (_) { /* refusé par le navigateur */ }
}
document.addEventListener("fullscreenchange", () => { fullOn = false; }); // Échap géré par le navigateur

const menu = $("exportMenu");
const closeMenu = () => { menu.hidden = true; $("exportBtn").setAttribute("aria-expanded", "false"); };
$("exportBtn").onclick = (e) => {
  e.stopPropagation();
  menu.hidden = !menu.hidden;
  $("exportBtn").setAttribute("aria-expanded", String(!menu.hidden));
};
menu.querySelectorAll("button").forEach((b) => { b.onclick = () => { closeMenu(); window.exportReport(b.dataset.fmt); }; });
document.addEventListener("click", closeMenu);

document.addEventListener("keydown", (e) => {
  const k = e.key.toLowerCase();
  if (mod(e) && ["+", "-", "=", "0", "p", "r"].includes(k)) e.preventDefault();
  if (e.key === "F5") e.preventDefault();
  if (e.key === "F11") { e.preventDefault(); toggleFull(); return; }
  if (e.key === "Escape") {
    closeMenu();
    if (fullOn) { toggleFull(); return; }
    if ($("split").classList.contains("show-details")) { closeDetails(); return; }
  }
  if (mod(e) && k === ",") { e.preventDefault(); showPage("settings"); return; }
  if (mod(e) && k === "f") { e.preventDefault(); showPage("scan"); $("filter").focus(); return; }
  if ($("page-scan").hidden) return;
  const f = state.selected && state.files.get(state.selected);
  if (mod(e) && k === "o" && f && (f.status !== "error" || f.container)) { e.preventDefault(); window.openFile(f.disk); return; }
  if (mod(e) && k === "e" && f) { e.preventDefault(); window.revealFile(f.disk); return; }
  if (e.target.matches("input, select")) return;
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    const rows = [...document.querySelectorAll("#rows tr")];
    if (!rows.length) return;
    e.preventDefault();
    let i = rows.findIndex((r) => r.dataset.path === state.selected);
    i = e.key === "ArrowDown" ? Math.min(rows.length - 1, i + 1) : Math.max(0, i - 1);
    select(rows[i].dataset.path, true);
  }
  if (e.key === "Enter" && f && (f.status !== "error" || f.container)) { e.preventDefault(); window.openFile(f.disk); }
});
// ---------- glisser-déposer ----------
// Sous Windows, un dossier ou un fichier déposé dans la fenêtre devient la
// cible. La page joint des objets File à un message (WebView2 113+) et le
// programme en lit le chemin. Un dossier ne peut pas être joint lui-même : la
// page y prend un fichier et indique de combien de niveaux remonter. Sans
// interception, le navigateur intégré ouvrirait l'élément à la place de l'interface.
const DROP_MSG = "drfinder:drop:";
const canDrop = () => platform === "windows" &&
  !!(window.chrome && chrome.webview && typeof chrome.webview.postMessageWithAdditionalObjects === "function");
const hasFiles = (e) => !!e.dataTransfer && Array.from(e.dataTransfer.types || []).includes("Files");
let dragTimer = null, dropWatch = null;
function setDragging(on) {
  document.body.classList.toggle("dragging", on);
  $("dropOverlay").hidden = !on;
}
["dragenter", "dragover"].forEach((type) => window.addEventListener(type, (e) => {
  e.preventDefault();
  e.stopPropagation();
  if (!e.dataTransfer) return;
  // « copy » : le dépôt a lieu et l'on peut expliquer un refus ; « none » le bloquerait sans message.
  e.dataTransfer.dropEffect = hasFiles(e) ? "copy" : "none";
  if (hasFiles(e) && canDrop() && !state.running) {
    setDragging(true);
    clearTimeout(dragTimer); // dragover se répète tant que l'élément survole la fenêtre
    dragTimer = setTimeout(() => setDragging(false), 250);
  }
}, true));
window.addEventListener("drop", (e) => {
  e.preventDefault();
  e.stopPropagation();
  clearTimeout(dragTimer);
  setDragging(false);
  if (!hasFiles(e)) return;
  if (state.running) { toast("Analyse en cours : arrêtez-la ou attendez la fin avant de changer de cible.", true); return; }
  if (!canDrop()) {
    toast(platform === "windows"
      ? "Glisser-déposer indisponible (composant WebView2 trop ancien) : glissez sur l'icône de DRFinder.exe, ou utilisez Dossier / Fichier."
      : "Utilisez les boutons Dossier / Fichier, ou collez le chemin dans le champ Cible.", true);
    return;
  }
  // Les entrées doivent être lues pendant l'événement : après, la liste est vidée.
  const entries = Array.from(e.dataTransfer.items || [])
    .filter((it) => it.kind === "file")
    .map((it) => (it.webkitGetAsEntry ? it.webkitGetAsEntry() : null));
  const plain = Array.from(e.dataTransfer.files || []);
  sendDrop(entries, plain).catch((err) => toast("Dépôt impossible : " + (err && err.message || err), true));
}, true);

const readEntries = (dir) => new Promise((resolve, reject) => {
  const reader = dir.createReader(), out = [];
  const next = () => reader.readEntries((batch) => {
    if (!batch.length) resolve(out); else { out.push(...batch); next(); }
  }, reject);
  next();
});
const entryFile = (en) => new Promise((resolve, reject) => en.file(resolve, reject));

// firstFile cherche un fichier dans le dossier, au plus près (parcours en largeur).
async function firstFile(dir) {
  let level = [dir], budget = 5000;
  for (let depth = 1; level.length && depth <= 16 && budget > 0; depth++) {
    const next = [];
    for (const d of level) {
      const list = await readEntries(d);
      budget -= list.length;
      const f = list.find((x) => x.isFile);
      if (f) return { file: await entryFile(f), depth };
      next.push(...list.filter((x) => x.isDirectory));
      if (budget <= 0) break;
    }
    level = next;
  }
  return null;
}

async function sendDrop(entries, plain) {
  const files = [], depths = [];
  let emptyDirs = 0;
  for (let i = 0; i < entries.length; i++) {
    const en = entries[i];
    if (en && en.isDirectory) {
      const f = await firstFile(en);
      if (f) { files.push(f.file); depths.push(f.depth); } else emptyDirs++;
    } else if (en && en.isFile) {
      // Le File de la liste d'origine est le plus sûr à joindre ; sinon celui de l'entrée.
      files.push(plain.find((x) => x.name === en.name) || await entryFile(en));
      depths.push(0);
    }
  }
  if (!entries.length && plain.length) { files.push(...plain); plain.forEach(() => depths.push(0)); }
  if (!files.length) {
    toast(emptyDirs ? "Dossier vide : rien à analyser." : "Élément non reconnu : utilisez Dossier / Fichier.", true);
    return;
  }
  chrome.webview.postMessageWithAdditionalObjects(DROP_MSG + JSON.stringify(depths), files);
  clearTimeout(dropWatch);
  dropWatch = setTimeout(() => toast("Le programme n'a pas reçu l'élément déposé : utilisez Dossier / Fichier, ou glissez sur l'icône de DRFinder.exe.", true), 4000);
}

function setTarget(p) {
  $("path").value = p;
  const t = document.querySelector(".target");
  t.classList.remove("flash");
  void t.offsetWidth; // relance l'animation
  t.classList.add("flash");
  $("path").focus();
}

function onDropped(ev) {
  clearTimeout(dropWatch);
  const items = ev.items || [];
  const pick = items.find((x) => x.ok);
  if (!pick) {
    toast(items.length
      ? "Seuls les dossiers, les documents PDF ou Word et les archives peuvent être analysés."
      : `Emplacement de l'élément déposé illisible (${ev.received || 0} chemin reçu sur ${ev.total || 0}) : utilisez Dossier / Fichier.`, true);
    return;
  }
  setTarget(pick.path);
  const name = splitPath(pick.path)[1] || pick.path;
  if (ev.total > 1) {
    toast(`${ev.total} éléments déposés : seul « ${name} » est retenu. Pour tout analyser, déposez leur dossier.`);
  } else {
    toast(`Cible : ${name} ${pick.dir ? "(dossier)" : ""} — lancez l'analyse avec Entrée.`);
  }
}

// ---------- effacer ----------
// Repart de zéro : résultats, filtres et cible. Si des résultats n'ont pas été
// exportés, un second clic (dans les 4 s) confirme l'effacement.
let clearArmed = null;
function disarmClear() {
  clearTimeout(clearArmed);
  clearArmed = null;
  $("clear").classList.remove("confirm");
  $("clearText").textContent = "Effacer";
}
function onClear() {
  if (state.running) return;
  const c = counts();
  if (c.marked + c.error > 0 && !state.exported && !clearArmed) {
    $("clear").classList.add("confirm");
    $("clearText").textContent = "Confirmer l'effacement";
    clearArmed = setTimeout(disarmClear, 4000);
    return;
  }
  disarmClear();
  if (window.clearResults) window.clearResults().catch(() => {});
  clearInterval(state.timer);
  $("stReport").hidden = true;
  closeDetails();
  Object.assign(state, { total: 0, done: 0, files: new Map(), selected: null, t0: 0, exported: false });
  labelInfo.clear();
  $("labelFilter").dataset.k = ""; refreshLabelFilter();
  $("filter").value = "";
  $("path").value = "";
  $("elapsed").textContent = "--:--";
  $("stState").textContent = "Prêt";
  updateSummary(); render(); renderDetails();
  $("path").focus();
  toast("Résultats effacés : prêt pour une nouvelle analyse.");
}

document.addEventListener("contextmenu", (e) => { if (!e.target.closest("input, .selectable")) e.preventDefault(); });

// ---------- démarrage ----------
applyTheme();
updateSummary();
render();
renderDetails();
// Textes propres au système (Windows, macOS ou Linux).
const REVEAL = { windows: "Explorateur", darwin: "Finder", linux: "Dossier" };
const OCR_NAME = { windows: "OCR intégré à Windows", darwin: "OCR intégré à macOS (Vision)", linux: "tesseract" };
function applyPlatform(p) {
  platform = p || "windows";
  const os = { windows: "Windows", darwin: "macOS", linux: "Linux" }[platform] || "système";
  $("path").placeholder = { darwin: "/Users/nom/Documents ou un fichier", linux: "/home/nom/Documents ou un fichier" }[platform] || $("path").placeholder;
  $("ocrDesc").textContent = `${OCR_NAME[platform] || "OCR"}. Vérifié à la première image rencontrée.`;
  $("ocrChip").title = `Moteur de lecture des images (${OCR_NAME[platform] || "OCR"})`;
  $("setTheme").querySelector('option[value="system"]').textContent = "Selon " + os;
  document.querySelectorAll("[data-os]").forEach((n) => { n.textContent = os; });
  document.querySelectorAll("[data-reveal]").forEach((n) => { n.textContent = REVEAL[platform] || "dossier"; });
  if (platform === "darwin") document.querySelectorAll("kbd[data-mod]").forEach((n) => { n.textContent = "⌘"; });
  document.querySelectorAll("[data-only]").forEach((n) => { n.hidden = n.dataset.only !== (platform === "windows" ? "windows" : "browser"); });
  if (!canDrop()) document.querySelectorAll(".drop-badge").forEach((n) => { n.hidden = true; });
  render(); // texte de l'état vide selon le système
}

window.ready().then((info) => {
  applyPlatform(info.platform);
  $("version").textContent = "v" + info.version;
  $("about").textContent = `DRFinder ${info.version} · analyse locale des PDF et DOCX · ${OCR_NAME[platform] || "OCR"}`;
  if (info.path) $("path").value = info.path;
  pump();
});
