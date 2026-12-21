// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Typed schema for the wizard settings document. The API document is flat and
// keyed by wizard string id. This schema is the nested HCL view of it. The HCL
// name of a leaf is the last string id segment in snake_case.
//
// Support is checked by key set, not by version number, since the version a
// service reports is a database id that differs per installation.
//
// Mirrors testdata/wizard.json. TestSettingsSchemaCoversWizardVersion checks it.

type cdnSettingsKind int

const (
	kindBool cdnSettingsKind = iota
	kindString
	kindInt
	kindFloat
	kindStringList
	// kindCsvList is stored as one comma separated string, so entries cannot hold a comma
	kindCsvList
	kindNameValueRows
)

// cdnSettingsField is a group (children) or a leaf (wizard string id and kind).
type cdnSettingsField struct {
	name      string
	wire      string
	kind      cdnSettingsKind
	sensitive bool
	options   []string // select values, in wizard order (kindString only)
	legacy    []string // older wizard spellings of options, still valid on old services
	dflt      string   // wizard-shipped default, shown in the description
	global    bool     // service wide, not allowed in override rules
	about     string   // what the setting does, one sentence
	docs      string   // docs page and anchor under cdnDocsPath, "" when the wizard links none
	children  []cdnSettingsField
}

// The wizard links each field to a path under cdnDocsPath on cdnDocsHost.
const (
	cdnDocsHost = "https://www.varnish-cdn.com"
	cdnDocsPath = "/docs/configuration/configuration/"
)

func grp(name string, children ...cdnSettingsField) cdnSettingsField {
	return cdnSettingsField{name: name, children: children}
}

// lf builds a leaf named after the last segment of its string id.
func lf(kind cdnSettingsKind, wire string) cdnSettingsField {
	name := wire
	if i := strings.LastIndex(wire, "."); i >= 0 {
		name = wire[i+1:]
	}
	return cdnSettingsField{name: camelToSnake(name), wire: wire, kind: kind}
}

// lfn builds a leaf with an explicit name, for ids that prefix other ids (general.sharding).
func lfn(kind cdnSettingsKind, name, wire string) cdnSettingsField {
	return cdnSettingsField{name: name, wire: wire, kind: kind}
}

// lsel builds a select leaf limited to options, with the default in its description.
func lsel(wire, dflt string, options ...string) cdnSettingsField {
	f := lf(kindString, wire)
	f.options = options
	f.dflt = dflt
	return f
}

// withLegacy also accepts values a renamed option has on older wizard versions.
func (f cdnSettingsField) withLegacy(values ...string) cdnSettingsField {
	f.legacy = values
	return f
}

// asGlobal marks a leaf that is not allowed in override rules.
func (f cdnSettingsField) asGlobal() cdnSettingsField {
	f.global = true
	return f
}

// doc sets what the leaf does and its docs page ("" for none).
func (f cdnSettingsField) doc(about, page string) cdnSettingsField {
	f.about = about
	f.docs = page
	return f
}

// lfsec builds a sensitive leaf.
func lfsec(kind cdnSettingsKind, wire string) cdnSettingsField {
	f := lf(kind, wire)
	f.sensitive = true
	return f
}

