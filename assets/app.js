(() => {
  const THEME_KEY = "rwiki-color-scheme";
  const metaScheme = document.querySelector('meta[name="color-scheme"]');
  const darkMql = window.matchMedia("(prefers-color-scheme: dark)");

  function getStoredScheme() {
    try {
      const v = localStorage.getItem(THEME_KEY);
      return v === "light" || v === "dark" ? v : null;
    } catch {
      return null;
    }
  }

  function getResolvedScheme() {
    const stored = getStoredScheme();
    if (stored) return stored;
    return darkMql.matches ? "dark" : "light";
  }

  function applySchemeMeta(stored) {
    if (!metaScheme) return;
    metaScheme.content = stored ?? "light dark";
  }

  // Two-state toggle following modern dark-mode-toggle semantics:
  // Target = opposite of currently rendered scheme; if target matches OS default, remove stored override.
  const themeBtn = document.getElementById("theme-toggle");
  if (themeBtn) {
    themeBtn.addEventListener("click", () => {
      const currentRendered = getResolvedScheme();
      const target = currentRendered === "dark" ? "light" : "dark";
      const systemScheme = darkMql.matches ? "dark" : "light";
      let nextStored = null;
      if (target !== systemScheme) {
        nextStored = target;
        try { localStorage.setItem(THEME_KEY, target); } catch {}
      } else {
        try { localStorage.removeItem(THEME_KEY); } catch {}
      }
      applySchemeMeta(nextStored);
      void renderMermaidDiagrams();
    });
  }

  window.addEventListener("storage", (event) => {
    if (event.key !== THEME_KEY) return;
    applySchemeMeta(getStoredScheme());
    void renderMermaidDiagrams();
  });

  // React to OS theme changes (never clears explicit stored preference)
  darkMql.addEventListener("change", () => {
    if (!getStoredScheme()) {
      void renderMermaidDiagrams();
    }
  });

  // Sidebar quick filter
  const filterInput = document.getElementById("sidebar-filter");
  if (filterInput) {
    filterInput.addEventListener("input", () => {
      const q = filterInput.value.trim().toLowerCase();
      const nav = document.getElementById("desktop-nav");
      if (!nav) return;
      const links = nav.querySelectorAll("a.nav-link");
      links.forEach((a) => {
        const match = !q || (a.textContent || "").toLowerCase().includes(q);
        a.style.display = match ? "" : "none";
      });
      const groups = nav.querySelectorAll("details.nav-group");
      groups.forEach((g) => {
        if (!q) {
          g.style.display = "";
          return;
        }
        const anyVisible = Array.from(g.querySelectorAll("a.nav-link")).some(
          (a) => a.style.display !== "none",
        );
        g.style.display = anyVisible ? "" : "none";
        if (anyVisible) g.open = true;
      });
    });
  }

  // Copy code buttons
  document.querySelectorAll("[data-copy-code]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const block = btn.closest(".code-block");
      const code = block?.querySelector("pre code")?.textContent ?? "";
      if (!code) return;
      try {
        await navigator.clipboard.writeText(code);
        const orig = btn.textContent;
        btn.textContent = "已复制";
        setTimeout(() => { btn.textContent = orig; }, 1600);
      } catch {
        btn.textContent = "复制失败";
        setTimeout(() => { btn.textContent = "复制"; }, 1600);
      }
    });
  });

  // TOC active scroll-spy
  const tocLinks = Array.from(document.querySelectorAll(".toc-item a"));
  if (tocLinks.length > 0 && "IntersectionObserver" in window) {
    const headingEls = tocLinks
      .map((a) => document.getElementById((a.getAttribute("href") || "").slice(1)))
      .filter(Boolean);
    const linkById = new Map(
      tocLinks.map((a) => [(a.getAttribute("href") || "").slice(1), a]),
    );
    const tocObserver = new IntersectionObserver(
      (entries) => {
        const visible = entries
          .filter((e) => e.isIntersecting)
          .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (visible.length > 0) {
          const activeId = visible[0].target.id;
          tocLinks.forEach((a) => a.classList.remove("is-active"));
          linkById.get(activeId)?.classList.add("is-active");
        }
      },
      { rootMargin: "-64px 0px -72% 0px", threshold: 0 },
    );
    headingEls.forEach((el) => tocObserver.observe(el));
  }

  // Search Modal Dialog (closedby="any" + Safari fallback + keyboard nav)
  const searchDialog = document.getElementById("search-dialog");
  const searchOpenBtn = document.getElementById("search-open");
  const searchCloseBtn = document.getElementById("search-close");
  const searchInput = document.getElementById("search-input");
  const searchResults = document.getElementById("search-results");
  let selectedIdx = 0;

  function openSearch() {
    if (!searchDialog) return;
    if (!searchDialog.open) searchDialog.showModal();
    if (searchInput) {
      searchInput.focus();
      searchInput.select();
    }
    renderSearchResults(searchInput?.value ?? "");
  }

  if (searchOpenBtn) searchOpenBtn.addEventListener("click", openSearch);
  if (searchCloseBtn) searchCloseBtn.addEventListener("click", () => searchDialog?.close());

  // Mandatory light-dismiss fallback for browsers without closedby (Safari)
  if (searchDialog && !("closedBy" in HTMLDialogElement.prototype)) {
    searchDialog.addEventListener("click", (event) => {
      if (event.target !== searchDialog) return;
      const rect = searchDialog.getBoundingClientRect();
      const inside =
        rect.top <= event.clientY &&
        event.clientY <= rect.top + rect.height &&
        rect.left <= event.clientX &&
        event.clientX <= rect.left + rect.width;
      if (!inside) searchDialog.close();
    });
  }

  document.addEventListener("keydown", (event) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
      event.preventDefault();
      openSearch();
      return;
    }
    if (
      event.key === "/" &&
      !event.metaKey &&
      !event.ctrlKey &&
      !event.altKey &&
      !(document.activeElement instanceof HTMLInputElement) &&
      !(document.activeElement instanceof HTMLTextAreaElement)
    ) {
      event.preventDefault();
      openSearch();
    }
  });

  function scoreDoc(doc, terms) {
    const title = (doc.title || "").toLowerCase();
    const summary = (doc.summary || "").toLowerCase();
    const tags = (doc.tags || []).join(" ").toLowerCase();
    const headings = (doc.headings || []).join(" ").toLowerCase();
    const text = (doc.text || "").toLowerCase();
    let score = 0;
    for (const t of terms) {
      let matched = false;
      if (title.includes(t)) { score += 12; matched = true; }
      if (headings.includes(t)) { score += 6; matched = true; }
      if (tags.includes(t)) { score += 5; matched = true; }
      if (summary.includes(t)) { score += 4; matched = true; }
      if (text.includes(t)) { score += 2; matched = true; }
      if (!matched) return 0;
    }
    return score;
  }

  function buildSnippet(doc, firstTerm) {
    const source = doc.summary || doc.text || "";
    if (!firstTerm) return source.slice(0, 140);
    const lower = (doc.text || "").toLowerCase();
    const pos = lower.indexOf(firstTerm);
    if (pos === -1) return source.slice(0, 140);
    const start = Math.max(0, pos - 40);
    const end = Math.min(doc.text.length, pos + 110);
    return (start > 0 ? "…" : "") + doc.text.slice(start, end) + (end < doc.text.length ? "…" : "");
  }

  function renderSearchResults(query) {
    if (!searchResults) return;
    const docs = Array.isArray(window.__RWIKI_SEARCH_INDEX__)
      ? window.__RWIKI_SEARCH_INDEX__
      : [];
    const q = query.trim().toLowerCase();
    const terms = q ? q.split(/\s+/).filter(Boolean) : [];
    const hits = terms.length === 0
      ? docs.slice(0, 10)
      : docs
          .map((d) => ({ doc: d, score: scoreDoc(d, terms) }))
          .filter((x) => x.score > 0)
          .sort((a, b) => b.score - a.score)
          .slice(0, 16)
          .map((x) => x.doc);

    selectedIdx = 0;
    if (hits.length === 0) {
      searchResults.innerHTML = '<div class="search-empty">未找到匹配的文档条目</div>';
      return;
    }
    searchResults.innerHTML = "";
    hits.forEach((doc, idx) => {
      const a = document.createElement("a");
      a.className = "search-hit" + (idx === 0 ? " is-selected" : "");
      a.href = doc.href;
      const tEl = document.createElement("div");
      tEl.className = "search-hit-title";
      tEl.textContent = doc.title;
      const mEl = document.createElement("div");
      mEl.className = "search-hit-meta";
      mEl.textContent = doc.id + (doc.kind ? " · " + doc.kind : "");
      const sEl = document.createElement("div");
      sEl.className = "search-hit-snippet";
      sEl.textContent = buildSnippet(doc, terms[0] || "");
      a.append(tEl, mEl, sEl);
      searchResults.appendChild(a);
    });
  }

  if (searchInput) {
    searchInput.addEventListener("input", () => renderSearchResults(searchInput.value));
    searchInput.addEventListener("keydown", (event) => {
      const links = Array.from(searchResults?.querySelectorAll(".search-hit") ?? []);
      if (links.length === 0) return;
      if (event.key === "ArrowDown") {
        event.preventDefault();
        selectedIdx = (selectedIdx + 1) % links.length;
      } else if (event.key === "ArrowUp") {
        event.preventDefault();
        selectedIdx = (selectedIdx - 1 + links.length) % links.length;
      } else if (event.key === "Enter") {
        event.preventDefault();
        links[selectedIdx]?.click();
        return;
      } else {
        return;
      }
      links.forEach((el, idx) => el.classList.toggle("is-selected", idx === selectedIdx));
      links[selectedIdx]?.scrollIntoView({ block: "nearest" });
    });
  }

  // Mobile Navigation Drawer (<dialog> + scroll-snap + IntersectionObserver + fallbacks)
  const drawer = document.getElementById("mobile-drawer");
  const drawerOpenBtn = document.getElementById("drawer-open");
  const drawerCloseBtn = document.getElementById("drawer-close");
  const scroller = drawer?.querySelector(".Drawer-scroller");
  const sheet = drawer?.querySelector(".Drawer-sheet");

  if (drawer && drawerOpenBtn && drawerCloseBtn && scroller && sheet) {
    async function openDrawer() {
      drawer.showModal();
      if (!CSS.supports("scroll-initial-target", "nearest")) {
        scroller.scrollTo({ left: scroller.offsetWidth, behavior: "instant" });
        await new Promise((r) =>
          requestAnimationFrame(() => requestAnimationFrame(r)),
        );
      }
      scroller.scrollTo({ left: 0, behavior: "auto" });
    }

    function closeDrawer() {
      scroller.scrollTo({ left: scroller.offsetWidth, behavior: "auto" });
    }

    if (!CSS.supports("animation-timeline: scroll()")) {
      scroller.addEventListener("scroll", () => {
        const w = sheet.offsetWidth || 1;
        const ratio = Math.max(0, Math.min(1, 1 - scroller.scrollLeft / w));
        drawer.style.setProperty("--drawer-backdrop", String(ratio));
      });
    }

    const visibleThreshold = Math.min(0.05, 1 / Math.max(window.innerWidth, 320));
    const drawerObserver = new IntersectionObserver(
      (entries) => {
        const entry = entries[entries.length - 1];
        if (!entry) return;
        if (entry.intersectionRatio < visibleThreshold && drawer.open) {
          drawer.close();
          drawerOpenBtn.setAttribute("aria-expanded", "false");
        }
        if (entry.intersectionRatio === 1) {
          drawerOpenBtn.setAttribute("aria-expanded", "true");
        }
      },
      { root: drawer, threshold: [visibleThreshold, 1] },
    );
    drawerObserver.observe(sheet);

    drawerOpenBtn.addEventListener("click", openDrawer);
    drawerCloseBtn.addEventListener("click", closeDrawer);
    drawer.addEventListener("click", (event) => {
      if (!sheet.contains(event.target)) closeDrawer();
    });
    drawer.addEventListener("cancel", (event) => {
      if (event.cancelable) {
        event.preventDefault();
        closeDrawer();
      }
    });
  }

  // Progressive Mermaid rendering (gracefully keeps code block if offline)
  let mermaidModPromise = null;
  let mermaidRenderSeq = 0;

  async function renderMermaidDiagrams() {
    const blocks = Array.from(document.querySelectorAll(".mermaid-card"));
    if (blocks.length === 0) return;

    // Cache original source on first pass
    for (const card of blocks) {
      if (!card.dataset.mermaidSrc) {
        const pre = card.querySelector("pre.mermaid");
        if (pre) card.dataset.mermaidSrc = pre.textContent ?? "";
      }
    }

    try {
      if (!mermaidModPromise) {
        mermaidModPromise = import(
          "https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs"
        );
      }
      const mod = await mermaidModPromise;
      const mermaid = mod.default ?? mod;
      const theme = getResolvedScheme() === "dark" ? "dark" : "default";
      mermaid.initialize({
        startOnLoad: false,
        theme,
        securityLevel: "strict",
        fontFamily: "inherit",
      });
      for (const card of blocks) {
        const src = card.dataset.mermaidSrc;
        if (!src) continue;
        try {
          mermaidRenderSeq += 1;
          const { svg } = await mermaid.render("rwiki-mmd-" + mermaidRenderSeq, src);
          const existingPre = card.querySelector("pre.mermaid");
          let container = card.querySelector(".mermaid-rendered");
          if (!container) {
            container = document.createElement("div");
            container.className = "mermaid-rendered";
            card.appendChild(container);
          }
          container.innerHTML = svg;
          if (existingPre) existingPre.style.display = "none";
        } catch {
          // Leave clean code block fallback visible for this diagram
        }
      }
    } catch {
      // Offline or diagram syntax edge case: leave clean styled code fallback visible
    }
  }

  void renderMermaidDiagrams();
})();
