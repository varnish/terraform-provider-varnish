// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

var (
	_ resource.Resource                   = (*cdnServiceResource)(nil)
	_ resource.ResourceWithConfigure      = (*cdnServiceResource)(nil)
	_ resource.ResourceWithImportState    = (*cdnServiceResource)(nil)
	_ resource.ResourceWithValidateConfig = (*cdnServiceResource)(nil)
	_ resource.ResourceWithIdentity       = (*cdnServiceResource)(nil)
	_ list.ListResourceWithConfigure      = (*cdnServiceResource)(nil)
)

type cdnServiceResource struct {
	client *client.Client
}

// NewCDNServiceResource is the factory for varnish_cdn_service.
func NewCDNServiceResource() resource.Resource { return &cdnServiceResource{} }

// NewCDNServiceListResource is the factory for the varnish_cdn_service list resource.
func NewCDNServiceListResource() list.ListResource { return &cdnServiceResource{} }

type cdnServiceModel struct {
	ID                     types.String     `tfsdk:"id"`
	Name                   types.String     `tfsdk:"name"`
	WizardAnswerTemplateID types.Int64      `tfsdk:"wizard_answer_template_id"`
	Deployed               types.Bool       `tfsdk:"deployed"`
	OriginSecret           types.String     `tfsdk:"origin_secret"`
	Status                 types.String     `tfsdk:"status"`
	CreatedAt              types.String     `tfsdk:"created_at"`
	UpdatedAt              types.String     `tfsdk:"updated_at"`
	Settings               types.Object     `tfsdk:"settings"`
	Locations              types.Set        `tfsdk:"locations"`
	LocationState          types.String     `tfsdk:"location_state"`
	Origins                []cdnOriginModel `tfsdk:"origin"`
	Domains                []cdnDomainModel `tfsdk:"domain"`

	HMACKeyWO          types.String `tfsdk:"edge_auth_hmac_key_wo"`
	HMACKeyWOVersion   types.Int64  `tfsdk:"edge_auth_hmac_key_wo_version"`
	CatKeysetWO        types.String `tfsdk:"edge_auth_cat_keyset_wo"`
	CatKeysetWOVersion types.Int64  `tfsdk:"edge_auth_cat_keyset_wo_version"`
}

type cdnOriginModel struct {
	Name             types.String `tfsdk:"name"`
	Host             types.String `tfsdk:"host"`
	Port             types.Int64  `tfsdk:"port"`
	EnableTLS        types.Bool   `tfsdk:"enable_tls"`
	HostHeader       types.String `tfsdk:"host_header"`
	IsDefault        types.Bool   `tfsdk:"is_default"`
	AllowInsecureTLS types.Bool   `tfsdk:"allow_insecure_tls"`
	BackendType      types.String `tfsdk:"backend_type"`
	// a pointer: null when the origin has no s3 block
	S3 *cdnOriginS3Model `tfsdk:"s3"`
}

type cdnOriginS3Model struct {
	Bucket              types.String `tfsdk:"bucket"`
	Region              types.String `tfsdk:"region"`
	Provider            types.String `tfsdk:"provider"`
	AccessKeyID         types.String `tfsdk:"access_key_id"`
	SecretWO            types.String `tfsdk:"secret_access_key_wo"`
	SecretWOVersion     types.Int64  `tfsdk:"secret_access_key_wo_version"`
	IndexDocument       types.String `tfsdk:"index_document"`
	ErrorDocument       types.String `tfsdk:"error_document"`
	ErrorDocumentMaxAge types.Int64  `tfsdk:"error_document_max_age"`
}

type cdnDomainModel struct {
	FQDN       types.String `tfsdk:"fqdn"`
	Subdomain  types.String `tfsdk:"subdomain"`
	TLS        types.Bool   `tfsdk:"tls"`
	CertID     types.Int64  `tfsdk:"cert_id"`
	ID         types.String `tfsdk:"id"`
	Status     types.String `tfsdk:"status"`
	TXTRecord  types.String `tfsdk:"txt_record"`
	VerifiedAt types.String `tfsdk:"verified_at"`
	IsCDN      types.Bool   `tfsdk:"is_cdn"`
}

func (r *cdnServiceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cdn_service"
}

