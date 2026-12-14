const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const [, , site] = process.argv;
(async () => {
  const b = await chromium.launch();
  const owner = await b.newContext({
    ignoreHTTPSErrors: true,
    permissions: ["clipboard-read", "clipboard-write"],
  });
  const p = await owner.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  p.on("console", (m) => {
    if (m.type() === "error") console.log(m.text());
  });
  p.setDefaultTimeout(4500);
  try {
    await p.goto(site + "/manage");
    await p.route("**/presence", (route) =>
      route.fulfill({
        status: 403,
        headers: { "Access-Control-Allow-Origin": site },
      }),
    );
    await p.reload();
    await p.waitForSelector("text=User not permitted");
    assert.equal(await p.isDisabled(".signin"), true);
    assert.equal(await p.locator("textarea").count(), 0);
    await p.unroute("**/presence");
    await p.context().clearCookies();
    await p.goto(site);
    await p.waitForSelector(".signin");
    assert.equal(await p.locator("textarea,#config,#search").count(), 0);
    const pattern = () => p.getAttribute("#print", "fill");
    const first = await pattern();
    assert.match(first, /^url[(]#(ginkgo|tide|grove|blocks)[)]$/);
    assert.equal(await p.locator("#traces").count(), 0);
    await p.waitForSelector("#flap", { timeout: 9000 });
    await p.waitForFunction(
      () =>
        document.querySelector("#flap").getBoundingClientRect().height > 100,
    );
    await p.click("#flap");
    await p.waitForSelector("#peel", { state: "hidden", timeout: 1200 });
    const pressed = Date.now();
    await p.waitForSelector("#flap", { timeout: 4000 });
    assert(Date.now() - pressed >= 1900);
    assert.equal(await pattern(), first);
    await p.click("#replay");
    assert.notEqual(await pattern(), first);
    const second = await pattern();
    await p.waitForSelector(".lane .glue span", { state: "attached" });
    await p.emulateMedia({ reducedMotion: "reduce" });
    await p.waitForSelector("#replay", { state: "hidden" });
    assert.equal(await p.locator(".lane").count(), 0);
    assert.equal(await p.inputValue("#theme"), "paste");
    await p.click(".theme");
    assert.equal(
      await p.getAttribute("[data-print=random]", "aria-pressed"),
      "true",
    );
    await p.selectOption("#theme", "mocha");
    await p.keyboard.press("Escape");
    await p.waitForSelector("#presence[data-state=yes]");
    assert.equal(await p.innerText("#network"), "Hello, Alex");
    await p.route("**/presence", (route) => route.abort());
    await p.waitForSelector("#presence[data-state=unknown]", { timeout: 8000 });
    assert.equal(await pattern(), second);
    assert.equal(await p.innerText("#network"), "User not permitted");
    assert.equal(
      await p.innerText("#signin-hint"),
      "Check you’re on the right tailnet and retry.",
    );
    assert.equal(await p.isDisabled(".signin"), true);
    await p.unroute("**/presence");
    await p.waitForSelector("#presence[data-state=yes]", { timeout: 8000 });
    assert.equal(await p.innerText("#network"), "Hello, Alex");
    assert.equal(await pattern(), second);
    assert.equal(await p.isVisible("#signin-hint"), false);
    await p.setViewportSize({ width: 320, height: 700 });
    assert(
      await p.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await p.setViewportSize({ width: 1280, height: 720 });
    if (process.env.LANDING_PATH)
      await p.screenshot({ path: process.env.LANDING_PATH });
    await p.click(".theme");
    await p.click("[data-print=grove]");
    await p.keyboard.press("Escape");
    await p.reload();
    const chosenPattern = await pattern();
    assert.equal(chosenPattern, "url(#grove)");
    await p.emulateMedia({ reducedMotion: "no-preference" });
    await p.click(".signin");

    await p.waitForSelector("#body");
    assert.equal(await p.inputValue("#theme"), "mocha");
    assert.equal(await pattern(), chosenPattern);
    async function checkStatic(page) {
      assert.equal(await page.locator("#wall.quiet #print").count(), 1);
      assert.equal(
        await page
          .locator("#peel,#drops,#replay,script[src*='paper.js']")
          .count(),
        0,
      );
      assert(
        await page
          .locator("#wall")
          .evaluate((w) => Number(getComputedStyle(w).opacity) <= 0.2),
      );
    }
    await checkStatic(p);
    await p.getByRole("button", { name: "Account menu" }).click();
    assert(await p.isVisible("#sign-out"));
    await p.waitForSelector('#profile-name:text("Alex")');
    assert.equal(await p.innerText("#profile .avatar"), "A");
    assert.equal(await p.innerText(".account"), "A");
    assert.equal(
      await p.getAttribute("[data-print=grove]", "aria-pressed"),
      "true",
    );
    await p.click("[data-print=random]");
    assert.notEqual(await pattern(), chosenPattern);
    for (const theme of [
      "nord",
      "latte",
      "dracula",
      "tokyo",
      "gruvbox",
      "light",
      "dark",
      "system",
    ]) {
      await p.selectOption("#theme", theme);
      assert.equal(await p.getAttribute("html", "data-theme"), theme);
    }
    await p.keyboard.press("Escape");
    await p.evaluate(() => document.fonts.ready);
    async function aligned(selectors) {
      const positions = await p.evaluate(
        (names) =>
          names.map((name) => {
            const el = document.querySelector(name);
            return (
              el.getBoundingClientRect().left +
              parseFloat(getComputedStyle(el).paddingLeft) *
                (name === ".mark" ? 0 : 1)
            );
          }),
        selectors,
      );
      assert.ok(
        Math.max(...positions) - Math.min(...positions) < 1,
        JSON.stringify({ selectors, positions }),
      );
    }
    for (const width of [360, 1280]) {
      await p.setViewportSize({ width, height: 720 });
      await aligned([".mark", "#title", "#body", "#info", ".options label"]);
    }
    if (process.env.EDITOR_PATH) {
      await p.emulateMedia({ colorScheme: "dark" });
      await p.screenshot({ path: process.env.EDITOR_PATH });
      await p.emulateMedia({ colorScheme: "light" });
    }
    const content =
      "services:\n  demo:\n    image: example\n# <script>bad()</script>\n";
    async function checkNewExpiry() {
      assert.equal(await p.locator("#result").isVisible(), false);
      assert.equal(await p.locator("#ttl").inputValue(), "2592000");
      assert.equal(await p.locator('#ttl option[value="-1"]').count(), 0);
    }
    await checkNewExpiry();
    await p.fill("#body", content);
    await p.click("#edit");
    assert.equal(await p.innerText("#expiry"), "Expires 30 days after saving");
    await p.selectOption("#ttl", "0");
    assert.equal(await p.innerText("#expiry"), "Never expires");
    await p.selectOption("#ttl", "2592000");
    await p.click("#edit");
    await p.fill("#title", "compose.yaml");
    await p.click("#language");
    await p.fill("#query", "yml");
    await p.keyboard.press("Enter");
    await p.waitForSelector('#language:text("YAML")');
    await p.keyboard.press("Meta+Enter");
    await p.waitForSelector("#code .hljs-attr");
    if (process.env.PREVIEW_PATH)
      await p.screenshot({ path: process.env.PREVIEW_PATH });
    assert.equal(await p.locator("#code").textContent(), content);
    await p.waitForSelector("#paste-url");
    assert.equal(
      await p.locator("#share").evaluate((el) => el === document.activeElement),
      true,
    );
    assert.equal(await p.locator(".options").isVisible(), false);
    assert.ok(
      (await p.locator("#paste-url").boundingBox()).y <
        (await p.locator("pre").boundingBox()).y,
    );
    await p.click("#share");
    const url = await p.evaluate(() => navigator.clipboard.readText());
    assert(url.startsWith(site + "/p/"));
    await aligned([".mark", "#title", "#paste-url", "#link-label", "#info"]);
    assert.equal(await p.innerText("#paste-url"), url);
    assert.equal(await p.getAttribute("#paste-url", "href"), url);
    assert.equal(await p.locator("#ttl").inputValue(), "-1");
    await p.click("#new");
    await checkNewExpiry();
    assert.equal(await p.locator("#results").textContent(), "");
    await p.keyboard.press("Meta+k");
    await p.fill("#query", "example");
    await p.waitForSelector("#results time");
    assert.equal(await p.innerText("#results time"), "Today");
    assert.deepEqual(
      await p.evaluate(() =>
        [0, 1, 2, 7, 20].map((days) =>
          pasteDate(new Date(2026, 2, 30 - days), new Date(2026, 2, 30)),
        ),
      ),
      ["Today", "Yesterday", "Last week", "Last week", "10 Mar"],
    );
    await p.waitForSelector('#results button:has-text("compose.yaml")');

    await p.keyboard.press("Enter");
    await p.waitForSelector("#code .hljs-attr");
    await p.click("#search");
    await p.waitForSelector('#results [data-shortcut="6"]');
    assert.deepEqual(await p.locator("#results kbd").allTextContents(), [
      "1",
      "2",
      "3",
      "4",
      "5",
      "6",
    ]);
    if (process.env.PALETTE_PATH)
      await p.screenshot({ path: process.env.PALETTE_PATH });
    await p.keyboard.press("2");
    await p.waitForSelector('#results button:has-text("YAML")');
    await p.keyboard.press("Escape");
    await p.click("#search");
    await p.fill("#query", "rename");
    await p.waitForSelector("#results button:has-text('Rename paste')");
    await p.keyboard.press("3");
    assert.equal(await p.inputValue("#query"), "rename3");
    await p.keyboard.press("Escape");
    await p.keyboard.press("Meta+k");
    await p.keyboard.press("3");
    assert(
      await p.locator("#title").evaluate((el) => document.activeElement === el),
    );
    await p.fill("#title", "changed.yaml");
    await p.click("#save");
    await p.waitForSelector("#paste-url");
    assert.equal(await p.innerText("#paste-url"), url);
    await p.keyboard.press("Meta+k");
    await p.waitForSelector('#results button:has-text("changed.yaml")');
    await p.keyboard.press("Escape");
    assert.equal(await p.locator("#results").textContent(), "");
    const guest = await b.newPage({ ignoreHTTPSErrors: true });
    guest.setDefaultTimeout(3500);
    const ownerView = await p.context().newPage();
    await ownerView.goto(url);
    assert.equal(
      await ownerView.locator("dialog,textarea,#search,#config").count(),
      0,
    );
    await ownerView.close();
    await guest.goto(url);
    await checkStatic(guest);
    await guest.waitForSelector("#code .hljs-attr");
    assert.equal(await guest.locator(".title").textContent(), "changed.yaml");
    assert.equal(await guest.locator("dialog,textarea,#search").count(), 0);
    await guest.click("#raw");
    await guest.waitForURL("**/raw/*");
    assert.equal(
      await guest.evaluate(() => document.contentType),
      "text/plain",
    );
    assert.equal(await guest.locator("body").textContent(), content);
    assert.equal(await p.locator("#ttl").inputValue(), "-1");
    await p.click("#new");
    await checkNewExpiry();
    await p.fill("#body", "one time");
    await p.selectOption("#ttl", "3600");
    await p.check("#burn");
    assert.equal(await p.locator("#ttl").inputValue(), "3600");
    await p.click("#save");
    await p.click("#share");
    const burn = await p.evaluate(() => navigator.clipboard.readText());
    assert.equal(await p.innerText("#paste-url"), burn);
    assert.equal(await p.innerText("#link-label"), "One-time link");
    await guest.goto(burn);
    await checkStatic(guest);
    await guest.click("text=Reveal paste");
    await guest.waitForSelector("#code");
    await checkStatic(guest);
    assert.equal(await guest.locator("#code").textContent(), "one time");
    const next = guest.waitForEvent("popup");
    await guest.click("#raw");
    const raw = await next;
    await raw.waitForLoadState();
    assert.equal(await raw.evaluate(() => document.contentType), "text/plain");
    assert.equal((await guest.goto(burn)).status(), 404);
    assert.equal(await guest.innerText("h1"), "Paste unavailable");
    assert.equal(
      await guest.locator("#config, #search, #code, textarea").count(),
      0,
    );
    await p.setViewportSize({ width: 360, height: 800 });
    assert(
      await p.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await require("./workflows.cjs")(p, guest, site);
    // A lost tailnet must dismiss even a dirty draft without a confirmation.
    await p.click("#new");
    await p.fill("#body", "unsaved local draft");
    await p.route("**/renew", (route) => route.abort());
    const revoked = p.waitForResponse((r) => r.url() === site + "/logout", {
      timeout: 9000,
    });
    await p.waitForURL("**/signed-out", { timeout: 9000 });
    assert.equal((await revoked).status(), 204);
    assert.equal(await p.locator("textarea,#results").count(), 0);
    assert.equal((await p.request.get(site + "/library")).status(), 401);
    assert.deepEqual(errors, []);
  } catch (e) {
    console.error(
      p.url(),
      (await p.locator("body").innerText()).slice(0, 450),
      errors,
    );
    throw e;
  } finally {
    await b.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
