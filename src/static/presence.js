(() => {
  const badge = document.querySelector("#presence"),
    check = document.querySelector("#check"),
    link = badge.querySelector(".signin"),
    url = badge.dataset.probe;
  function show(state, text, reason) {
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
    if (!response.ok) throw new Error(response.status);
    if (response.status !== 204) return response.json();
  }
  function failed(error) {
    if (error.message === "403")
      show(
        "unknown",
        "Access denied",
        "Use a device owned by an allowed Tailscale user.",
      );
    else
      show(
        "unknown",
        "Tailscale unavailable",
        "Check your tailnet connection and browser permissions, then retry.",
      );
  }
  async function test() {
    if (check.disabled) return;
    if (!url) {
      failed(new Error());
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