// cdnSettingsTree is the section list of the settings attribute, overrides aside.
var cdnSettingsTree = []cdnSettingsField{
	grp("general",
		lf(kindStringList, "general.allowMethods").doc("HTTP methods clients may use.", "general#allowed-methods"),
		lf(kindBool, "general.uncacheable").doc("Disables caching.", "general#disable-cache"),
		lsel("general.debugMode", "disable", "disable", "enable").asGlobal().
			doc("Adds an X-CDN-error header to every response that explains how the CDN handled the request.", "general#debug-mode"),
		lf(kindBool, "general.enableCacheableTTLOverride").
			doc("Gives cacheable objects the fixed TTL in cacheable_ttl_override.", "general#time-to-live-of-objects-ttl"),
		lf(kindString, "general.cacheableTTLOverride").doc("TTL of cacheable objects, a duration such as 10m.", "general#set-static-ttl"),
		lf(kindBool, "general.enableErrorCodeTTLOverride").
			doc("Gives 4xx and 5xx responses the fixed TTL in error_code_ttl_override.", "general#time-to-live-of-objects-ttl"),
		lf(kindString, "general.errorCodeTTLOverride").doc("TTL of 4xx and 5xx responses, a duration such as 10m.", "general#set-static-ttl"),
		lf(kindString, "general.uncacheableTTL").
			doc("How long the CDN remembers that an object is uncacheable, a duration such as 1m.", "general#uncacheable-ttl"),
		lf(kindString, "general.firstByteTimeout").
			doc("How long to wait for the first byte from the origin, a duration such as 10s.", "general#first-byte-timeout"),
		lsel("general.websocket", "disable", "disable", "enable", "exclusive").
			doc("Whether clients can open WebSocket connections to the origin. exclusive allows only WebSocket traffic. "+
				"WebSocket traffic is billed per minute of connection time.", "general#websocket"),
		lf(kindBool, "general.allowBodyWithGet").doc("Allows request bodies on GET and HEAD requests.", ""),
		lsel("general.urlDecodeReserved", "enabled", "enabled", "skip").asGlobal().
			doc("Decodes percent-encoded characters that need no encoding in the request URL, such as %61 to a. "+
				"skip leaves the URL as sent.", "general#reserved-character-url-decoding"),
		lf(kindString, "general.maxReqBodySize").
			doc("Largest request body allowed, in bytes, with an optional k, m or g suffix, such as 10m.", "general#max-body-size"),
		grp("chunked_body",
			lsel("general.chunkedBody.action", "deny", "deny", "cache", "allow").
				doc("What to do with chunked request bodies.", "general#big-uploads"),
		),
		grp("sharding",
			lfn(kindBool, "enable", "general.sharding").doc("Sends similar requests to the same origin.", "general#sharding"),
			lsel("general.sharding.hashSource", "url", "url", "client_ip").
				doc("What sharding groups requests by.", "general#sharding"),
		),
		lf(kindBool, "general.backendRetry").
			doc("Retries a request that got a 5xx response from the origin, on another origin if there is one.", "general#backend-retry"),
		lf(kindBool, "general.enableUrlRewrite").
			doc("Rewrites the request URL to url_rewrite, then matches rules again.", "general#url-rewrite"),
		lf(kindString, "general.urlRewrite").doc("Path the request URL is rewritten to. Must start with /.", "general#url-rewrite"),
	),
	grp("high_availability",
		lf(kindBool, "highAvailability.enableStaleIfError").
			doc("Keeps objects after their TTL and serves them when the origin is down.", "high-availability#stale-if-error"),
		grp("stale_if_error",
			lf(kindString, "highAvailability.staleIfError.keepStaleDuration").
				doc("How long to keep stale objects, a duration such as 10m.", "high-availability#keep-stale-duration"),
			grp("stale_revive",
				lf(kindBool, "highAvailability.staleIfError.staleRevive.enable").
					doc("Serves stale objects again for a short time when the origin fails.", "high-availability#stale-revive"),
				lf(kindString, "highAvailability.staleIfError.staleRevive.ttl").
					doc("TTL of a revived object, a duration such as 1m.", "high-availability#stale-revive-ttl"),
				lf(kindString, "highAvailability.staleIfError.staleRevive.grace").
					doc("Grace (stale-while-revalidate) of a revived object, a duration such as 10m.", "high-availability#stale-revive-grace"),
			),
		),
	),
	grp("query_params",
		grp("remove_query_parameters",
			lsel("queryParams.removeQueryParameters.action", "sort", "redirect", "continue", "sort", "off").
				doc("What to do with query parameters before the cache lookup. redirect and continue remove them, "+
					"redirect by redirecting the client. sort sorts them by name.", "query-parameters#query-parameters"),
		),
	),
	grp("headers",
		grp("on_auth_header",
			lsel("headers.onAuthHeader.action", "pass", "remove", "pass").
				doc("What to do with requests that carry an Authorization header.", "headers#on-authorization-header"),
		),
		lf(kindStringList, "headers.unsetHeadersForDelivery").
			doc("Headers removed from responses to clients. At most 5.", "headers#remove-returned-headers"),
		lf(kindStringList, "headers.hashHeaders").doc("Request headers added to the cache key. At most 5.", "headers#custom-cache-key-headers"),
		// headers sent to the origin, typically carrying origin authentication
		lfsec(kindNameValueRows, "headers.setBackendHeaders").
			doc("Headers added to requests to the origin. At most 5 rows.", "headers#set-request-headers"),
		lf(kindNameValueRows, "headers.setHeadersForDelivery").
			doc("Headers added to responses to clients. At most 5 rows.", "headers#set-response-headers"),
		lf(kindBool, "headers.trueClientIp").asGlobal().
			doc("Adds an X-True-Client-IP header with the client IP address.", "general#true-client-ip"),
	),
	grp("cookies",
		grp("on_cookie",
			lsel("cookies.onCookie.action", "remove", "pass", "remove", "allow_list").withLegacy("allowList").
				doc("What to do with requests that carry cookies. pass keeps them and bypasses the cache, "+
					"allow_list keeps only the cookies in allow_list.", "cookies#on-cookie"),
			lf(kindStringList, "cookies.onCookie.allowList").
				doc("Cookies kept when action is allow_list. All others are removed. At most 5.", ""),
			lf(kindBool, "cookies.onCookie.allowWordpressCookies").
				doc("Also keeps cookies commonly used by WordPress when action is allow_list.", ""),
			lf(kindBool, "cookies.onCookie.allowDrupalCookies").
				doc("Also keeps cookies commonly used by Drupal when action is allow_list.", ""),
		),
		grp("on_set_cookie",
			lsel("cookies.onSetCookie.action", "pass", "pass", "remove", "allow_list", "deny_list").withLegacy("allowList", "denyList").
				doc("What to do when the origin sends Set-Cookie headers. pass bypasses the cache, remove removes them, "+
					"allow_list and deny_list keep or remove the listed ones.", "cookies#on-set-cookie"),
			lf(kindStringList, "cookies.onSetCookie.allowList").
				doc("Set-Cookie headers kept when action is allow_list. All others are removed. At most 5.", ""),
			lf(kindStringList, "cookies.onSetCookie.denyList").
				doc("Set-Cookie headers removed when action is deny_list. All others are kept. At most 5.", ""),
		),
	),
	grp("security",
		lf(kindBool, "security.httpsRedirect").doc("Redirects HTTP requests to HTTPS.", "security#https-redirect"),
		lf(kindBool, "security.hsts").asGlobal().
			doc("Sends an HSTS header, which tells browsers to connect only over HTTPS.", "security#enable-hsts"),
		lsel("security.botVerifySettings", "enabled", "enabled", "disabled").asGlobal().
			doc("Verifies the identity of known good bots.", "security#bot-verification"),
		lf(kindBool, "security.enableHotlinkProtection").
			doc("Stops other sites from using your images and other files.", "security#hotlink-protection"),
		grp("hotlink_protection",
			lf(kindCsvList, "security.hotlinkProtection.friends").
				doc("Host names of other sites allowed to use your files.", "security#hotlink-friends"),
		),
		grp("asn_filter",
			lf(kindBool, "security.asnFilter.enable").
				doc("Blocks requests from chosen countries or networks (ASNs).", "security#asn-filter"),
			lf(kindBool, "security.asnFilter.allowVerifiedBots").doc("Lets verified bots pass the filter.", "security#asn-filter"),
			lsel("security.asnFilter.action", "404", "429", "404", "403").doc("HTTP status code of filtered requests.", ""),
			lsel("security.asnFilter.type", "country_deny_list", "country_deny_list", "country_allow_list", "asn_deny_list", "asn_allow_list").
				doc("Which list the filter uses.", ""),
			lf(kindStringList, "security.asnFilter.countryDenyList").
				doc("Countries blocked when type is country_deny_list, as ISO 3166-1 alpha-2 codes such as SE.", ""),
			lf(kindStringList, "security.asnFilter.countryAllowList").
				doc("Countries allowed when type is country_allow_list, as ISO 3166-1 alpha-2 codes such as SE.", ""),
			lf(kindCsvList, "security.asnFilter.asnDenyList").doc("ASNs blocked when type is asn_deny_list, such as AS1234.", ""),
			lf(kindCsvList, "security.asnFilter.asnAllowList").doc("ASNs allowed when type is asn_allow_list, such as AS1234.", ""),
		),
		grp("bot_protection",
			lf(kindBool, "security.botProtection.vpow").
				doc("Turns on standard bot protection, which challenges suspected bots. A billed add-on.", "security#bot-protection-standard"),
			lsel("security.botProtection.mode", "both", "captcha", "pow", "both").asGlobal().
				doc("How suspected bots are challenged: a CAPTCHA, proof of work (pow), or both.", "security#bot-protection-standard"),
			lf(kindString, "security.botProtection.captchaTtl").asGlobal().
				doc("How long a visitor stays cleared after solving the CAPTCHA, a duration such as 1h.", "security#bot-protection-standard"),
		),
		grp("waf",
			lf(kindBool, "security.waf.enable").doc("Turns on the web application firewall (WAF).", "security#waf"),
			lsel("security.waf.mode", "deny", "detect", "deny").asGlobal().
				doc("In detect mode the WAF only logs requests that match its rules, in deny mode it blocks them.", "security#waf"),
			lf(kindBool, "security.waf.owasp").asGlobal().
				doc("Turns on the OWASP Core Rule Set (Managed WAF - Standard).", "security#waf"),
			lf(kindBool, "security.waf.atomic").asGlobal().
				doc("Turns on the advanced rule set from Atomicorp (Managed WAF - Advanced). A billed add-on.", "security#waf"),
			lf(kindCsvList, "security.waf.skipRuleId").asGlobal().
				doc("Ids of WAF rules to skip, to fix false positives. A blocked response names the rule in its X-WAF-Info header.", "security#waf"),
			grp("bypass",
				lf(kindBool, "security.waf.bypass.enable").doc("Lets clients in bypass.acl skip the WAF.", "security#acls"),
				lf(kindCsvList, "security.waf.bypass.acl").asGlobal().
					doc("IP addresses and CIDR ranges that skip the WAF. A leading ! excludes an entry.", "security#acls"),
			),
		),
		grp("allow_list",
			lf(kindBool, "security.allowList.enable").
				doc("Allows only clients in allow_list.acl. Others get status 403.", "security#acls"),
			lf(kindCsvList, "security.allowList.acl").asGlobal().
				doc("IP addresses and CIDR ranges of the allow list. A leading ! excludes an entry.", "security#acls"),
		),
		grp("deny_list",
			lf(kindBool, "security.denyList.enable").doc("Blocks clients in deny_list.acl.", "security#acls"),
			lsel("security.denyList.action", "403", "400", "403", "404").doc("HTTP status code of blocked clients.", "security#acls"),
			lf(kindCsvList, "security.denyList.acl").asGlobal().
				doc("IP addresses and CIDR ranges of the deny list. A leading ! excludes an entry.", "security#acls"),
		),
		grp("ratelimit",
			lf(kindBool, "security.ratelimit.enable").asGlobal().
				doc("Limits the request rate of each client, for all requests and for requests that go to the origin.", "security#rate-limiting"),
			lf(kindFloat, "security.ratelimit.clientRate").asGlobal().doc("Requests per second a client may send.", ""),
			lf(kindString, "security.ratelimit.clientCreditLimit").asGlobal().
				doc("How long a client can save unused requests for a burst, a duration such as 1m.", ""),
			lf(kindFloat, "security.ratelimit.fetchRate").asGlobal().
				doc("Requests per second a client may send that go to the origin.", ""),
			lf(kindString, "security.ratelimit.fetchCreditLimit").asGlobal().
				doc("How long a client can save unused origin requests for a burst, a duration such as 1m.", ""),
		),
		grp("edge_auth",
			grp("hmac",
				lf(kindBool, "security.edgeAuth.hmac.enable").doc("Requires a valid timed HMAC signature on every request.", "security#hmac-tokens"),
				lf(kindInt, "security.edgeAuth.hmac.ttl").doc("How long a signature stays valid, in seconds. At least 1.", "security#hmac-tokens"),
				lsel("security.edgeAuth.hmac.tokenLocation", "header", "header", "query").
					doc("Whether clients send the signature in headers or in a query parameter.", "security#hmac-tokens"),
				lf(kindString, "security.edgeAuth.hmac.timestampHeader").doc("Request header with the signing timestamp.", "security#hmac-tokens"),
				lf(kindString, "security.edgeAuth.hmac.macHeader").doc("Request header with the signature.", "security#hmac-tokens"),
				lf(kindString, "security.edgeAuth.hmac.queryParam").doc("Query parameter with the signature.", "security#hmac-tokens"),
			),
			grp("cat",
				lf(kindBool, "security.edgeAuth.cat.enable").doc("Requires a valid Common Access Token (CAT) on every request.", "security#common-access-tokens"),
				lsel("security.edgeAuth.cat.tokenLocation", "header", "header", "query").
					doc("Whether clients send the token in a header or in a query parameter.", "security#common-access-tokens"),
				lf(kindString, "security.edgeAuth.cat.queryParam").doc("Query parameter with the token.", "security#common-access-tokens"),
			),
		),
	),
	grp("optimisation",
		grp("imageopt",
			lf(kindBool, "optimisation.imageopt.webp").
				doc("Converts images to WebP for browsers that support it.", "image-handling#image-optimisation"),
			lf(kindInt, "optimisation.imageopt.quality").
				doc("Image quality when converting to WebP, 0 to 100. Lower values give smaller files. Requires webp = true.", ""),
			grp("imagetrans",
				lf(kindBool, "optimisation.imageopt.imagetrans.enable").
					doc("Resizes images at the edge to the size given in query parameters. Billed per transformation. Requires webp = true.", "image-handling#image-transformation"),
				lf(kindString, "optimisation.imageopt.imagetrans.widthParam").
					doc("Query parameter that sets the image width. Requires imagetrans.enable and webp to be true.", "image-handling#width-parameter"),
				lf(kindString, "optimisation.imageopt.imagetrans.heightParam").
					doc("Query parameter that sets the image height. Requires imagetrans.enable and webp to be true.", "image-handling#height-parameter"),
				lf(kindCsvList, "optimisation.imageopt.imagetrans.allowedDimensions").
					doc("Allowed width and height pairs, such as 200x300. Requires imagetrans.enable and webp to be true.", "image-handling#allowed-dimensions"),
				lf(kindCsvList, "optimisation.imageopt.imagetrans.allowedWidths").
					doc("Allowed widths for resizes that keep the aspect ratio. Requires imagetrans.enable and webp to be true.", "image-handling#allowed-dimensions"),
				lf(kindCsvList, "optimisation.imageopt.imagetrans.allowedHeights").
					doc("Allowed heights for resizes that keep the aspect ratio. Requires imagetrans.enable and webp to be true.", "image-handling#allowed-dimensions"),
			),
		),
	),
}

