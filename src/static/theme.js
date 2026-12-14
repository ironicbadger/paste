(() => {
  const root = document.documentElement;
  const key = "paste-theme";
  const names = {
    paste: "Paste",
    system: "System",
    nord: "Nord",
    mocha: "Catppuccin Mocha",
    latte: "Catppuccin Latte",
    tokyo: "Tokyo Night",
    dracula: "Dracula",
    gruvbox: "Gruvbox",
    light: "GitHub Light",
    dark: "GitHub Dark",
  };
  function apply(value) {
    root.dataset.theme = Object.hasOwn(names, value) ? value : "paste";
    const label = document.querySelector("#theme-name");
    if (label) {
      label.textContent = names[root.dataset.theme];
      label.parentElement.setAttribute(
        "aria-label",
        label.textContent + ", theme and wallpaper",
      );
    }
    document
      .querySelectorAll("#theme")
      .forEach((s) => (s.value = root.dataset.theme));
  }
  try {
    apply(localStorage.getItem(key));
  } catch {
    apply("paste");
  }

  const choiceKey = "paste-wallpaper-choice",
    lastKey = "paste-wallpaper";

  let pinned, last;
  try {
    pinned = localStorage.getItem(choiceKey);
  } catch {}
  try {
    last = sessionStorage.getItem(lastKey);
  } catch {}
  window.pickWallpaper = (shuffle = true) => {
    const buttons = document.querySelectorAll("#prints [data-print]");
    const ids = Array.from(buttons, (b) => b.dataset.print).filter(
      (id) => id !== "random",
    );
    const print = document.querySelector("#print");
    if (!print || !ids.length) return;
    const choice = ids.includes(pinned) ? pinned : "random";
    if (choice !== "random") last = choice;
    else if (shuffle || !ids.includes(last)) {
      const options = ids.filter((id) => id !== last);
      last = options[Math.floor(Math.random() * options.length)];
    }
    print.setAttribute("fill", "url(#" + last + ")");
    buttons.forEach((b) =>
      b.setAttribute("aria-pressed", b.dataset.print === choice),
    );
    try {
      sessionStorage.setItem(lastKey, last);
    } catch {}
  };
  addEventListener("storage", (e) => {
    if (e.storageArea !== localStorage) return;
    if (e.key === key || e.key === null) apply(e.newValue);
    if (e.key === choiceKey || e.key === null) {
      pinned = e.newValue;
      window.pickWallpaper();
    }
  });
  addEventListener("DOMContentLoaded", () => {
    window.pickWallpaper(false);
    const picker = document.querySelector("#appearance");
    if (!picker) return;
    const trigger = document.querySelector(".theme");
    function position() {
      const rect = trigger.getBoundingClientRect();
      picker.style.right = Math.max(12, innerWidth - rect.right) + "px";
      const top = Math.max(12, rect.bottom + 8);
      picker.style.top = top + "px";
      picker.style.maxHeight = Math.max(0, innerHeight - top - 12) + "px";
    }
    picker.addEventListener("beforetoggle", position);
    addEventListener("resize", position);
    for (const button of picker.querySelectorAll("[data-print]"))
      button.onclick = () => {
        pinned = button.dataset.print;
        window.pickWallpaper();
        try {
          localStorage.setItem(choiceKey, pinned);
        } catch {}
      };
    const s = document.querySelector("#theme");
    if (!s) return;
    for (const [id, name] of Object.entries(names)) s.add(new Option(name, id));
    apply(root.dataset.theme);
    s.onchange = () => {
      apply(s.value);
      try {
        localStorage.setItem(key, s.value);
      } catch {}
    };
  });
})();
