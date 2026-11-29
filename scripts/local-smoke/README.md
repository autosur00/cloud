# Loopback Cloud smoke test

The probe uses the Go standard library, ignores HTTP proxies, and addresses a
Cloud instance on the local machine. Use a disposable Cloud instance and a
Base administrator token from a local IAM issuer. See the repository README's
IAM setup. Export `SMOKE_TOKEN` before running the probe.

```sh
CGO_ENABLED=0 CLOUD_BASE_EMBED=1 make boot BOOT_APPS="base kms workflow iam o11y audit"
GO111MODULE=off GOPROXY=off go run ./scripts/local-smoke -url http://127.0.0.1:8080
make dev-stop
```

`make boot` builds and launches the loopback server. `make dev` launches the
Hanzo Dev coding session. The first build needs the Go modules in the local
cache or access to the module proxy. To repeat the build with a populated
cache and module downloads disabled, add `GOPROXY=off` before `make boot`.

The probe checks the host, KMS and Workflow health responses, the OpenAPI 3
document, MCP tool discovery and Base record CRUD. Cloud now exposes its
durable engine under `/v1/workflow` (formerly `/v1/tasks`).
The probe creates a uniquely named collection and attempts to remove it on
exit. Any failed probe or collection cleanup exits with a nonzero status.

Run the probe's local HTTP fixture tests with:

```sh
GO111MODULE=off GOPROXY=off go test -v ./scripts/local-smoke
```
