// Small progressive enhancements: theme toggle, formulas, diagrams, code copy
// buttons and the Ctrl+K quick finder. Every page works without this file.
(function () {
  "use strict";

  var root = document.documentElement;
  var base = root.getAttribute("data-base") || "";

  function isDark() {
    return root.classList.contains("dark");
  }

  // ---- theme ----
  var themeBtn = document.querySelector("[data-theme-toggle]");
  if (themeBtn) {
    themeBtn.addEventListener("click", function () {
      var dark = !isDark();
      root.classList.toggle("dark", dark);
      try { localStorage.setItem("theme", dark ? "dark" : "light"); } catch (e) {}
      if (window.mermaid) renderDiagrams(true);
    });
  }

  // ---- formulas (KaTeX, loaded with defer before this file) ----
  function renderMath() {
    if (!window.katex) return;
    document.querySelectorAll(".math-inline, .math-display").forEach(function (el) {
      if (el.getAttribute("data-rendered")) return;
      try {
        window.katex.render(el.textContent, el, {
          displayMode: el.classList.contains("math-display"),
          throwOnError: false
        });
        el.setAttribute("data-rendered", "1");
      } catch (e) { /* leave the source text in place */ }
    });
  }
  renderMath();

  // ---- diagrams (Mermaid) ----
  function renderDiagrams(retheme) {
    if (!window.mermaid) return;
    if (!retheme && !document.querySelector("pre.mermaid")) return;
    window.mermaid.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      theme: isDark() ? "dark" : "default"
    });
    if (retheme) {
      // Re-render from the saved source so the new theme applies.
      document.querySelectorAll("pre.mermaid[data-src]").forEach(function (el) {
        el.removeAttribute("data-processed");
        el.textContent = el.getAttribute("data-src");
      });
    } else {
      document.querySelectorAll("pre.mermaid").forEach(function (el) {
        el.setAttribute("data-src", el.textContent);
      });
    }
    window.mermaid.run({ querySelector: "pre.mermaid" });
  }
  renderDiagrams(false);

  // ---- code copy buttons ----
  document.querySelectorAll(".code-block").forEach(function (block) {
    var pre = block.querySelector("pre");
    if (!pre || !navigator.clipboard) return;
    var btn = document.createElement("button");
    btn.type = "button";
    btn.className = "code-copy";
    btn.textContent = "复制";
    btn.addEventListener("click", function () {
      navigator.clipboard.writeText(pre.innerText).then(function () {
        btn.textContent = "已复制";
        setTimeout(function () { btn.textContent = "复制"; }, 1500);
      });
    });
    block.appendChild(btn);
  });

  // ---- Ctrl+K quick finder ----
  var dialog = document.querySelector("[data-search-dialog]");
  var input = document.querySelector("[data-search-input]");
  var list = document.querySelector("[data-search-results]");
  var openBtn = document.querySelector("[data-search-open]");
  if (!dialog || !input || !list) return;

  var index = null;
  var items = [];
  var active = 0;

  function loadIndex() {
    if (index) return Promise.resolve(index);
    return fetch(base + "/search.json")
      .then(function (r) { return r.json(); })
      .then(function (data) { index = data; return data; })
      .catch(function () { index = []; return index; });
  }

  function score(item, q) {
    var t = item.t.toLowerCase();
    var a = (item.a || "").toLowerCase();
    if (t === q) return 100;
    if (t.indexOf(q) === 0) return 80;
    if (t.indexOf(q) >= 0) return 60;
    if (a.indexOf(q) >= 0) return 40;
    return 0;
  }

  function render() {
    list.textContent = "";
    if (items.length === 0) {
      var empty = document.createElement("li");
      empty.className = "empty";
      empty.textContent = input.value ? "没有匹配的内容" : "输入关键词开始搜索";
      list.appendChild(empty);
      return;
    }
    items.forEach(function (item, i) {
      var li = document.createElement("li");
      li.setAttribute("aria-selected", i === active ? "true" : "false");
      var a = document.createElement("a");
      a.href = item.u;
      a.textContent = item.t;
      var kind = document.createElement("span");
      kind.className = "kind";
      kind.textContent = item.k;
      a.appendChild(kind);
      if (item.s) {
        var sub = document.createElement("span");
        sub.className = "sub";
        sub.textContent = item.s;
        a.appendChild(sub);
      }
      li.appendChild(a);
      li.addEventListener("mouseenter", function () { active = i; render(); });
      list.appendChild(li);
    });
  }

  function search() {
    var q = input.value.trim().toLowerCase();
    if (!q) { items = []; active = 0; render(); return; }
    loadIndex().then(function (data) {
      items = data
        .map(function (it) { return { item: it, s: score(it, q) }; })
        .filter(function (x) { return x.s > 0; })
        .sort(function (x, y) { return y.s - x.s; })
        .slice(0, 30)
        .map(function (x) { return x.item; });
      active = 0;
      render();
    });
  }

  function open() {
    if (dialog.open) return;
    dialog.showModal();
    input.value = "";
    items = [];
    render();
    input.focus();
    loadIndex();
  }

  input.addEventListener("input", search);
  input.addEventListener("keydown", function (e) {
    if (e.key === "ArrowDown") {
      active = Math.min(active + 1, items.length - 1);
      render();
      e.preventDefault();
    } else if (e.key === "ArrowUp") {
      active = Math.max(active - 1, 0);
      render();
      e.preventDefault();
    } else if (e.key === "Enter" && items[active]) {
      window.location.href = items[active].u;
    }
  });
  document.addEventListener("keydown", function (e) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      open();
    }
  });
  if (openBtn) openBtn.addEventListener("click", open);
  dialog.addEventListener("click", function (e) {
    if (e.target === dialog) dialog.close();
  });
})();
