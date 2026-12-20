# LaunchBay Development Environment

Spins up a complete local environment — API, worker, frontend, Postgres, NATS and
Argo Workflows — in a k3d (k3s in Docker) cluster.

## Prerequisites

- Docker Desktop, OrbStack, or Docker Engine
- k3d (`brew install k3d`)
- kubectl (`brew install kubectl`)

## Quick Start

Run every script **from the repository root**. They `cd` to the repo root
themselves, so `./hacking/start.sh` works from anywhere.

```bash
# 1. Create the cluster, deploy Postgres, NATS, Argo, and run River migrations
./hacking/start.sh

# 2. Build the images and deploy API, worker and frontend
./hacking/build-and-deploy.sh

# 3. Seed a demo organization, application, versions and a login account
./hacking/run-seeder.sh

# 4. Open the frontend and sign in with admin / launchbay
#    API:      http://launchbay-api.localhost:8080
#    Frontend: http://launchbay-frontend.localhost:8080

# 5. When done
./hacking/teardown.sh
```

Everything is deployed into the `launchbay` namespace (Argo into `argo`). The
scripts pass `-n` explicitly, so you do not need to switch context.

## Signing in

There is no external identity provider in this environment. The API's sign-in
method is password (the default when no `OIDC_ISSUER` is set), so the frontend
shows a username and password form and authenticates against the API's own
`/auth/login` endpoint. To sign in through Entra ID, Google or Auth0 instead,
see [docs/sign-in.md](../docs/sign-in.md).

The seeder creates the account:

| | |
|---|---|
| Username | `admin` |
| Password | `launchbay` |

Both are set in `k8s/seeder/job.yaml` (`SEED_USERNAME` / `SEED_PASSWORD`), and
`run-seeder.sh` prints them when it finishes. Change them there if you want
something else; the seeder falls back to these same values when they are unset.

Note that the seeder **clears the database** before seeding, which drops the
account along with everything else. Re-running it recreates the account, so a
fresh seed always leaves you able to sign in.

## Connecting Claude

The API runs with `MCP_ENABLED=true` and `API_PUBLIC_URL=http://launchbay-api.localhost:8080`
(`k8s/api/deployment.yaml`), so an MCP client on this machine can connect to
it. With Claude Code:

```
claude mcp add --transport http launchbay http://launchbay-api.localhost:8080/mcp
```

then `/mcp` → `launchbay` → **Authenticate**, sign in as above and approve.
claude.ai cannot reach this environment: it connects from Anthropic's cloud.
See [docs/mcp.md](../docs/mcp.md).

## What Gets Deployed

`start.sh`:

1. **k3d cluster** with host port 8080 mapped to the cluster ingress
2. **Namespaces** — `launchbay` and `argo`
3. **Argo Workflows** — used by the Kubernetes step type
4. **PostgreSQL** — persistent storage, plus a `launchbay_queue` database created
   by an initdb script for River
5. **NATS** — message broker for satellite fan-out
6. **Vault** — dev mode with its UI on, declared as the `team-vault` secret
   backend, with a Job that enables Kubernetes auth and writes a demo secret.
   See `./hacking/vault.sh`.
7. **River migrations** — a Job that applies River's schema to `launchbay_queue`.
   The worker will not start without it.

`build-and-deploy.sh`:

8. **API** (2 replicas), **Worker**, **Frontend**

`satellite.sh`, after `run-seeder.sh`:

9. **Satellite**, plus the secret, step type and step sequence a deploy needs to
   reach it. See "Testing a Vault secret end to end" below.

## Images

The backend image contains all three binaries — `api`, `worker` and `seeder` —
built by `hacking/Dockerfile` from the repo root. The frontend is built from
`frontend/Dockerfile` with `frontend/` as its build context.

Both are built for the host's native architecture and imported straight into the
cluster with `k3d image import`, which is why the deployments set
`imagePullPolicy: Never`.

## Scripts

