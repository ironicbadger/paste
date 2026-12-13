"use strict";
const $ = (s) => document.querySelector(s);
const code = $("#code"),
  language = $("#language"),
  meta = $("#meta");
let languages = [],
  worker,
  seq = 0,
  timer,
  source = code.textContent;
let lang = language.dataset.lang || "plaintext";
function label() {
  language.textContent =
    languages.find((l) => l.id === lang)?.name ||
    (lang === "plaintext" ? "Plain Text" : lang);
}
function start() {
  worker = new Worker("/static/worker.js");
  worker.onmessage = ({ data }) => {
    if (data.languages) {
      languages = data.languages;
      label();
      if (!meta) {
        language.disabled = false;
        language.dispatchEvent(new Event("ready"));
      }
      return;
    }
    if (data.seq !== seq) return;
    clearTimeout(timer);
    if (data.html !== undefined) {
      // Only use Highlight.js escaped output. User strings otherwise go through textContent.
      code.innerHTML = data.html;
    }
  };
}
function show(text, expires, burn) {
  source = text;
  const count = text.split(String.fromCharCode(10)).length;
  $("#lines").textContent =
    count > 5000
      ? ""
      : Array.from({ length: count }, (_, i) => i + 1).join(
          String.fromCharCode(10),
        );
  code.textContent = text;
  seq++;
  clearTimeout(timer);
  label();
  $("#info").textContent =
    (text ? text.split(String.fromCharCode(10)).length : 0) +
    " lines · " +
    new TextEncoder().encode(text).length +
    " B";
  $("#expiry").textContent =
    burn && meta
      ? "Link used · Copy before leaving"
      : (burn ? "One-time · " : "") +
        (expires
          ? "Expires " + new Date(expires * 1000).toLocaleString()
          : "Never expires");
  if (lang !== "plaintext" && text) {
    worker.postMessage({ text, lang, seq });
    timer = setTimeout(() => {
      worker.terminate();
      start();
    }, 2500);
  }
}
async function copy(button, text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    window.prompt("Copy manually", text);
    return;
  }
  const old = button.textContent;
  button.disabled = true;
  button.textContent = "Copied";
  setTimeout(() => {
    button.textContent = old;
    button.disabled = false;
  }, 1200);
}
function localRaw(text) {
  const url = URL.createObjectURL(
    new Blob([text], { type: "text/plain;charset=utf-8" }),
  );
  window.open(url, "_blank", "noopener");
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}
start();
if (meta) {
  show(source, Number(meta.dataset.expires), meta.dataset.burn === "true");
  $("#copy").onclick = () => copy($("#copy"), source);
  if (meta.dataset.burn === "true") $("#raw").onclick = () => localRaw(source);
}
