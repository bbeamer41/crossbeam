/* Copyright (C) 2026 K5LEB */
/* SPDX-License-Identifier: GPL-3.0-or-later */
/* Dark is the default. A saved light choice is applied before the stylesheet paints. */
(function () {
  var key = "crossbeam-theme";
  var theme = "dark";
  try {
    if (localStorage.getItem(key) === "light") {
      theme = "light";
    }
  } catch (err) {
    theme = "dark";
  }
  if (theme === "light") {
    document.documentElement.setAttribute("data-theme", "light");
  } else {
    document.documentElement.removeAttribute("data-theme");
  }

  function paint() {
    var button = document.getElementById("theme-toggle");
    if (!button) {
      return;
    }
    button.setAttribute("aria-pressed", theme === "dark" ? "true" : "false");
  }

  function toggle() {
    if (theme === "light") {
      theme = "dark";
      document.documentElement.removeAttribute("data-theme");
    } else {
      theme = "light";
      document.documentElement.setAttribute("data-theme", "light");
    }
    try {
      localStorage.setItem(key, theme);
    } catch (err) {
      /* The page still switches. The choice is forgotten on the next visit. */
    }
    paint();
  }

  document.addEventListener("DOMContentLoaded", function () {
    paint();
    var button = document.getElementById("theme-toggle");
    if (button) {
      button.addEventListener("click", toggle);
    }
  });
})();
