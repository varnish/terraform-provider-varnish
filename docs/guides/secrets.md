---
page_title: "Secrets"
subcategory: ""
description: |-
  How the provider handles keys that the API never returns: edge authentication keys and S3 secret access keys.
---

# Secrets

Some keys of `varnish_cdn_service` are accepted by the API but never returned. They
are write-only attributes, each with a version attribute:

| Key | Version | Used for |
|-----|---------|----------|
| `edge_auth_hmac_key_wo` | `edge_auth_hmac_key_wo_version` | HMAC edge authentication, `settings.security.edge_auth.hmac` |
| `edge_auth_cat_keyset_wo` | `edge_auth_cat_keyset_wo_version` | Common Access Tokens, `settings.security.edge_auth.cat` |
| `origin.s3.secret_access_key_wo` | `origin.s3.secret_access_key_wo_version` | A private S3 bucket, see [S3 origins](s3-origins) |

Write-only attributes need Terraform 1.11+ or OpenTofu 1.11+.

## How they are handled

- **Not in state.** The value is never stored in the state or shown in a plan.
  Only the version is stored.
- **A version is required.** Terraform cannot compare a value it does not store, so
  the version tells the provider when to send the key. Setting a key without its
  version is an error. The key must not be empty.
- **When a key is sent.** The edge authentication keys are sent when the service is
  created, and when their version changes. An S3 secret is sent when the origin is
  new, when `access_key_id` changes, and when its version changes. The API accepts
  the access key id and the secret only together.
- **Rotate by bumping the version.** Set the new value and change the version, for
  example from 1 to 2. A new value with the same version is not sent.
- **No drift detection.** The API never returns the key, so Terraform cannot see a
  change made outside Terraform. A key that someone rotated in the web UI is kept
  until you change the version.
- **Cannot be cleared.** The API keeps the stored key when it gets no value. Removing
  the key from the configuration only stops Terraform from managing it. The same
  applies to the `access_key_id` and `secret_access_key_wo` pair of an S3 origin.
- **Sent once after import.** An imported service has no version in state. The first
  apply with a key in the configuration shows the version as a change and sends the
  key, which replaces the stored one.
- **Not allowed in override rules.** The provider rejects an override rule for
  `security.edgeAuth.hmacKey` or `security.edgeAuth.catKeyset`.

When the HMAC key changes, the CDN also keeps accepting the previous key, so URLs
that were signed with it keep working until they expire.

## Example

Write-only attributes accept ephemeral values. Pass keys in ephemeral variables,
for example from `TF_VAR_*` environment variables, or from an ephemeral resource of
a secret store. Never write them as literals.

```terraform
variable "hmac_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "s3_secret_access_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "varnish_cdn_service" "web" {
  domain {
    fqdn = "www.example.com"
    tls  = true
  }

  origin {
    name       = "default"
    host       = "origin.example.com"
    port       = 443
    enable_tls = true
    is_default = true
  }

  origin {
    name         = "assets"
    host         = "assets.s3.eu-north-1.amazonaws.com"
    enable_tls   = true
    backend_type = "s3"
    s3 {
      bucket                       = "assets"
      region                       = "eu-north-1"
      access_key_id                = "AKIAEXAMPLE"
      secret_access_key_wo         = var.s3_secret_access_key
      secret_access_key_wo_version = 1
    }
  }

  edge_auth_hmac_key_wo         = var.hmac_key
  edge_auth_hmac_key_wo_version = 1

  settings = {
    security = {
      edge_auth = {
        hmac = { enable = true, ttl = 300 }
      }
    }
  }
}
```

To rotate the HMAC key, apply with the new key in `TF_VAR_hmac_key` and
`edge_auth_hmac_key_wo_version = 2`.

## Other sensitive fields

`settings.headers.set_backend_headers` row values are hidden in plan output, since
they often carry origin credentials. The API returns them, so they work like other
settings: they are stored in state, Terraform detects drift, and they can be changed
and removed.
