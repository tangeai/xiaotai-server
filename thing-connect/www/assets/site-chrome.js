(() => {
  "use strict";
  const i18n = window.SiteI18n;
  const t = i18n.t;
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
  i18n.onChange(() => {
    menu.setAttribute("aria-label", t(nav.classList.contains("menu-open") ? "site.menuClose" : "site.menuOpen"));
  });
  for (const button of document.querySelectorAll("[data-open-qr]")) {
    const dialog = document.getElementById(`qr-${button.dataset.openQr}`);
    button.addEventListener("click", () => dialog.showModal());
    dialog.addEventListener("click", (event) => {
      if (event.target === dialog) dialog.close();
    });
  }
})();
