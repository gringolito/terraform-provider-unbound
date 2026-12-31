# Terraform Provider for Unbound

A Terraform provider for the configuration of an [Unbound](https://nlnetlabs.nl/projects/unbound/)
DNS resolver.

The provider doesn't manage anything yet. The requirements are in the
[open epics](https://github.com/gringolito/terraform-provider-unbound/issues?q=is%3Aissue+label%3Atype%3Aepic).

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

`make unit-tests` runs the tests without the acceptance tests. `make generate` rebuilds `docs/` from
the schema and examples, and `make fmt` formats the code and the examples. `make check-generate`
fails while a regenerated file is unstaged, so stage the result of `make generate` first.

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

Then build the provider and validate the example configuration. With an override, `terraform init`
isn't needed:

```shell
make install
terraform -chdir=examples/provider validate
```

## License

[Mozilla Public License 2.0](LICENSE)
