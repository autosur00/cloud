# Loopback Cloud smoke test

The probe uses the Go standard library and sends requests directly to a literal
loopback address. It checks host, Base, KMS and Workflow health, the Base health
entry in the OpenAPI 3 document, the Base tool in MCP `tools/list`, and Base
record CRUD. Cloud exposes its durable task engine under `/v1/workflow`.
The probe starts at `/mcp` and follows the host's same-address redirect to
`/v1/mcp`.

Use a fresh Cloud checkout and a disposable organization in a local IAM issuer.
Follow the repository's [local IAM setup](../../README.md#iam-and-kms) and obtain a
token for an administrator or owner of that organization. Export it as
`SMOKE_TOKEN`. Set `CLOUD_IAM_ISSUER` to the token issuer and
`CLOUD_OIDC_DISCOVERY` to the local provider's discovery document URL (for example,
`http://127.0.0.1:8000/.well-known/openid-configuration`) so Cloud and
Base can verify the token over loopback.

With Go 1.27.1 and the project's Go modules already in the local module cache,
run the commands below. Populate the cache with `go mod download` while online.
`GOPROXY=off` disables module downloads during the build and tests.

```sh
CGO_ENABLED=0 GOPROXY=off CLOUD_BASE_EMBED=1 make boot \
  BOOT_APPS="base kms workflow iam o11y audit" \
  BOOT_LISTEN=127.0.0.1:18080 BOOT_ZAP_LISTEN=127.0.0.1:19653
GO111MODULE=off GOPROXY=off go run ./scripts/local-smoke -url http://127.0.0.1:18080
make dev-stop
```

`make boot` builds and starts the loopback Cloud server. The `make dev` target
launches a Hanzo Dev coding session. The probe creates a temporary collection
whose record rules require an authenticated caller, and attempts to remove the
collection on exit. Any failed check or failed cleanup exits with a nonzero
status.

On the current split-plugin OSS Cloud image, Base writes require an audit
service that the image does not include. Base collection creation therefore
returns HTTP 503. The disposable dev setting `CLOUD_AUDIT_DISABLED=true` lets
you exercise Base separately, and KMS readiness returns HTTP 503 in that mode
because KMS requires an audit recorder. Running the full probe against one
instance requires a working audit backend.

Run the offline HTTP fixture tests and the repository test suite with:

```sh
GO111MODULE=off GOPROXY=off go test -count=1 -v ./scripts/local-smoke
CGO_ENABLED=0 GOPROXY=off go test ./...
```