func (r *cdnServiceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A CDN service: a set of origins and domains deployed to the CDN.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Server-assigned service identifier.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Computed:      true,
				Description:   "Service name. Set from the first domain at creation. It can be renamed in the UI.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"wizard_answer_template_id": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				Description: "Wizard answer template id used at creation time. Defaults to the latest available template when omitted. " +
					"Available ids come from the varnish_cdn_wizard_templates data source (answerTemplates[].id). " +
					"Changing it recreates the service, except when state holds no value yet (services created before the " +
					"API recorded the template id report none): setting it then only adopts it into state.",
				PlanModifiers: []planmodifier.Int64{
					// first, so an omitted value is not unknown != state for RequiresReplaceIf
					int64planmodifier.UseStateForUnknown(),
					int64planmodifier.RequiresReplaceIf(cdnRequiresReplaceAnswerTemplate,
						cdnAnswerTemplateReplaceDesc, cdnAnswerTemplateReplaceDesc),
				},
			},
			cdnDeployedAttrName: schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the service is deployed. Services auto-deploy on create.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"origin_secret": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "Shared secret the CDN sends to origins.",
				PlanModifiers: keepString,
			},
			cdnStatusAttrName: schema.StringAttribute{
				Computed:    true,
				Description: "Service status (deployed/undeployed/unknown).",
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation timestamp (RFC3339).",
				PlanModifiers: keepString,
			},
			"updated_at": schema.StringAttribute{
				Computed:    true,
				Description: "Last update timestamp (RFC3339).",
			},
			cdnSettingsAttrName: cdnSettingsAttribute(),
			cdnLocationsAttrName: schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Names of the locations the service is served from, as listed by the varnish_cdn_locations data source. " +
					"Choose one region, or one or more countries. Names match case-insensitively. An empty set removes the restriction. " +
					"Omit it to keep the current choice. APIs without location support report an empty set and reject a non-empty one.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			cdnLocationStateAttrName: schema.StringAttribute{
				Computed: true,
				Description: "Whether the service is served from its chosen locations. settled: it is. " +
					"migrating: normal after changing locations, and becomes settled once the move completes. " +
					"blocked: a chosen location has no capacity, so the service stays where it was until you choose another location. " +
					"Null when the API has no location support.",
			},
			cdnHMACKeyAttrName: cdnWizardSecretAttribute(cdnHMACKeyAttrName, wireHMACKey,
				"Shared secret your application signs URLs with. After a change the previous key also stays valid, "+
					"so URLs signed with it keep working.", "security#hmac-tokens"),
			cdnHMACKeyAttrName + cdnWOVersionSuffix: cdnWOVersionAttribute(cdnHMACKeyAttrName),
			cdnCatKeysetAttrName: cdnWizardSecretAttribute(cdnCatKeysetAttrName, wireCatKeyset,
				"COSE key set that verifies Common Access Tokens, base64url encoded.", "security#common-access-tokens"),
			cdnCatKeysetAttrName + cdnWOVersionSuffix: cdnWOVersionAttribute(cdnCatKeysetAttrName),
		},
		Blocks: map[string]schema.Block{
			"origin": schema.ListNestedBlock{
				Description: "Origin servers for the service. Exactly one should be marked is_default.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "Origin name.",
						},
						"host": schema.StringAttribute{
							Required:    true,
							Description: "Origin hostname or IP.",
						},
						"port": schema.Int64Attribute{
							Optional:    true,
							Description: "Origin port (e.g. 80 or 443). Required for http origins, not allowed for s3 origins.",
						},
						"enable_tls": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Connect to the origin over TLS.",
						},
						"host_header": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString(""),
							Description: "Host header to send to the origin.",
						},
						"is_default": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Whether this is the default origin.",
						},
						"allow_insecure_tls": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Skip origin TLS certificate verification.",
						},
						"backend_type": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     stringdefault.StaticString(client.OriginBackendHTTP),
							Validators:  []validator.String{stringvalidator.OneOf(client.OriginBackendHTTP, client.OriginBackendS3)},
							Description: "Origin type: http, or s3 for an S3 bucket configured in the s3 block.",
						},
					},
					Blocks: map[string]schema.Block{
						cdnOriginS3AttrName: cdnOriginS3Block(),
					},
				},
			},
			cdnDomainAttrName: schema.ListNestedBlock{
				Description: "Domains served by this service.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"fqdn": schema.StringAttribute{
							Required:    true,
							Description: "Fully-qualified domain name. Wildcards (e.g. \"*.example.com\") are supported.",
						},
						"subdomain": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  stringdefault.StaticString(""),
							Description: "Required when fqdn is an apex domain such as example.com, and not allowed otherwise. " +
								"The service is served on subdomain.fqdn, e.g. www.example.com, and the apex redirects to it. " +
								"Accounts without apex redirect support reject it. There, set fqdn to the host name to serve instead.",
						},
						"tls": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Whether TLS is enabled for the domain.",
						},
						"cert_id": schema.Int64Attribute{
							Optional: true,
							Computed: true,
							Description: "Certificate id attached to the domain. Leave unset to use the CDN's automatic (ACME) certificate. " +
								"Removing cert_id from an existing domain does not detach the certificate, it keeps the one already attached. " +
								"Set cert_id to another certificate instead.",
						},
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "Server-assigned domain identifier.",
						},
						"status": schema.StringAttribute{
							Computed:    true,
							Description: "Domain verification status.",
						},
						"txt_record": schema.StringAttribute{
							Computed:    true,
							Description: "TXT record value for domain verification.",
						},
						"verified_at": schema.StringAttribute{
							Computed:    true,
							Description: "Verification timestamp (RFC3339).",
						},
						"is_cdn": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether this is the generated CDN domain.",
						},
					},
				},
			},
		},
	}
}

