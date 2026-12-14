# Container builds

A push to `main` tests Paste and publishes `latest` and `sha-<commit>` for Linux amd64 and arm64. The [workflow](../.github/workflows/container.yml) pins actions to commits. Tests and both builds must succeed before the GHCR login step.

## Why builds were slow

Changing source code or an embedded stylesheet invalidated the Docker layer that compiled the whole application for both platforms. The old cache exported intermediate Docker layers on each push. A fresh runner had no compiled packages to reuse after a layer miss.

In [the reported run](https://github.com/ironicbadger/paste/actions/runs/49184366882/job/151304595370), the two overlapping builds each reported 151.6 seconds. Cache export took 55 seconds and image publication took 8 seconds. The job ran for 303 seconds. Four successful jobs that compiled Paste took [253](https://github.com/ironicbadger/paste/actions/runs/49181366260), [277](https://github.com/ironicbadger/paste/actions/runs/49181904722), [228](https://github.com/ironicbadger/paste/actions/runs/49183638586) and [303](https://github.com/ironicbadger/paste/actions/runs/49184366882) seconds. A [later push](https://github.com/ironicbadger/paste/actions/runs/49185328228) reused the entire build layer and took 25 seconds. These were different commits.

## What changed

- **Slow source rebuilds · High** — [setup-go](https://github.com/actions/setup-go#caching-dependency-files-and-build-outputs) restores modules and compiled packages on the runner. The cache key includes the Go version, runner platform, `go.mod` and `go.sum`. Both targets share one cache. Tests use the same `-trimpath` setting as the release build so native dependencies can be reused.
- **Missing publication checks · High** — Each push now runs Go tests and all vet checks before publication. The arm64 build runs alongside the native tests and amd64 build. The workflow checks both exit statuses. The optional browser suite remains a [separate local check](setup.md).
- **Cache export overhead · Medium** — Buildx packages the release binaries through a [named build context](https://docs.docker.com/build/concepts/context/#named-contexts) called `build`. It replaces the builder stage in CI. Both paths use the same final scratch stage with CA certificates, licences and UID/GID 65532. Ordinary Docker builds still compile directly from source and use a local compiler cache mount.

## Local comparison

The benchmark used an isolated copy of `2970f56`, Go 1.27.4 on macOS arm64, a warm module cache and two concurrent builds with `GOMAXPROCS=2` each. Each iteration appended a different comment to an embedded stylesheet. The cold runs used a fresh compiler cache each time. Each warm run started with a copy of the cache from the fifth cold run.

| Dual-platform compile and link | Five wall times in seconds | Median |
| --- | --- | ---: |
| Empty compiler cache | 31.13, 28.44, 26.03, 27.10, 27.63 | 27.63 s |
| Restored compiler cache | 1.70, 1.85, 1.83, 1.78, 1.84 | 1.83 s |

For each architecture, the timed command was `CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$arch" ./src`. The median fell by 93% for this step. Timings exclude cache transfer, tests, image assembly and publishing.

## Verification

- [x] Lint the workflow with actionlint and ShellCheck. Run `docker buildx build --check .`.
- [x] Simulate a failing test, a failing amd64 build and a failing arm64 build independently. Each error caused the Bash step to fail.
- [x] Run the workflow’s Bash step on Linux arm64 with Go 1.27.5. Tests and vet passed. Buildx packaged both Linux targets without repeating compilation. Both exported filesystems contained a stripped, statically linked binary of the correct architecture, licences, a CA bundle and the Tailscale directory. Only arm64 was run.
- [x] Compare the arm64 binaries built from source and packaged through the runner context using the same Go toolchain and source snapshot. They matched byte for byte.
- [x] Start both arm64 images with no external network, a read-only root, no capabilities and a fresh volume. Both ran as UID/GID 65532, initialized SQLite, served `/signin` and returned HTTP 401 for anonymous access to `/static/editor.js`.
- [ ] Verify hosted cache transfer and GHCR publication on the next authorized pushes. Compare at least five changed-source jobs with a warm cache against the previous runs. Record cold runs separately. The first job after a dependency or Go version change has to repopulate the cache. Documentation-only pushes still publish a commit tag and may take longer than the old full layer hit.

These checks used disposable local resources. No GitHub workflow was dispatched and no image was published.
