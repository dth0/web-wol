# web-wol

A small web app for waking machines on your network with Wake-on-LAN. Register
machines in the browser, then wake them with one click. It's a single Go binary
that stores its data in SQLite and is designed to run on Kubernetes.

- Add, edit, delete and wake machines from a web page or a JSON API
- Optional online check that shows when a machine has come up
- Optional login page
- Images for amd64 and arm64

## Run it locally

You need Go 1.27.5 or later.

```bash
CGO_ENABLED=0 go build -o bin/web-wol ./cmd/web-wol
WOL_ADDR=127.0.0.1:8080 ./bin/web-wol
```

Open http://127.0.0.1:8080.

## Run it in a container

Host networking is required, because broadcasts from a container network don't
reach your LAN.

```bash
podman run -d --name web-wol --network host -v web-wol:/data \
  -e WOL_USERNAME=admin -e WOL_PASSWORD=change-me \
  ghcr.io/dth0/web-wol:0.2.0
```

Open http://localhost:8980.

## Deploy to Kubernetes

The manifests need a default StorageClass backed by local or block storage. Don't
use NFS, because SQLite's locking is unreliable on it.

```bash
kubectl apply -f deploy/base/namespace.yaml
kubectl -n web-wol create secret generic web-wol \
  --from-literal=username=admin --from-literal=password="$(openssl rand -hex 16)"
kubectl apply -k deploy/base
kubectl -n web-wol rollout status deploy/web-wol
```

Show the generated password:

```bash
kubectl -n web-wol get secret web-wol -o jsonpath='{.data.password}' | base64 -d
```

Open the app without an Ingress:

```bash
kubectl -n web-wol port-forward svc/web-wol 8080:80
```

The pod uses `hostNetwork`, so the app is also reachable without TLS on port 8980
of the node it runs on.

If your nodes are on different networks, add a `nodeSelector` so the pod runs on
one that can reach your machines. To add that, an Ingress or other settings of
your own, create a kustomize overlay in `deploy/overlays/`, which Git ignores:

```yaml
# deploy/overlays/home/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: web-wol
resources:
  - ../../base
  - ingress.yaml # yours, pointing at the web-wol Service, port "http"
```

## Add a machine

| Field | Example | Notes |
|---|---|---|
| Name | `nas` | |
| MAC address | `aa:bb:cc:dd:ee:ff` | Each one can be registered once |
| Broadcast address | `192.168.1.255` | The broadcast address of the machine's network |
| WoL port | `9` | Optional, defaults to 9 |
| IP or hostname, TCP port | `192.168.1.10`, `22` | Optional, for the online check |

The online check opens a TCP connection. A refused connection also counts as
online. A firewall that silently drops the connection makes the machine look
offline.

To wake a machine on another VLAN, your router must forward directed broadcasts
to it.

## Configuration

| Variable | Default | Description |
|---|---|---|
| `WOL_ADDR` | `:8080` (`:8980` in the image) | Listen address |
| `WOL_DB` | `web-wol.db` (`/data/web-wol.db` in the image) | SQLite database file |
| `WOL_USERNAME`, `WOL_PASSWORD` | unset | Set both to require a login |

Without a login, anyone who can reach the app can use it.
Sessions last 30 days and end when the app restarts.

## API

Scripts can log in with basic auth, as in the examples below.

| Method | Path | Action |
|---|---|---|
| `GET` | `/api/machines` | List machines |
| `POST` | `/api/machines` | Add a machine |
| `PUT` | `/api/machines/{id}` | Replace a machine |
| `DELETE` | `/api/machines/{id}` | Delete a machine |
| `POST` | `/api/machines/{id}/wake` | Send the magic packet |
| `GET` | `/api/machines/{id}/status` | `online`, `offline` or `unknown` |
| `GET` | `/healthz` | Health check, never needs a login |

```bash
curl -u admin:change-me http://localhost:8980/api/machines \
  -d '{"name":"nas","mac":"aa:bb:cc:dd:ee:ff","broadcast":"192.168.1.255","host":"192.168.1.10","check_port":22}'
curl -u admin:change-me -X POST http://localhost:8980/api/machines/1/wake
```

## A machine doesn't wake up

Wake-on-LAN has no confirmation, so "Packet sent" only means the packet left the
app.

1. Check that Wake-on-LAN is enabled in the machine's BIOS or UEFI and in its
   operating system's network settings.
2. Check the MAC and broadcast addresses.
3. On another machine on the same network, run
   `sudo tcpdump -i <interface> udp port 9` and click **Wake**. If packets
   arrive, the problem is on the machine you're waking. If not, look at the app's
   logs and where it's running.

## Development

See [AGENTS.md](AGENTS.md) for the code layout, commands and project rules.

## License

[MIT](LICENSE)
