# Paste

A little self-hosted pastebin for sharing code, logs and config files. Sign in with Tailscale, paste some text and hit **⌘ Enter** or **Ctrl Enter** to get a link. Whoever you send it to can open it without a Tailscale account.

![Paste previewing a Bash script in Catppuccin Mocha with the Tide wallpaper](docs/paste.png)

## How it works

- **Private library.** Press **⌘ K** or **Ctrl K** to search your pastes by title or content. Shared links show just the paste.
- **Plain text or highlighted code.** Pick a language for syntax highlighting or open **Raw** for the literal text.
- **Your call on expiry.** Pastes last 30 days by default. Choose a different lifetime, keep one indefinitely or let it disappear after the first reveal.
- **Wallpaper.** Open the profile menu to pick a theme and a pattern, or leave it on Random. If the wallpaper starts peeling on the sign-in page, click the loose corner.

## Run it yourself

Paste runs in one Docker container with SQLite and an embedded Tailscale node. You'll need Docker Compose, an HTTPS reverse proxy and a tailnet with MagicDNS and HTTPS certificates enabled.

Save this as `compose.yaml` and put a copy of [`.env.example`](.env.example) alongside it as `.env`.

```yaml
services:
  paste:
    image: ghcr.io/ironicbadger/paste:latest
    restart: unless-stopped
    env_file: .env
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - paste-data:/data
    read_only: true
    cap_drop: [ALL]
    security_opt:
      - no-new-privileges:true
volumes:
  paste-data:
```

Set your public URL and the exact Tailscale login names allowed to create pastes in `.env`.

```dotenv
PUBLIC_URL=https://paste.example.com
TS_HOSTNAME=paste
TS_AUTHKEY=
PASTE_ALLOWED_USERS=alice@example.com,bob@example.com
```

Choose how to enrol Paste on your tailnet on first run.

- **Auth key.** Create a [Tailscale auth key](https://console.tailscale.com/admin/settings/keys) with **Reusable** and **Ephemeral** off. Set `TS_AUTHKEY` in `.env` and run `docker compose up -d`. Once Paste joins, clear the key from `.env` and run `docker compose up -d --force-recreate`. The `paste-data` volume keeps the node identity.
- **Login link.** Leave `TS_AUTHKEY` blank, run `docker compose up -d` and open the enrolment link from `docker compose logs paste`.

Point your HTTPS reverse proxy at `127.0.0.1:8080`. Allow your devices to reach the Paste node on tailnet TCP 443, open your public URL and click the greeting.

Sign-in uses the Tailscale device owner's identity. Anyone using that device can sign in as its owner. An empty allowlist disables sign-in. The editor checks your connection every three seconds. Switching tailnets or losing access signs you out and discards unsaved text.

Every push to `main` publishes Linux images for amd64 and arm64 to [GHCR](https://github.com/ironicbadger/paste/pkgs/container/paste). Use `latest` for the newest build or pin `sha-<full commit SHA>` for a specific revision. The [Compose file in this repo](compose.yaml) builds from source.

Only allowlisted users can create pastes. **Anyone with a link can read it.** Use a secret manager for credentials.

[Setup, backups and development](docs/setup.md)
