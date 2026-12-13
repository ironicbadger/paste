(() => {
  const badge = document.querySelector("#presence"),
    check = document.querySelector("#check"),
    link = badge.querySelector("a"),
    url = badge.dataset.probe;
  function show(state, text, reason) {
    badge.dataset.state = state;
    document.querySelector("#network").textContent = text;
    link.title = reason;
    link.setAttribute("aria-label", text + ". " + reason);
    check.hidden = state !== "unknown";
  }
  async function test() {
    if (check.disabled) return;
    if (!url) {
      show(
        "unknown",
        "Sign in",
        "Tailscale check unavailable. Sign in with Tailscale.",
      );
      check.onclick = () => location.reload();
      return;
    }
    check.disabled = true;
    show("checking", "Sign in", "Checking Tailscale…");
    try {
      const response = await fetch(url + "/presence", {
        signal: AbortSignal.timeout(5000),
        credentials: "omit",
        cache: "no-store",
        redirect: "error",
        referrerPolicy: "no-referrer",
      });
      if (!response.ok) throw Error();
      const { name } = await response.json();
      show(
        "yes",
        name ? "Hello, " + name : "Sign in",
        "Tailscale detected. Sign in to verify editor access.",
      );
    } catch {
      show(
        "unknown",
        "Sign in",
        "Tailscale not detected. Check your connection or try signing in.",
      );
    } finally {
      check.disabled = false;
    }
  }
  check.onclick = test;
  addEventListener("online", test);
  addEventListener("pageshow", (e) => {
    if (e.persisted) test();
  });
  test();
})();
