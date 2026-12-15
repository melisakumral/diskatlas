// diskatlas dashboard: hash-routed pages over one JSON snapshot, kept
// fresh by a server-sent event stream.
(function () {
  "use strict";

  const $ = (s) => document.querySelector(s);
  const PAGES = ["overview", "sunburst", "largest", "duplicates", "types", "about"];
  const KIND_COLORS = {
    video: "#ff6b5e", image: "#ff9248", audio: "#f5c04a", archive: "#e8577e", "disk image": "#c95b8f",
    document: "#ffc49b", code: "#9a7bd1", data: "#d9667a", other: "#8d6f8a",
  };

  // Token: taken from ?token= once, then kept for this tab only.
  const params = new URLSearchParams(location.search);
  let token = params.get("token") || sessionStorage.getItem("diskatlas-token") || "";
  if (params.get("token")) {
    sessionStorage.setItem("diskatlas-token", token);
    params.delete("token");
    const q = params.toString();
    history.replaceState(null, "", location.pathname + (q ? "?" + q : "") + location.hash);
  }

  let snap = null, lgTab = "files", sb = null, ovSun = null, sideSun = null;

  // ---------- formatting ----------
  function fmtSize(n) {
    if (n < 0) return "-" + fmtSize(-n);
    if (n < 1024) return n + " B";
    const u = ["KB", "MB", "GB", "TB", "PB"];
    let v = n / 1024, i = 0;
    while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
    return (v >= 100 ? v.toFixed(0) : v >= 10 ? v.toFixed(1) : v.toFixed(2)) + " " + u[i];
  }
  const fmtNum = (n) => Number(n || 0).toLocaleString("en-US");
  const pct = (a, b) => (b > 0 ? (a * 100) / b : 0);
  function fmtAge(days) {
    if (days >= 365) { const y = Math.floor(days / 365); return y + (y === 1 ? " year" : " years"); }
    if (days >= 30) { const m = Math.floor(days / 30); return m + (m === 1 ? " month" : " months"); }
    if (days >= 1) return days + (days === 1 ? " day" : " days");
    return "today";
  }
  const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  function splitPath(p) {
    const i = p.lastIndexOf("/");
    return i < 0 ? ["", p] : [p.slice(0, i + 1), p.slice(i + 1)];
  }
  const pathHTML = (p) => { const [d, b] = splitPath(p); return `<span class="dir">${esc(d)}</span>${esc(b)}`; };
  const kindColor = (k) => KIND_COLORS[k] || KIND_COLORS.other;
  const chip = (k) => `<span class="chip" style="color:${kindColor(k)};border-color:${kindColor(k)}55">${esc(k)}</span>`;

  // ---------- networking ----------
  async function api(path, opts) {
    const res = await fetch(path, Object.assign({ headers: { "X-Diskatlas-Token": token }, cache: "no-store" }, opts));
    if (res.status === 401) throw new Error("unauthorized");
    return res;
  }

  async function load() {
    try {
      const res = await api("/api/state");
      snap = await res.json();
      render();
    } catch (e) {
      setStatus("error", e.message === "unauthorized" ? "Open the link printed by diskatlas serve (token missing)" : "Cannot reach diskatlas");
    }
  }

  function connect() {
    const es = new EventSource("/api/events?token=" + encodeURIComponent(token));
    let last = -1;
    es.addEventListener("state", (e) => {
      const d = JSON.parse(e.data);
      if (d.version !== last) { last = d.version; load(); }
    });
    es.addEventListener("progress", (e) => {
      const d = JSON.parse(e.data);
      const what = d.phase === "hashing" ? "Comparing look-alike files" : "Reading folders";
      setStatus("scanning", `Scanning · ${fmtNum(d.files)} files`);
      $("#scan-progress").textContent = `${what} · ${fmtNum(d.files)} files · ${fmtNum(d.dirs)} folders · ${fmtSize(d.bytes)}`;
      $("#rescan").disabled = true;
      $("#rescan").classList.add("busy");
    });
    es.onerror = () => setStatus("error", "Reconnecting…");
  }

  function setStatus(kind, text) {
    const s = $("#status");
    s.className = "status " + kind;
    $("#status-text").textContent = text;
  }

  // ---------- rendering ----------
  function render() {
    if (!snap) return;
    $("#root-label").textContent = snap.root;
    $("#demo-tag").hidden = !snap.demo;
    const ready = snap.status === "ready" || (snap.status === "error" && snap.tree);
    $("#scanning").hidden = ready;
    $(".pages").hidden = !ready;
    const busy = snap.status === "scanning";
    $("#rescan").disabled = busy;
    $("#rescan").classList.toggle("busy", busy);
    if (snap.status === "error") setStatus("error", "Scan failed: " + snap.error);
    else if (busy) setStatus("scanning", "Scanning…");
    else setStatus("ready", "Scanned " + new Date(snap.scannedAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) + " · " + (snap.scan.durationMs + snap.scan.hashMs) + " ms");
    if (!ready) return;
    const groups = snap.dupes.stats.groups;
    $("#nav-dupes").textContent = groups ? groups : "";
    renderOverview();
    renderSunburst();
    renderLargest();
    renderDupes();
    renderTypes();
    renderAbout();
  }

  const clone = (t) => JSON.parse(JSON.stringify(t));

  function renderOverview() {
    const t = snap.totals;
    $("#ov-total").textContent = fmtSize(t.bytes);
    $("#ov-sub").textContent = `${fmtNum(t.files)} files in ${fmtNum(t.dirs)} folders · scanned with ${snap.scan.workers} workers`;
    const tree = clone(snap.tree);
    Sunburst.colorize(tree);
    const kids = (tree.children || []).slice(0, 9);
    $("#ov-stack").innerHTML = kids.map((c, i) => `<span title="${esc(c.rest ? "other" : c.name)} ${fmtSize(c.size)}" style="flex:${Math.max(c.size, 1)};background:${c.color};animation-delay:${i * 60}ms"></span>`).join("");
    $("#ov-legend").innerHTML = kids.slice(0, 7).map((c) => `<li><i style="background:${c.color}"></i>${esc(c.rest ? "other" : c.name)} <b>${pct(c.size, t.bytes).toFixed(0)}%</b></li>`).join("");

    if (!ovSun) ovSun = Sunburst.create($("#ov-sun"), { radius: 105, center: 0.27, rings: 3, labels: false, interactive: false });
    ovSun.setData(clone(snap.tree), snap.root);
    if (!sideSun) {
      const s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      s.setAttribute("viewBox", "-55 -55 110 110");
      $("#side-ring").appendChild(s);
      sideSun = Sunburst.create(s, { radius: 52, center: 0.3, rings: 2, labels: false, interactive: false });
    }
    sideSun.setData(clone(snap.tree), snap.root);

    // KPI: reclaimable with a donut of its share.
    const share = pct(t.reclaimable, t.bytes);
    $("#kpi-reclaim").textContent = fmtSize(t.reclaimable);
    $("#kpi-reclaim-sub").textContent = t.duplicateFiles ? `${fmtNum(t.duplicateFiles)} files in ${snap.dupes.stats.groups} copy groups` : "no duplicate files";
    $("#kpi-dupe-donut").innerHTML = donutMini(share);
    // KPI: stale bytes with an age column spark.
    $("#kpi-stale").textContent = fmtSize(t.staleBytes);
    $("#kpi-stale-sub").textContent = `${fmtNum(t.staleFiles)} files untouched ${fmtAge(snap.staleAfterDays)}+`;
    $("#kpi-age-bars").innerHTML = sparkBars(snap.ages.map((a) => a.bytes), ["#ffc49b", "#ffb27a", "#ff9248", "#ff6b5e", "#e8577e", "#b2457f"]);
    // KPI: largest folder with its top-level share.
    const top = (tree.children || []).find((c) => c.dir && !c.rest);
    $("#kpi-folder").textContent = top ? fmtSize(top.size) : "–";
    $("#kpi-folder-sub").textContent = top ? `${top.name}/ · ${pct(top.size, t.bytes).toFixed(1)}% of all` : "";
    $("#kpi-folder-spark").innerHTML = sparkLine(snap.topDirs.filter((d) => d.depth === 1).map((d) => d.size));
    $("#kpi-files").textContent = fmtNum(t.files);
    const avg = t.files ? t.bytes / t.files : 0;
    $("#kpi-files-sub").textContent = `average ${fmtSize(Math.round(avg))} · ${fmtNum(t.dirs)} folders`;
    $("#kpi-size-hist").innerHTML = sparkBars(snap.sizes.map((s) => s.files), null);

    const maxAge = Math.max(1, ...snap.ages.map((a) => a.bytes));
    const ageCols = ["#ffc49b", "#ffb27a", "#ff9248", "#ff6b5e", "#e8577e", "#b2457f"];
    $("#ov-ages").innerHTML = snap.ages.map((a, i) => `<div class="col-bar"><b>${fmtSize(a.bytes)}</b><div class="bar" style="height:${Math.max(2, (a.bytes / maxAge) * 100)}%;background:linear-gradient(180deg, ${ageCols[i]}, ${ageCols[i]}aa);animation-delay:${i * 70}ms"></div><span>${a.label}</span></div>`).join("");

    const tf = snap.topFiles.slice(0, 5), mx = tf.length ? tf[0].size : 1;
    $("#ov-top").innerHTML = tf.length ? tf.map((f, i) => `<li><span class="path" title="${esc(f.path)}">${esc(f.path)}</span><span class="size">${fmtSize(f.size)}</span><span class="meter"><i style="width:${(f.size / mx) * 100}%;animation-delay:${i * 80}ms"></i></span></li>`).join("") : empty("No files yet", "This folder holds no files.");
  }

  function donutMini(share) {
    const r = 15, c = 2 * Math.PI * r, f = Math.max(0.02, Math.min(1, share / 100));
    return `<circle cx="18" cy="18" r="${r}" fill="none" stroke="var(--surface-2)" stroke-width="5"/>` +
      `<circle cx="18" cy="18" r="${r}" fill="none" stroke="#ff6b5e" stroke-width="5" stroke-linecap="round" stroke-dasharray="${(c * f).toFixed(2)} ${c.toFixed(2)}" transform="rotate(-90 18 18)"/>` +
      `<text x="18" y="21.5" text-anchor="middle" font-size="9" font-weight="700" fill="var(--text)">${share < 10 ? share.toFixed(1) : share.toFixed(0)}%</text>`;
  }
  function sparkBars(vals, colors) {
    const mx = Math.max(1, ...vals), w = 72 / vals.length;
    return vals.map((v, i) => {
      const h = Math.max(1.5, (v / mx) * 26);
      const col = colors ? colors[i % colors.length] : `hsl(${20 + i * 7} 95% ${62 + i * 2}%)`;
      return `<rect x="${(i * w + 1).toFixed(1)}" y="${(28 - h).toFixed(1)}" width="${(w - 2).toFixed(1)}" height="${h.toFixed(1)}" rx="1.5" fill="${col}"/>`;
    }).join("");
  }
  function sparkLine(vals) {
    if (vals.length < 2) vals = [vals[0] || 0, vals[0] || 0];
    const mx = Math.max(1, ...vals), step = 72 / (vals.length - 1);
    const pts = vals.map((v, i) => `${(i * step).toFixed(1)},${(26 - (v / mx) * 24).toFixed(1)}`);
    return `<defs><linearGradient id="spk" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ff9248" stop-opacity=".45"/><stop offset="1" stop-color="#ff9248" stop-opacity="0"/></linearGradient></defs>` +
      `<path d="M0,28 L${pts.join(" L")} L72,28 Z" fill="url(#spk)"/><polyline points="${pts.join(" ")}" fill="none" stroke="#ff9248" stroke-width="1.8" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>`;
  }

  // ---------- sunburst page ----------
  function renderSunburst() {
    if (!sb) {
      const tip = $("#sb-tip");
      sb = Sunburst.create($("#sunburst"), {
        format: fmtSize,
        onFocus: (n) => {
          sideFor(n);
          crumbs(n);
          const want = "#/sunburst" + (n.path ? "/" + n.path.split("/").map(encodeURIComponent).join("/") : "");
          if (currentPage() === "sunburst" && location.hash !== want) history.replaceState(null, "", want);
        },
        onHover: (n, e) => {
          if (!n) { tip.hidden = true; return; }
          const box = $(".sb-chart").getBoundingClientRect();
          const name = n.rest ? `${n.files} smaller items in ${n.path || "the root"}` : n.path || snap.root;
          tip.innerHTML = `<b>${esc(name)}</b>${fmtSize(n.size)} <span>· ${pct(n.size, snap.totals.bytes).toFixed(1)}% of all${n.dir && !n.rest ? " · " + fmtNum(n.files) + " files" : ""}</span>`;
          tip.hidden = false;
          const x = Math.min(e.clientX - box.left + 16, box.width - 290);
          tip.style.left = x + "px";
          tip.style.top = (e.clientY - box.top + 14) + "px";
        },
      });
    }
    const p = hashFocus(); // read first: setData rewrites the hash for the current focus
    sb.setData(clone(snap.tree), snap.root);
    if (p) sb.focusPath(p);
  }

  function hashFocus() {
    const m = location.hash.match(/^#\/sunburst\/(.+)$/);
    return m ? m[1].split("/").map(decodeURIComponent).join("/") : "";
  }

  function sideFor(n) {
    const isRoot = !n.parent;
    $("#sb-name").textContent = isRoot ? snap.root : n.path + "/";
    $("#sb-meta").innerHTML = [
      [fmtSize(n.size), "size"],
      [pct(n.size, snap.totals.bytes).toFixed(1) + "%", "of everything"],
      [fmtNum(n.files), "files"],
      [fmtNum(n.dirs), "folders"],
    ].map(([b, s]) => `<div><b>${b}</b><span>${s}</span></div>`).join("");
    const kids = n.children || [];
    $("#sb-kids").innerHTML = kids.length ? kids.slice(0, 40).map((c, i) => {
      const nm = c.rest ? (c.name === "files" ? `${c.files} files` : `${c.files} smaller items`) : c.name + (c.dir ? "/" : "");
      const can = c.dir && !c.rest && (c.children || []).length;
      return `<li class="${can ? "" : "file"}" data-i="${i}"><i style="background:${c.color}"></i><span class="n" title="${esc(nm)}">${esc(nm)}</span><span class="s">${fmtSize(c.size)}</span><span class="m"><em style="width:${pct(c.size, n.size)}%;background:${c.color}"></em></span></li>`;
    }).join("") : `<li class="file"><span class="n" style="grid-column:1/4;color:var(--muted)">Nothing below this folder.</span></li>`;
    $("#sb-kids").onclick = (e) => {
      const li = e.target.closest("li[data-i]");
      if (!li) return;
      const c = kids[+li.dataset.i];
      if (c && c.dir && !c.rest && (c.children || []).length) sb.focusPath(c.path);
    };
  }

  function crumbs(n) {
    const chain = [];
    for (let p = n; p; p = p.parent) chain.unshift(p);
    const nav = $("#sb-crumbs");
    nav.innerHTML = chain.map((c, i) => `${i ? '<span class="sep">/</span>' : ""}<button type="button" data-p="${esc(c.path)}">${esc(i ? c.name : snap.root)}</button>`).join("");
    nav.onclick = (e) => { const b = e.target.closest("button"); if (b) sb.focusPath(b.dataset.p); };
  }

  // ---------- largest ----------
  function renderLargest() {
    const tbl = $("#lg-table");
    let head, rows, hint;
    if (lgTab === "dirs") {
      const list = snap.topDirs;
      const mx = list.length ? list[0].size : 1;
      hint = "Folders ranked by everything inside them. Click one to open it in the sunburst.";
      head = `<div class="row head"><span>#</span><span>Folder</span><span>Size</span><span class="r">Files</span><span class="r">Share</span></div>`;
      rows = list.map((d, i) => `<div class="row" style="animation-delay:${Math.min(i, 20) * 18}ms"><span class="rank">${i + 1}</span><span class="p"><a href="#/sunburst/${d.path.split("/").map(encodeURIComponent).join("/")}" title="${esc(d.path)}">${pathHTML(d.path)}/</a></span><span class="sz">${fmtSize(d.size)}<i style="width:${(d.size / mx) * 100}%"></i></span><span class="r">${fmtNum(d.files)}</span><span class="r">${pct(d.size, snap.totals.bytes).toFixed(1)}%</span></div>`);
    } else {
      const stale = lgTab === "stale";
      const list = stale ? snap.stale : snap.topFiles;
      const mx = list.length ? list[0].size : 1;
      hint = stale
        ? `Files not modified for ${fmtAge(snap.staleAfterDays)} or more: ${fmtSize(snap.totals.staleBytes)} in ${fmtNum(snap.totals.staleFiles)} files.`
        : "The biggest individual files, wherever they live.";
      head = `<div class="row head"><span>#</span><span>File</span><span>Size</span><span>Kind</span><span class="r">Modified</span></div>`;
      rows = list.map((f, i) => `<div class="row" style="animation-delay:${Math.min(i, 20) * 18}ms"><span class="rank">${i + 1}</span><span class="p" title="${esc(f.path)}">${pathHTML(f.path)}</span><span class="sz">${fmtSize(f.size)}<i style="width:${(f.size / mx) * 100}%"></i></span><span>${chip(f.kind)}</span><span class="r">${fmtAge(f.ageDays)} ago</span></div>`);
    }
    $("#lg-hint").textContent = hint;
    tbl.innerHTML = rows.length ? head + rows.join("") : empty(lgTab === "stale" ? "Nothing gathering dust" : "Nothing here", lgTab === "stale" ? "Every file was modified recently." : "This folder is empty.");
  }

  // ---------- duplicates ----------
  function renderDupes() {
    const st = snap.dupes.stats;
    const stages = [
      ["Files considered", st.files, "#9a7bd1"],
      ["Same size", st.sizeMatched, "#e8577e"],
      ["Same quick hash", st.partialMatch, "#ff6b5e"],
      ["Same SHA-256", st.confirmed, "#f5c04a"],
    ];
    const mx = Math.max(1, st.files);
    $("#dup-funnel").innerHTML = stages.map(([l, v, c], i) => `<div class="stage"><span>${l}</span><div class="track"><i style="width:${Math.max(1.5, (v / mx) * 100)}%;background:${c};animation-delay:${i * 120}ms"></i></div><b>${fmtNum(v)}</b></div>`).join("") +
      `<p class="hint">${fmtSize(st.bytesRead)} read to confirm ${fmtNum(st.confirmed)} files${st.hardlinksSeen ? ` · ${st.hardlinksSeen} hard links ignored` : ""}${st.unreadable ? ` · ${st.unreadable} unreadable` : ""}.</p>`;
    const share = pct(st.reclaimable, snap.totals.bytes);
    const r = 70, c = 2 * Math.PI * r, f = Math.max(0.005, Math.min(1, share / 100));
    $("#dup-ring").innerHTML = `<svg viewBox="0 0 170 170"><defs><linearGradient id="rg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#e8577e"/><stop offset="1" stop-color="#f5c04a"/></linearGradient></defs>` +
      `<circle cx="85" cy="85" r="${r}" fill="none" stroke="var(--surface-2)" stroke-width="14"/>` +
      `<circle cx="85" cy="85" r="${r}" fill="none" stroke="url(#rg)" stroke-width="14" stroke-linecap="round" stroke-dasharray="${(c * f).toFixed(1)} ${c.toFixed(1)}" transform="rotate(-90 85 85)"/>` +
      `<text x="85" y="86" text-anchor="middle" font-size="24" font-weight="700" fill="var(--text)">${fmtSize(st.reclaimable)}</text>` +
      `<text x="85" y="108" text-anchor="middle" font-size="11" fill="var(--muted)">${share.toFixed(1)}% of the scan</text></svg>`;
    $("#dup-reclaim-sub").textContent = st.groups ? `${st.groups} groups · ${fmtNum(st.confirmed)} files` : "No copies found";
    const gs = snap.dupes.groups;
    $("#dup-groups").innerHTML = gs.length ? gs.map((g, i) => {
      // Suggest keeping the copy with the shortest path; it is usually the original.
      const keep = g.paths.reduce((a, p) => (p.length < a.length ? p : a), g.paths[0]);
      const [, base] = splitPath(g.paths.find((p) => p !== keep) || keep);
      return `<article class="group glass" style="animation-delay:${Math.min(i, 12) * 40}ms"><header><span class="copies">×${g.paths.length}</span><div style="min-width:0"><h4 title="${esc(base)}">${esc(base)}</h4><span class="gsub">${fmtSize(g.size)} each</span></div><span class="gfree">${fmtSize(g.reclaimable)}<small>to free</small></span></header>` +
        `<ul>${g.paths.map((p) => `<li class="${p === keep ? "keep" : ""}" title="${esc(p)}">${esc(p)}</li>`).join("")}</ul><div class="hash">sha256 ${g.sha256}</div></article>`;
    }).join("") + (st.groups > gs.length ? `<p class="more">Showing the ${gs.length} groups that free the most space of ${st.groups}. Run <code>diskatlas dupes</code> for all.</p>` : "")
      : empty("Every file is one of a kind", "No two files share the same content.", true);
  }

  // ---------- types ----------
  function renderTypes() {
    const kinds = snap.types.kinds, total = snap.totals.bytes || 1;
    const svg = $("#ty-donut");
    let a = 0, html = "";
    const R = 112, r = 74;
    for (const k of kinds) {
      const span = (k.bytes / total) * Math.PI * 2;
      if (span > 0.002) html += `<path d="${ring(a, a + span, r, R)}" fill="${kindColor(k.kind)}"><title>${esc(k.kind)} ${fmtSize(k.bytes)}</title></path>`;
      a += span;
    }
    html += `<text class="d-size" text-anchor="middle" y="6">${fmtSize(snap.totals.bytes)}</text><text class="d-label" text-anchor="middle" y="28">${kinds.length} kinds</text>`;
    svg.innerHTML = html;
    $("#ty-legend").innerHTML = kinds.map((k) => `<li><i style="background:${kindColor(k.kind)}"></i><span>${esc(k.kind)}</span><b>${fmtSize(k.bytes)}</b><span style="flex:none;width:44px;text-align:right">${pct(k.bytes, total).toFixed(1)}%</span></li>`).join("");
    const mxb = Math.max(1, ...snap.sizes.map((s) => s.files));
    $("#ty-bands").innerHTML = snap.sizes.map((s, i) => `<div class="band"><span>${s.label}</span><div class="track"><i style="width:${(s.files / mxb) * 100}%;animation-delay:${i * 60}ms"></i></div><b>${fmtNum(s.files)} <small>· ${fmtSize(s.bytes)}</small></b></div>`).join("");
    $("#ty-kinds").innerHTML = kinds.map((k, i) => {
      const mx = k.top.length ? k.top[0].bytes : 1;
      return `<article class="kind glass" style="--c:${kindColor(k.kind)};animation-delay:${i * 50}ms"><header><h3>${esc(k.kind)}</h3><strong>${fmtSize(k.bytes)}</strong></header><p class="ksub">${fmtNum(k.files)} files · ${pct(k.bytes, total).toFixed(1)}%</p>` +
        k.top.map((e) => `<div class="ext"><code>${e.ext ? "." + esc(e.ext) : "none"}</code><div class="track"><i style="width:${(e.bytes / mx) * 100}%"></i></div><b>${fmtSize(e.bytes)}</b></div>`).join("") + `</article>`;
    }).join("");
  }

  function ring(a0, a1, r0, r1) {
    const p = (a, r) => `${(Math.sin(a) * r).toFixed(2)},${(-Math.cos(a) * r).toFixed(2)}`;
    if (a1 - a0 >= Math.PI * 2 - 1e-4) a1 = a0 + Math.PI * 2 - 1e-4;
    const pad = Math.min(0.012, (a1 - a0) / 4);
    a0 += pad; a1 -= pad;
    const l = a1 - a0 > Math.PI ? 1 : 0;
    return `M${p(a0, r1)}A${r1},${r1} 0 ${l} 1 ${p(a1, r1)}L${p(a1, r0)}A${r0},${r0} 0 ${l} 0 ${p(a0, r0)}Z`;
  }

  // ---------- about ----------
  function renderAbout() {
    const s = snap.scan;
    const facts = [
      ["Folder", snap.demo ? snap.root + " (synthetic)" : snap.root],
      ["Walk", s.durationMs + " ms"],
      ["Duplicate check", s.hashMs + " ms"],
      ["Workers", s.workers],
      ["Symbolic links", s.followSymlinks ? "followed, loops guarded" : "not followed"],
      ["Links skipped", fmtNum(s.symlinksSkipped)],
      ["Link loops avoided", fmtNum(s.loopsAvoided)],
      ["Special entries skipped", fmtNum(s.special)],
      ["Unreadable entries", fmtNum(s.errorCount)],
      ["Stale after", fmtAge(snap.staleAfterDays)],
    ];
    $("#ab-facts").innerHTML = facts.map(([k, v]) => `<dt>${k}</dt><dd title="${esc(v)}">${esc(v)}</dd>`).join("");
  }

  // ---------- empty states ----------
  function empty(title, text, sun) {
    const art = sun
      ? `<svg viewBox="0 0 180 120"><defs><linearGradient id="es" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#f5c04a"/><stop offset="1" stop-color="#ff6b5e"/></linearGradient></defs><circle cx="90" cy="78" r="34" fill="url(#es)" opacity=".9"/><g stroke="#ff9248" stroke-width="3" stroke-linecap="round" opacity=".6"><path d="M90 20v10M40 50l8 6M140 50l-8 6M26 82h12M142 82h12"/></g><path d="M10 96c30-10 50-10 80 0s50 10 80 0v24H10z" fill="var(--surface-2)"/></svg>`
      : `<svg viewBox="0 0 180 120"><rect x="40" y="30" width="100" height="70" rx="10" fill="var(--surface-2)" stroke="var(--line-2)"/><path d="M40 46h100" stroke="var(--line-2)"/><circle cx="90" cy="72" r="14" fill="none" stroke="#ff9248" stroke-width="3"/><path d="M100 82l10 10" stroke="#ff9248" stroke-width="3" stroke-linecap="round"/></svg>`;
    return `<div class="empty">${art}<h3>${esc(title)}</h3><p>${esc(text)}</p></div>`;
  }

  // ---------- routing ----------
  function currentPage() {
    const m = location.hash.match(/^#\/([a-z]+)/);
    return m && PAGES.includes(m[1]) ? m[1] : "overview";
  }
  function route() {
    const page = currentPage();
    document.querySelectorAll(".page").forEach((p) => p.classList.toggle("active", p.id === "page-" + page));
    document.querySelectorAll(".nav a").forEach((a) => a.classList.toggle("active", a.dataset.page === page));
    document.title = "diskatlas · " + $("#page-" + page).dataset.title;
    if (page === "sunburst" && sb && snap) {
      const p = hashFocus();
      sb.focusPath(p);
    }
  }

  // ---------- wiring ----------
  $("#lg-tabs").addEventListener("click", (e) => {
    const b = e.target.closest("button[data-tab]");
    if (!b) return;
    lgTab = b.dataset.tab;
    document.querySelectorAll("#lg-tabs button").forEach((x) => x.setAttribute("aria-selected", x === b ? "true" : "false"));
    if (snap) renderLargest();
  });

  async function rescan() {
    try {
      const res = await api("/api/rescan", { method: "POST" });
      if (res.status === 409) toast("A scan is already running");
      else toast("Scanning again…");
    } catch (e) { toast("Rescan failed: " + e.message); }
  }
  $("#rescan").addEventListener("click", rescan);

  function applyTheme(t) {
    document.documentElement.dataset.theme = t;
    localStorage.setItem("diskatlas-theme", t);
    if (snap) render();
  }
  $("#theme").addEventListener("click", () => applyTheme(document.documentElement.dataset.theme === "dark" ? "light" : "dark"));
  const saved = localStorage.getItem("diskatlas-theme") || params.get("theme");
  if (saved === "light" || saved === "dark") document.documentElement.dataset.theme = saved;

  let toastTimer = 0;
  function toast(msg) {
    const t = $("#toast");
    t.textContent = msg;
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { t.hidden = true; }, 2200);
  }

  document.addEventListener("keydown", (e) => {
    if (e.target.closest("input, textarea") || e.metaKey || e.ctrlKey || e.altKey) return;
    const n = parseInt(e.key, 10);
    if (n >= 1 && n <= PAGES.length) location.hash = "#/" + PAGES[n - 1];
    else if (e.key === "r" || e.key === "R") rescan();
    else if (e.key === "t" || e.key === "T") $("#theme").click();
    else if (e.key === "Escape" && currentPage() === "sunburst" && sb) sb.up();
  });

  window.addEventListener("hashchange", route);
  route();
  load().then(connect);
})();