const cdnSettingsDescription = "Wizard (caching/security/routing) configuration. Every leaf is optional and computed: " +
	"leaves you do not set keep tracking the server, so unmanaged parts of the wizard never show as drift. " +
	"Removing a leaf you previously set does not revert it, it only stops managing it. " +
	"An omitted field tracks the service's current value, which starts from its wizard answer template default; " +
	"terraform plan and import show the effective values. " +
	"What the fields mean is documented at https://www.varnish-cdn.com/docs/configuration."

const cdnOverridesDescription = "Custom rules: settings applied only to requests matching the given paths, extensions or origin. " +
	"The list is declared in full and is applied in order. " +
	"Settings that apply to the whole service, marked as such in their description, cannot be used in an override, " +
	"and neither can the edge auth secrets."

// cdnSettingsAttribute builds the typed settings attribute of varnish_cdn_service.
func cdnSettingsAttribute() schema.SingleNestedAttribute {
	attrs := make(map[string]schema.Attribute, len(cdnSettingsTree)+1)
	for _, f := range cdnSettingsTree {
		attrs[f.name] = f.attribute()
	}
	attrs[cdnOverridesAttrName] = cdnOverridesAttribute()
	return schema.SingleNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   cdnSettingsDescription,
		Attributes:    attrs,
		PlanModifiers: keepObject,
	}
}

