# Running Paste

One container runs Go, embedded Tailscale (tsnet) and SQLite. No sidecar, external database, subscription, browser CDN or anonymous upload route. Public sharing needs an existing HTTPS reverse proxy and domain. No real identities or server credentials are included.

## Set up

Use a single HTTPS origin, e.g. `PUBLIC_URL=https://paste.example.com`. The editor lives at `/`, shared pastes at `/p/{id}` and raw text at `/raw/{id}`.

1. Enable MagicDNS and HTTPS certificates on your tailnet. Allow personal devices to reach the embedded Paste node on TCP 443. Use a non-sensitive node name because the sign-in page includes the private certificate hostname.
2. Find your exact login with `tailscale status --json | jq -r '. as $s | $s.User[($s.Self.UserID | tostring)].LoginName'` on your own device. Use the login name, usually an email address. Tagged servers can't sign in.
3. From the repository root, build from source with the commands below. Edit `.env` before starting. Set `PUBLIC_URL`, `TS_HOSTNAME` and `PASTE_ALLOWED_USERS=alice@example.com,bob@example.com`. Supply a one-use, non-ephemeral `TS_AUTHKEY` or follow the enrolment URL in the private container logs.

   ```sh
   cp .env.example .env
   chmod 600 .env
   # Edit .env here.
   docker compose up -d --build
   docker compose logs paste
   ```

4. Forward PUBLIC_URL via HTTPS to the host's 127.0.0.1:8080. Preserve the original Host and Origin headers. Disable proxy caching and avoid logging URL paths, which contain bearer links. If Traefik runs in Docker, attach this service to its existing proxy network, route to port 8080 by service name, and remove the loopback port mapping if unnecessary. Keep the volume and other settings. Route all paths on this hostname to the same service. Keep authentication in Paste so shared links remain accessible. Rate-limit sign-in attempts at the proxy. For pre-cutover testing use a local hostname override with a valid certificate or an isolated test domain matching `PUBLIC_URL`.
5. Remove any bootstrap key after enrolment. Recreate the container with `docker compose up -d --force-recreate --no-build` after editing the env file. Visit your public URL on a personal tailnet device. Grant local network access if your browser asks, then click the greeting.
6. Verify with a harmless sample in a signed-out browser off the tailnet. Open the normal link and Raw. Test a separate disposable burn link once. Visit the editor in a private window to check sign-in. Do this before changing any existing DNS or retiring a legacy service.

## Use

- A green dot means an allowed Tailscale user was detected. If the check fails, verify MagicDNS, HTTPS, tailnet access rules and browser local network permissions. With Random selected (the default), each sign-in page load and replay chooses Ginkgo, Tide, Grove or Cubes at random, skipping the last pattern when session storage is available. Use the circular arrow to replay. Click or tap the loose corner to smooth it back down for a couple of seconds. It reveals only sample code. Reduced motion skips it. The editor and shared pages use a faint, static version of the last pattern seen in that tab. Choose a wallpaper thumbnail in the theme picker to keep that pattern across visits, including replays. Choose Random to resume shuffling. The colour picker remembers a browser-local preference across sign-in, viewing and editing. Paste is the default theme. System follows the device setting. Nord, Catppuccin Mocha and Latte, Dracula, Gruvbox, Tokyo Night and GitHub Light and Dark use palettes adapted for the interface and syntax highlighting. Raw stays plain text.

- The editor opens blank. Press ⌘K or Ctrl+K or click Search to fetch your own active pastes and commands. Each row shows when the paste was created in local time, with weeks starting on Monday. Hover the date for the exact time. Search titles or contents, navigate with arrows, select with Enter and close with Esc. Release ⌘K and tap a visible number with the search empty. Start a numeric search with a space. The palette loads titles and dates first. Search terms travel in a protected request body. One small, ordinary match can open directly from the response. One-time pastes always get a fresh check. Closing clears the results. Switching away from the tab dismisses the palette. The current paste remains visible.
- Click Plain Text or the current language, or search for Select language mode. Search by name or alias such as yml, js or sh. The selected Highlight.js language applies in Preview and the saved public page. Editing uses a plain textarea. Use ⌘Enter or Ctrl+Enter to save.
- Rename inline or through the palette and save. Renaming or editing preserves the link. Anyone who already has it can see updates. Delete from the palette to revoke it. After saving, the full URL appears above the content. Press Enter on the focused Copy link button to copy it.
- If another tab saved first, the server rejects stale edits and deletes. Reopen the saved paste from Search, or choose **Use as new draft**, pick an expiry and save under a new link. A retry of an unchanged submission uses the same request ID. The server keeps a receipt for an hour, without paste content.
- Ordinary links use /p/{id}. Raw opens /raw/{id} as a literal UTF-8 text/plain response. In the editor, Raw opens a separate tab so your work stays in place. Anyone with a link can read and forward it. No public listing is available.
- Timers run from save when choosing a new duration. New pastes default to 30 days. Choices include one hour, one day, one week and never. Edits keep the original deadline by default. Expired content stops serving immediately and is swept every minute.
- Burn after reading requires an explicit same-origin Reveal form submission. Only one simultaneous reader can obtain the content. GET and HEAD do not consume it. The database deletes the paste before delivery, so a connection failure can lose it. Raw uses an in-browser text/plain blob after reveal, with no reusable server raw URL. Unsaved drafts also open locally. A recipient can still save or screenshot content.
- Each paste is limited to 256 KiB. Use plain text for unsupported languages. Highlighting runs in a local worker with a time limit and plain text fallback.