- `start.sh` — creates the cluster and deploys Postgres, NATS, Argo, River migrations
- `build-and-deploy.sh` — builds both images and deploys API, worker, frontend
- `run-seeder.sh` — runs the seeder Job against the running cluster, then prints the sign-in credentials
- `rebuild.sh [api|worker|frontend|all]` — rebuild and restart one service
- `logs.sh [api|worker|frontend|all] [-f]` — view pod logs
- `status.sh` — cluster, pods, services, deployments, PVCs
- `psql.sh` — interactive psql against the application database
- `teardown.sh` — destroys the cluster

## Directory Structure

```
hacking/
├── README.md
├── start.sh · build-and-deploy.sh · rebuild.sh · run-seeder.sh · satellite.sh
├── logs.sh · status.sh · psql.sh · vault.sh · teardown.sh
├── Dockerfile          # backend: api + worker + seeder
└── k8s/
    ├── namespace/      # launchbay, argo
    ├── argo-workflows/ # minimal install + extra RBAC
    ├── postgres/       # pvc, deployment, service, initdb configmap
    ├── nats/
    ├── vault/          # dev-mode Vault, its RBAC, and the configure job
    ├── satellite/          # the satellite, its identity and its API key
    ├── river/          # migrate-up job
    ├── api/
    ├── worker/
    ├── frontend/
    └── seeder/
```

## Configuration

Environment is set inline in the deployment manifests. Notable values:

- `DB_HOST=postgres`, `DB_NAME=launchbay`, user/password `launchbay`
- `RIVER_DB_NAME=launchbay_queue` (default in `internal/config`)
- `NATS_URL=nats://nats:4222`
- `JWT_SECRET` — **required**; the process panics without it. The manifests set a
  throwaway dev value.
- `SECRETS_ENCRYPTION_KEYS` — **required by the API and the worker**; each
  exits at startup without it. The API will not accept a secret it cannot
  encrypt, and the worker cannot run a stdlib step whose secrets it cannot
  decrypt. Both must be given the same value. The format is a
  comma-separated list of `id:base64key`, each key 32 bytes once decoded. The
  manifests set a throwaway dev key. Generate a real one with:

  ```sh
  openssl rand -base64 32
  ```

  Rotating is additive: append another `id:base64key` pair and it becomes the
  key new writes use, while values written under the older key keep reading.
  Run `go run ./cmd/secrets-rotate` to rewrite those older values, after which
  the retired key can be dropped from the list. `SECRETS_ENCRYPTION_PRIMARY_KEY_ID`
  overrides which key encrypts, if you need to roll back to an earlier one.
- `SECRETS_BACKENDS` — optional. Declares secret backends beyond the built-in
  database one, as semicolon-separated entries of comma-separated `key=value`
  pairs:

  ```
  name=team-vault,type=vault;name=cluster,type=kubernetes,orgs=acme|beta
  ```

  `name` and `type` are required. `centralized` says whether Launchbay itself
  can reach the backend; when false the values are read only by the satellite
  running the deploy and never pass through the control plane. `orgs` is a
  pipe-separated allowlist of organization names; omit it to offer the backend
  to everyone, and note that an empty `orgs=` is rejected rather than read as
  "everyone". A type's own connection details are prefixed `setting.`, so a
  misspelled key is an error rather than a setting that is quietly ignored.
  A backend that is not centralized takes no settings at all, because nothing
  in the control plane would read them; that configuration belongs on the
  satellite. The manifests declare none, so only the built-in backend is offered.

### Kubernetes Secrets as a backend

`type=kubernetes` points Launchbay at Secrets in the cluster a satellite runs in.
Launchbay never reads or writes them: the satellite does, with its own service
account, and the control plane refuses to serve their values. A secret in this
backend is registered, never created, with a key of the form
`namespace/name/key`. That shape is checked at registration; whether the Secret
exists is not, because nothing in the control plane can look.

```
SECRETS_BACKENDS="name=cluster,type=kubernetes"
```

The satellite needs RBAC to read the Secrets it will be asked for. Grant it
per namespace, listing the Secrets rather than the whole namespace where you
can:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: launchbay-satellite-secrets
  namespace: deploys
