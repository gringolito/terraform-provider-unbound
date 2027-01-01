# Terraform Provider for Unbound

A Terraform provider for the configuration of an [Unbound](https://nlnetlabs.nl/projects/unbound/)
DNS resolver.

The provider manages stub zones and access control rules, through the HTTPS API of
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
| The tests pass.                         | `make testacc`        |
| The generated documentation is current. | `make check-generate` |

`make unit-tests` runs the tests without the acceptance tests, which run against an in-memory
server. `make generate` rebuilds `docs/` from the schema and examples, and `make fmt` formats the
code and the examples. `make check-generate` fails while a regenerated file is unstaged, so stage
the result of `make generate` first.

The API specification in `testserver/openapi.yaml` is a copy of
[unbound-manager's](https://github.com/gringolito/unbound-manager/blob/main/api/openapi.yaml), at
the commit named in `GNUmakefile`. The test server checks every request and response against it. To
update it, change `OPENAPI_COMMIT` and run `make update-openapi`. CI runs `make check-openapi`,
which fails if the copy differs from that commit.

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