// Copies of the API's S3 origin rules.
const cdnS3ErrorDocumentMaxAgeMax = 999999999

var (
	cdnS3IndexDocument = stringvalidator.RegexMatches(regexp.MustCompile(`^[A-Za-z0-9_~-][A-Za-z0-9._~-]*$`),
		"must be a plain file name, without a slash or a query and not starting with a dot")
	cdnS3ErrorDocument = stringvalidator.RegexMatches(regexp.MustCompile(`^(/[A-Za-z0-9_~-][A-Za-z0-9._~-]*)+$`),
		"must be an absolute path to a file, without a query and not ending in a slash")
	cdnS3NoCommaOrControl   = stringvalidator.RegexMatches(cdnS3NoCommaOrControlRe, cdnS3NoCommaOrControlMsg)
	cdnS3NoCommaOrControlRe = regexp.MustCompile(`^[^\x00-\x1f\x7f,]*$`)
)

const cdnS3NoCommaOrControlMsg = "must not contain commas or control characters"

// cdnSecretNoCommaOrControl is cdnS3NoCommaOrControl without the value in its error.
type cdnSecretNoCommaOrControl struct{}

func (cdnSecretNoCommaOrControl) Description(context.Context) string { return cdnS3NoCommaOrControlMsg }

func (cdnSecretNoCommaOrControl) MarkdownDescription(context.Context) string {
	return cdnS3NoCommaOrControlMsg
}

func (cdnSecretNoCommaOrControl) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || cdnS3NoCommaOrControlRe.MatchString(req.ConfigValue.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid Attribute Value",
		fmt.Sprintf("Attribute %s %s.", req.Path, cdnS3NoCommaOrControlMsg))
}

const (
	cdnWOVersionSuffix   = "_version"
	cdnS3SecretAttrName  = "secret_access_key_wo"
	cdnHMACKeyAttrName   = "edge_auth_hmac_key_wo"
	cdnCatKeysetAttrName = "edge_auth_cat_keyset_wo"

	cdnWriteOnlyNote = "Write-only: not stored in state, needs Terraform 1.11+ or OpenTofu 1.11+. The API never returns it."
)

func cdnWizardSecretAttribute(name, wire, about, docs string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:   true,
		Sensitive:  true,
		WriteOnly:  true,
		Validators: []validator.String{stringvalidator.LengthAtLeast(1), cdnRequiresWOVersion(name)},
		Description: about + " Wizard string id: " + wire + ". Applies to the whole service. " + cdnWriteOnlyNote +
			" Requires " + name + cdnWOVersionSuffix + ". It is sent on create, and when " + name + cdnWOVersionSuffix + " changes." +
			" See " + cdnDocsHost + cdnDocsPath + docs,
	}
}

// cdnRequiresWOVersion requires the sibling version, without which the secret is never sent after create.
func cdnRequiresWOVersion(secret string) validator.String {
	return stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName(secret + cdnWOVersionSuffix))
}

func cdnWOVersionAttribute(secret string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Optional:    true,
		Description: "Change it to send a new " + secret + " value.",
	}
}

