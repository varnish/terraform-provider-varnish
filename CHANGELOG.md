## 0.3.0 (2026-12-22)

BREAKING CHANGES:

* `varnish_cdn_service`: An override rule for a setting that applies to the whole
  service (such as `security.waf.mode`) is now rejected at plan time. Newer APIs
  drop such rules, which makes the apply fail with an inconsistent result. Remove
  such rules from `settings.overrides` and set the value in `settings` instead.

FEATURES:

* `varnish_cdn_service`: Wizard settings follow wizard version 27. New settings
  `settings.general.debug_mode` and `settings.security.edge_auth` (HMAC and CAT
  edge authentication). The keys are the write-only attributes
  `edge_auth_hmac_key_wo` and `edge_auth_cat_keyset_wo`, which need Terraform 1.11+
  or OpenTofu 1.11+. They are never stored in state. They are sent on create and
  when `edge_auth_hmac_key_wo_version` or `edge_auth_cat_keyset_wo_version` changes.
  Services on wizard version 26 keep working.
* `varnish_cdn_service`: S3 buckets as origins, with `origin.backend_type = "s3"` and
  an `origin.s3` block. `port` is now optional, and is still required for http
  origins. The secret is the write-only `s3.secret_access_key_wo`, never stored in
  state. It is sent for a new origin, and when `s3.access_key_id` or
  `s3.secret_access_key_wo_version` changes. On update, an API without S3 support
  is refused before any change. On create, the service is rolled back.
* `varnish_cdn_service`: New attribute `locations`, the locations the service is
  served from, and the computed `location_state`. APIs without location support
  report an empty set and reject a non-empty one.
* **New data source:** `varnish_cdn_locations`, the locations a service can choose.

IMPROVEMENTS:

* `varnish_cdn_service`: Every `settings` field and edge authentication key now says
  what it does and links to its page in the Varnish CDN documentation, where there
  is one.
* New guides: getting started, settings and overrides, WAF, secrets, S3 origins and
  service locations.

BUG FIXES:

* `varnish_cdn_service`: Origins keep their S3 settings when read, so an origin update
  no longer turns an S3 origin created in the UI into an http origin.

## 0.2.0 (2026-11-02)
  
FEATURES:

* `varnish_cdn_service`: Wizard settings follow wizard version 26.
* `varnish_cdn_service`: New settings `settings.cookies.on_cookie.allow_wordpress_cookies`
  and `settings.cookies.on_cookie.allow_drupal_cookies`. They apply when the
  `on_cookie` action is `allow_list`.

BUG FIXES:

* `varnish_cdn_service`: Plans show only real changes. Computed values and unset
  settings keep their state values instead of showing as `(known after apply)`.
* `varnish_cdn_service`: Existing domains keep their computed values (`id`, `status`,
  `txt_record`, `verified_at`, `is_cdn`, `cert_id`) in the plan. They are matched by
  `fqdn` and `subdomain`, so adding or removing a domain does not affect the others.
  `status` and `verified_at` stay unknown when `tls` or `cert_id` changes.
* `varnish_cdn_service`: Create and update send only the settings set in the
  configuration. Changes made in the UI between plan and apply are kept.

## 0.1.1 (2026-10-21)

SECURITY:

* Built with Go 1.27.3, which includes security fixes to `crypto/x509`.

## 0.1.0 (2026-10-19)

Initial release, with support for Varnish CDN.

FEATURES:

* **New resource:** `varnish_cdn_service`, a CDN service with its origins, domains and
  wizard settings.
* **New resource:** `varnish_cdn_certificate`, an uploaded TLS certificate.
* **New resource:** `varnish_cdn_purge_token`, a long-lived token that can only
  invalidate cached content.
* **New resource:** `varnish_org_user`, an organization user, from invite to member.
* **New data source:** `varnish_cdn_domain_dns`, the DNS records a domain needs and
  its verification status.
* **New data source:** `varnish_cdn_wizard_templates`, the available wizard templates.
* **New data source:** `varnish_roles`, the role names for `varnish_org_user`.
* **New list resources** for all four resources, for bulk import with
  `terraform query` (Terraform 1.14 or newer).
* Import by ID, or by identity on Terraform 1.12+ and OpenTofu 1.12+.
* Wizard settings follow wizard version 25. Services on older wizard versions keep
  working, and settings their version does not have stay unmanaged.
