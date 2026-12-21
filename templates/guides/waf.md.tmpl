---
page_title: "Web application firewall (WAF)"
subcategory: ""
description: |-
  Turn on the WAF in detect mode, review matches, fix false positives and switch to deny mode.
---

# Web application firewall (WAF)

The WAF checks requests that go to the origin against ModSecurity rules, and can
block attacks such as SQL injection and cross-site scripting. The settings are in
`settings.security.waf` of `varnish_cdn_service`.

## Rule sets

Turn on one of the two rule sets:

- `owasp`: the OWASP Core Rule Set (Managed WAF - Standard).
- `atomic`: the advanced rule set from Atomicorp (Managed WAF - Advanced), with
  thousands of rules that are updated daily. When `atomic` is true, the OWASP rules
  are not loaded, even if `owasp` is also true.

`atomic` is a billed add-on. It costs a monthly fee per deployed service, counted
for each day it is true. Billing follows the value of `atomic`, so set
`atomic = false` when you no longer want it.

When the WAF is on, it limits request bodies to 10 MB, in addition to
`general.max_req_body_size`.

## 1. Start in detect mode

In detect mode the WAF logs requests that match its rules, but blocks nothing.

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
    security = {
      waf = {
        enable = true
        mode   = "detect"
        owasp  = true
      }
    }
  }
}
```

## 2. Review the matches

Let normal traffic run for a while. Then open the service's security page in the
web UI. The Threat log tab lists the requests that matched WAF rules, with the id of
each rule. A match on a request you know is fine is a false positive.

## 3. Skip rules that give false positives

Add the ids of those rules to `skip_rule_id`. The WAF does not run them.

```terraform
waf = {
  enable       = true
  mode         = "detect"
  owasp        = true
  skip_rule_id = ["942100", "920350"]
}
```

## 4. Switch to deny mode

When the Threat log shows no more false positives, set `mode = "deny"`. The WAF
now blocks matching requests, usually with status 403. A blocked response has an
`X-WAF-Info` header that names the rule, such as `X-WAF-Info: id=942100`. Use it to
find a rule to add to `skip_rule_id` later.

## Let trusted clients skip the WAF

Clients such as monitoring tools or your own scanners can trigger rules. List their
IP addresses or CIDR ranges in `bypass.acl` and set `bypass.enable = true`. A
leading `!` excludes an address from a range.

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
    security = {
      waf = {
        enable       = true
        mode         = "deny"
        owasp        = true
        skip_rule_id = ["942100"]
        bypass = {
          enable = true
          acl    = ["192.0.2.0/24", "!192.0.2.23", "2001:db8::/32"]
        }
      }
    }
  }
}
```

## WAF settings in override rules

Only `security.waf.enable` and `security.waf.bypass.enable` work in an override
rule. `mode`, `owasp`, `atomic`, `skip_rule_id` and `bypass.acl` apply to the whole
service. An override rule for them is an error at plan time.

The WAF is loaded only when `waf.enable` is true in `settings`. An override can then
turn it off for some requests, or turn on the bypass for some paths. An override
cannot turn the WAF on when `settings` has it off.

```terraform
settings = {
  security = {
    waf = {
      enable = true
      mode   = "deny"
      owasp  = true
      bypass = {
        enable = false
        acl    = ["192.0.2.0/24"]
      }
    }
  }

  overrides = [
    {
      name       = "no-waf-for-static-files"
      extensions = ["css", "js", "png"]
      rules = [
        { string_id = "security.waf.enable", value = jsonencode(false) },
      ]
    },
    {
      name  = "office-skips-waf-on-admin"
      paths = ["^/admin/"]
      rules = [
        { string_id = "security.waf.bypass.enable", value = jsonencode(true) },
      ]
    },
  ]
}
```