func cdnOriginS3Block() schema.SingleNestedBlock {
	return schema.SingleNestedBlock{
		Description: "S3 bucket of an s3 origin. Required when backend_type is s3, not allowed otherwise. " +
			"The origin's host must be the bucket's virtual-hosted endpoint, starting with \"<bucket>.\", enable_tls must be true, " +
			"and port, host_header and allow_insecure_tls must be unset.",
		Attributes: map[string]schema.Attribute{
			"bucket": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1), cdnS3NoCommaOrControl},
				Description: "Bucket name, in lower case. Required when the s3 block is set.",
			},
			"region": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1), cdnS3NoCommaOrControl},
				Description: "Bucket region, e.g. eu-north-1. Required when the s3 block is set.",
			},
			"provider": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(client.S3ProviderAWS),
				Validators:  []validator.String{stringvalidator.OneOf(client.S3ProviderAWS, client.S3ProviderGCP, client.S3ProviderCustom)},
				Description: "aws, gcp, or custom for another S3-compatible service that uses AWS SigV4 signing.",
			},
			"access_key_id": schema.StringAttribute{
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), cdnS3NoCommaOrControl},
				Description: "Access key id of a private bucket. Set it together with secret_access_key_wo. " +
					"The API cannot clear credentials: removing both from the configuration keeps the stored key pair.",
			},
			cdnS3SecretAttrName: schema.StringAttribute{
				Optional:   true,
				Sensitive:  true,
				WriteOnly:  true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), cdnSecretNoCommaOrControl{}, cdnRequiresWOVersion(cdnS3SecretAttrName)},
				Description: "Secret access key. " + cdnWriteOnlyNote + " Requires secret_access_key_wo_version. " +
					"It is sent when the origin is new, when access_key_id changes " +
					"or when secret_access_key_wo_version changes. Removing it from the configuration keeps the stored key.",
			},
			cdnS3SecretAttrName + cdnWOVersionSuffix: cdnWOVersionAttribute(cdnS3SecretAttrName),
			"index_document": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{cdnS3IndexDocument},
				Description: "File name served for a directory request, e.g. index.html.",
			},
			"error_document": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{cdnS3ErrorDocument},
				Description: "Absolute path of the page served on errors, e.g. /404.html.",
			},
			"error_document_max_age": schema.Int64Attribute{
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(0, cdnS3ErrorDocumentMaxAgeMax)},
				Description: "Max age in seconds of the error document response. Requires error_document.",
			},
		},
	}
}

const cdnAnswerTemplateReplaceDesc = "Requires replace unless the prior state has no answer template id (post-import adoption)."

// cdnRequiresReplaceAnswerTemplate forces replacement when the answer template
// changes, unless state has none. Imported services may lack it.
func cdnRequiresReplaceAnswerTemplate(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !req.StateValue.IsNull()
}

func (r *cdnServiceResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = idIdentitySchema()
}

