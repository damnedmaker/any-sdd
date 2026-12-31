// Adds a Copy button under each command block of a to-do. Browsers offer the
// clipboard only on https and localhost.
(function () {
  if (!navigator.clipboard) {
    return;
  }
  document.querySelectorAll(".todo-body pre").forEach(function (pre) {
    var button = document.createElement("button");
    button.type = "button";
    button.textContent = "Copy";
    button.setAttribute("aria-live", "polite");
    button.addEventListener("click", function () {
      // without the last newline a pasted command does not run by itself
      navigator.clipboard.writeText(pre.textContent.replace(/\n$/, "")).then(
        function () {
          button.textContent = "Copied";
        },
        function () {
          button.textContent = "Copy failed";
        }
      );
    });
    pre.after(button);
  });
})();
