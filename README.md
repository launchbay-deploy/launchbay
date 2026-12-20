# Launchbay

Launchbay is a self-hosted deployment platform. You describe your
applications, the places they run (deploy targets, made up of dimensions such
as environment and region) and the steps a deploy takes. Launchbay then runs
those deploys, records who deployed what where, and shows the state of every
target.

It consists of:

- an **API and worker** (the control plane), backed by Postgres;
- **satellites**, which run deploy steps close to your infrastructure and take
  only the deploys meant for the targets they declare;
- a **web UI**;
- a **CLI**, and an optional **MCP server** so AI assistants can work with
  Launchbay as the signed-in user.

Launchbay is self-hosted only: there is no hosted version.

## Getting it

Every release is published as container images:

- `ghcr.io/launchbay-deploy/launchbay`: API, worker, satellite and CLI
- `ghcr.io/launchbay-deploy/launchbay-frontend`: the web UI

Both are versioned together; use the same version of each.

## Trying it locally

[`hacking/`](hacking/README.md) spins up a complete environment in a local
k3d cluster, with a seeded demo organization:

```bash
./hacking/start.sh
./hacking/build-and-deploy.sh
./hacking/run-seeder.sh
```

## Documentation

- [Sign-in](docs/sign-in.md): connecting an OpenID Connect provider (Entra ID,
  Google, Auth0, Keycloak, ...)
- [Step sequences](docs/step-sequences.md) and [step types](docs/step-types.md)
- [Dimension groups](docs/dimension-groups.md),
  [target variables](docs/target-variables.md) and
  [deployment requirements](docs/deployment-requirements.md)
- [Rollouts](docs/rollouts.md)
- [Artifact storage](docs/artifact-storage.md): keeping artifacts in Google
  Cloud Storage, S3 or an S3-compatible store
- [MCP server](docs/mcp.md)
- [Architecture decision records](adr/)

## Repository layout

```
backend/    Go API, worker, satellite, seeder and CLI
frontend/   React/Vite web UI
hacking/    Local k3d environment
docs/       Documentation
adr/        Architecture decision records
```

## Contributing and support

Bug reports and feature requests are welcome as
[issues](https://github.com/launchbay-deploy/launchbay/issues). Pull requests
are not accepted yet; see [CONTRIBUTING.md](CONTRIBUTING.md).

## Licence

Launchbay is licensed under the [Elastic License 2.0](LICENSE). In short: you
may use, modify and run it for yourself and your organization, but you may
not offer it to others as a hosted or managed service. This summary is not
the licence; read [LICENSE](LICENSE) for the terms.