func (r *cdnServiceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// ValidateConfig checks that exactly one origin is the default, as the API requires.
func (r *cdnServiceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	r.validateDomains(ctx, req, resp)
	cdnValidateOverrides(ctx, req.Config, &resp.Diagnostics)
	cdnValidateLocations(ctx, req.Config, &resp.Diagnostics)

	origins, ok := cdnOriginList(ctx, req.Config, &resp.Diagnostics)
	if !ok {
		return // origin not yet known; let apply-time validation handle it
	}
	defaults := 0
	for _, o := range origins {
		if o.IsDefault.IsUnknown() {
			return // value not yet known; let apply-time validation handle it
		}
		if o.IsDefault.ValueBool() {
			defaults++
		}
	}
	if len(origins) > 0 && defaults != 1 {
		resp.Diagnostics.AddAttributeError(
			path.Root("origin"),
			"Exactly one default origin required",
			fmt.Sprintf("a service must have exactly one origin with is_default = true; found %d", defaults),
		)
	}

	for i, o := range origins {
		for _, problem := range cdnCheckOrigin(o) {
			resp.Diagnostics.AddAttributeError(path.Root("origin").AtListIndex(i), "Invalid origin", problem)
		}
	}
}

// cdnCheckOrigin applies the API's port and S3 rules to the known values of an origin.
func cdnCheckOrigin(o cdnOriginModel) []string {
	if o.BackendType.IsUnknown() {
		return nil
	}

	var problems []string
	if o.BackendType.ValueString() != client.OriginBackendS3 {
		if o.Port.IsNull() {
			problems = append(problems, "port is required for an http origin.")
		}
		if o.S3 != nil {
			problems = append(problems, `an s3 block requires backend_type = "s3".`)
		}
		return problems
	}

	if o.S3 == nil {
		problems = append(problems, `backend_type = "s3" requires an s3 block.`)
	}
	if !o.Port.IsNull() && !o.Port.IsUnknown() {
		problems = append(problems, "an s3 origin must not set port.")
	}
	if !o.EnableTLS.IsUnknown() && !o.EnableTLS.ValueBool() {
		problems = append(problems, "an s3 origin requires enable_tls = true.")
	}
	if host, ok := knownString(o.HostHeader); ok && host != "" {
		problems = append(problems, "an s3 origin must not set host_header.")
	}
	if !o.AllowInsecureTLS.IsUnknown() && o.AllowInsecureTLS.ValueBool() {
		problems = append(problems, "an s3 origin must not set allow_insecure_tls.")
	}
	if o.S3 == nil {
		return problems
	}
	if o.S3.Bucket.IsNull() {
		problems = append(problems, "s3 bucket is required.")
	}
	if o.S3.Region.IsNull() {
		problems = append(problems, "s3 region is required.")
	}

	host, hostOK := knownString(o.Host)
	bucket, bucketOK := knownString(o.S3.Bucket)
	if hostOK && bucketOK && !o.S3.Bucket.IsNull() {
		// the API lower-cases both, which would show as a change after apply
		if host != strings.ToLower(host) || bucket != strings.ToLower(bucket) {
			problems = append(problems, "host and s3 bucket must be in lower case.")
		}
		if !strings.HasPrefix(host, bucket+".") {
			problems = append(problems, fmt.Sprintf("host %q must be the bucket's virtual-hosted endpoint, starting with %q.", host, bucket+"."))
		}
	}
	if !o.S3.SecretWO.IsNull() && o.S3.AccessKeyID.IsNull() {
		problems = append(problems, "s3 secret_access_key_wo requires access_key_id.")
	}
	if !o.S3.ErrorDocumentMaxAge.IsNull() && o.S3.ErrorDocument.IsNull() {
		problems = append(problems, "s3 error_document_max_age requires error_document.")
	}
	return problems
}

// checkSupport fails before any write when the API lacks S3 origins or
// locations the plan uses. S3 support needs an existing service, so create
// (id 0) checks the stored origins after the fact instead.
func (r *cdnServiceResource) checkSupport(ctx context.Context, id int, origins []client.ServiceOrigin, locations []string) diag.Diagnostics {
	var diags diag.Diagnostics

	if id > 0 && cdnHasS3Origin(origins) {
		supported, err := r.client.S3Support(ctx, id)
		if err != nil {
			diags.AddError("Failed to check S3 origin support", err.Error())
			return diags
		}
		if !supported {
			diags.AddError("S3 origins not supported", "the API does not support S3 origins: remove the s3 origins from the configuration.")
			return diags
		}
	}

	if len(locations) > 0 {
		if _, err := r.client.ListLocations(ctx); err != nil {
			if client.IsNotFound(err) {
				err = errLocationsUnsupported
			}
			diags.AddError(locationsSummary(err, "Failed to check location support"), err.Error())
		}
	}
	return diags
}

func (r *cdnServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config cdnServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if len(plan.Domains) == 0 {
		resp.Diagnostics.AddError("Invalid service", "at least one domain is required")
		return
	}
	if len(plan.Origins) == 0 {
		resp.Diagnostics.AddError("Invalid service", "at least one origin is required")
		return
	}

	// use the configured answer template, or the latest
	templateID := int(plan.WizardAnswerTemplateID.ValueInt64())
	if plan.WizardAnswerTemplateID.IsNull() || plan.WizardAnswerTemplateID.IsUnknown() {
		latest, err := r.client.LatestAnswerTemplateID(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to resolve wizard answer template", err.Error())
			return
		}
		templateID = latest
	}
	plan.WizardAnswerTemplateID = types.Int64Value(int64(templateID))

	locations, ldiags := tfSetToStrings(ctx, plan.Locations)
	resp.Diagnostics.Append(ldiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	allOrigins := cdnOriginsToAPI(plan.Origins)
	cdnSetS3Secrets(allOrigins, cdnS3SecretsToSend(config.Origins, nil))
	resp.Diagnostics.Append(r.checkSupport(ctx, 0, allOrigins, locations)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wizard := client.ServiceWizard{
		WizardAnswerTemplateID: templateID,
		Domains:                cdnDomainsToAPI(plan.Domains),
		// create takes one origin, the rest are set after
		Origins:   []client.ServiceOrigin{allOrigins[cdnDefaultOriginIndex(allOrigins)]},
		Locations: locations,
	}

	svc, err := r.client.CreateService(ctx, wizard)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create service", err.Error())
		return
	}

	// Terraform drops the resource when Create fails, so delete the service if a
	// later step fails. Otherwise it is orphaned and the domain stays taken.
	rollback := func() {
		if delErr := r.client.DeleteService(ctx, svc.ID); delErr != nil && !client.IsNotFound(delErr) {
			resp.Diagnostics.AddWarning("Rollback failed",
				fmt.Sprintf("could not delete partially-created service %d after a failed create; "+
					"delete it manually to avoid a duplicate-domain conflict: %v", svc.ID, delErr))
		}
	}
	fail := func(summary string, cause error) {
		resp.Diagnostics.AddError(summary, cause.Error())
		rollback()
	}

	if len(allOrigins) > 1 {
		if err := r.client.SetOrigins(ctx, svc.ID, allOrigins); err != nil {
			fail("Failed to set service origins", err)
			return
		}
	}

	settings, sdiags := r.applySettings(ctx, svc.ID, config.Settings, cdnWizardSecretsToSend(config, nil))
	resp.Diagnostics.Append(sdiags...)
	if sdiags.HasError() {
		rollback()
		return
	}

	// the service deploys on create, so undeploy when deployed = false
	if !plan.Deployed.IsNull() && !plan.Deployed.IsUnknown() && !plan.Deployed.ValueBool() {
		if err := r.client.Undeploy(ctx, svc.ID); err != nil {
			fail("Failed to undeploy service", err)
			return
		}
	}

	// an API without location support ignores them in the create payload
	locs, locErr := r.getLocations(ctx, svc.ID)
	if locErr == nil && locs == nil && len(locations) > 0 {
		locErr = errLocationsUnsupported
	}
	locationsSet := !plan.Locations.IsNull() && !plan.Locations.IsUnknown()
	if locErr != nil && locationsSet {
		fail(locationsSummary(locErr, locationsReadFailed), locErr)
		return
	}

	full, err := r.client.GetService(ctx, svc.ID)
	if err != nil {
		fail("Failed to read created service", err)
		return
	}
	if err := cdnCheckS3Origins(allOrigins, full.Origins); err != nil {
		fail("S3 origins not supported", err)
		return
	}

	state, diags := cdnServiceAPIToModel(full, plan)
	resp.Diagnostics.Append(diags...)
	settingsObj, sdiags := cdnSettingsFromAPI(ctx, settings)
	resp.Diagnostics.Append(sdiags...)
	state.Settings = settingsObj
	if locErr != nil {
		resp.Diagnostics.AddWarning(locationsReadFailed, fmt.Sprintf("service %d: %v.", svc.ID, locErr))
		state.Locations, state.LocationState = types.SetNull(types.StringType), types.StringNull()
	} else {
		var d diag.Diagnostics
		state.Locations, state.LocationState, d = cdnLocationsFromAPI(ctx, plan.Locations, locs)
		resp.Diagnostics.Append(d...)
	}
	if resp.Diagnostics.HasError() {
		rollback()
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setIDIdentity(ctx, resp.Identity, state.ID)...)
}

func (r *cdnServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state cdnServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service ID", err.Error())
		return
	}
	resp.Diagnostics.Append(setIDIdentity(ctx, resp.Identity, state.ID)...)

	newState, diags := r.read(ctx, id, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if newState == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, *newState)...)
}