const cdnOverridesAttrName = "overrides"

func legacyNote(legacy []string) string {
	if len(legacy) == 0 {
		return ""
	}
	return " (services on an older wizard version use " + strings.Join(legacy, ", ") + " instead)"
}

// An omitted setting keeps its state value in the plan, so an update shows only real changes.
var (
	keepObject = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	keepList   = []planmodifier.List{listplanmodifier.UseStateForUnknown()}
	keepString = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
)

// noComma rejects a comma in a csv-backed list entry.
var noComma = stringvalidator.RegexMatches(regexp.MustCompile(`^[^,]*$`),
	"must not contain a comma: the wizard stores this setting as a comma separated list")

func (f cdnSettingsField) attribute() schema.Attribute {
	if f.children != nil {
		attrs := make(map[string]schema.Attribute, len(f.children))
		for _, c := range f.children {
			attrs[c.name] = c.attribute()
		}
		return schema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: attrs, PlanModifiers: keepObject}
	}

	desc := f.about + " Wizard string id: " + f.wire + "."
	if f.global {
		desc += " Applies to the whole service, so it cannot be used in an override rule."
	}
	link := ""
	if f.docs != "" {
		link = " See " + cdnDocsHost + cdnDocsPath + f.docs
	}
	switch f.kind {
	case kindBool:
		return schema.BoolAttribute{Optional: true, Computed: true, Description: desc + link,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	case kindInt:
		return schema.Int64Attribute{Optional: true, Computed: true, Description: desc + link,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
	case kindFloat:
		return schema.Float64Attribute{Optional: true, Computed: true,
			Description:   desc + " It is stored as a 32 bit float, so it keeps about 7 significant digits." + link,
			PlanModifiers: []planmodifier.Float64{float64planmodifier.UseStateForUnknown()}}
	case kindStringList:
		return schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Description: desc + link,
			PlanModifiers: keepList}
	case kindCsvList:
		return schema.ListAttribute{
			Optional:      true,
			Computed:      true,
			ElementType:   types.StringType,
			Validators:    []validator.List{listvalidator.ValueStringsAre(noComma)},
			Description:   desc + " Entries must not contain a comma." + link,
			PlanModifiers: keepList,
		}
	case kindNameValueRows:
		if f.sensitive {
			desc += " Row values are treated as secrets and hidden from plan output."
		}
		return schema.ListNestedAttribute{
			Optional:      true,
			Computed:      true,
			Description:   desc + link,
			PlanModifiers: keepList,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name":  schema.StringAttribute{Required: true},
				"value": schema.StringAttribute{Required: true, Sensitive: f.sensitive},
			}},
		}
	}
	if f.options != nil {
		return schema.StringAttribute{
			Optional:   true,
			Computed:   true,
			Validators: []validator.String{stringvalidator.OneOf(append(slices.Clone(f.options), f.legacy...)...)},
			Description: desc + " Valid values: " + strings.Join(f.options, ", ") + legacyNote(f.legacy) +
				". Wizard default: " + f.dflt + " (omit to track the service value)." + link,
			PlanModifiers: keepString,
		}
	}
	return schema.StringAttribute{Optional: true, Computed: true, Description: desc + link, PlanModifiers: keepString}
}

