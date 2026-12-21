# Locations a CDN service can be served from.
data "varnish_cdn_locations" "all" {}

output "countries" {
  value = [for l in data.varnish_cdn_locations.all.locations : l.name if l.kind == "country"]
}