// read returns the service with its settings, or nil when it is gone.
func (r *cdnServiceResource) read(ctx context.Context, id int, prior cdnServiceModel) (*cdnServiceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	svc, err := r.client.GetService(ctx, id)
	if err != nil {
		if !client.IsNotFound(err) {
			diags.AddError("Failed to read service", err.Error())
		}
		return nil, diags
	}

	m, d := cdnServiceAPIToModel(svc, prior)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	// always read settings so an import gets the full configuration
	imported := prior.Settings.IsNull()
	diags.Append(r.refreshSettings(ctx, id, &m, imported)...)
	diags.Append(r.refreshLocations(ctx, id, &m)...)
	if diags.HasError() {
		return nil, diags
	}
	return &m, diags
}

// refreshSettings reads the wizard settings into state. A failure is an error on
// import. On refresh it is a warning and prior settings are kept, since destroy
// refreshes first and would otherwise be blocked.
func (r *cdnServiceResource) refreshSettings(ctx context.Context, id int, state *cdnServiceModel, fatal bool) diag.Diagnostics {
	var diags diag.Diagnostics

	report := func(summary, detail string) {
		if fatal {
			diags.AddError(summary, detail+" The service's wizard settings could not be imported.")
			return
		}
		diags.AddWarning(summary, detail+" Keeping the wizard settings recorded in state. "+
			"Run terraform destroy -refresh=false if you need to remove the resource without reading them.")
	}

	settings, err := r.client.GetWizardSettings(ctx, id)
	if err != nil {
		report("Failed to read wizard settings", fmt.Sprintf("service %d: %v.", id, err))
		return diags
	}

	settingsObj, sdiags := cdnSettingsFromAPI(ctx, settings)
	if sdiags.HasError() {
		diags.Append(sdiags.Warnings()...)
		for _, e := range sdiags.Errors() {
			report(e.Summary(), e.Detail())
		}
		return diags
	}

	diags.Append(sdiags...)
	state.Settings = settingsObj
	return diags
}

