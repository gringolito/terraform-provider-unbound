# Terraform Provider for Unbound

A Terraform provider for the configuration of an [Unbound](https://nlnetlabs.nl/projects/unbound/)
DNS resolver.

The provider manages stub zones, through the HTTPS API of
[unbound-manager](https://github.com/gringolito/unbound-manager). The other settings are in the
[open epics](https://github.com/gringolito/terraform-provider-unbound/issues?q=is%3Aissue+label%3Atype%3Aepic).
The [documentation](docs/index.md) describes how to connect and what can be managed.

## Development

You need [Go](https://go.dev), [Terraform](https://developer.hashicorp.com/terraform),
[golangci-lint](https://golangci-lint.run) 2 and Make.

Run the CI checks locally:

| Check                                   | Command               |
|-----------------------------------------|-----------------------|
| The code builds.                        | `make build`          |
| The linters pass and examples are formatted. | `make lint`      |
| The tests pass against the test server. | `make testacc`        |
| The tests pass against Ubuntu 24.04's Unbound. | `make testacc-real` |
| The tests pass against the latest Unbound. | `make testacc-real UNBOUND=latest` |
| The latest Unbound release is the one tested. | `make check-unbound` |
| The generated documentation is current. | `make check-generate` |

`make unit-tests` runs the tests without the acceptance tests. `make generate` rebuilds `docs/` from
the schema and examples, and `make fmt` formats the code and the examples. `make check-generate`
fails while a regenerated file is unstaged, so stage the result of `make generate` first.

### Testing against the real service

`make testacc` runs the acceptance tests against the test server, an in-memory stand-in for the
service. `make testacc-real` runs them against unbound-manager and a real Unbound, and also needs
[Docker](https://www.docker.com). It builds a resolver image with only the bootstrap configuration,
and each test runs its own container of it. Terraform applies one change at a time there, until the
service [handles simultaneous changes](https://github.com/gringolito/unbound-manager/issues/5).
Building the latest Unbound from source takes a few minutes the first time.

In a new test:

- Get the server from `newService`, and read and change it with `requestAPI`, so that the test works
  against both servers.
- While the pinned unbound-manager doesn't support the resource, add it to `notOnRealService` in
  `provider/support_test.go`, and start the names of its tests with the resource's, as in
  `TestAccLocalZone` for `unbound_local_zone`. Those tests then run only against the test server, and
  the test output lists the resource. `TestAccRealServiceSupport` fails once the service supports it.
- A test that needs controls only the test server has, such as failing every change, gets its server
  from `newTestServer`.

The versions under test are in `GNUmakefile`. `OPENAPI_COMMIT` is the unbound-manager commit.
`UNBOUND_VERSION` is the latest Unbound release: when `make check-unbound` fails in CI, set it to
the new version, and `UNBOUND_SHA256` to the checksum in
`https://nlnetlabs.nl/downloads/unbound/unbound-<version>.tar.gz.sha256`.

A run that is killed leaves its containers behind, stopped after 30 minutes. Remove them with
`docker container prune --filter label=terraform-provider-unbound-test`.

The API specification in `testserver/openapi.yaml` is a copy of
[unbound-manager's](https://github.com/gringolito/unbound-manager/blob/main/api/openapi.yaml), at
the commit named in `GNUmakefile`. The test server checks every request and response against it. To
update it, change `OPENAPI_COMMIT`, which also moves the service that `make testacc-real` runs, and
run `make update-openapi`. CI runs `make check-openapi`, which fails if the copy differs from that
commit.

To try a local build, add a
[development override](https://developer.hashicorp.com/terraform/cli/config/config-file#development-overrides-for-provider-developers)
to `~/.terraformrc`, pointing at your Go binary directory (`go env GOBIN`, or `bin` under
`go env GOPATH` when that is empty):

```hcl
provider_installation {
  dev_overrides {
    "gringolito/unbound" = "/home/you/go/bin"
  }
  direct {}
}
```

Then build the provider. With an override, `terraform init` isn't needed, so `terraform validate`
and `terraform plan` work right away in a directory with your own configuration:

```shell
make install
```

## License

[Mozilla Public License 2.0](LICENSE)
