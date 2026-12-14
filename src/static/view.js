"use strict";
const $ = (s) => document.querySelector(s);
const code = $("#code"),
  language = $("#language"),
  meta = $("#meta");
let languages = [],
  worker,
  ready,
  seq = 0,
  timer;
let lang = language.dataset.lang || "plaintext";
function label() {
  language.textContent =
    languages.find((l) => l.id === lang)?.name ||
    (lang === "plaintext" ? "Plain Text" : lang);
  if (!meta)
    language.setAttribute(
      "aria-label",
      language.textContent + ", select language mode",
    );
}
function stopHighlighting() {
  worker?.terminate();
  worker = ready = null;
}
// Plain text needs neither a worker nor the language bundle.
function start() {
  if (ready) return ready;
  worker = new Worker("/static/worker.js?v=2");
  ready = new Promise((resolve, reject) => {
    const fail = () => {
      clearTimeout(timeout);
      stopHighlighting();
      reject(new Error("Languages unavailable. Close and try again."));
    };
    const timeout = setTimeout(fail, 10000);
    worker.onerror = fail;
    worker.onmessage = ({ data }) => {
      if (data.languages) {
        clearTimeout(timeout);
        languages = data.languages;
        label();
        resolve(languages);
        return;
      }
      if (data.seq !== seq) return;
      clearTimeout(timer);
      if (data.html !== undefined) {
        // Only use Highlight.js escaped output. User strings otherwise go through textContent.
        code.innerHTML = data.html;
      }
    };
  });
  return ready;
}
const encoder = new TextEncoder();
function formatBytes(n) {
  return n < 1024 ? n + " B" : (n / 1024).toFixed(1) + " KiB";
}
async function show(text, expires, burn) {
  const request = ++seq;
  clearTimeout(timer);
  const count = text ? text.split("\n").length : 0;
  $("#lines").textContent =
    count > 5000
      ? ""
      : Array.from({ length: count }, (_, i) => i + 1).join("\n");
  code.textContent = text;
  label();
  $("#info").textContent =
    count +
    (count === 1 ? " line · " : " lines · ") +
    formatBytes(encoder.encode(text).length);
  $("#expiry").textContent =
    burn && meta
      ? "Link used · Copy before leaving"
      : (burn ? "One-time · " : "") +
        (expires
          ? "Expires " + new Date(expires * 1000).toLocaleString()
          : "Never expires");
  if (lang === "plaintext" || !text) return;
  try {
    await start();
    if (request !== seq) return;
    worker.postMessage({ text, lang, seq });
    timer = setTimeout(stopHighlighting, 2500);
  } catch {
    // The unformatted source remains readable and copyable.
  }
}
const feedback = new WeakMap();
function resetFeedback(button) {
  const old = feedback.get(button);
  if (!old) return;
  clearTimeout(old.timer);
  button.textContent = old.label;
  feedback.delete(button);
}
async function copy(button, text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    window.prompt("Copy manually", text);
    return;
  }
  resetFeedback(button);
  feedback.set(button, {
    label: button.textContent,
    timer: setTimeout(() => resetFeedback(button), 1200),
  });
  button.textContent = "Copied";
}
function localRaw(text) {
  const url = URL.createObjectURL(
    new Blob([text], { type: "text/plain;charset=utf-8" }),
  );
  window.open(url, "_blank", "noopener");
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}
if (meta) {
  const source = code.textContent;
  show(source, Number(meta.dataset.expires), meta.dataset.burn === "true");
  $("#copy").onclick = () => copy($("#copy"), source);
  if (meta.dataset.burn === "true") $("#raw").onclick = () => localRaw(source);
}
