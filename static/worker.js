importScripts("/static/highlight.js");
const languages = hljs
  .listLanguages()
  .map((id) => {
    const l = hljs.getLanguage(id);
    return { id, name: l.name || id, aliases: l.aliases || [] };
  })
  .sort((a, b) => a.name.localeCompare(b.name));
postMessage({ languages });
onmessage = ({ data: { lang, text, seq } }) => {
  try {
    const result = hljs.highlight(text, {
      language: lang,
      ignoreIllegals: true,
    });
    postMessage({ html: result.value, seq });
  } catch {
    postMessage({ seq });
  }
};
