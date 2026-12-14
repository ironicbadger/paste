(() => {
  const badge = document.querySelector("#presence"),
    check = document.querySelector("#check"),
    link = badge.querySelector(".signin"),
    url = badge.dataset.probe;
  const hint = document.querySelector("#signin-hint");
  function show(state, text, reason) {
    hint.hidden = state !== "unknown";
    hint.textContent = hint.hidden ? "" : reason;
    badge.dataset.state = state;
    document.querySelector("#network").textContent = text;
    link.title = reason;
    link.setAttribute("aria-label", text + ". " + reason);
    link.disabled = state !== "yes";
    check.hidden = state !== "unknown";
  }
  async function request(path, data) {
    const response = await fetch(path, {
      method: data ? "POST" : "GET",
      body: data ? new URLSearchParams(data) : undefined,
      signal: AbortSignal.timeout(8000),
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
    if (error.status === 403 && error.privateCheck) {
      show(
        "unknown",
        "Account not allowed",
        "Switch to an allowed Tailscale account and retry.",
      );
    } else if (error.status === 401 && error.privateCheck) {
      show(
        "unknown",
        "Can’t verify device",
        "Use a personal Tailscale device and retry.",
      );
    } else if (error.status) {
      show("unknown", "Sign-in failed", "Retry to start a new sign-in.");
    } else {
      show(
        "unknown",
        "Can’t verify Tailscale",
        "Check you’re on the right tailnet and retry.",
      );
    }
  }
  async function test() {
    if (check.disabled) return;
    if (!url) {
      show(
        "unknown",
        "Not ready yet",
        "Paste is connecting to Tailscale. Retry in a moment.",
      );
      check.onclick = () => location.reload();
      return;
    }
    check.disabled = true;
    show("checking", "Checking…", "Checking Tailscale");
    try {
      const { name } = await request(url + "/presence");
      show(
        "yes",
        name ? "Hello, " + name : "Sign in",
        "Sign in with Tailscale",
      );
    } catch (error) {
      failed(error);
    } finally {
      check.disabled = false;
    }
  }
  link.onclick = async () => {
    check.disabled = true;
    show("checking", "Signing in…", "Verifying Tailscale identity");
    try {
      const { binding } = await request("/login/start", {});
      const { ticket } = await request(url + "/ticket", { binding });
      await request("/login", { ticket });
      location.replace("/");
    } catch (error) {
      failed(error);
    } finally {
      check.disabled = false;
    }
  };
  check.onclick = test;
  addEventListener("online", test);
  addEventListener("pageshow", (e) => {
    if (e.persisted) test();
  });
  test();
})();
