// Small progressive enhancements. Every page also works without JavaScript.
(function () {
  "use strict";

  // htmx requests carry the CSRF token in a header.
  document.addEventListener("htmx:configRequest", function (event) {
    var meta = document.querySelector('meta[name="csrf-token"]');
    if (meta) {
      event.detail.headers["X-CSRF-Token"] = meta.getAttribute("content");
    }
  });

  // Forms with data-confirm ask before they are sent (archive, delete).
  document.addEventListener("submit", function (event) {
    var form = event.target;
    var message = form.getAttribute && form.getAttribute("data-confirm");
    if (message && !window.confirm(message)) {
      event.preventDefault();
    }
  }, true);

  // A pair of radio buttons enables its own input only when the "own" choice is selected.
  function syncToggles(root) {
    var radios = root.querySelectorAll("input[type=radio][data-toggles]");
    var targets = {};
    radios.forEach(function (radio) {
      var id = radio.getAttribute("data-toggles");
      if (radio.checked) {
        targets[id] = radio.value === "own";
      }
    });
    Object.keys(targets).forEach(function (id) {
      var input = document.getElementById(id);
      if (input) {
        input.disabled = !targets[id];
      }
    });
  }

  document.addEventListener("change", function (event) {
    if (event.target.matches && event.target.matches("input[type=radio][data-toggles]")) {
      syncToggles(document);
      if (event.target.value === "own") {
        var input = document.getElementById(event.target.getAttribute("data-toggles"));
        if (input) {
          input.focus();
        }
      }
    }
  });

  // The "use the category's setting" choices show the selected category's values.
  document.addEventListener("change", function (event) {
    if (event.target.id !== "category_id") {
      return;
    }
    var option = event.target.selectedOptions[0];
    document.querySelectorAll("[data-category-shows]").forEach(function (span) {
      var value = option && option.getAttribute("data-" + span.getAttribute("data-category-shows"));
      span.textContent = value ? "(" + value + ")" : "";
    });
  });

  document.addEventListener("DOMContentLoaded", function () {
    syncToggles(document);
  });
})();