// emptyStringList is the default for an override's paths and extensions. Without
// it, Terraform fills a null computed attribute from the element that used to
// be at that list index, so reordering overrides would mix their values.
var emptyStringList = types.ListValueMust(types.StringType, []attr.Value{})

func cdnOverridesAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   cdnOverridesDescription,
		PlanModifiers: keepList,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Rule name.",
			},
			"paths": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				Default:     listdefault.StaticValue(emptyStringList),
				ElementType: types.StringType,
				Description: "Request paths the rule applies to.",
			},
			"extensions": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				Default:     listdefault.StaticValue(emptyStringList),
				ElementType: types.StringType,
				Description: "File extensions the rule applies to.",
			},
			"origin_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "Origin the rule applies to.",
			},
			// a set, since the API returns rules in its own order
			"rules": schema.SetNestedAttribute{
				Required:    true,
				Description: "Settings overridden by this rule. The order is not significant.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"string_id": schema.StringAttribute{
						Required:    true,
						Description: "Wizard string id of the overridden setting, e.g. general.uncacheable.",
					},
					"value": schema.StringAttribute{
						Required:    true,
						Sensitive:   true,
						CustomType:  jsontypes.NormalizedType{},
						Description: "Value as JSON (use jsonencode), encoded like the setting itself.",
					},
				}},
			},
		}},
	}
}

