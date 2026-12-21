---
page_title: "Service locations"
subcategory: ""
description: |-
  Choose the region or countries a CDN service is served from.
---

# Service locations

By default a service has no location limit. The `locations` attribute of
`varnish_cdn_service` limits it to one region, or to one or more countries. The
`varnish_cdn_locations` data source lists the names you can use.

```terraform
data "varnish_cdn_locations" "all" {}

locals {
  # Countries by ISO 3166-1 alpha-2 code. country is null for a region.
  nordic = [
    for l in data.varnish_cdn_locations.all.locations : l.name
    if l.kind == "country" && try(contains(["SE", "NO", "DK", "FI"], l.country), false)
  ]
}

resource "varnish_cdn_service" "web" {
  locations = local.nordic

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

output "location_state" {
  value = varnish_cdn_service.web.location_state
}
```

## Rules

- Choose one region, or one or more countries. The API rejects a region together
  with any other location.
- Names match without regard to case. Two names that differ only in case are
  rejected.
- `locations = []` removes the limit.
- Omit `locations` to keep the current choice, for example one made in the web UI.
- A location that has no capacity right now is rejected with a message to try
  again later.

## Location state

`location_state` shows whether the service is served from its chosen locations:

- `settled`: it is served from the chosen locations.
- `migrating`: it is moving to the chosen locations.
- `blocked`: a chosen location cannot serve it right now. The service is not moved
  elsewhere. Choose another location to move it.

An API without location support reports `locations` as an empty set and
`location_state` as null, and rejects a non-empty `locations`.
