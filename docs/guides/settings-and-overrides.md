---
page_title: "Settings and overrides"
subcategory: ""
description: |-
  How varnish_cdn_service settings track the server, how override rules work, and which settings apply to the whole service.
---

# Settings and overrides

The `settings` attribute of `varnish_cdn_service` holds the wizard configuration:
caching, headers, cookies, security and image optimisation. It has one section per
wizard step: `general`, `high_availability`, `query_params`, `headers`, `cookies`,
`security` and `optimisation`, plus `overrides`. The
[resource documentation](../resources/cdn_service) describes every field, with its
valid values, its wizard string id and a link to the Varnish CDN documentation.

## Set only what you want to manage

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

  settings = {
    general = {
      first_byte_timeout = "30s"
      allow_methods      = ["GET", "HEAD"]
    }
    security = {
      https_redirect = true
    }
  }
}
```

Every field is optional:

- A field you do not set tracks the value on the server. `terraform plan` and
  `terraform import` show the current values, but a change made in the web UI to a
  field you do not set never shows as drift.
- Create and update send only the fields you set. They are merged into the current
  settings, so changes made in the web UI to other fields are kept.
- Removing a field from the configuration does not revert it. Terraform only stops
  managing it, and the server keeps the last value. To go back to the default, set
  the default value. The description of a select field shows the wizard default.
- A new service starts from its wizard answer template. Set
  `wizard_answer_template_id` to choose one. The `varnish_cdn_wizard_templates`
  data source lists them. Changing it later replaces the service.

The settings a service has depend on its wizard version. A field that the
service's wizard version does not have stays null, and setting it fails with an
error. A setting on the server that this provider does not know gives a warning and
keeps its value.

## Override rules

`settings.overrides` applies other settings to requests that match some paths or
file extensions. Each rule sets a wizard string id to a JSON value. Encode the value
with `jsonencode`, in the same form as the setting: a bool, a string (the option
value for a select field), a list of strings, or a list of `{ name, value }`
objects.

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

  settings = {
    overrides = [
      {
        name       = "cache-images-long"
        extensions = ["jpg", "png", "webp"]
        rules = [
          { string_id = "general.enableCacheableTTLOverride", value = jsonencode(true) },
          { string_id = "general.cacheableTTLOverride", value = jsonencode("7d") },
        ]
      },
      {
        name  = "api-no-cache"
        paths = ["^/api/"]
        rules = [
          { string_id = "general.uncacheable", value = jsonencode(true) },
          { string_id = "general.allowMethods", value = jsonencode(["GET", "HEAD", "POST"]) },
        ]
      },
    ]
  }
}
```

- An override has either `paths` or `extensions`, not both.
- A path matches anywhere in the URL, query string included. Start it with `^` to
  match only at the start of the URL.
- An extension matches a URL that has `.<extension>` at its end, or right before a
  `?` or `#`. The query string counts too, so `/page?file=a.png` matches `png`.
- `origin_name` sends the matching requests to another origin of the service.
- A request uses the first override that matches. Order matters.
- The settings that a rule does not name keep the values from `settings`, not from
  other overrides.
- The list is declared in full. Omit `overrides` to keep the
  overrides on the server as they are. Set `overrides = []` to remove all of them.
- Rule values are hidden in plan output.

## Settings for the whole service

Some settings apply to the whole service. An override rule for them is an error at
plan time, since the API drops such a rule and the apply would fail. Set these in
`settings` only:

- `general.debug_mode`, `general.url_decode_reserved`
- `headers.true_client_ip`
- `security.hsts`, `security.bot_verify_settings`
- `security.bot_protection.mode`, `security.bot_protection.captcha_ttl`
- `security.waf.mode`, `security.waf.owasp`, `security.waf.atomic`,
  `security.waf.skip_rule_id`, `security.waf.bypass.acl`
- `security.allow_list.acl`, `security.deny_list.acl`
- all of `security.ratelimit`

The ACL lists apply to the whole service, but their `enable` fields work in an
override. For example, an override can turn on `security.allow_list.enable` for
`^/admin/` only.

The edge authentication keys, `security.edgeAuth.hmacKey` and
`security.edgeAuth.catKeyset`, are not settings. They are write-only attributes of
the resource and cannot be used in an override rule. See the [Secrets](secrets)
guide.
