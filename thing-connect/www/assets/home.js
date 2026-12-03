(() => {
  "use strict";
  const i18n = window.SiteI18n;
  const t = i18n.t;
  const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
  const nav = document.querySelector(".site-header .nav");
  const menu = document.querySelector(".menu-button");
  function closeMenu() {
    nav.classList.remove("menu-open");
    menu.setAttribute("aria-expanded", "false");
    menu.setAttribute("aria-label", t("site.menuOpen"));
  }
  menu.addEventListener("click", () => {
    const open = nav.classList.toggle("menu-open");
    menu.setAttribute("aria-expanded", String(open));
    menu.setAttribute(
      "aria-label",
      t(open ? "site.menuClose" : "site.menuOpen"),
    );
  });
  nav
    .querySelectorAll("a")
    .forEach((link) => link.addEventListener("click", closeMenu));
  document.addEventListener("click", (event) => {
    if (!nav.contains(event.target)) closeMenu();
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && nav.classList.contains("menu-open")) {
      event.preventDefault();
      closeMenu();
      menu.focus();
    }
  });
  let loggedIn = false;
  try {
    loggedIn = Boolean(localStorage.getItem("token"));
  } catch {
    /* Storage can be disabled. */
  }
  document.querySelectorAll("[data-auth-guest]").forEach((item) => {
    item.hidden = loggedIn;
  });
  document.querySelectorAll("[data-auth-user]").forEach((item) => {
    item.hidden = !loggedIn;
  });
  document.querySelector("#year").textContent = String(
    new Date().getFullYear(),
  );
  // The homepage consumes the existing catalog in its published sort order.
  // Links go directly to each board's resources, with no second selection step.
  const grid = document.querySelector("#home-boards");
  const status = document.querySelector("#home-board-state");
  const retry = document.querySelector("#home-board-retry");
  const boardPreview = document.querySelector("#stage-boards");
  const boardPreviewStatus = document.querySelector("#stage-board-state");
  const mobileBoards = document.querySelector("#mobile-boards");
  const mobileBoardStatus = document.querySelector("#mobile-board-state");
  let boards = [];
  let catalogState = "loading";
  let loading = false;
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
  function boardImage(board, eager = false) {
    const art = element("div", "product-art");
    const fallback = element(
      "span",
      "board-image-fallback",
      board.chip || board.model || "BOARD",
    );
    art.append(fallback);
    const imageURL = boardImageURL(board.image_url);
    if (imageURL) {
      const image = element("img", "");
      image.alt = t("boards.productImage", { name: board.name });
      image.loading = eager ? "eager" : "lazy";
      image.addEventListener("load", () => { fallback.hidden = true; }, { once: true });
      image.addEventListener("error", () => image.remove(), { once: true });
      image.src = imageURL;
      art.append(image);
    }
    return art;
  }

  function previewTile(board) {
    const tile = element("div", "stage-board-tile");
    tile.append(boardImage(board, true), element("strong", "", board.name));
    if (board.chip) tile.append(element("small", "", board.chip));
    return tile;
  }

  function boardCard(board) {
    const card = element("article", "catalog-card");
    const art = boardImage(board);
    const heading = element("h3", "", board.name);
    if (board.detail_slug) {
      const link = element("a", "", board.name);
      link.href = `/boards/${encodeURIComponent(board.detail_slug)}`;
      heading.replaceChildren(link);
    }
    const info = element("div", "catalog-info");
    info.append(heading);
    if (board.chip) info.append(element("small", "", board.chip));
    window.BoardResources.enableVideo(art, board.effect_video_url, board.name);
    const video = art.querySelector(".board-video-play");
    if (video) video.textContent = t("landing.effectVideo");
    const actions = window.BoardResources.actions(board, t);
    if (!actions.childElementCount)
      actions.append(
        element("span", "board-pending", t("landing.pendingLinks")),
      );
    info.append(actions);
    card.append(art, info);
    return card;
  }
  function featuredBoards(items) {
    return items.filter((board) => typeof board?.name === "string").slice(0, 3);
  }

  function renderCatalog() {
    grid.replaceChildren(...boards.map(boardCard));
    boardPreview.replaceChildren(...boards.map(previewTile));
    mobileBoards.replaceChildren(...boards.map((board) => boardImage(board)));
    grid.setAttribute("aria-busy", String(catalogState === "loading"));
    status.hidden = catalogState === "ready";
    mobileBoardStatus.hidden = status.hidden;
    mobileBoards.hidden = !status.hidden;
    const key = {
      ready: "landing.stageBoards",
      loading: "landing.loading",
      empty: "landing.empty",
      error: "landing.failed",
    }[catalogState];
    status.textContent = t(key);
    boardPreviewStatus.textContent = t(key);
    mobileBoardStatus.textContent = t(key);
    retry.hidden = catalogState !== "error";
  }

  async function loadCatalog() {
    if (loading) return;
    loading = true;
    catalogState = "loading";
    renderCatalog();
    try {
      const response = await fetch("/v1/boards", {
        headers: { Accept: "application/json" },
        cache: "no-store",
        signal: AbortSignal.timeout(8000),
      });
      const body = await response.json();
      if (
        !response.ok ||
        body.code !== 200 ||
        !Array.isArray(body.data?.boards)
      )
        throw new Error("Invalid catalog");
      boards = featuredBoards(body.data.boards);
      catalogState = boards.length ? "ready" : "empty";
    } catch {
      boards = [];
      catalogState = "error";
    } finally {
      loading = false;
      renderCatalog();
    }
  }
  retry.addEventListener("click", loadCatalog);

  const stage = document.querySelector("#hero-stage");
  const slides = [...stage.querySelectorAll("[data-stage]")];
  const videoButton = document.querySelector("#btn-hero-video");
  const closeVideoButton = document.querySelector("#close-stage-video");
  const videoFrame = document.querySelector("#stage-video-frame");
  const hoverMedia = matchMedia("(hover: hover) and (width > 680px)");
  const previews = [...document.querySelectorAll("[data-hover-preview]")];
  let hovered;
  let previewTimer;
  let videoOpen = false;

  function showStage(name) {
    stage.classList.toggle("playing-video", name === "video");
    for (const slide of slides) {
      const active = slide.dataset.stage === name;
      slide.classList.toggle("active", active);
      slide.classList.toggle("exit-up", !active && slide.dataset.stage === "default");
      slide.setAttribute("aria-hidden", String(!active));
      slide.inert = !active;
    }
  }

  function showPreview(focused = document.activeElement) {
    clearTimeout(previewTimer);
    if (videoOpen) return;
    const keyboardPreview = previews.includes(focused) && focused.matches(":focus-visible");
    const target = hoverMedia.matches && (hovered || (keyboardPreview && focused));
    if (target) {
      previewTimer = setTimeout(() => showStage(target.dataset.hoverPreview), 200);
    } else {
      showStage("default");
    }
  }

  for (const trigger of previews) {
    trigger.addEventListener("pointerenter", (event) => {
      if (event.pointerType === "touch" || !hoverMedia.matches) return;
      hovered = trigger;
      showPreview();
    });
    trigger.addEventListener("pointerleave", () => {
      if (hovered === trigger) hovered = undefined;
      showPreview();
    });
    trigger.addEventListener("focus", () => showPreview(trigger));
    trigger.addEventListener("focusout", (event) => showPreview(event.relatedTarget));
  }
  hoverMedia.addEventListener("change", () => {
    hovered = undefined;
    showPreview();
  });

  function closeVideo() {
    videoOpen = false;
    hovered = undefined;
    videoButton.setAttribute("aria-expanded", "false");
    if (stage.contains(document.activeElement)) videoButton.focus({ preventScroll: true });
    videoFrame.replaceChildren();
    showStage("default");
  }

  videoButton.addEventListener("click", () => {
    if (videoOpen) {
      closeVideo();
      return;
    }
    videoOpen = true;
    clearTimeout(previewTimer);
    const frame = document.createElement("iframe");
    frame.src = "https://player.bilibili.com/player.html?bvid=BV1uGbZ6HE2i&autoplay=1";
    frame.title = t("landing.videoTitle");
    frame.allow = "autoplay; fullscreen; picture-in-picture";
    frame.allowFullscreen = true;
    videoFrame.append(frame);
    showStage("video");
    videoButton.setAttribute("aria-expanded", "true");
    closeVideoButton.focus({ preventScroll: true });
    stage.scrollIntoView({ block: "start" });
  });
  closeVideoButton.addEventListener("click", closeVideo);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && videoOpen && !document.querySelector("dialog[open]") && !event.defaultPrevented) {
      event.preventDefault();
      closeVideo();
    }
  });

  const repo = "https://github.com/tangeai/xiaotai-sim";
  const windowsZip = repo + "/releases/latest/download/XiaoTai-Sim-Windows-x64.zip";
  const macZip = repo + "/releases/latest/download/XiaoTai-Sim-macOS-arm64.zip";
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
      href: windowsZip,
      icon: '<path fill="currentColor" d="M3 5.5 10.8 4.4v7.1H3V5.5Zm8.9-1.3L21 3v8.5h-9.1V4.2ZM3 12.5h7.8v7.1L3 18.5v-6Zm8.9 0H21V21l-9.1-1.2v-7.3Z"/>',
      git: String.raw`${clone}
cd xiaotai-sim\device-sim-py
py -3.14 -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
if ($LASTEXITCODE -eq 0) { .\.venv\Scripts\python.exe device_sim_main.py }`,
      alt: String.raw`Invoke-WebRequest -Uri "${windowsZip}" -OutFile XiaoTai-Sim.zip
Expand-Archive -Path XiaoTai-Sim.zip -DestinationPath .
.\XiaoTai-Sim\XiaoTai-Sim.exe`,
    },
    mac: {
      label: "landing.downloadMac",
      hint: "landing.hintDesktop",
      href: macZip,
      icon: '<path fill="currentColor" d="M16.4 12.6c0-2 1.6-3 1.7-3.1-.9-1.4-2.4-1.6-2.9-1.6-1.2-.1-2.4.7-3 .7-.6 0-1.6-.7-2.6-.7-1.4 0-2.6.8-3.3 2-1.4 2.4-.4 6 1 8 .7 1 1.5 2.1 2.5 2 1 0 1.4-.6 2.6-.6 1.2 0 1.6.6 2.6.6 1.1 0 1.8-1.1 2.4-2 .8-1.1 1.1-2.3 1.1-2.3 0 0-2.1-.8-2.1-3ZM14.3 6.5c.6-.7 1-1.6.9-2.5-.8 0-1.8.5-2.4 1.2-.5.6-1 1.6-.8 2.5.9.1 1.8-.5 2.3-1.2Z"/>',
      git: sourceUnix.replace("python3 -m venv", '"$(brew --prefix python@3.14)/bin/python3.14" -m venv'),
      alt: String.raw`curl -fL "${macZip}" -o XiaoTai-Sim.zip && \
  ditto -x -k XiaoTai-Sim.zip . && open ./XiaoTai-Sim.app`,
    },
    linux: {
      label: "landing.downloadLinux",
      hint: "landing.hintLinux",
      href: repo + "#快速开始",
      icon: '<path d="m4 5 6 6-6 6m8 2h8" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>',
      git: sourceUnix,
      alt: `${clone}
cd xiaotai-sim/device-sim-c
make WERROR=1 && ./device-sim --mac AA:BB:CC:DD:EE:FF`,
    },
  };

  const download = document.querySelector("#hero-dl-btn");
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
  let mode = "git";
  let copyResult = "";

  // These elements carry fallback copy in the template and switch with the selected state.
  for (const id of ["hero-dl-label", "os-hint", "sim-caption", "toggle-source", "drawer-alt", "rtc-title", "rtc-desc", "home-board-state", "stage-board-state", "mobile-board-state"]) {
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
    download.href = config.href;
    document.querySelector("#hero-dl-icon").innerHTML = `<svg viewBox="0 0 24 24" focusable="false">${config.icon}</svg>`;
    document.querySelector("#hero-dl-label").textContent = t(config.label);
    document.querySelector("#os-hint").textContent = t(mobileVisitor ? "landing.hintMobile" : config.hint);
    document.querySelector("#sim-caption").textContent = t(linux ? "landing.simCaptionLinux" : "landing.simCaption");
    document.querySelector("#drawer-alt").textContent = t(linux ? "landing.linuxCRun" : "landing.zipRun");
    document.querySelector("#drawer-note").textContent = t(mode === "git"
      ? { win: "landing.sourceWinNote", mac: "landing.sourceMacNote", linux: "landing.sourceLinuxNote" }[platform]
      : linux ? "landing.sourceCNote" : "landing.zipNote");
    command.textContent = config[mode];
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
  sourceToggle.addEventListener("click", () => setDrawerOpen(drawer.hidden));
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
  function openSimulatorHash() {
    if (location.hash === "#simulator") setDrawerOpen(true);
  }
  window.addEventListener("hashchange", openSimulatorHash);
  setDrawerOpen(platform === "linux");
  openSimulatorHash();

  const strip = document.querySelector("#rtc-strip");
  const capabilityButtons = [...strip.querySelectorAll("[data-cap]")];
  const capabilityIcon = document.querySelector("#rtc-icon-stage");
  const capabilityIcons = [
    '<div class="anim-wave"><span></span><span></span><span></span><span></span><span></span></div>',
    '<div class="anim-pulse"></div>',
    '<div class="anim-intercom"><span></span><span></span><span></span></div>',
    '<div class="anim-live"></div>',
  ];
  let capability = 0;
  let manualCapability = false;
  let cycle;

  function renderCapabilityCopy() {
    const key = capabilityButtons[capability].dataset.cap;
    document.querySelector("#rtc-title").textContent = t(`landing.${key}Title`);
    document.querySelector("#rtc-desc").textContent = t(`landing.${key}Copy`);
  }

  function showCapability(index) {
    capability = index;
    capabilityIcon.innerHTML = capabilityIcons[index];
    renderCapabilityCopy();
    capabilityButtons.forEach((button, i) => button.setAttribute("aria-pressed", String(i === index)));
  }

  function updateCycle() {
    clearInterval(cycle);
    if (manualCapability || reducedMotion.matches || document.hidden || strip.matches(":hover, :focus-within")) return;
    cycle = setInterval(() => showCapability((capability + 1) % capabilityButtons.length), 3800);
  }

  capabilityButtons.forEach((button, index) => button.addEventListener("click", () => {
    manualCapability = true;
    showCapability(index);
    updateCycle();
  }));
  for (const event of ["mouseenter", "mouseleave", "focusin"])
    strip.addEventListener(event, updateCycle);
  strip.addEventListener("focusout", () => queueMicrotask(updateCycle));
  reducedMotion.addEventListener("change", updateCycle);
  document.addEventListener("visibilitychange", updateCycle);
  showCapability(0);
  updateCycle();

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

  for (const button of document.querySelectorAll("[data-open-qr]")) {
    const dialog = document.getElementById(`qr-${button.dataset.openQr}`);
    button.addEventListener("click", () => dialog.showModal());
  }
  for (const dialog of document.querySelectorAll("dialog")) {
    dialog.addEventListener("click", (event) => {
      if (event.target === dialog) dialog.close();
    });
  }

  i18n.onChange(() => {
    menu.setAttribute("aria-label", t(nav.classList.contains("menu-open") ? "site.menuClose" : "site.menuOpen"));
    setDrawerOpen(!drawer.hidden);
    renderCommands();
    updateCopyStatus(copyResult);
    renderCapabilityCopy();
    if (videoOpen) videoFrame.firstElementChild.title = t("landing.videoTitle");
    renderCatalog();
  });
  renderCommands();

  const initial = document.getElementById("public-catalog-data");
  if (initial) {
    try {
      const value = JSON.parse(initial.textContent);
      if (!Array.isArray(value.boards) || !["ready", "empty", "error"].includes(value.status))
        throw new Error("Invalid catalog");
      boards = featuredBoards(value.boards);
      catalogState = value.status === "error" ? "error" : boards.length ? "ready" : "empty";
      renderCatalog();
      return;
    } catch {
      /* Fetch fallback for invalid bootstrap data. */
    }
  }
  loadCatalog();
})();
