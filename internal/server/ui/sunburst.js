// Zoomable sunburst drawn with plain SVG. Each ring is one folder level;
// clicking a folder eases the view so that folder fills the full circle.
(function () {
  "use strict";

  const NS = "http://www.w3.org/2000/svg";
  const TAU = Math.PI * 2;
  const BASES = ["#ff6b5e", "#ff9248", "#f5c04a", "#e8577e", "#ffb27a", "#c95b8f", "#ff8f70", "#f2a541", "#d9667a", "#ffd08a", "#ef7f5f", "#b8578a"];
  const REST = "#6d4a78";
  const reduced = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  function hexToHsl(hex) {
    const n = parseInt(hex.slice(1), 16);
    const r = (n >> 16) / 255, g = ((n >> 8) & 255) / 255, b = (n & 255) / 255;
    const mx = Math.max(r, g, b), mn = Math.min(r, g, b);
    let h = 0, s = 0;
    const l = (mx + mn) / 2;
    if (mx !== mn) {
      const d = mx - mn;
      s = l > 0.5 ? d / (2 - mx - mn) : d / (mx + mn);
      if (mx === r) h = (g - b) / d + (g < b ? 6 : 0);
      else if (mx === g) h = (b - r) / d + 2;
      else h = (r - g) / d + 4;
      h *= 60;
    }
    return [h, s * 100, l * 100];
  }
  const hsl = (h, s, l) => `hsl(${((h % 360) + 360) % 360.0} ${Math.max(0, Math.min(100, s)).toFixed(1)}% ${Math.max(0, Math.min(100, l)).toFixed(1)}%)`;

  // colorize assigns every node a colour: top-level folders take a sunset
  // base, deeper levels lighten towards peach.
  function colorize(root) {
    root.color = "transparent";
    (root.children || []).forEach((c, i) => paint(c, c.rest ? null : hexToHsl(BASES[i % BASES.length]), 1, i));
  }
  function paint(n, base, depth, idx) {
    if (n.rest || !base) {
      n.color = getComputedStyle(document.documentElement).getPropertyValue("--muted-ring").trim() || REST;
    } else {
      const [h, s, l] = base;
      const shift = depth === 1 ? 0 : ((idx % 3) - 1) * 5;
      n.color = hsl(h + shift + (depth - 1) * 3, s - (depth - 1) * 5 - (n.dir ? 0 : 10), l + (depth - 1) * 6.5);
    }
    (n.children || []).forEach((c, i) => paint(c, base && !c.rest ? base : null, depth + 1, i));
  }

  function partition(root) {
    const all = [];
    (function walk(n, x0, x1, depth, parent) {
      n.x0 = x0; n.x1 = x1; n.depth = depth; n.parent = parent;
      all.push(n);
      const kids = n.children || [];
      const sum = kids.reduce((a, c) => a + c.size, 0) || 1;
      const span = n.size > 0 ? Math.min(1, sum / n.size) : 0;
      let x = x0;
      for (const c of kids) {
        const w = (x1 - x0) * span * (c.size / sum);
        walk(c, x, x + w, depth + 1, n);
        x += w;
      }
    })(root, 0, 1, 0, null);
    return all;
  }

  function arcPath(a0, a1, r0, r1) {
    const pad = Math.min(0.006, (a1 - a0) / 4);
    a0 += pad; a1 -= pad;
    if (a1 - a0 >= TAU - 0.0001) a1 = a0 + TAU - 0.0001;
    const large = a1 - a0 > Math.PI ? 1 : 0;
    const p = (a, r) => `${(Math.sin(a) * r).toFixed(2)},${(-Math.cos(a) * r).toFixed(2)}`;
    return `M${p(a0, r1)}A${r1},${r1} 0 ${large} 1 ${p(a1, r1)}L${p(a1, r0)}A${r0},${r0} 0 ${large} 0 ${p(a0, r0)}Z`;
  }

  const ease = (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);

  function el(name, attrs, parent) {
    const e = document.createElementNS(NS, name);
    for (const k in attrs) e.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(e);
    return e;
  }

  function create(svg, opts) {
    const o = Object.assign({ radius: 290, center: 0.26, rings: 4, labels: true, interactive: true, format: String, onFocus() {}, onHover() {} }, opts);
    const R = o.radius, R0 = R * o.center, W = (R - R0) / o.rings;
    let root = null, nodes = [], focus = null, rootLabel = "";
    let view = { x0: 0, x1: 1, d: 0 }, sweep = 1, anim = 0;

    const gArcs = el("g", {}, svg);
    const gText = el("g", {}, svg);
    let center = null, cSize, cName, cUp;
    if (o.interactive) {
      center = el("g", { class: "center", role: "button", tabindex: "0", "aria-label": "Step out" }, svg);
      el("circle", { class: "center-disc", r: R0 - 6 }, center);
      cSize = el("text", { class: "c-size", "text-anchor": "middle", y: 6 }, center);
      cName = el("text", { class: "c-name", "text-anchor": "middle", y: 28 }, center);
      cUp = el("text", { class: "c-up", "text-anchor": "middle", y: -30 }, center);
      center.addEventListener("click", () => up());
    } else {
      el("circle", { r: R0 - 3, fill: "url(#sunCore)" }, svg);
      const defs = el("defs", {}, svg);
      const g = el("radialGradient", { id: "sunCore" }, defs);
      el("stop", { offset: "0", "stop-color": "#ffd08a" }, g);
      el("stop", { offset: ".7", "stop-color": "#ff9248" }, g);
      el("stop", { offset: "1", "stop-color": "#e8577e", "stop-opacity": ".85" }, g);
    }

    function setData(tree, label) {
      const keep = focus ? focus.path : "";
      root = tree; rootLabel = label || "";
      root.name = rootLabel;
      colorize(root);
      nodes = partition(root);
      gArcs.textContent = ""; gText.textContent = "";
      for (const n of nodes) {
        if (n === root) continue;
        n.el = el("path", { class: "arc", fill: n.color }, gArcs);
        n.el.__node = n;
        if (o.labels) n.tx = el("text", { "text-anchor": "middle", dy: "0.35em" }, gText);
      }
      const target = find(keep) || root;
      focus = target;
      view = { x0: target.x0, x1: target.x1, d: target.depth };
      if (!anim && !reduced() && sweep === 1 && !svg.__drawn) { sweep = 0; intro(); }
      svg.__drawn = true;
      draw();
      updateCenter();
      o.onFocus(focus);
    }

    function find(path) {
      if (!root) return null;
      if (!path) return root;
      return nodes.find((n) => n.dir && !n.rest && n.path === path) || null;
    }

    function intro() {
      const t0 = performance.now();
      const step = (t) => {
        sweep = ease(Math.min(1, (t - t0) / 1100));
        draw();
        if (sweep < 1) requestAnimationFrame(step);
      };
      requestAnimationFrame(step);
    }

    function draw() {
      const span = view.x1 - view.x0 || 1;
      for (const n of nodes) {
        if (n === root) continue;
        const a0 = Math.max(0, Math.min(1, (n.x0 - view.x0) / span)) * TAU * sweep;
        const a1 = Math.max(0, Math.min(1, (n.x1 - view.x0) / span)) * TAU * sweep;
        const ring = n.depth - view.d;
        const vis = ring > 0.02 && ring < o.rings + 0.98 && a1 - a0 > 0.0015;
        if (!vis) { n.el.setAttribute("d", ""); n.el.style.display = "none"; if (n.tx) n.tx.style.display = "none"; n.shown = false; continue; }
        const r0 = Math.max(R0, R0 + (ring - 1) * W);
        const r1 = Math.max(r0 + 1, R0 + ring * W - 1.5);
        const op = Math.min(1, ring) * Math.max(0, Math.min(1, o.rings + 1 - ring));
        n.el.style.display = "";
        n.el.setAttribute("d", arcPath(a0, a1, r0, r1));
        n.el.style.opacity = op.toFixed(3);
        n.shown = op > 0.5;
        if (n.tx) label(n, a0, a1, r0, r1, op);
      }
    }

    function label(n, a0, a1, r0, r1, op) {
      const mid = (a0 + a1) / 2, rm = (r0 + r1) / 2;
      const arcLen = (a1 - a0) * rm;
      const name = n.rest ? (n.files === 1 ? "1 file" : n.files + " items") : n.name;
      let max = Math.floor((arcLen - 8) / 6.4);
      let text = null, radial = false;
      if (max >= 4) {
        text = name.length > max ? name.slice(0, max - 1) + "…" : name;
      } else if (arcLen > 13) {
        max = Math.floor((r1 - r0 - 8) / 6.4);
        if (max >= 4) { text = name.length > max ? name.slice(0, max - 1) + "…" : name; radial = true; }
      }
      if (!text || op < 0.6) { n.tx.style.display = "none"; return; }
      const deg = (mid * 180) / Math.PI;
      const x = Math.sin(mid) * rm, y = -Math.cos(mid) * rm;
      let rot;
      if (radial) rot = deg - 90 + (deg > 180 ? 180 : 0);
      else rot = deg + (deg > 90 && deg < 270 ? 180 : 0);
      n.tx.style.display = "";
      n.tx.setAttribute("transform", `translate(${x.toFixed(1)},${y.toFixed(1)}) rotate(${rot.toFixed(1)})`);
      n.tx.style.opacity = op;
      if (n.tx.textContent !== text) n.tx.textContent = text;
    }

    function zoomTo(target) {
      if (!target || !target.dir || target.rest) return;
      focus = target;
      updateCenter();
      o.onFocus(focus);
      const from = Object.assign({}, view), to = { x0: target.x0, x1: target.x1, d: target.depth };
      if (reduced()) { view = to; draw(); return; }
      const t0 = performance.now(), id = ++anim;
      const step = (t) => {
        if (id !== anim) return;
        const k = ease(Math.min(1, (t - t0) / 750));
        view = { x0: from.x0 + (to.x0 - from.x0) * k, x1: from.x1 + (to.x1 - from.x1) * k, d: from.d + (to.d - from.d) * k };
        draw();
        if (k < 1) requestAnimationFrame(step); else anim = 0;
      };
      requestAnimationFrame(step);
    }

    function up() { if (focus && focus.parent) zoomTo(focus.parent); }

    function updateCenter() {
      if (!center || !focus) return;
      cSize.textContent = o.format(focus.size);
      const nm = focus === root ? rootLabel.split(/[\\/]/).filter(Boolean).pop() || rootLabel : focus.name;
      cName.textContent = nm.length > 18 ? nm.slice(0, 17) + "…" : nm;
      cUp.textContent = focus.parent ? "↑ step out" : "";
      center.style.cursor = focus.parent ? "pointer" : "default";
    }

    function ancestry(n) { const s = new Set(); for (let p = n; p; p = p.parent) s.add(p); return s; }

    if (o.interactive) {
      gArcs.addEventListener("click", (e) => {
        const n = e.target.__node;
        if (!n) return;
        if (n.dir && !n.rest && (n.children || []).length) zoomTo(n);
      });
      gArcs.addEventListener("mousemove", (e) => {
        const n = e.target.__node;
        if (!n) return;
        const keep = ancestry(n);
        for (const m of nodes) if (m.el) { m.el.classList.toggle("dim", !keep.has(m)); m.el.classList.toggle("hot", m === n); }
        o.onHover(n, e);
      });
      gArcs.addEventListener("mouseleave", () => {
        for (const m of nodes) if (m.el) m.el.classList.remove("dim", "hot");
        o.onHover(null);
      });
    }

    return {
      setData,
      focusPath(path) { const t = find(path); if (t && t !== focus) zoomTo(t); return t; },
      up,
      get focus() { return focus; },
      get root() { return root; },
    };
  }

  window.Sunburst = { create, colorize, BASES };
})();