func (r *cdnServiceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config cdnServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service ID", err.Error())
		return
	}

	s3Secrets := cdnS3SecretsToSend(config.Origins, state.Origins)
	originsChanged := cdnOriginsChanged(state.Origins, plan.Origins) || len(s3Secrets) > 0
	if originsChanged {
		resp.Diagnostics.Append(r.checkSupport(ctx, id, cdnOriginsToAPI(plan.Origins), nil)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	// locations first, so a deploy below does not serve from everywhere first
	located := plan
	resp.Diagnostics.Append(r.applyLocations(ctx, id, plan, state, &located)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if originsChanged {
		origins := cdnOriginsToAPI(plan.Origins)
		cdnSetS3Secrets(origins, s3Secrets)
		if err := r.client.SetOrigins(ctx, id, origins); err != nil {
			resp.Diagnostics.AddError("Failed to update origins", err.Error())
			return
		}
	}

	plan2 := cdnDiffDomains(state.Domains, plan.Domains)
	for _, d := range plan2.toAdd {
		if _, err := r.client.AddDomains(ctx, id, []client.Domain{cdnDomainToAPI(d, 0)}); err != nil {
			resp.Diagnostics.AddError("Failed to add domain", err.Error())
			return
		}
	}
	for _, upd := range plan2.toUpdate {
		d := cdnDomainToAPI(upd.plan, upd.id)
		if _, err := r.client.UpdateDomain(ctx, id, d); err != nil {
			resp.Diagnostics.AddError("Failed to update domain", err.Error())
			return
		}
	}
	for _, did := range plan2.toDelete {
		if err := r.client.DeleteDomain(ctx, id, did); err != nil && !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Failed to delete domain", err.Error())
			return
		}
	}

	if !plan.Deployed.IsUnknown() && !plan.Deployed.IsNull() {
		want := plan.Deployed.ValueBool()
		have := state.Deployed.ValueBool()
		if want != have {
			if want {
				err = r.client.Deploy(ctx, id)
			} else {
				err = r.client.Undeploy(ctx, id)
			}
			if err != nil {
				resp.Diagnostics.AddError("Failed to change deploy state", err.Error())
				return
			}
		}
	}

	// plan.Settings holds state values for unset leaves, so apply only what config sets
	var settings *client.CDNWizardSettings
	secrets := cdnWizardSecretsToSend(config, &state)
	if !plan.Settings.Equal(state.Settings) || len(secrets) > 0 {
		var sdiags diag.Diagnostics
		settings, sdiags = r.applySettings(ctx, id, config.Settings, secrets)
		resp.Diagnostics.Append(sdiags...)
		if sdiags.HasError() {
			return
		}
	}

	svc, err := r.client.GetService(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read updated service", err.Error())
		return
	}
	if originsChanged {
		if err := cdnCheckS3Origins(cdnOriginsToAPI(plan.Origins), svc.Origins); err != nil {
			resp.Diagnostics.AddError("S3 origins not supported", err.Error()+
				". The API has stored them as http origins: remove the s3 origins from the configuration.")
			return
		}
	}

	newState, diags := cdnServiceAPIToModel(svc, plan)
	resp.Diagnostics.Append(diags...)
	newState.Locations, newState.LocationState = located.Locations, located.LocationState
	if resp.Diagnostics.HasError() {
		return
	}
	cdnKeepPlanned(config, plan, &newState)
	if settings != nil {
		settingsObj, sdiags := cdnSettingsFromAPI(ctx, settings)
		resp.Diagnostics.Append(sdiags...)
		if !sdiags.HasError() {
			newState.Settings = settingsObj
			kept := cdnSettingsKeepPlanned(ctx, config.Settings, plan.Settings, settingsObj, &resp.Diagnostics)
			if obj, ok := kept.(types.Object); ok {
				newState.Settings = obj
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
	resp.Diagnostics.Append(setIDIdentity(ctx, resp.Identity, newState.ID)...)
}

func (r *cdnServiceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state cdnServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service ID", err.Error())
		return
	}

	if err := r.client.DeleteService(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete service", err.Error())
	}
}

func (r *cdnServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID(ctx, req, resp)
}

func (r *cdnServiceResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		Description: "Lists the CDN services, including their wizard settings when the resource is included.",
	}
}

func (r *cdnServiceResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	svcs, err := r.client.ListServices(ctx)
	if err != nil {
		listError(stream, "Failed to list services", err.Error())
		return
	}

	stream.Results = listResults(ctx, req, svcs, func(svc client.Service, result *list.ListResult) bool {
		result.DisplayName = svc.Name
		result.Diagnostics.Append(setIDIdentity(ctx, result.Identity, types.StringValue(strconv.Itoa(svc.ID)))...)
		if !req.IncludeResource || result.Diagnostics.HasError() {
			return true
		}

		prior := cdnServiceModel{Settings: types.ObjectNull(cdnSettingsObjectType().AttrTypes)}
		m, diags := r.read(ctx, svc.ID, prior)
		result.Diagnostics.Append(diags...)
		if result.Diagnostics.HasError() {
			return true
		}
		if m == nil {
			return false
		}
		result.Diagnostics.Append(result.Resource.Set(ctx, *m)...)
		return true
	})
}

// cdnServiceAPIToModel maps a Service into the model, keeping the prior order of
// origins and domains. Settings are copied from prior.
func cdnServiceAPIToModel(svc *client.Service, prior cdnServiceModel) (cdnServiceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	m := cdnServiceModel{
		ID:                     types.StringValue(strconv.Itoa(svc.ID)),
		Name:                   types.StringValue(svc.Name),
		WizardAnswerTemplateID: cdnAnswerTemplateID(svc, prior.WizardAnswerTemplateID),
		Deployed:               types.BoolValue(svc.Status == client.ServiceStatusDeployed),
		OriginSecret:           types.StringValue(svc.OriginSecret),
		Status:                 types.StringValue(svc.Status.String()),
		CreatedAt:              types.StringValue(timeToRFC3339(svc.CreatedAt)),
		UpdatedAt:              types.StringValue(timeToRFC3339(svc.UpdatedAt)),
		Settings:               prior.Settings,
		Locations:              prior.Locations,
		LocationState:          prior.LocationState,
		Origins:                cdnOrderedOrigins(prior.Origins, svc.Origins),
		Domains:                cdnOrderedDomains(prior.Domains, svc.Domains),
		HMACKeyWO:              types.StringNull(),
		HMACKeyWOVersion:       prior.HMACKeyWOVersion,
		CatKeysetWO:            types.StringNull(),
		CatKeysetWOVersion:     prior.CatKeysetWOVersion,
	}
	return m, diags
}

// cdnAnswerTemplateID returns the service's answer template, or the prior value
// for old services where the API has none.
func cdnAnswerTemplateID(svc *client.Service, prior types.Int64) types.Int64 {
	if svc.WizardAnswerTemplateID != 0 {
		return types.Int64Value(int64(svc.WizardAnswerTemplateID))
	}
	return prior
}

// applySettings merges the configured settings and secrets onto the current
// document and writes it. Nothing is written when unchanged, to avoid a redeploy.
func (r *cdnServiceResource) applySettings(ctx context.Context, id int, configured types.Object, secrets map[string]any) (*client.CDNWizardSettings, diag.Diagnostics) {
	var diags diag.Diagnostics

	live, err := r.client.GetWizardSettings(ctx, id)
	if err != nil {
		diags.AddError("Failed to read wizard settings", fmt.Sprintf("service %d: %v", id, err))
		return nil, diags
	}

	overlay, d := cdnSettingsOverlay(ctx, configured)
	diags.Append(d...)
	maps.Copy(overlay.settings, secrets)
	if diags.HasError() {
		return nil, diags
	}

	var missing []string
	wizardSecrets := cdnWizardSecrets(cdnServiceModel{})
	for k := range overlay.settings {
		if _, ok := live.Settings[k]; !ok {
			if s, isSecret := wizardSecrets[k]; isSecret {
				k = s.attr
			}
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		diags.AddError("Setting not in wizard version",
			fmt.Sprintf("service %d: its wizard version does not have %s. Upgrade the service's wizard version, "+
				"or remove these settings from the configuration.", id, strings.Join(missing, ", ")))
		return nil, diags
	}

	merged := cdnMergeSettings(*live, overlay)
	if jsonEqual(*live, merged) {
		return live, diags
	}
	if err := r.client.PutWizardSettings(ctx, id, &merged); err != nil {
		diags.AddError("Failed to apply wizard settings", fmt.Sprintf("service %d: %v", id, err))
		return nil, diags
	}

	// the write returns the service, so re-read the settings
	out, err := r.client.GetWizardSettings(ctx, id)
	if err != nil {
		diags.AddError("Failed to read wizard settings", fmt.Sprintf("service %d: %v", id, err))
		return nil, diags
	}
	return out, diags
}
