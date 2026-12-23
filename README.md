# Terraform provider for Aceituno

Manage the sources, destinations and signature checks of an [Aceituno](https://aceituno.io) account as code.

```hcl
terraform {
  required_providers {
    aceituno = {
      source = "aceitunoio/aceituno"
    }
  }
}

provider "aceituno" {}

resource "aceituno_source" "stripe" {
  name = "Stripe"
}

resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/hooks/stripe"
}
```

Create an API key on the account page of Aceituno and give it to the provider with `api_key` or the `ACEITUNO_API_KEY` environment variable. The provider talks to `https://api.aceituno.io`, which `endpoint` or `ACEITUNO_ENDPOINT` can change.

| Resource | What it manages |
| --- | --- |
| `aceituno_source` | A source and its ingest URL |
| `aceituno_destination` | Where the events of a source are delivered, with its limits, filter and signing secret |
| `aceituno_signature_check` | The signature check of a source |

The reference of each resource is in [docs](docs).

## Development

```sh
go test ./...
```

The tests run Terraform against an in-memory copy of the API, so they need the `terraform` binary on the path.

The acceptance tests run against a real Aceituno, for example a local backend or `internal.aceituno.io`, with an API key of a test account:

```sh
TF_ACC=1 ACEITUNO_ENDPOINT=https://internal.aceituno.io ACEITUNO_API_KEY=ace_... go test -run TestAcc ./internal/provider
```

They create and destroy their own resources, with names that start with `tf-acc-`.

The reference in `docs` is generated from the schema and the examples. After changing either:

```sh
go generate ./...
```

## Releasing

Push a tag like `v0.1.0`. The release workflow builds the binaries for every platform with GoReleaser and signs the checksums with the GPG key in the repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`. The Terraform Registry and the OpenTofu Registry then pick the release up, once the repository is added to them and the public part of the key is registered.
