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

1. Register an OIDC web client with the callback `https://paste.example.com/callback`, substituting your own hostname.
2. Copy `.env.example` to `.env`, set your public URL, issuer and client credentials, then run `docker compose up -d --build`.
3. Enrol the node, proxy your hostname to port 8080 and sign in. The first sign-in shows your verified subject ID. Put it in `PASTE_ALLOWED_USERS` and run `docker compose up -d --force-recreate`.

Only allowlisted users can create pastes. **Anyone with a link can read it.** Use a secret manager for credentials.

[Setup, backups and development](docs/setup.md)
