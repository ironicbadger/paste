const assert = require("node:assert/strict");

// Continue in the signed-in browser with a consumed one-time paste.
module.exports = async function workflows(p, guest, site) {
  const focused = () => p.evaluate(() => document.activeElement.id);
  const key = (name) => p.keyboard.press(name);
  const message = (text) =>
    p.locator(".message").filter({ hasText: text }).waitFor();
  const link = () => p.innerText("#paste-url");
  const raw = async (url) =>
    (await guest.request.get(url.replace("/p/", "/raw/"))).text();
  await p.click("#edit");
  assert.equal(await focused(), "body");
  await p.fill("#body", "new one-time draft");
  await p.click("#save");
  await message("expired or deleted");
  await p.click("#recover");
  assert.equal(await p.inputValue("#body"), "new one-time draft");
  assert(await p.isChecked("#burn"));
  assert.equal(await focused(), "ttl");
  await p.click("#save");
  await message("Choose an expiry");
  await p.selectOption("#ttl", "3600");
  await key("Control+Enter");
  await p.waitForSelector("#paste-url");
  assert.equal(await p.innerText("#link-label"), "One-time link");
  const oneTime = await link();
  assert.equal(
    (await guest.request.get(oneTime.replace("/p/", "/raw/"))).status(),
    404,
  );
  await p.click("#new");
  await p.click("#save");
  await message("Enter some text");
  assert.equal(await focused(), "body");
  await p.fill("#body", "é".repeat(131073));
  assert.match(await p.innerText("#info"), /^2 B over/);
  await p.click("#save");
  await message("Maximum paste size is 256 KiB.");
  await p.fill("#body", "Original content");
  assert.equal(await p.innerText(".message"), "");
  await p.fill("#title", "Recovery test");

  // Deliberately drop the response *after* SQLite has committed.
  let attempts = 0;
  await p.route("**/save", async (r) => {
    attempts++;
    const response = await r.fetch();
    assert.equal(response.status(), 200);
    if (attempts === 1) await r.abort();
    else await r.fulfill({ response });
  });
  await key("Control+Enter");
  await message("Request failed");
  assert.equal(await p.inputValue("#body"), "Original content");
  assert.equal(await focused(), "body");
  await key("Control+Enter");
  await p.waitForSelector("#paste-url");
  const saved = await link();
  await key("Control+Enter");
  await p.click("#search");
  await p.fill("#query", "recovery test");
  await p.waitForSelector("#results time");
  assert.equal(attempts, 2);
  assert.equal(await p.locator("#results time").count(), 1);
  await p.unroute("**/save");
  await key("Escape");
  assert.equal(await p.locator("dialog").isVisible(), false);
  await p.click("#copy");
  assert.equal(
    await p.evaluate(() => navigator.clipboard.readText()),
    "Original content",
  );
  const opened = p.waitForEvent("popup");
  await p.click("#raw");
  const textPage = await opened;
  await textPage.waitForLoadState();
  assert.equal(
    await textPage.evaluate(() => document.contentType),
    "text/plain",
  );
  assert.equal(await textPage.textContent("body"), "Original content");
  await textPage.close();
  assert.equal(await link(), saved);
  assert.match(await p.innerText("#info"), /^1 line · /);

  const second = await p.context().newPage();
  second.setDefaultTimeout(4500);
  await second.goto(site);
  await second.click("#search");
  await second.fill("#query", "original content");
  await second.keyboard.press("Enter");
  await second.waitForSelector("#paste-url");
  assert.equal(await second.innerText("#paste-url"), saved);
  await p.click("#edit");
  await p.fill("#body", "New content");
  await key("Control+k");
  await p.waitForSelector("#results time");
  assert.equal(await p.locator('[data-shortcut="4"]').count(), 0);
  await key("ArrowDown");
  const active = await p.getAttribute("#query", "aria-activedescendant");
  assert.equal(
    await p.getAttribute("#results [aria-selected=true]", "id"),
    active,
  );
  await key("Tab");
  assert.equal(await focused(), "close");
  await key("Escape");
  assert.equal(await focused(), "body");
  await p.route(
    "**/save",
    async (r) => {
      const response = await r.fetch();
      assert.equal(response.status(), 200);
      await r.abort();
    },
    { times: 1 },
  );
  await key("Control+Enter");
  await message("Request failed");
  assert.equal(await raw(saved), "New content");
  await key("Control+Enter");
  await p.waitForSelector("#paste-url");
  await second.fill("#title", "Stale rename");
  await second.click("#save");
  await second.waitForSelector("#recover");
  assert.match(await second.innerText(".message"), /changed/i);
  assert.equal(await second.inputValue("#body"), "Original content");
  assert.equal(await raw(saved), "New content");
  second.once("dialog", (d) => d.accept());
  await second.click("#new");
  await second.close();

  // Cancel slow requests. Neither an old response nor an HTTP failure
  // should change the draft or consume the editor's keyboard focus.
  let release;
  const held = new Promise((resolve) => {
    release = resolve;
  });
  const cancelled = p.waitForEvent("requestfailed", (r) =>
    r.url().endsWith("/library?summary=1"),
  );
  await p.route(
    "**/library?summary=1",
    async (r) => {
      await held;
      if (!r.request().failure()) await r.fulfill({ json: [] });
    },
    { times: 1 },
  );
  const requested = p.waitForRequest("**/library?summary=1");
  await key("Control+k");
  await requested;
  await p.waitForSelector("#search-status");
  await key("Enter");
  assert(await p.isVisible("dialog"));
  await p.fill("#query", "no such paste");
  await p.waitForSelector('#search-status:text("No matches")');
  await cancelled;
  release();
  await key("Escape");
  await p.route("**/library?summary=1", (r) => r.fulfill({ status: 503 }), {
    times: 1,
  });
  await p.click("#search");
  await p.waitForSelector('#search-status:text("Request failed")');
  await p.click("#close");
  assert.equal(await link(), saved);
  await p.click("#search");
  await key("4");
  await p.waitForSelector('#share:text("Copied")');
  assert.equal(await p.evaluate(() => navigator.clipboard.readText()), saved);
  await key("Control+k");
  p.once("dialog", (d) => d.dismiss());
  await key("5");
  assert.equal(await raw(saved), "New content");
  await p.route("**/delete", (r) => r.fulfill({ status: 500 }), { times: 1 });
  await key("Control+k");
  p.once("dialog", (d) => d.accept());
  await key("5");
  await message("Request failed");
  assert.equal(await focused(), "search");
  await key("Control+k");
  p.once("dialog", (d) => d.accept());
  await key("5");
  await message("Paste deleted");
  assert.equal(await focused(), "body");
  assert.equal((await guest.request.get(saved)).status(), 404);
  await p.fill("#body", "Recover a transient network interruption");
  await p.route("**/renew", (r) => r.abort(), { times: 1 });
  const resumed = p.waitForResponse(
    (r) => r.url().endsWith("/renew") && r.status() === 204,
  );
  await p.evaluate(() => window.dispatchEvent(new Event("focus")));
  await resumed;
  await p.waitForSelector("#body");
  assert.equal(
    await p.inputValue("#body"),
    "Recover a transient network interruption",
  );
  await p.fill("#body", "");
};
