---
page_title: "S3 origins"
subcategory: ""
description: |-
  Serve content from an S3 bucket, public or private.
---

# S3 origins

An origin of `varnish_cdn_service` can be an S3 bucket instead of a web server. Set
`backend_type = "s3"` and add an `s3` block.

```terraform
resource "varnish_cdn_service" "web" {
  domain {
    fqdn = "www.example.com"
    tls  = true
  }

  origin {
    name         = "site"
    host         = "example-site.s3.eu-north-1.amazonaws.com"
    enable_tls   = true
    is_default   = true
    backend_type = "s3"
    s3 {
      bucket         = "example-site"
      region         = "eu-north-1"
      index_document = "index.html"
      error_document = "/404.html"
    }
  }
}
```

## Rules

The API checks these rules. The provider checks most of them at plan time.

- `host` is the bucket's virtual-hosted endpoint: the bucket name, a dot, then the
  provider's endpoint, such as `example-site.s3.eu-north-1.amazonaws.com`.
  Path-style hosts such as `s3.eu-north-1.amazonaws.com` or
  `storage.googleapis.com` are rejected.
- `host` and `bucket` are in lower case.
- `enable_tls` is true.
- `port`, `host_header` and `allow_insecure_tls` are not set.

## Fields of the s3 block

- `bucket` and `region` are required.
- `provider` is `aws` (the default), `gcp`, or `custom` for another S3-compatible
  service that uses AWS SigV4 signing.
- `access_key_id` and `secret_access_key_wo` are for a private bucket. Leave both
  out for a public bucket. `secret_access_key_wo` is write-only, needs Terraform
  1.11+ or OpenTofu 1.11+, requires `access_key_id`, and requires
  `secret_access_key_wo_version`. It is never stored in state. It is sent when the
  origin is new, when `access_key_id` changes, and when
  `secret_access_key_wo_version` changes. To rotate the secret, set the new value
  and bump the version. The API cannot clear the credentials. See the
  [Secrets](secrets) guide.
- `index_document` is the file served for a directory request, such as
  `index.html`. It is a plain file name, without a slash.
- `error_document` is the absolute path of the page served on errors, such as
  `/404.html`. `error_document_max_age` sets its max age in seconds and requires
  `error_document`.

## Serve some paths from a bucket

An override rule with `origin_name` sends matching requests to another origin. Here
`/assets/` comes from a private bucket and the rest from the web server:

```terraform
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
    host         = "example-assets.s3.eu-north-1.amazonaws.com"
    enable_tls   = true
    backend_type = "s3"
    s3 {
      bucket                       = "example-assets"
      region                       = "eu-north-1"
      access_key_id                = "AKIAEXAMPLE"
      secret_access_key_wo         = var.s3_secret_access_key
      secret_access_key_wo_version = 1
    }
  }

  settings = {
    overrides = [
      {
        name        = "assets-from-s3"
        paths       = ["^/assets/"]
        origin_name = "assets"
        rules = [
          { string_id = "general.enableCacheableTTLOverride", value = jsonencode(true) },
          { string_id = "general.cacheableTTLOverride", value = jsonencode("1d") },
        ]
      },
    ]
  }
}
```

An API without S3 support stores an S3 origin as an http origin. The provider
detects this: an update is refused before any change, and a create is rolled back.