var cdnNameValueType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":  types.StringType,
	"value": types.StringType,
}}

var cdnOverrideRuleType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"string_id": types.StringType,
	"value":     jsontypes.NormalizedType{},
}}

var cdnOverrideType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":        types.StringType,
	"paths":       types.ListType{ElemType: types.StringType},
	"extensions":  types.ListType{ElemType: types.StringType},
	"origin_name": types.StringType,
	"rules":       types.SetType{ElemType: cdnOverrideRuleType},
}}

func cdnSettingsObjectType() types.ObjectType {
	at := make(map[string]attr.Type, len(cdnSettingsTree)+1)
	for _, f := range cdnSettingsTree {
		at[f.name] = f.attrType()
	}
	at[cdnOverridesAttrName] = types.ListType{ElemType: cdnOverrideType}
	return types.ObjectType{AttrTypes: at}
}

func (f cdnSettingsField) attrType() attr.Type {
	if f.children != nil {
		at := make(map[string]attr.Type, len(f.children))
		for _, c := range f.children {
			at[c.name] = c.attrType()
		}
		return types.ObjectType{AttrTypes: at}
	}
	switch f.kind {
	case kindBool:
		return types.BoolType
	case kindInt:
		return types.Int64Type
	case kindFloat:
		return types.Float64Type
	case kindStringList, kindCsvList:
		return types.ListType{ElemType: types.StringType}
	case kindNameValueRows:
		return types.ListType{ElemType: cdnNameValueType}
	}
	return types.StringType
}

// camelToSnake renders a lowerCamelCase wizard string id segment as an HCL name,
// keeping acronym runs together (cacheableTTLOverride -> cacheable_ttl_override).
func camelToSnake(s string) string {
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		if unicode.IsUpper(r) {
			prevLower := i > 0 && !unicode.IsUpper(rs[i-1])
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if i > 0 && (prevLower || nextLower) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
