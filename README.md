# Terraform Provider ccproxy

The ccproxy provider manages [ccproxy](https://github.com/IUCLabs/ccproxy)
subscriptions and roles through the ccproxy admin API. It works with Terraform
and OpenTofu.

## Quick start

Prebuilt provider archives are on the [releases page](https://github.com/IUCLabs/terraform-provider-ccproxy/releases).

```hcl
terraform {
  required_providers {
    ccproxy = {
      source = "IUCLabs/ccproxy"
    }
  }
}

provider "ccproxy" {
  endpoint = "https://ccproxy.example.com"
  # token defaults to the CCPROXY_TOKEN environment variable
}
```

| Attribute  | Environment variable | Notes                                                       |
|------------|----------------------|-------------------------------------------------------------|
| `endpoint` | `CCPROXY_ENDPOINT`   | Admin API base URL; https, or http only to a loopback host. |
| `token`    | `CCPROXY_TOKEN`      | Vault identity token for the admin audience. Sensitive.     |

Both are required, from the provider block or the environment; the block wins.

## Resources

- [`ccproxy_subscription`](docs/resources/subscription.md): an upstream subscription, by alias. Its setup-token stays in Vault.
- [`ccproxy_role`](docs/resources/role.md): who may exchange a Vault identity token for a ccproxy key, and which subscriptions those keys use.

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0 or [OpenTofu](https://opentofu.org) >= 1.6
- [Go](https://go.dev/doc/install) >= 1.26 (to build the provider)

## Building

```sh
make build       # or: go build
make test
TF_ACC=1 make test   # also run acceptance tests (needs terraform on PATH; tofu: see below)
make lint        # go vet + golangci-lint
make pre-commit
make docs        # regenerate docs/ from the schema and examples/
```

Acceptance tests use `terraform` from `PATH` by default. To run them with
OpenTofu, point the test framework at it and keep the provider address it
expects:

```sh
TF_ACC=1 TF_ACC_TERRAFORM_PATH="$(command -v tofu)" TF_ACC_PROVIDER_NAMESPACE=hashicorp make test
```

## Documentation

See [`docs/`](docs/index.md) for the provider reference, and
[`examples/`](examples/) for usage.

## License

[MIT](LICENSE)