rules:
  - apiGroups: [""]
    resources: ["secrets"]
    resourceNames: ["app-credentials"]   # omit to allow every Secret here
    verbs: ["get"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: launchbay-satellite-secrets
  namespace: deploys
subjects:
  - kind: ServiceAccount
    name: launchbay-satellite
    namespace: launchbay
roleRef:
  kind: Role
  name: launchbay-satellite-secrets
  apiGroup: rbac.authorization.k8s.io
```

Repeat the Role and RoleBinding in every namespace the satellite should read from.
Launchbay imposes no namespace restriction of its own: what the satellite can read
is exactly what the cluster lets it read, and a refused read fails the step the
same way a missing Secret does, naming the secret but not its key.

**The hacking environment runs no satellite**, so there is nothing here to grant.
Run one outside the cluster against this API to exercise the path.

### HashiCorp Vault as a backend

`type=vault` points Launchbay at a Vault KV v2 store that only the satellite can
reach. Vault can be written to and read back, so the listing reports the type
as writable and verifiable, but every Vault instance is decentralized in this
version: create is refused and a registered key is taken on trust, because the
control plane holds no Vault token. A key has the form `mount/path#field`, for
example `secret/app/db#password`, and that shape is checked at registration.

**This environment declares its Vault at the organization level**, not in
server configuration: there is no `SECRETS_BACKENDS` on the API or worker
deployment. The seeder declares a backend called `team-vault` against the
seeded organization, which is what Administration → Secret Backends creates
when you do it by hand. An organization's own backend is always decentralized,
so it is a name and a type and nothing else — exactly what a Vault backend
needs, since the control plane would have nothing to do with an address.

To declare it the installation-wide way instead, put this back on both
deployments:

```
SECRETS_BACKENDS="name=team-vault,type=vault"
```

Either way the satellite is what talks to Vault, so the address lives there along
with the rest of its Vault configuration:

Each variable carries the backend's name, uppercased with hyphens replaced by
underscores, so one satellite can serve several Vaults without them sharing a store.
For the backend `team-vault` the prefix is `TEAM_VAULT`:

| Variable | Meaning |
| --- | --- |
| `SATELLITE_TEAM_VAULT_VAULT_ADDR` | The Vault server, scheme and host |
| `SATELLITE_TEAM_VAULT_VAULT_ROLE` | The Vault role the satellite logs in as |
| `SATELLITE_TEAM_VAULT_VAULT_AUTH_MOUNT` | Where Vault mounts the Kubernetes auth method, default `kubernetes` |
| `SATELLITE_TEAM_VAULT_VAULT_TOKEN_PATH` | The service account token to log in with, default the one Kubernetes projects |

There is deliberately no unprefixed form. A single default Vault is how a
mistyped prefix would quietly read the wrong store.

The satellite authenticates with Vault's Kubernetes auth method, presenting the
service account token its own pod is given. Vault's role decides what it may
read, so the policy attached to that role is the access control, not anything
in Launchbay. The Vault token the satellite mints is held in memory for the life of
its lease and never logged. A refused login, a missing path, or a missing field
fails the step before the container starts, naming the secret and its scope but
not the path it lives at.

Vault's own setup is in `hacking/k8s/vault/configure-job.yml`, which is a
working example of what a production Vault needs: the Kubernetes auth method
enabled and configured, a policy saying which paths may be read, and a role
binding that policy to a service account name and namespace.

**This environment runs a Vault**, in dev mode, declared as the backend
`team-vault` on both the API and the worker. `./hacking/start.sh` brings it up
and configures it.

Vault is at **http://launchbay-vault.localhost:8080**, through the same k3d load
balancer as the API and the frontend. That one address serves both the web UI
and Vault's own API, so nothing here needs a port-forward, including a satellite
running on your machine. In a browser, sign in with the Token method and the
root token that `./hacking/vault.sh` prints. The UI is the quickest way to add a
secret to register against, or to see why a policy refused a read.

To use it from a terminal:

```bash
./hacking/vault.sh             # address, root token, and what to export
./hacking/vault.sh configure   # after the Vault pod restarts
./hacking/vault.sh token       # mint a fresh satellite service account token
./hacking/vault.sh cli kv get secret/launchbay/demo
./hacking/logs.sh vault        # why a login was refused
```

`vault.sh` with no argument prints everything needed to register the demo
secret and point a satellite at it, including a freshly minted service account
token for the `launchbay-satellite` identity. That token is the same proof a satellite
pod would present from its own projected token, so a satellite running on your
machine can authenticate exactly as one in the cluster would.

Dev mode keeps Vault entirely in memory. When the pod restarts, the auth
method, the policy and the demo secret are gone, which is why the setup lives
in a job that can be run again rather than on a volume.

### Testing a Vault secret end to end

A Vault secret is only resolved by a satellite, so seeing one reach a container
takes a satellite. `./hacking/satellite.sh`, run after `./hacking/run-seeder.sh`,
wires up everything that needs:

```bash
./hacking/satellite.sh          # secret, step type, step sequence, satellite
./hacking/satellite.sh deploy   # run a deploy and show what the step logged
./hacking/satellite.sh status   # what is wired up right now
./hacking/logs.sh satellite     # what the satellite did with the job
```

What it puts in place:

1. **The secret** `DB_PASSWORD`, registered against the `team-vault` backend and
   pointing at `secret/launchbay/demo#password`. LaunchBay stores the key and
   never the value.
2. **A step type** that runs a pod, with one input marked `kind: secret`.
3. **A step sequence** on the seeded application passing
   `{{ secrets.DB_PASSWORD }} `into that input. It replaces the seeded GitHub
   Actions sequence, which needs a GitHub App this environment does not have.
4. **A satellite**, targeted at `environment=dev`, running as the
   `launchbay-satellite` service account. That is what lets it log in to Vault with
   its own projected token, and what lets it create the pod.

The step prints the value it was given and then checks it, so a deploy log
reading `the step was given: ***` followed by `resolved from Vault correctly`
is the whole path working: the reference was pinned at deploy creation, the
satellite resolved it against Vault, the pod got the real value, and the log got a
masked one.

The organization id is the one thing the satellite's manifest cannot carry, because
the seeder mints a new one each run. `satellite.sh` writes it into a ConfigMap and
restarts the satellite, which is why it has to run after the seeder. The satellite's
API key needs no such handling: the seeder hashes the key from the
`launchbay-satellite-key` Secret and the satellite presents the same literal, so a
re-seed does not strand a running satellite.

Everything else about the Vault path works without a satellite: declaring the
backend, registering a key, seeing create refused, and seeing a stdlib step
refuse to save against a decentralized secret.

To check the satellite's Vault resolver against this Vault without running a whole
satellite, there is an opt-in test. The rest of the package's Vault tests use a
test server, which proves the resolver speaks the protocol it was written
against; this one proves that protocol is the one Vault actually speaks:

```bash
cd backend
LAUNCHBAY_VAULT_ADDR=http://launchbay-vault.localhost:8080 \
LAUNCHBAY_VAULT_TOKEN_PATH="$(../hacking/vault.sh token)" \
  go test ./internal/satelliteexec -run Live -v
```

It skips when those variables are unset, so it costs nothing in CI.
- Artifact storage and the GitHub App are not configured. With no
  `ARTIFACT_BUCKET`, the API and worker log that artifact storage is off and
  start; the artifact upload, complete-upload and delete endpoints answer 501.
  See `docs/artifact-storage.md` to turn it on.

## Known Issues

- **The API logs one crash on a fresh cluster.** Both API replicas run ent
  auto-migration on startup and race each other creating tables, so one panics
  with a `pg_type_typname_nsp_index` duplicate key error and restarts. It
  succeeds on the retry, so the deployment converges — but expect to see
  `RESTARTS: 1` on one API pod.
- **Re-applying the postgres initdb ConfigMap has no effect on an existing
  cluster.** Postgres only runs `/docker-entrypoint-initdb.d/` when its data
  directory is empty. Run `./hacking/teardown.sh` and start again.

## Troubleshooting

```bash
# Overall status
./hacking/status.sh

# Is the cluster up?
k3d cluster list

# Pods and logs
kubectl -n launchbay get pods
./hacking/logs.sh api -f

# Restart a service
kubectl -n launchbay rollout restart deployment/api

# Database
./hacking/psql.sh
kubectl -n launchbay port-forward svc/postgres 5432:5432

# NATS
kubectl -n launchbay port-forward svc/nats 4222:4222
```
