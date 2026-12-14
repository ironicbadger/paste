(() => {
  const badge = document.querySelector("#presence"),
    check = document.querySelector("#check"),
    link = badge.querySelector(".signin"),
    url = badge.dataset.probe;
  const hint = document.querySelector("#signin-hint");
  function show(state, text, reason) {
    if (
      badge.dataset.state === state &&
      link.title === reason &&
      document.querySelector("#network").textContent === text
    )
      return;
    hint.hidden = state !== "unknown";
    hint.textContent = hint.hidden ? "" : reason;
    badge.dataset.state = state;
    document.querySelector("#network").textContent = text;
    link.title = reason;
    link.setAttribute("aria-label", text + ". " + reason);
    link.disabled = state !== "yes";
    check.hidden = state !== "unknown";
  }
  async function request(path, data, signal) {
    const response = await fetch(path, {
      method: data ? "POST" : "GET",
      body: data ? new URLSearchParams(data) : undefined,
      signal: signal ?? AbortSignal.timeout(8000),
      credentials: "same-origin",
      cache: "no-store",
      redirect: "error",
      referrerPolicy: "no-referrer",
    });
    if (!response.ok) {
      const error = new Error("Sign-in request failed");
      error.status = response.status;
      error.privateCheck = path.startsWith("https://");
      throw error;
    }
    if (response.status !== 204) return response.json();
  }
  function failed(error) {
    if (error.privateCheck && [401, 403].includes(error.status)) {
      denied();
    } else if (error.status) {
      show("unknown", "Sign-in failed", "Retry to start a new sign-in.");
    } else denied();
  }
  function denied() {
    show(
      "unknown",
      "User not permitted",
      "Check you’re on the right tailnet and retry.",
    );
  }
  // A tailnet switch need not fire a browser network event.
  let timer,
    probe,
    signingIn = false;
  function pause() {
    clearTimeout(timer);
    probe?.abort();
    probe = null;
  }
  function schedule() {
    if (!document.hidden && !signingIn) timer = setTimeout(test, 3000);
  }
  async function test() {
    pause();
    if (document.hidden || signingIn) return;
    if (!url) {
      show(
        "unknown",
        "Not ready yet",
        "Paste is connecting to Tailscale. Retry in a moment.",
      );
      check.onclick = () => location.reload();
      return;
    }
    const current = (probe = new AbortController());
    if (!badge.dataset.state)
      show("checking", "Checking…", "Checking Tailscale");
    try {
      const { name } = await request(
        url + "/presence",
        undefined,
        AbortSignal.any([current.signal, AbortSignal.timeout(4000)]),
      );
      if (probe !== current) return;
      show(
        "yes",
        name ? "Hello, " + name : "Sign in",
        "Sign in with Tailscale",
      );
    } catch (error) {
      if (probe === current) failed(error);
    } finally {
      if (probe === current) {
        probe = null;
        schedule();
      }
    }
  }
  link.onclick = async () => {
    pause();
    signingIn = true;
    show("checking", "Signing in…", "Verifying Tailscale identity");
    try {
      const { binding } = await request("/login/start", {});
      const { ticket } = await request(url + "/ticket", { binding });
      await request("/login", { ticket });
      location.replace("/");
    } catch (error) {
      signingIn = false;
      failed(error);
      schedule();
    }
  };
  check.onclick = test;
  addEventListener("online", test);
  addEventListener("focus", test);
  addEventListener("pagehide", pause);
  document.addEventListener("visibilitychange", test);
  addEventListener("pageshow", (e) => {
    if (e.persisted) {
      signingIn = false;
      test();
    }
  });
  test();
})();
