"use strict";
const dialog = $("dialog"),
  query = $("#query"),
  results = $("#results"),
  searchStatus = $("#search-status");
let palette,
  selected,
  request,
  pendingEnter,
  debounce,
  previousTerm = "";

function cancelSearch() {
  clearTimeout(debounce);
  request?.abort();
  request = null;
  pendingEnter = false;
}
function closePalette() {
  cancelSearch();
  dialog.close();
  results.replaceChildren();
  searchStatus.textContent = query.value = "";
  query.removeAttribute("aria-activedescendant");
  palette = null;
  previousTerm = "";
}
function select(index, scroll = true) {
  const rows = results.getElementsByTagName("button");
  if (!rows.length) return;
  const previous = rows[selected];
  previous?.setAttribute("aria-selected", "false");
  selected = (index + rows.length) % rows.length;
  const active = rows[selected];
  active.setAttribute("aria-selected", "true");
  query.setAttribute("aria-activedescendant", active.id);
  if (scroll) active.scrollIntoView({ block: "nearest" });
}
const weekday = new Intl.DateTimeFormat("en-GB", { weekday: "long" });
const monthDay = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
});
const fullDate = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
  year: "numeric",
});
function pasteDate(created, today) {
  // Compare local calendar days even across daylight saving changes.
  const day = (d) =>
    Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 86400000;
  const age = day(today) - day(created);
  const sinceMonday = (today.getDay() + 6) % 7;
  if (age === 0) return "Today";
  if (age === 1) return "Yesterday";
  if (age > 0 && age <= sinceMonday) return weekday.format(created);
  if (age > 0 && age <= sinceMonday + 7) return "Last week";
  return (
    created.getFullYear() === today.getFullYear() ? monthDay : fullDate
  ).format(created);
}
function draw(matches, status = "") {
  const fragment = document.createDocumentFragment();
  const today = new Date();
  let group;
  matches.forEach((x, i) => {
    if (group !== x.group) {
      group = x.group;
      const h = document.createElement("div");
      h.className = "group";
      h.role = "presentation";
      h.textContent = group;
      fragment.append(h);
    }
    const b = document.createElement("button"),
      m = document.createElement("small");
    b.id = "option-" + i;
    b.role = "option";
    b.tabIndex = -1;
    if (x.created) {
      const title = document.createElement("span");
      title.className = "paste-title";
      title.textContent = title.title = x.name;
      b.append(title);
    } else b.append(x.name);
    if (x.shortcut && !query.value) {
      const key = document.createElement("kbd");
      key.textContent = x.shortcut;
      b.dataset.shortcut = x.shortcut;
      b.setAttribute("aria-keyshortcuts", x.shortcut);
      m.append(key);
    } else m.textContent = x.meta || "";
    b.append(m);
    if (x.created) {
      const stamp = document.createElement("time");
      stamp.dateTime = x.created.toISOString();
      stamp.title = x.created.toLocaleString();
      stamp.textContent = pasteDate(x.created, today);
      b.append(stamp);
    }
    b.onpointermove = (e) => {
      if (e.pointerType === "mouse" && selected !== i) select(i, false);
    };
    b.onmousedown = (e) => e.preventDefault();
    b.onclick = x.run;
    fragment.append(b);
  });
  results.replaceChildren(fragment);
  results.scrollTop = 0;
  query.removeAttribute("aria-activedescendant");
  searchStatus.textContent = status || (matches.length ? "" : "No matches");
  selected = -1;
  if (!status) select(0, false);
}
function action(shortcut, name, run) {
  return {
    shortcut,
    name,
    group: "Actions",
    run: () => {
      closePalette();
      run();
    },
  };
}
function actions(term) {
  const list = [
    action(1, "New paste", () => $("#new").click()),
    action(2, "Select language mode", () => openPalette("language")),
  ];
  if (current) {
    list.push(
      action(3, "Rename paste", () => {
        title.focus();
        title.select();
      }),
    );
    if (!dirty())
      list.push(
        action(4, "Copy link", () => {
          display(false);
          $("#share").focus();
          $("#share").click();
        }),
      );
    list.push(
      action(5, "Delete paste", () => {
        if (confirm("Delete this paste permanently?"))
          write("/delete", { ID: current.ID, Revision: current.Revision });
      }),
    );
  }
  list.push(action(6, "Sign out", signOut));
  return list.filter((x) => x.name.toLowerCase().includes(term));
}
function modes(term) {
  const matches = [];
  for (const l of languages) {
    const words = [l.name, l.id, ...l.aliases].map((x) => x.toLowerCase());
    if (words.join(" ").includes(term))
      matches.push({
        name: l.name,
        exact: words.includes(term),
        group: "Language mode",
        meta: lang === l.id ? "✓" : l.id,
        run: () => {
          closePalette();
          if (lang !== l.id) {
            changed();
            lang = l.id;
            display(editing);
          }
          if (editing) body.focus();
        },
      });
  }
  return matches.sort((a, b) => Number(b.exact) - Number(a.exact));
}
async function openPaste(item) {
  if (!leave()) return;
  if (item.Body && (!item.Expires || item.Expires * 1000 > Date.now())) {
    closePalette();
    load(item);
    return;
  }
  cancelSearch();
  const { signal } = (request = new AbortController());
  draw([], "Opening paste…");
  try {
    const p = await api(
      "/library/" + encodeURIComponent(item.ID),
      undefined,
      signal,
    );
    if (signal.aborted) return;
    closePalette();
    load(p);
  } catch (e) {
    if (!signal.aborted) draw([], errorMessage(e));
  }
}
async function search(term, signal) {
  try {
    if (palette === "language") {
      if (!languages.length) await start();
      if (signal.aborted) return;
      draw(modes(term));
    } else {
      const pastes = await (term
        ? api("/library", { Query: term, IncludeSingle: true }, signal)
        : api("/library?summary=1", undefined, signal));
      if (signal.aborted) return;
      draw(
        pastes
          .map((p) => ({
            name: p.Title,
            meta: current?.ID === p.ID ? "Current" : p.Lang,
            group: "Pastes",
            created: new Date(p.Created * 1000),
            run: () => openPaste(p),
          }))
          .concat(actions(term)),
      );
    }
    if (pendingEnter) results.querySelector('[aria-selected="true"]')?.click();
  } catch (e) {
    if (!signal.aborted)
      draw(
        [],
        palette === "language"
          ? "Languages unavailable. Close and try again."
          : errorMessage(e),
      );
  }
}
function refreshResults() {
  cancelSearch();
  const term = query.value.trim().toLowerCase();
  const { signal } = (request = new AbortController());
  if (palette === "language") {
    if (!languages.length) draw([], "Loading languages…");
  } else {
    // Keep numbered commands available while the library loads. Enter
    // waits for the real first match instead of activating a command.
    draw(actions(term), "Searching…");
    // Coalesce keystrokes, but run pasted search strings immediately.
    const typing = Math.abs(term.length - previousTerm.length) <= 1;
    previousTerm = term;
    if (term && typing) {
      debounce = setTimeout(() => search(term, signal), 50);
      return;
    }
  }
  search(term, signal);
}
function openPalette(kind) {
  if (busy || locked) return;
  if (dialog.open) {
    closePalette();
    return;
  }
  palette = kind;
  query.placeholder =
    kind === "language"
      ? "Select language mode…"
      : "Search titles, contents or actions…";
  query.setAttribute("aria-label", query.placeholder);
  dialog.showModal();
  query.focus();
  refreshResults();
}
$("#search").onclick = () => openPalette("library");
language.onclick = () => openPalette("language");
$("#close").onclick = closePalette;
query.oninput = refreshResults;
dialog.oncancel = (e) => {
  e.preventDefault();
  closePalette();
};
dialog.onclick = (e) => {
  if (e.target === dialog) closePalette();
};
document.addEventListener("keydown", (e) => {
  if (e.isComposing || e.defaultPrevented) return;
  const mod = e.metaKey || e.ctrlKey;
  if (mod && e.key.toLowerCase() === "k") {
    e.preventDefault();
    if (!e.repeat) openPalette("library");
  } else if (!dialog.open) {
    if (mod && e.key === "Enter") {
      e.preventDefault();
      if (!e.repeat) save();
    }
  } else if (e.key === "Escape") {
    // Native search inputs otherwise clear their value and leave history visible.
    e.preventDefault();
    closePalette();
  } else if (e.target === query) {
    if (
      palette === "library" &&
      !mod &&
      !e.altKey &&
      !query.value &&
      !e.shiftKey &&
      /^[1-6]$/.test(e.key)
    ) {
      const command = results.querySelector('[data-shortcut="' + e.key + '"]');
      if (command) {
        e.preventDefault();
        if (!e.repeat && (e.key !== "6" || confirm("Sign out?")))
          command.click();
      }
    } else if (["ArrowUp", "ArrowDown"].includes(e.key)) {
      e.preventDefault();
      select(selected + (e.key === "ArrowDown" ? 1 : -1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (e.repeat) return;
      const active = results.querySelector('[aria-selected="true"]');
      if (active) active.click();
      else pendingEnter = true;
    }
  }
});