## Account menu

The editor shows your first name and profile photo from Tailscale. After verification, the browser loads the image directly from a supported Google, GitHub or Gravatar host without a referrer. The provider can see your IP address. Paste never looks up an email address on Gravatar. If the image is missing or blocked, the menu uses your initial or a generic icon. Public links never load your profile.

## Boundaries and recovery

The browser talks directly to the private tsnet listener for sign-in. Tailscale WhoIs identifies the connecting device owner. Forwarded IPs and identity headers are ignored. Only the public origin can read the private response in a browser. A single-use ticket expires after 30 seconds and is bound to a browser cookie. The editor checks the same Tailscale owner every three seconds and before library requests or writes. If a connection drops during a check, the editor hides and tries once more for up to 1.25 seconds. A denial, timeout, offline event or failed recheck signs you out and discards unsaved drafts. Only the private listener can renew access. The server denies access after 15 seconds without renewal, even if logout cannot reach it. A suspended tab can therefore require a new sign-in. The browser cookie lasts up to eight hours. Sign out on shared machines. Anyone using an allowed device can sign in as its owner.

Use exact, case-sensitive login names separated by commas. Empty entries, whitespace inside a login or a wildcard deny access. Each protected request checks the current allowlist. The first successful ticket issuance pins the login to a Tailscale user ID in SQLite. Restrict tailnet access to intended users before enrolment. A different account with the same login cannot inherit the library. Shared links never initiate the network check. Old OIDC sessions and paste ownership remain separate and do not grant access.

Public reads use only SQLite and remain independent of Tailscale availability. The service needs valid configuration at startup. Sessions and pending login challenges are stored in the same database. Content is unencrypted on disk. Restrict and encrypt the host storage and backups. The Docker volume holds /data/paste.db and the private /data/tailscale node state. Never run two copies of the same node identity.

Paste adds revision tracking and a submission receipt table on first start with an older database. Before upgrades, stop the container, retain the old image tag and copy the volume to private encrypted storage. For example, with an encrypted directory already mounted at /secure/paste-backup and a running service, run these commands from the Compose directory.

    cid=$(docker compose ps -q paste)
    docker compose stop paste
    docker cp -a "$cid:/data/." /secure/paste-backup/
    docker compose start paste

Use a fresh backup directory per snapshot. Keep .env separately in a secret store. Never use docker compose down -v unless intentionally erasing the volume.

For rollback, disconnect public ingress, stop the container, keep a separate copy of current data, restore the old image and matching snapshot into an empty volume owned by UID/GID 65532, then recreate with the original configuration. Preserve the existing node identity only if the old instance is offline. For isolated restore tests copy just the database and enroll a different node. With the service stopped, use SQLite to clear session and ticket tables before bringing a restored database online. Run PRAGMA integrity_check and verify a sample using a private test route. Reconcile deletions before restoring public access. Historical backups can resurrect consumed or deleted pastes. If uncertain, remove restored one-time records and do not expose unverified links. A fresh empty database is safest for disposable pastes.

## Development

Go 1.27.4 or newer. From the repository root, build with `go build -o paste ./src`. Run `go test ./...` and `go vet ./...`. The optional Chromium test uses loopback TLS servers, temporary SQLite and a simulated Tailscale identity. It needs no real tailnet. With Node installed, run from the repository root.

    npm install --no-save --package-lock=false playwright
    npx playwright install chromium
    BROWSER_TEST=1 go test -count=1 -v ./src

The Dockerfile builds a static Linux executable with Go's pure-Go SQLite driver. The container runs as 65532:65532. Rebuild regularly for dependency and CA updates. The locally served assets include Highlight.js 11.12.0 bundled from lib/index.js with esbuild --bundle --minify --global-name=hljs, GitHub themes, Inter and IBM Plex Mono. See [licenses](../licenses/).
