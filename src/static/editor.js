"use strict";
const cfg = $("#config").dataset;
const title = $("#title"),
  body = $("#body"),
  ttl = $("#ttl"),
  burn = $("#burn"),
  message = $(".message");
let current,
  editing,
  busy = false,
  requestID;
const recover = $("#recover");
const maxBytes = 256 * 1024;
function clearMessage() {
  message.textContent = "";
  recover.hidden = true;
}
function changed() {
  clearMessage();
  requestID = undefined;
}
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
  else updateTools();
}
function stats() {
  const size = encoder.encode(body.value).length;
  $("#info").textContent =
    size > maxBytes
      ? (size - maxBytes).toLocaleString() + " B over the 256 KiB limit"
      : formatBytes(size) + " / 256 KiB";
  $("#expiry").textContent =
    ttl.value === "-1" && current?.Expires
      ? "Expires " + new Date(current.Expires * 1000).toLocaleString()
      : "";
  updateTools();
}
function updateTools() {
  $("#raw").hidden = !body.value;
  $("#copy").disabled = !body.value;
}
function load(p) {
  current = p;
  resetFeedback($("#copy"));
  resetFeedback($("#share"));
  changed();
  title.value = p?.Title || "";
  body.value = p?.Body || "";
  if (p) p.Body = body.value; // Textareas normalise CRLF to LF.
  lang = p?.Lang || "plaintext";
  burn.checked = !!p?.Burn;
  // Only a saved paste has a deadline that can be retained.
  ttl.querySelector('option[value=""]')?.remove();
  ttl.querySelector('option[value="-1"]')?.remove();
  if (p) ttl.prepend(new Option("Keep existing", "-1"));
  ttl.value = p ? "-1" : "2592000";
  display(!p);
  if (!busy) (p ? $("#share") : body).focus();
}
let locked = false,
  renewTimer,
  pending;

