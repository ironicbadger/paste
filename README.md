# Paste

A little self-hosted pastebin for sharing code, logs and config files. Sign in with Tailscale, paste some text and hit **⌘ Enter** or **Ctrl Enter** to get a link. Whoever you send it to can open it without a Tailscale account.

![Paste previewing a Bash script in Catppuccin Mocha with the Tide wallpaper](docs/paste.png)

## How it works

- **Private library.** Press **⌘ K** or **Ctrl K** to search your pastes by title or content. Shared links show just the paste.
- **Plain text or highlighted code.** Pick a language for syntax highlighting or open **Raw** for the literal text.
- **Your call on expiry.** Pastes last 30 days by default. Choose a different lifetime, keep one indefinitely or let it disappear after the first reveal.
- **Wallpaper.** Pick a theme and a pattern, or leave it on Random. If the wallpaper starts peeling on the sign-in page, click the loose corner.

## Run it yourself

Paste runs in one Docker container with SQLite and an embedded Tailscale node. You'll need Docker Compose, an HTTPS reverse proxy and [tsidp](https://tailscale.com/docs/features/tsidp).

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
    tmpfs:
      - /tmp:mode=1777,size=16m
    cap_drop: [ALL]
    security_opt:
      - no-new-privileges:true
volumes:
  paste-data:
```

1. Register an OIDC web client with the callback `https://paste.example.com/callback`, substituting your own hostname.
2. Set `PUBLIC_URL`, `OIDC_ISSUER`, `OIDC_CLIENT_ID` and `OIDC_CLIENT_SECRET` in `.env`. Run `docker compose up -d` and enrol the node using the link in `docker compose logs paste`.
3. Point your HTTPS reverse proxy at `127.0.0.1:8080` and sign in. The first sign-in shows your verified subject ID. Put it in `PASTE_ALLOWED_USERS` and run `docker compose up -d --force-recreate`.

Every push to `main` publishes Linux images for amd64 and arm64 to [GHCR](https://github.com/ironicbadger/paste/pkgs/container/paste). Use `latest` for the newest build or pin `sha-<full commit SHA>` for a specific revision. The [Compose file in this repo](compose.yaml) builds from source.

Only allowlisted users can create pastes. **Anyone with a link can read it.** Use a secret manager for credentials.

[Setup, backups and development](docs/setup.md)
