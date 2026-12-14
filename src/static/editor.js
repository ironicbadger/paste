"use strict";
const cfg = $("#config").dataset,
  dialog = $("dialog"),
  query = $("#query"),
  results = $("#results");
const title = $("#title"),
  body = $("#body"),
  ttl = $("#ttl"),
  burn = $("#burn"),
  message = $(".message");
let current,
  editing,
  busy = false,
  palette = "",
  list = [],
  selected = 0,
  generation = 0;
const dirty = () =>
  current
    ? title.value !== current.Title ||
      body.value !== current.Body ||
      lang !== current.Lang ||
      ttl.value !== "-1" ||
      burn.checked !== current.Burn
    : !!(body.value || title.value);
const leave = () => !busy && (!dirty() || confirm("Discard unsaved changes?"));
const link = () => cfg.public + "/p/" + current.ID;
function updateResult() {
  const saved = current && !editing && !dirty();
  $("#result").hidden = !saved;
  $(".options").hidden = !!saved;
  $("#link-label").textContent = current?.Burn ? "One-time link" : "Share link";
  const url = $("#paste-url");
  url.textContent = current ? link() : "";
  if (current) url.href = link();
  else url.removeAttribute("href");
}
function display(edit) {
  editing = edit;
  body.hidden = !edit;
  $("pre").hidden = edit;
  $("#edit").textContent = edit ? "Preview" : "Edit";
  $("#save").textContent = current ? "Save changes" : "Create paste";
  updateResult();
  $("#raw").hidden = !body.value;
  show(
    edit ? "" : body.value,
    ttl.value === "-1" ? current?.Expires || 0 : 0,
    burn.checked,
  );
  if (!edit && Number(ttl.value) > 0) {
    $("#expiry").textContent =
      (burn.checked ? "One-time · " : "") +
      "Expires " +
      ttl.selectedOptions[0].text +
      " after saving";
  }
  if (edit) stats();
}
function stats() {
  $("#info").textContent =
    new TextEncoder().encode(body.value).length + " / 262144 B";
  $("#expiry").textContent =
    ttl.value === "-1" && current?.Expires
      ? "Expires " + new Date(current.Expires * 1000).toLocaleString()
      : "";
  $("#raw").hidden = !body.value;
}
function load(p) {
  current = p;
  message.textContent = "";
  title.value = p?.Title || "";
  body.value = p?.Body || "";
  lang = p?.Lang || "plaintext";
  burn.checked = !!p?.Burn;
  // Only a saved paste has a deadline that can be retained.
  ttl.querySelector('option[value="-1"]')?.remove();
  if (p) ttl.prepend(new Option("Keep existing", "-1"));
  ttl.value = p ? "-1" : "2592000";
  display(!p);
  if (!p) body.focus();
}
let locked = false,
  renewTimer,
  pending;

async function lockEditor() {
  if (locked) return;
  locked = true;
  clearTimeout(renewTimer);
  if (dialog.open) closePalette();
  document.body.replaceChildren();
  document.body.inert = true;
  await fetch("/logout", {
    signal: AbortSignal.timeout(1500),
    method: "POST",
    headers: { "X-CSRF-Token": cfg.token },
    keepalive: true,
  }).catch(() => {});
  location.replace("/signed-out");
}

