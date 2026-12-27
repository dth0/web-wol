# AGENTS.md

web-wol is a small Go web app that wakes machines with Wake-on-LAN. It runs as
a single pod on Kubernetes. Waking registered machines is its only purpose, so
keep the scope and the dependency list small.

## Commands

```bash
CGO_ENABLED=0 go build -o bin/web-wol ./cmd/web-wol
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l .                                    # must print nothing
WOL_ADDR=127.0.0.1:8080 ./bin/web-wol         # run locally, without a login
kubectl kustomize deploy/base                 # render the manifests
```

Run the tests, vet and gofmt before committing. The UI has no automated tests,
so check changes to it in a browser.

## Layout

- `cmd/web-wol`: configuration, startup and shutdown
- `internal/wol`: builds and sends magic packets
- `internal/store`: `Machine` validation and SQLite storage
- `internal/status`: TCP online check
- `internal/web`: JSON API, login and sessions, and the embedded templates and static files
- `deploy/base`: generic kustomize manifests
- `deploy/overlays`: site-specific manifests, gitignored

## Configuration

| Variable | Default | Notes |
|---|---|---|
| `WOL_ADDR` | `:8080` | The image and manifests use `:8980` |
| `WOL_DB` | `web-wol.db` | The image and manifests use `/data/web-wol.db` |
| `WOL_USERNAME`, `WOL_PASSWORD` | unset | Set both to require a login, or neither |

## Rules

- **No CGO.** The image is distroless and static, and is cross-compiled. SQLite
  is `modernc.org/sqlite`.
- **No frontend build step.** Use `html/template` and plain JS and CSS. The
  Content-Security-Policy blocks inline scripts and styles.
- **Migrations are append-only.** Add to the end of `migrations` in
  `internal/store/store.go`; never edit or reorder existing entries.
- **Validate in `Machine.Normalize`.** Its errors are shown to users.
- **Tests must not send packets to a real network.** Use loopback
  (`127.255.255.255`) or replace `Server.Send`.
- **This repository is public.** Never commit real hostnames, IP or MAC
  addresses, credentials or databases. Site-specific values belong in
  `deploy/overlays`.

## Deployment constraints

- `hostNetwork: true` is required: broadcasts from the pod network do not reach
  the LAN. It also exposes the app on the node's IP, so the manifests require
  the login Secret.
- Keep one replica and the `Recreate` strategy. SQLite has a single writer, and
  the host port cannot be shared.
- Do not put the database on NFS.
- `/healthz` must work without a login, because the probes use it.
- Browsers log in on `/login` and get a session cookie. The API also accepts basic
  auth for scripts, but must not send `WWW-Authenticate`: that brings back the
  browser's own login prompt.

## Releasing an image

Images must support both amd64 and arm64. Use a new version each time, and
update `newTag` in `deploy/base/kustomization.yaml` to match.

```bash
V=x.y.z
podman build --platform linux/amd64,linux/arm64 --manifest ghcr.io/dth0/web-wol:$V .
podman manifest push --all ghcr.io/dth0/web-wol:$V docker://ghcr.io/dth0/web-wol:$V
```

## Git

The repository uses the SHA-256 object format, which some Git tools do not
support. Cloning works as usual; for a manual setup, use
`git init --object-format=sha256`.
