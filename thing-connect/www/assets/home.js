(() => {
  "use strict";
  const i18n = window.SiteI18n;
  const t = i18n.t;
  const boardPreview = document.querySelector("#stage-boards");
  const boardPreviewStatus = document.querySelector("#stage-board-state");
  const boardPreviewCopy = document.querySelector("#stage-board-copy");
  const boardControls = document.querySelector("#stage-board-controls");
  const previousBoards = document.querySelector("#stage-board-prev");
  const nextBoards = document.querySelector("#stage-board-next");
  const compactBoards = matchMedia("(max-width: 480px)");
  const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
  let catalogState = "loading";
  const element = (tag, className, text) => {
    const node = document.createElement(tag);
    node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  };
  function boardImageURL(value) {
    if (typeof value !== "string" || !value) return "";
    if (
      /^\/v1\/board-images\/[a-f0-9]{64}\.(?:png|jpg|webp)$/.test(value)
    )
      return value;
    try {
      const url = new URL(value);
      return url.protocol === "https:" && !url.username && !url.password
        ? url.href
        : "";
    } catch {
      return "";
    }
  }
  function boardImage(board) {
    const art = element("div", "product-art");
    const fallback = element(
      "span",
      "board-image-fallback",
      board.chip || board.model || "BOARD",
    );
    art.setAttribute("aria-hidden", "true");
    art.append(fallback);
    const imageURL = boardImageURL(board.image_url);
    if (imageURL) {
      const image = element("img", "");
      image.alt = "";
      image.loading = "lazy";
      image.addEventListener("load", () => { fallback.hidden = true; }, { once: true });
      image.addEventListener("error", () => image.remove(), { once: true });
      image.src = imageURL;
      art.append(image);
    }
    return art;
  }

  function previewTile(board) {
    const tile = element("a", "stage-board-tile");
    tile.href = board.detail_slug ? `/boards/${encodeURIComponent(board.detail_slug)}` : "/boards";
    tile.append(boardImage(board), element("strong", "", board.name));
    if (board.chip) tile.append(element("small", "", board.chip));
    return tile;
  }

  function renderCatalogStatus() {
    const ready = catalogState === "ready";
    boardPreview.setAttribute("aria-busy", String(catalogState === "loading"));
    boardPreview.hidden = !ready;
    boardPreviewCopy.hidden = !ready;
    boardPreviewStatus.hidden = ready;
    if (!ready) boardPreviewStatus.textContent = t({
      loading: "landing.loading",
      empty: "landing.empty",
      error: "landing.failed",
    }[catalogState]);
  }

  function showCatalog(items, status) {
    const boards = items.filter((board) => typeof board?.name === "string");
    catalogState = status === "error" ? "error" : boards.length ? "ready" : "empty";
    boardPreview.replaceChildren(...boards.map(previewTile));
    renderCatalogStatus();
    updateBoardControls();
  }

  function updateBoardControls() {
    const limit = boardPreview.scrollWidth - boardPreview.clientWidth;
    boardControls.hidden = limit <= 1;
    previousBoards.disabled = boardPreview.scrollLeft <= 1;
    nextBoards.disabled = boardPreview.scrollLeft >= limit - 1;
  }

  function scrollBoards(direction) {
    const [first, second] = boardPreview.children;
    if (!second) return;
    const step = second.getBoundingClientRect().left - first.getBoundingClientRect().left;
    const target = Math.round(boardPreview.scrollLeft / step) + direction * (compactBoards.matches ? 1 : 3);
    boardPreview.scrollTo({
      left: target * step,
      behavior: reducedMotion.matches ? "instant" : "smooth",
    });
  }

  previousBoards.addEventListener("click", () => scrollBoards(-1));
  nextBoards.addEventListener("click", () => scrollBoards(1));
  boardPreview.addEventListener("scroll", updateBoardControls, { passive: true });
  new ResizeObserver(updateBoardControls).observe(boardPreview);

  async function loadCatalog() {
    try {
      const response = await fetch("/v1/boards", {
        headers: { Accept: "application/json" },
        cache: "no-store",
        signal: AbortSignal.timeout(8000),
      });
      const body = await response.json();
      if (!response.ok || body.code !== 200 || !Array.isArray(body.data?.boards))
        throw new Error("Invalid catalog");
      showCatalog(body.data.boards, "ready");
    } catch {
      showCatalog([], "error");
    }
  }

  const tabs = [...document.querySelectorAll("[data-stage-tab]")];
  const slides = [...document.querySelectorAll("#hero-stage [data-stage]")];
  const videoFrame = document.querySelector("#stage-video-frame");
  const playVideoButton = document.querySelector("#play-stage-video");
  const closeVideoButton = document.querySelector("#close-stage-video");
  const hoverMedia = matchMedia("(hover: hover) and (width > 680px)");
  let currentStage = "boards";
  let previewTimer;
  let player;

  function playVideo() {
    player = document.createElement("iframe");
    player.src = "https://player.bilibili.com/player.html?bvid=BV1JpsP63EhY&autoplay=1";
    player.title = t("landing.videoTitle");
    player.allow = "autoplay; fullscreen; picture-in-picture";
    player.allowFullscreen = true;
    playVideoButton.hidden = true;
    videoFrame.append(player);
  }

  function showStage(name) {
    clearTimeout(previewTimer);
    if (name === currentStage) return;
    currentStage = name;
    if (name !== "video" && player) {
      player.remove();
      player = undefined;
      playVideoButton.hidden = false;
    }
    for (const tab of tabs) {
      const active = tab.dataset.stageTab === name;
      tab.setAttribute("aria-selected", String(active));
      tab.tabIndex = active ? 0 : -1;
    }
    for (const slide of slides) {
      const active = slide.dataset.stage === name;
      slide.classList.toggle("leaving", !active && slide.classList.contains("active"));
      slide.classList.toggle("active", active);
      slide.setAttribute("aria-hidden", String(!active));
      slide.inert = !active;
    }
  }

  function closeVideo() {
    showStage("sim");
    document.querySelector("#tab-sim").focus({ preventScroll: true });
  }

  function schedulePreview(name) {
    clearTimeout(previewTimer);
    if (hoverMedia.matches)
      previewTimer = setTimeout(() => showStage(name), 200);
  }

  document.querySelector(".mobile-demo-link")?.addEventListener("click", () => {
    showStage("video");
    if (!player) playVideo();
  });

  tabs.forEach((tab, index) => {
    tab.addEventListener("pointerenter", (event) => {
      if (event.pointerType !== "touch") schedulePreview(tab.dataset.stageTab);
    });
    tab.addEventListener("pointerleave", () => clearTimeout(previewTimer));
    tab.addEventListener("click", () => {
      const name = tab.dataset.stageTab;
      if (name === "video" && player) {
        closeVideo();
        return;
      }
      showStage(name);
      if (name === "video") playVideo();
    });
    tab.addEventListener("keydown", (event) => {
      const target = {
        ArrowLeft: (index + tabs.length - 1) % tabs.length,
        ArrowRight: (index + 1) % tabs.length,
        Home: 0,
        End: tabs.length - 1,
      }[event.key];
      if (target === undefined) return;
      event.preventDefault();
      tab.tabIndex = -1;
      tabs[target].tabIndex = 0;
      tabs[target].focus();
    });
  });
  tabs[0].parentElement.addEventListener("focusout", (event) => {
    if (tabs.includes(event.relatedTarget)) return;
    for (const tab of tabs) tab.tabIndex = tab.dataset.stageTab === currentStage ? 0 : -1;
  });

  for (const trigger of document.querySelectorAll("[data-hover-preview]")) {
    const previewFromAction = () => {
      if (!player) schedulePreview(trigger.dataset.hoverPreview);
    };
    trigger.addEventListener("pointerenter", (event) => {
      if (event.pointerType !== "touch") previewFromAction();
    });
    trigger.addEventListener("pointerleave", () => clearTimeout(previewTimer));
    trigger.addEventListener("focus", () => {
      if (trigger.matches(":focus-visible")) previewFromAction();
    });
    trigger.addEventListener("blur", () => clearTimeout(previewTimer));
  }
  hoverMedia.addEventListener("change", () => clearTimeout(previewTimer));
  playVideoButton.addEventListener("click", () => {
    playVideo();
    closeVideoButton.focus({ preventScroll: true });
  });
  closeVideoButton.addEventListener("click", closeVideo);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && currentStage === "video" && !document.querySelector("dialog[open]") && !event.defaultPrevented) {
      event.preventDefault();
      closeVideo();
    }
  });

  const repo = "https://github.com/tangeai/xiaotai-sim";
  const githubRelease = repo + "/releases/latest/download/";
  const ossRelease = "https://icam-media-cloud-user-public.oss-cn-shenzhen.aliyuncs.com/xiaotai/sim/XiaoTai-Sim-v1.1.5-";
  const clone = `git clone ${repo}.git --depth 1`;
  const sourceUnix = `${clone}
cd xiaotai-sim/device-sim-py
python3 -m venv .venv
./.venv/bin/python -m pip install -r requirements.txt &&
  ./.venv/bin/python device_sim_main.py`;
  const platforms = {
    win: {
      label: "landing.downloadWin",
      hint: "landing.hintDesktop",
      href: githubRelease + "XiaoTai-Sim-Windows-x64.zip",
      chineseHref: ossRelease + "Windows-x64.zip",
      icon: '<path fill="currentColor" d="M3 5.5 10.8 4.4v7.1H3V5.5Zm8.9-1.3L21 3v8.5h-9.1V4.2ZM3 12.5h7.8v7.1L3 18.5v-6Zm8.9 0H21V21l-9.1-1.2v-7.3Z"/>',
      git: String.raw`${clone}
cd xiaotai-sim\device-sim-py
py -3.14 -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
if ($LASTEXITCODE -eq 0) { .\.venv\Scripts\python.exe device_sim_main.py }`,
      alt: (href) => String.raw`Invoke-WebRequest -Uri "${href}" -OutFile XiaoTai-Sim.zip
Expand-Archive -Path XiaoTai-Sim.zip -DestinationPath .
.\XiaoTai-Sim\XiaoTai-Sim.exe`,
    },
    mac: {
      label: "landing.downloadMac",
      hint: "landing.hintDesktop",
      href: githubRelease + "XiaoTai-Sim-macOS-arm64.zip",
      chineseHref: ossRelease + "macOS-arm64.zip",
      icon: '<path fill="currentColor" d="M16.4 12.6c0-2 1.6-3 1.7-3.1-.9-1.4-2.4-1.6-2.9-1.6-1.2-.1-2.4.7-3 .7-.6 0-1.6-.7-2.6-.7-1.4 0-2.6.8-3.3 2-1.4 2.4-.4 6 1 8 .7 1 1.5 2.1 2.5 2 1 0 1.4-.6 2.6-.6 1.2 0 1.6.6 2.6.6 1.1 0 1.8-1.1 2.4-2 .8-1.1 1.1-2.3 1.1-2.3 0 0-2.1-.8-2.1-3ZM14.3 6.5c.6-.7 1-1.6.9-2.5-.8 0-1.8.5-2.4 1.2-.5.6-1 1.6-.8 2.5.9.1 1.8-.5 2.3-1.2Z"/>',
      git: sourceUnix.replace("python3 -m venv", '"$(brew --prefix python@3.14)/bin/python3.14" -m venv'),
      alt: (href) => String.raw`curl -fL "${href}" -o XiaoTai-Sim.zip && \
  ditto -x -k XiaoTai-Sim.zip . && open ./XiaoTai-Sim.app`,
    },
    linux: {
      label: "landing.downloadLinux",
      hint: "landing.hintLinux",
      href: repo + "#快速开始",
      icon: '<path d="m4 5 6 6-6 6m8 2h8" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>',
      git: sourceUnix,
      alt: () => `${clone}
cd xiaotai-sim/device-sim-c
make WERROR=1 && ./device-sim --mac AA:BB:CC:DD:EE:FF`,
    },
  };

  const download = document.querySelector("#hero-dl-btn");
  const previewDownload = document.querySelector("#sim-preview-download");
  const platformButtons = [...document.querySelectorAll("[data-os]")];
  const sourceToggle = document.querySelector("#toggle-source");
  const drawer = document.querySelector("#source-drawer");
  const command = document.querySelector("#drawer-code");
  const modeButtons = [...drawer.querySelectorAll("[data-run-mode]")];
  const copyStatus = document.querySelector("#copy-status");
  const os = navigator.userAgentData?.platform || navigator.platform || navigator.userAgent;
  const mobileVisitor = /iPhone|iPad|iPod|Android/i.test(navigator.userAgent)
    || (/Mac/i.test(os) && navigator.maxTouchPoints > 1);
  let platform = mobileVisitor ? "win" : /Mac/i.test(os) ? "mac" : /Linux/i.test(os) ? "linux" : "win";
  const simImage = document.querySelector(".stage-sim-image");
  const simPreview = document.querySelector("#sim-preview");
  const previewImage = document.querySelector("#sim-preview-image");
  document.querySelector("#sim-preview-mobile-hint").hidden = !mobileVisitor;
  let mode = "git";
  let copyResult = "";

  // These elements carry fallback copy in the template and switch with the selected state.
  for (const id of ["hero-dl-label", "os-hint", "toggle-source", "drawer-alt", "stage-board-state"]) {
    document.getElementById(id).removeAttribute("data-i18n");
  }

  function updateCopyStatus(key) {
    copyResult = key;
    copyStatus.textContent = key ? t(key) : "";
  }

  function setDrawerOpen(open) {
    drawer.hidden = !open;
    sourceToggle.setAttribute("aria-expanded", String(open));
    sourceToggle.textContent = t(open ? "landing.closeSourceDrawer" : "landing.openSourceDrawer");
  }

  function renderCommands() {
    const linux = platform === "linux";
    const config = platforms[platform];
    const href = i18n.getLanguage() === "zh-CN" ? config.chineseHref ?? config.href : config.href;
    const label = t(config.label);
    download.href = href;
    previewDownload.href = href;
    previewDownload.textContent = label;
    document.querySelector("#hero-dl-icon").innerHTML = `<svg viewBox="0 0 24 24" focusable="false">${config.icon}</svg>`;
    document.querySelector("#hero-dl-label").textContent = label;
    document.querySelector("#os-hint").textContent = t(mobileVisitor ? "landing.hintMobile" : config.hint);
    document.querySelector("#drawer-alt").textContent = t(linux ? "landing.linuxCRun" : "landing.zipRun");
    document.querySelector("#drawer-note").textContent = t(mode === "git"
      ? { win: "landing.sourceWinNote", mac: "landing.sourceMacNote", linux: "landing.sourceLinuxNote" }[platform]
      : linux ? "landing.sourceCNote" : "landing.zipNote");
    command.textContent = mode === "git" ? config.git : config.alt(href);
    for (const button of platformButtons)
      button.setAttribute("aria-pressed", String(button.dataset.os === platform));
    for (const button of modeButtons)
      button.setAttribute("aria-pressed", String(button.dataset.runMode === mode));
  }

  for (const button of platformButtons) {
    button.addEventListener("click", () => {
      platform = button.dataset.os;
      mode = "git";
      updateCopyStatus("");
      renderCommands();
      if (platform === "linux") setDrawerOpen(true);
    });
  }
  for (const button of modeButtons) {
    button.addEventListener("click", () => {
      mode = button.dataset.runMode;
      updateCopyStatus("");
      renderCommands();
    });
  }
  sourceToggle.addEventListener("click", () => {
    setDrawerOpen(drawer.hidden);
    if (!drawer.hidden) {
      drawer.querySelector("[data-run-mode]").focus({ preventScroll: true });
      drawer.scrollIntoView({ block: "nearest", behavior: "instant" });
    }
  });
  document.addEventListener("click", (event) => {
    if (!drawer.hidden && !drawer.contains(event.target) && !event.target.closest("a, button, dialog"))
      setDrawerOpen(false);
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !drawer.hidden && !event.defaultPrevented && !document.querySelector("dialog[open]")) {
      event.preventDefault();
      setDrawerOpen(false);
      sourceToggle.focus();
    }
  });
  document.querySelector("#copy-drawer-code").addEventListener("click", async () => {
    const text = command.textContent;
    try {
      await navigator.clipboard.writeText(text);
      if (command.textContent === text) updateCopyStatus("landing.copied");
    } catch {
      if (command.textContent !== text) return;
      const selection = window.getSelection();
      const range = document.createRange();
      range.selectNodeContents(command);
      selection.removeAllRanges();
      selection.addRange(range);
      updateCopyStatus("landing.copyFallback");
    }
  });
  function applyHomeHash() {
    if (location.hash === "#boards") showStage("boards");
    if (location.hash === "#simulator") {
      showStage("sim");
      setDrawerOpen(true);
    }
  }
  window.addEventListener("hashchange", applyHomeHash);
  setDrawerOpen(platform === "linux");
  applyHomeHash();

  const help = document.querySelector("#help-modal");
  const helpTabs = [...help.querySelectorAll("[data-help-tab]")];
  function showHelp(platform) {
    for (const tab of helpTabs) {
      const active = tab.dataset.helpTab === platform;
      tab.setAttribute("aria-pressed", String(active));
      document.getElementById(tab.getAttribute("aria-controls")).hidden = !active;
    }
  }
  helpTabs.forEach((tab) => tab.addEventListener("click", () => showHelp(tab.dataset.helpTab)));
  document.querySelector("#open-help").addEventListener("click", () => {
    showHelp(platform === "mac" ? "mac" : "win");
    help.showModal();
    help.querySelector('[aria-pressed="true"]').focus();
  });

  for (const dialog of [help, document.querySelector("#sim-preview")]) {
    dialog.addEventListener("click", (event) => {
      if (event.target === dialog) dialog.close();
    });
  }

  document.querySelector("#open-sim-preview").addEventListener("click", () => {
    previewImage.src = simImage.src;
    simPreview.showModal();
  });

  function updateScreenshot(language) {
    simImage.src = language === "en"
      ? "/site-assets/images/simulator-desktop-en.png?v=3"
      : "/site-assets/images/simulator-desktop.png?v=3";
    if (simPreview.open) previewImage.src = simImage.src;
  }

  i18n.onChange((language) => {
    setDrawerOpen(!drawer.hidden);
    renderCommands();
    updateCopyStatus(copyResult);
    if (player) player.title = t("landing.videoTitle");
    updateScreenshot(language);
    renderCatalogStatus();
  });
  renderCommands();
  updateScreenshot(i18n.getLanguage());
  renderCatalogStatus();

  const initial = document.getElementById("public-catalog-data");
  if (initial) {
    try {
      const value = JSON.parse(initial.textContent);
      if (!Array.isArray(value.boards) || !["ready", "empty", "error"].includes(value.status))
        throw new Error("Invalid catalog");
      showCatalog(value.boards, value.status);
      return;
    } catch {
      /* Fetch fallback for invalid bootstrap data. */
    }
  }
  loadCatalog();
})();
