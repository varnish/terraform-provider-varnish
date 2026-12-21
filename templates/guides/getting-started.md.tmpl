---
page_title: "Getting started"
subcategory: ""
description: |-
  Configure the provider, create a CDN service, verify its domains and get TLS certificates.
---

# Getting started

This guide creates a CDN service for `www.example.com` that fetches content from
`origin.example.com`.

## API token

The provider authenticates with a long-lived API access token. Create one in the web
UI, or with `POST /api/v1/cdn/sessions/api`. Pass it to the provider in an
environment variable, so it does not end up in your configuration:

```sh
export VARNISH_ACCESS_TOKEN="<token>"
```

## Provider configuration

```terraform
terraform {
  required_providers {
    varnish = {
      source = "varnish/varnish"
    }
  }
}

provider "varnish" {}
```

The provider uses `https://api.varnish-cdn.com` by default. Set `endpoint`, or the
`VARNISH_ENDPOINT` environment variable, to use another API.

## A minimal service

```terraform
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
}
```

- Exactly one origin must have `is_default = true`. The API allows at most 5 origins.
- The service is deployed when it is created. Set `deployed = false` to undeploy
  it, and `true` to deploy it again.
- The wizard settings (caching, security, headers) start from the latest wizard
  answer template. The [Settings and overrides](settings-and-overrides) guide shows
  how to change them.

## Verify the domain

The CDN serves a domain only after you prove that you control it. The
`varnish_cdn_domain_dns` data source returns the DNS records the domain needs:

- `expected_txt`: the value of a TXT record that proves control. The record can be
  on the domain itself or on a parent domain, for example `example.com` for
  `www.example.com`. Use the parent domain when the domain has a CNAME, because a
  CNAME cannot share its name with other records. For a wildcard domain
  `*.example.com`, put the record on `example.com`.
- `expected_cname`: where the domain should point, with a CNAME record.
- `expected_a_records`: for an apex domain such as `example.com`, which cannot have
  a CNAME. Add A records with these addresses on the apex, and a CNAME to
  `expected_cname` on the served name, for example `www.example.com` when
  `subdomain = "www"`.
- `expected_acme_cname`: needed for the automatic certificate, see below.

The CDN checks DNS on a schedule and marks the domain as verified when it finds the
TXT record. This example creates the records in Amazon Route 53. Any DNS provider
works the same way.

```terraform
variable "zone_id" {
  type = string
}

data "varnish_cdn_domain_dns" "www" {
  service_id = varnish_cdn_service.web.id
  fqdn       = "www.example.com"
}

# On the parent domain, since www.example.com has a CNAME.
resource "aws_route53_record" "verify" {
  zone_id = var.zone_id
  name    = "example.com"
  type    = "TXT"
  ttl     = 300
  records = [data.varnish_cdn_domain_dns.www.expected_txt]
}

resource "aws_route53_record" "www" {
  zone_id = var.zone_id
  name    = "www.example.com"
  type    = "CNAME"
  ttl     = 300
  records = [data.varnish_cdn_domain_dns.www.expected_cname]
}

output "www_verified" {
  value = data.varnish_cdn_domain_dns.www.verified
}
```

The data source reads DNS status when Terraform runs. `verified` and the other
status fields show the state at that time. Run `terraform apply` again later to see
the new status.

## Certificates

### Automatic certificate

A domain with `tls = true` and no `cert_id` gets a certificate from the CDN, issued
with ACME. The CDN proves control of the domain with a DNS challenge, so add a CNAME
record named `_acme-challenge.<domain>` that points to `expected_acme_cname`:

```terraform
resource "aws_route53_record" "acme" {
  zone_id = var.zone_id
  name    = "_acme-challenge.www.example.com"
  type    = "CNAME"
  ttl     = 300
  records = [data.varnish_cdn_domain_dns.www.expected_acme_cname]
}
```

For a wildcard domain `*.example.com`, the record name is
`_acme-challenge.example.com`. For an apex domain with a `subdomain`, the
certificate covers both names, so add the record for both, for example
`_acme-challenge.www.example.com` and `_acme-challenge.example.com`.

### Your own certificate

Upload the certificate with `varnish_cdn_certificate` and attach it with `cert_id`.
The domain must still be verified with the TXT record. It does not need the ACME
record.

```terraform
resource "varnish_cdn_certificate" "www" {
  name        = "www-example-com"
  certificate = file("${path.module}/www.example.com.crt")
  private_key = file("${path.module}/www.example.com.key")
}

resource "varnish_cdn_service" "web" {
  domain {
    fqdn    = "www.example.com"
    tls     = true
    cert_id = varnish_cdn_certificate.www.id
  }

  origin {
    name       = "default"
    host       = "origin.example.com"
    port       = 443
    enable_tls = true
    is_default = true
  }
}
```

The private key is stored in the Terraform state. Protect the state, for example
with an encrypted remote backend. Removing `cert_id` from a domain does not detach
the certificate. Set `cert_id` to another certificate instead.

## Next steps

- [Settings and overrides](settings-and-overrides): caching and security settings,
  and settings for some paths only.
- [Web application firewall](waf): turn on the WAF safely.
- [Secrets](secrets): how keys and passwords are handled.
- [S3 origins](s3-origins) and [Service locations](locations).