async function lockEditor() {
  if (locked) return;
  locked = true;
  clearTimeout(renewTimer);
  if ($("dialog")?.open) closePalette();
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
function renew(timeout) {
  return fetch(cfg.probe + "/renew", {
    method: "POST",
    body: new URLSearchParams({
      token: cfg.token,
      profile: profileLoaded ? "0" : "1",
    }),
    credentials: "omit",
    redirect: "error",
    cache: "no-store",
    referrerPolicy: "no-referrer",
    signal: AbortSignal.timeout(timeout),
  });
}
function verify() {
  if (locked) return Promise.resolve(false);
  if (pending) return pending;
  clearTimeout(renewTimer);
  pending = (async () => {
    try {
      if (!cfg.probe) throw Error();
      let r, restore;
      try {
        r = await renew(4000);
      } catch (error) {
        // Brief transport interruption. Never expose an unverified editor
        // while retrying, or retry a denial, timeout or offline transition.
        if (locked || error.name !== "TypeError" || !navigator.onLine)
          throw error;
        if ($("dialog")?.open) closePalette();
        restore = document.activeElement;
        document.body.hidden = true;
        r = await renew(1250);
      }
      if (!profileLoaded && r.status === 200) {
        const profile = await r.json();
        if (!locked) showProfile(profile);
        profileLoaded = true;
      } else if (r.status !== 204) throw Error();
      if (locked) return false;
      document.body.hidden = false;
      if (restore) restore.focus({ preventScroll: true });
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
async function api(path, data, signal) {
  if (!(await verify())) throw Error("Signed out.");
  const response = await fetch(path, {
    signal: signal
      ? AbortSignal.any([signal, AbortSignal.timeout(20000)])
      : AbortSignal.timeout(20000),
    ...(data && {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-CSRF-Token": cfg.token,
      },
      body: JSON.stringify(data),
    }),
  });
  if (response.status === 401 || response.status === 403) {
    lockEditor();
    throw Error("Signed out.");
  }
  if (!response.ok) {
    const reason = [400, 409].includes(response.status)
      ? (await response.text()).trim()
      : {
          404: "Paste expired or deleted.",
          413: "Maximum paste size is 256 KiB.",
        }[response.status];
    const error = new Error(reason || "Request failed. Try again.");
    error.status = response.status;
    throw error;
  }
  if (response.status !== 204) return response.json();
}
function errorMessage(error) {
  return error.status
    ? error.message
    : "Request failed. Check your connection and try again.";
}
function signOut() {
  if (leave()) lockEditor();
}
$("#sign-out").onclick = signOut;
async function write(path, data) {
  if (busy || locked) return;
  busy = true;
  clearMessage();
  const controls = document.querySelectorAll(
    ".appbar button,.toolbar button,.toolbar input,textarea,.options :is(button,input,select)",
  );
  controls.forEach((el) => (el.disabled = true));
  $("#save").textContent = path === "/delete" ? "Deleting…" : "Saving…";
  let target;
  try {
    const p = await api(path, data);
    if (locked) return;
    load(p);
    window.scrollTo(0, 0);
    target = p ? $("#share") : body;
    if (!p) message.textContent = "Paste deleted.";
  } catch (e) {
    message.textContent = errorMessage(e);
    if (path === "/save" && [404, 409].includes(e.status))
      recover.hidden = false;
    target = path === "/delete" ? $("#search") : editing ? body : $("#save");
    (recover.hidden ? message : recover).scrollIntoView({ block: "nearest" });
  } finally {
    busy = false;
    if (!locked) {
      controls.forEach((el) => (el.disabled = false));
      $("#copy").disabled = !body.value;
      $("#save").textContent = current ? "Save changes" : "Create paste";
      target.focus({ preventScroll: true });
    }
  }
}
recover.onclick = () => {
  changed();
  current = null;
  // Never silently replace a deadline with a longer one.
  ttl.querySelector('option[value="-1"]')?.remove();
  ttl.value = "";
  ttl.prepend(new Option("Choose expiry", "", true, true));
  display(true);
  ttl.focus();
};
function save() {
  if (busy || locked) return;
  if (current && !dirty()) {
    display(false);
    $("#share").focus();
    return;
  }
  if (!body.value || encoder.encode(body.value).length > maxBytes) {
    display(true);
    message.textContent = body.value
      ? "Maximum paste size is 256 KiB."
      : "Enter some text first.";
    body.focus();
    message.scrollIntoView({ block: "nearest" });
    return;
  }
  if (!ttl.value || (!current && ttl.value === "-1")) {
    message.textContent = "Choose an expiry for this paste.";
    ttl.focus();
    return;
  }
  write("/save", {
    ID: current?.ID,
    Revision: current?.Revision,
    RequestID: (requestID ??= crypto.randomUUID()),
    Title: title.value,
    Body: body.value,
    Lang: lang,
    TTL: Number(ttl.value),
    Burn: burn.checked,
  });
}
$("#raw").onclick = () => {
  if (current && !dirty() && !current.Burn)
    window.open(cfg.public + "/raw/" + current.ID, "_blank", "noopener");
  else localRaw(body.value);
};
$("#copy").onclick = () => copy($("#copy"), body.value);
$("#share").onclick = () => copy($("#share"), link());
$("#save").onclick = save;
$("#new").onclick = () => {
  if (leave()) load(null);
};
$("#edit").onclick = () => {
  display(!editing);
  if (editing) body.focus();
};
title.oninput = () => {
  changed();
  updateResult();
};
body.oninput = () => {
  resetFeedback($("#copy"));
  changed();
  stats();
};
ttl.onchange = burn.onchange = () => {
  changed();
  display(editing);
};
window.addEventListener("beforeunload", (e) => {
  if (!locked && dirty()) {
    e.preventDefault();
    e.returnValue = true;
  }
});
window.addEventListener("pagehide", () => {
  if ($("dialog")?.open) closePalette();
  document.body.hidden = true;
});
window.addEventListener("pageshow", (e) => {
  if (e.persisted) verify();
});
window.addEventListener("focus", verify);
window.addEventListener("online", verify);
window.addEventListener("offline", lockEditor);
if (!/Mac|iPhone|iPad/.test(navigator.platform))
  $("#search kbd").textContent = "Ctrl K";
load(null);
verify();
document.addEventListener("visibilitychange", () => {
  if (document.hidden && $("dialog")?.open) closePalette();
  if (!document.hidden) verify();
});