let profileLoaded = false;
function showProfile({ name, photo }) {
  const button = $(".account"),
    avatar = $("#profile .avatar");
  if (name) {
    $("#profile-name").textContent = name;
    button.title = name;
    button.setAttribute("aria-label", "Account menu for " + name);
    button.textContent = avatar.textContent = Array.from(name)[0].toUpperCase();
  } else avatar.replaceChildren(button.firstElementChild.cloneNode(true));
  if (!photo) return;
  const image = new Image();
  image.alt = "";
  image.referrerPolicy = "no-referrer";
  image.onload = () => {
    if (locked) return;
    button.replaceChildren(image);
    avatar.replaceChildren(image.cloneNode());
  };
  image.src = photo;
}
function verify() {
  if (locked) return Promise.resolve(false);
  if (pending) return pending;
  clearTimeout(renewTimer);
  pending = (async () => {
    try {
      if (!cfg.probe) throw Error();
      const r = await fetch(cfg.probe + "/renew", {
        method: "POST",
        body: new URLSearchParams({
          token: cfg.token,
          profile: profileLoaded ? "0" : "1",
        }),
        credentials: "omit",
        redirect: "error",
        cache: "no-store",
        referrerPolicy: "no-referrer",
        signal: AbortSignal.timeout(4000),
      });
      if (!profileLoaded && r.status === 200) {
        const profile = await r.json();
        if (!locked) showProfile(profile);
        profileLoaded = true;
      } else if (r.status !== 204) throw Error();
      if (locked) return false;
      document.body.hidden = false;
      renewTimer = setTimeout(verify, 3000);
      return true;
    } catch {
      lockEditor();
      return false;
    } finally {
      pending = null;
    }
  })();
  return pending;
}
async function api(path, data) {
  if (!(await verify())) throw Error("Signed out.");
  const response = await fetch(
    path,
    data
      ? {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-CSRF-Token": cfg.token,
          },
          body: JSON.stringify(data),
        }
      : {},
  );
  if (response.status === 401 || response.status === 403) {
    lockEditor();
    throw Error("Signed out.");
  }
  if (response.status === 400) {
    const reason = (await response.text()).trim();
    throw Error(reason || "Invalid request. Your draft is still here.");
  }
  if (!response.ok)
    throw Error(
      {
        404: "Paste expired or deleted.",
        413: "Maximum paste size is 256 KiB.",
      }[response.status] || "Request failed. Try again.",
    );
  if (response.status !== 204) return response.json();
}
function signOut() {
  if (leave()) lockEditor();
}
$("#sign-out").onclick = signOut;
async function write(path, data) {
  if (busy) return;
  busy = true;
  const controls = [
    ...document.querySelectorAll(
      ".appbar button,.toolbar button,.toolbar input,textarea,.options :is(button,input,select)",
    ),
  ];
  controls.forEach((el) => (el.disabled = true));
  try {
    const p = await api(path, data);
    load(p);
    if (p) {
      window.scrollTo(0, 0);
      $("#share").focus({ preventScroll: true });
    } else message.textContent = "Paste deleted.";
  } catch (e) {
    message.textContent = e.message;
  } finally {
    busy = false;
    controls.forEach((el) => (el.disabled = false));
  }
}
function save() {
  if (!body.value) {
    message.textContent = "Enter some text first.";
    return;
  }
  if (!ttl.value || (!current && ttl.value === "-1")) {
    message.textContent = "Choose an expiry for this paste.";
    ttl.focus();
    return;
  }
  write("/save", {
    ID: current?.ID,
    Title: title.value,
    Body: body.value,
    Lang: lang,
    TTL: Number(ttl.value),
    Burn: burn.checked,
  });
}
function closePalette() {
  generation++;
  dialog.close();
  results.replaceChildren();
  query.value = "";
  list = [];
  palette = "";
}
function select(i) {
  const rows = [...results.querySelectorAll("button")];
  if (!rows.length) return;
  selected = (i + rows.length) % rows.length;
  rows.forEach((b, j) => b.classList.toggle("active", j === selected));
  rows[selected].scrollIntoView({ block: "nearest" });
}
function pasteDate(created, today) {
  // Compare local calendar days even across daylight saving changes.
  const day = (d) =>
    Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 86400000;
  const age = day(today) - day(created);
  const sinceMonday = (today.getDay() + 6) % 7;
  if (age === 0) return "Today";
  if (age === 1) return "Yesterday";
  if (age > 0 && age <= sinceMonday)
    return created.toLocaleDateString("en-GB", { weekday: "long" });
  if (age > 0 && age <= sinceMonday + 7) return "Last week";
  return created.toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: created.getFullYear() === today.getFullYear() ? undefined : "numeric",
  });
}
function draw() {
  const term = query.value.trim().toLowerCase();
  results.replaceChildren();
  let group = "",
    i = 0;
  const matches = list.filter((x) => x.key.includes(term));
  if (palette === "language" && term)
    matches.sort(
      (a, b) => Number(b.words.includes(term)) - Number(a.words.includes(term)),
    );
  for (const x of matches) {
    if (group !== x.group) {
      group = x.group;
      const h = document.createElement("div");
      h.className = "group";
      h.textContent = group;
      results.append(h);
    }
    const b = document.createElement("button"),
      m = document.createElement("small");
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
    } else m.textContent = x.meta;
    b.append(m);
    if (x.created) {
      const stamp = document.createElement("time");
      stamp.dateTime = x.created.toISOString();
      stamp.title = x.created.toLocaleString();
      stamp.textContent = x.date;
      b.append(stamp);
    }
    const n = i++;
    b.onpointermove = () => {
      if (selected !== n) select(n);
    };
    b.onclick = () => {
      closePalette();
      x.run();
    };
    results.append(b);
  }
  if (!i) results.textContent = "No matches";
  results.scrollTop = 0;
  select(0);
}
async function openPalette(kind) {
  if (busy) return;
  if (dialog.open) {
    closePalette();
    return;
  }
  const id = ++generation;
  palette = kind;
  query.placeholder =
    kind === "language"
      ? "Select language mode…"
      : "Search titles, contents or actions…";
  dialog.showModal();
  query.focus();
  if (kind === "language") {
    if (!languages.length) {
      results.textContent = "Loading languages…";
      await new Promise((resolve) => {
        const ready = () => {
          clearTimeout(timeout);
          language.removeEventListener("ready", ready);
          resolve();
        };
        const timeout = setTimeout(ready, 5000);
        language.addEventListener("ready", ready);
      });
      if (id !== generation) return;
      if (!languages.length) {
        results.textContent = "Languages unavailable. Close and try again.";
        return;
      }
    }
    list = languages.map((l) => {
      const words = [l.name, l.id, ...l.aliases].map((x) => x.toLowerCase());
      return {
        name: l.name,
        key: words.join(" "),
        words,
        group: "Language mode",
        meta: lang === l.id ? "✓" : l.id,
        run: () => {
          lang = l.id;
          display(editing);
          if (editing) body.focus();
        },
      };
    });
  } else {
    list = [];
    function action(shortcut, name, run) {
      list.push({
        name,
        key: name.toLowerCase(),
        meta: "",
        shortcut,
        group: "Actions",
        run,
      });
    }
    action(1, "New paste", () => $("#new").click());
    action(2, "Select language mode", () => openPalette("language"));
    if (current) {
      action(3, "Rename paste", () => {
        title.focus();
        title.select();
      });
      action(4, "Copy link", () => $("#share").click());
      action(5, "Delete paste", () => {
        if (confirm("Delete this paste permanently?"))
          write("/delete", { ID: current.ID });
      });
    }
    action(6, "Sign out", signOut);
    draw();
    const actions = list;

    let pastes;
    try {
      pastes = await api("/library");
    } catch (e) {
      if (id === generation) {
        closePalette();
        message.textContent = e.message;
      }
      return;
    }
    if (id !== generation) return;
    const today = new Date();

    list = pastes
      .map((p) => {
        const created = new Date(p.Created * 1000);
        return {
          name: p.Title,
          key: (p.Title + " " + p.Body).toLowerCase(),
          meta: current?.ID === p.ID ? "Current" : p.Lang,
          group: "Pastes",
          created,
          date: pasteDate(created, today),
          run: () => {
            if (leave()) load(p);
          },
        };
      })
      .concat(actions);
  }
  draw();
}
$("#raw").onclick = (e) => {
  e.preventDefault();
  if (current && !dirty() && !current.Burn)
    location.assign(cfg.public + "/raw/" + current.ID);
  else localRaw(body.value);
};
$("#copy").onclick = () => copy($("#copy"), body.value);
$("#share").onclick = () => copy($("#share"), link());
$("#save").onclick = save;
$("#new").onclick = () => {
  if (leave()) load(null);
};
$("#edit").onclick = () => display(!editing);
$("#search").onclick = () => openPalette("library");
language.onclick = () => openPalette("language");
$("#close").onclick = closePalette;
query.oninput = draw;
dialog.oncancel = (e) => {
  e.preventDefault();
  closePalette();
};
dialog.onclick = (e) => {
  if (e.target === dialog) closePalette();
};
title.oninput = updateResult;
body.oninput = stats;
ttl.onchange = burn.onchange = () => display(editing);
document.addEventListener("keydown", (e) => {
  const mod = e.metaKey || e.ctrlKey;
  if (mod && e.key.toLowerCase() === "k") {
    e.preventDefault();
    openPalette("library");
    return;
  }
  if (dialog.open) {
    if (e.key === "Escape") {
      e.preventDefault();
      closePalette();
      return;
    }
    if (
      palette === "library" &&
      !mod &&
      !e.altKey &&
      !e.isComposing &&
      !query.value &&
      !e.shiftKey &&
      /^[1-6]$/.test(e.key)
    ) {
      const action = results.querySelector('[data-shortcut="' + e.key + '"]');
      if (action) {
        e.preventDefault();
        if (!e.repeat) action.click();
      }
      return;
    }
    if (["ArrowUp", "ArrowDown"].includes(e.key)) {
      e.preventDefault();
      select(selected + (e.key === "ArrowDown" ? 1 : -1));
      query.focus();
    }
    if (e.key === "Enter" && e.target === query) {
      e.preventDefault();
      results.querySelector(".active")?.click();
    }
  } else if (mod && e.key === "Enter") {
    e.preventDefault();
    save();
  }
});
window.addEventListener("beforeunload", (e) => {
  if (!locked && dirty()) {
    e.preventDefault();
    e.returnValue = true;
  }
});
window.addEventListener("pagehide", () => {
  if (dialog.open) closePalette();
  document.body.hidden = true;
});
window.addEventListener("pageshow", (e) => {
  if (e.persisted) verify();
});
window.addEventListener("focus", verify);
window.addEventListener("online", verify);
window.addEventListener("offline", lockEditor);
load(null);
verify();
document.addEventListener("visibilitychange", () => {
  if (document.hidden && dialog.open) closePalette();
  if (!document.hidden) verify();
});
