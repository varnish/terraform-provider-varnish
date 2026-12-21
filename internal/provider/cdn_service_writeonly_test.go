// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

// State written by 0.2.0 has no backend_type and no locations. A refresh
// against an API without location support must give a plan with no changes.
func TestLegacyStateRefreshesAndPlansClean(t *testing.T) {
	ctx := context.Background()
	r := &cdnServiceResource{client: apiClient(t, map[string]string{
		servicesPath + "/7":                 mustJSON(t, testService()),
		servicesPath + "/7/wizard/settings": wizardDefaultSettings,
	})}

	legacy := serviceState(settingsWith(t, nil))
	legacy.Origins[0].BackendType = types.StringNull()
	legacy.Locations = types.SetNull(types.StringType)

	refreshed, diags := r.read(ctx, 7, legacy)
	if diags.HasError() || refreshed == nil {
		t.Fatalf("read: %v", diags)
	}
	if refreshed.Origins[0].BackendType.ValueString() != client.OriginBackendHTTP {
		t.Errorf("backend_type = %v, want http", refreshed.Origins[0].BackendType)
	}

	config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))
	config.Origins[0].BackendType = types.StringNull()

	got := planService(t, *refreshed, *refreshed, config)
	if !planOf(t, r, got).Raw.Equal(planOf(t, r, *refreshed).Raw) {
		t.Errorf("plan differs from the refreshed state:\nplan:  %+v\nstate: %+v", got, *refreshed)
	}
}

// writeOnlyServer acts like the API for write-only values: it stores what is
// written and reads the S3 secret and the wizard secret back as "". With noS3
// it stores origins like an API without S3 support.
type writeOnlyServer struct {
	svc       client.Service
	settings  *client.CDNWizardSettings
	noS3      bool
	sentS3    string
	sentHMAC  any
	originPut int
	deletes   int
}

func (s *writeOnlyServer) client(t *testing.T) *client.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == servicesPath && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(mustJSON(t, client.Service{ID: 7})))
		case r.URL.Path == servicesPath+"/7" && r.Method == http.MethodDelete:
			s.deletes++
		case r.URL.Path == servicesPath+"/7" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(mustJSON(t, s.svc)))
		case r.URL.Path == servicesPath+"/7/origins" && r.Method == http.MethodPut:
			s.originPut++
			var in []client.ServiceOrigin
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Errorf("decode origins: %v", err)
			}
			for i := range in {
				if in[i].S3 != nil {
					s.sentS3 = in[i].S3.SecretAccessKey
					in[i].S3.SecretAccessKey = ""
				}
				if s.noS3 {
					in[i].BackendType, in[i].S3 = "", nil
				}
			}
			s.svc.Origins = in
		case r.URL.Path == servicesPath+"/7/wizard/settings" && r.Method == http.MethodPut:
			if err := json.NewDecoder(r.Body).Decode(s.settings); err != nil {
				t.Errorf("decode settings: %v", err)
			}
			s.sentHMAC = s.settings.Settings[wireHMACKey]
			s.settings.Settings[wireHMACKey] = ""
		case r.URL.Path == servicesPath+"/7/wizard/settings":
			_, _ = w.Write([]byte(mustJSON(t, s.settings)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return client.New(client.Config{Endpoint: srv.URL, AccessToken: "t"})
}

// An update sends configured secrets and keeps them in state, though the API
// reads them back as "".
func TestUpdate_KeepsWriteOnlySecrets(t *testing.T) {
	ctx := context.Background()

	state := serviceState(settingsWith(t, nil))
	state.Origins = append(state.Origins, s3Origin("old"))

	plan := state
	plan.Origins = []cdnOriginModel{state.Origins[0], s3Origin("new")}
	plan.Settings = settingsWith(t, map[string]any{wireHMACKey: "k1"})
	config := serviceConfigOf(hclSettings(t, wireHMACKey, types.StringValue("k1")))
	config.Origins = plan.Origins

	api := &writeOnlyServer{svc: testService(), settings: defaultSettings(t)}
	api.svc.Origins = cdnOriginsToAPI(state.Origins)
	// the API always sends backendType, which is how S3 support is detected
	api.svc.Origins[0].BackendType = client.OriginBackendHTTP
	api.svc.Origins[1].S3.SecretAccessKey = ""
	r := &cdnServiceResource{client: api.client(t)}

	resp := &resource.UpdateResponse{State: nullState(t, r), Identity: nullIdentity(t, r)}
	r.Update(ctx, resource.UpdateRequest{
		Plan:     planOf(t, r, plan),
		Config:   tfsdk.Config(planOf(t, r, config)),
		State:    tfsdk.State(planOf(t, r, state)),
		Identity: nullIdentity(t, r),
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("update: %v", resp.Diagnostics.Errors())
	}

	if api.originPut != 1 || api.sentS3 != "new" || api.sentHMAC != "k1" {
		t.Errorf("origin puts %d, sent s3 secret %q, sent hmac key %v; want 1, new, k1", api.originPut, api.sentS3, api.sentHMAC)
	}

	var got cdnServiceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state: %v", diags.Errors())
	}
	if got.Origins[1].S3 == nil || got.Origins[1].S3.SecretAccessKey.ValueString() != "new" {
		t.Errorf("s3 origin = %+v, want the planned secret", got.Origins[1].S3)
	}
	if !got.Settings.Equal(plan.Settings) {
		t.Error("state settings differ from the plan, Terraform would reject the apply")
	}

	// a refresh keeps both secrets
	refreshed, diags := r.read(ctx, 7, got)
	if diags.HasError() || refreshed == nil {
		t.Fatalf("read: %v", diags)
	}
	if refreshed.Origins[1].S3.SecretAccessKey.ValueString() != "new" || !refreshed.Settings.Equal(plan.Settings) {
		t.Error("a refresh lost a write-only value")
	}
}

// Terraform requires a Required attribute of a SingleNestedBlock even when the
// block is absent, so no attribute inside one may be Required.
func TestSingleNestedBlocksHaveNoRequired(t *testing.T) {
	resp := &resource.SchemaResponse{}
	(&cdnServiceResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)

	var walk func(name string, b schema.Block, single bool)
	walk = func(name string, b schema.Block, single bool) {
		var attrs map[string]schema.Attribute
		var blocks map[string]schema.Block
		switch v := b.(type) {
		case schema.SingleNestedBlock:
			attrs, blocks, single = v.Attributes, v.Blocks, true
		case schema.ListNestedBlock:
			attrs, blocks = v.NestedObject.Attributes, v.NestedObject.Blocks
		case schema.SetNestedBlock:
			attrs, blocks = v.NestedObject.Attributes, v.NestedObject.Blocks
		default:
			t.Fatalf("%s: unhandled block type %T", name, b)
		}
		for n, a := range attrs {
			if single && a.IsRequired() {
				t.Errorf("%s.%s is Required inside a single nested block", name, n)
			}
		}
		for n, c := range blocks {
			walk(name+"."+n, c, single)
		}
	}
	for n, b := range resp.Schema.Blocks {
		walk(n, b, false)
	}
}

// Optional S3 strings reject "", which the API treats as unset.
func TestOriginS3RejectsEmptyStrings(t *testing.T) {
	attrs := cdnOriginS3Block().Attributes
	for _, name := range []string{"access_key_id", "index_document", "error_document"} {
		resp := &validator.StringResponse{}
		for _, v := range attrs[name].(schema.StringAttribute).Validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue("")}, resp)
		}
		if !resp.Diagnostics.HasError() {
			t.Errorf("%s accepts an empty string", name)
		}
	}
}

// The S3 attribute validators copy the API's S3 origin rules.
func TestOriginS3Validators(t *testing.T) {
	ctx := context.Background()
	attrs := cdnOriginS3Block().Attributes

	strCases := []struct {
		attr, value string
		ok          bool
	}{
		{"index_document", "index.html", true},
		{"index_document", ".hidden", false},
		{"index_document", "dir/index.html", false},
		{"index_document", "index.html?x=1", false},
		{"error_document", "/errors/404.html", true},
		{"error_document", "404.html", false},
		{"error_document", "/errors/", false},
		{"error_document", "/", false},
		{"bucket", "assets", true},
		{"bucket", "", false},
		{"region", "eu-north-1\nx", false},
		{"access_key_id", "AK,ID", false},
		{"secret_access_key", "s3\x7fcret", false},
		{"secret_access_key", "", true},
	}
	for _, c := range strCases {
		resp := &validator.StringResponse{}
		for _, v := range attrs[c.attr].(schema.StringAttribute).Validators {
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(c.value)}, resp)
		}
		if resp.Diagnostics.HasError() == c.ok {
			t.Errorf("%s = %q: errors %v, want ok %v", c.attr, c.value, resp.Diagnostics.Errors(), c.ok)
		}
	}

	for age, ok := range map[int64]bool{0: true, cdnS3ErrorDocumentMaxAgeMax: true, -1: false, cdnS3ErrorDocumentMaxAgeMax + 1: false} {
		resp := &validator.Int64Response{}
		for _, v := range attrs["error_document_max_age"].(schema.Int64Attribute).Validators {
			v.ValidateInt64(ctx, validator.Int64Request{ConfigValue: types.Int64Value(age)}, resp)
		}
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("error_document_max_age = %d: errors %v, want ok %v", age, resp.Diagnostics.Errors(), ok)
		}
	}
}

// Dropping an S3 access key id warns that the stored credentials stay.
func TestModifyPlan_WarnsKeptS3Credentials(t *testing.T) {
	ctx := context.Background()
	r := &cdnServiceResource{}

	state := serviceState(settingsWith(t, nil))
	state.Origins = append(state.Origins, s3Origin("x"))

	unmanaged := s3Origin("")
	unmanaged.S3.AccessKeyID = types.StringNull()
	config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))
	config.Origins = []cdnOriginModel{state.Origins[0], unmanaged}
	plan := state
	plan.Origins = config.Origins

	for name, cfg := range map[string]cdnServiceModel{"dropped": config, "kept": state} {
		t.Run(name, func(t *testing.T) {
			req := resource.ModifyPlanRequest{
				State:  tfsdk.State(planOf(t, r, state)),
				Plan:   planOf(t, r, plan),
				Config: tfsdk.Config(planOf(t, r, cfg)),
			}
			resp := &resource.ModifyPlanResponse{Plan: req.Plan}
			r.ModifyPlan(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan: %v", resp.Diagnostics.Errors())
			}
			if got, want := len(resp.Diagnostics.Warnings()), map[string]int{"dropped": 1, "kept": 0}[name]; got != want {
				t.Errorf("warnings = %v, want %d", resp.Diagnostics.Warnings(), want)
			}
		})
	}
}

// Secrets equal to state are not re-sent, so a key rotated outside Terraform
// is not replaced by the old value from state on an unrelated change.
func TestUpdate_DoesNotResendUnchangedSecrets(t *testing.T) {
	ctx := context.Background()

	state := serviceState(settingsWith(t, map[string]any{wireHMACKey: "k1"}))
	state.Origins = append(state.Origins, s3Origin("x"))

	changed := s3Origin("x")
	changed.S3.IndexDocument = types.StringValue("home.html")
	plan := state
	plan.Origins = []cdnOriginModel{state.Origins[0], changed}
	plan.Settings = settingsWith(t, map[string]any{wireHMACKey: "k1", wireWafMode: "detect"})
	config := serviceConfigOf(plan.Settings)
	config.Origins = plan.Origins

	api := &writeOnlyServer{svc: testService(), settings: defaultSettings(t)}
	api.svc.Origins = cdnOriginsToAPI(state.Origins)
	api.svc.Origins[0].BackendType = client.OriginBackendHTTP
	api.svc.Origins[1].S3.SecretAccessKey = ""
	r := &cdnServiceResource{client: api.client(t)}

	resp := &resource.UpdateResponse{State: nullState(t, r), Identity: nullIdentity(t, r)}
	r.Update(ctx, resource.UpdateRequest{
		Plan:     planOf(t, r, plan),
		Config:   tfsdk.Config(planOf(t, r, config)),
		State:    tfsdk.State(planOf(t, r, state)),
		Identity: nullIdentity(t, r),
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("update: %v", resp.Diagnostics.Errors())
	}

	if api.originPut != 1 || api.sentS3 != "" {
		t.Errorf("origin puts %d, sent s3 secret %q; want 1 and none", api.originPut, api.sentS3)
	}
	if api.settings.Settings[wireWafMode] != "detect" || api.sentHMAC != "" {
		t.Errorf("waf mode %v, sent hmac key %v; want detect and none", api.settings.Settings[wireWafMode], api.sentHMAC)
	}

	var got cdnServiceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state: %v", diags.Errors())
	}
	if got.Origins[1].S3.SecretAccessKey.ValueString() != "x" || !got.Settings.Equal(plan.Settings) {
		t.Error("state lost a secret that was not re-sent")
	}
}

// An API without S3 support is refused before the origins are written.
func TestUpdate_RefusesS3WithoutSupport(t *testing.T) {
	ctx := context.Background()

	state := serviceState(settingsWith(t, nil))
	plan := state
	plan.Origins = append([]cdnOriginModel{}, state.Origins...)
	plan.Origins = append(plan.Origins, s3Origin("x"))
	config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))
	config.Origins = plan.Origins

	// testService origins carry no backendType, like an API without S3 support
	api := &writeOnlyServer{svc: testService(), settings: defaultSettings(t)}
	r := &cdnServiceResource{client: api.client(t)}

	resp := &resource.UpdateResponse{State: nullState(t, r), Identity: nullIdentity(t, r)}
	r.Update(ctx, resource.UpdateRequest{
		Plan:     planOf(t, r, plan),
		Config:   tfsdk.Config(planOf(t, r, config)),
		State:    tfsdk.State(planOf(t, r, state)),
		Identity: nullIdentity(t, r),
	}, resp)
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "does not support S3 origins") {
		t.Fatalf("want an S3 support error, got %v", resp.Diagnostics)
	}
	if api.originPut != 0 {
		t.Errorf("origin puts = %d, want none before the check", api.originPut)
	}
}

// createWith runs Create for plan and config against api.
func createWith(t *testing.T, api *writeOnlyServer, plan, config cdnServiceModel) (*cdnServiceResource, *resource.CreateResponse) {
	t.Helper()
	r := &cdnServiceResource{client: api.client(t)}
	resp := &resource.CreateResponse{State: nullState(t, r), Identity: nullIdentity(t, r)}
	r.Create(context.Background(), resource.CreateRequest{
		Plan:     planOf(t, r, plan),
		Config:   tfsdk.Config(planOf(t, r, config)),
		Identity: nullIdentity(t, r),
	}, resp)
	return r, resp
}

// A create on an API without S3 support stores the S3 origin as http, so the
// service is rolled back.
func TestCreate_RollsBackS3WithoutSupport(t *testing.T) {
	plan := serviceState(settingsWith(t, nil))
	plan.Origins = append(plan.Origins, s3Origin("x"))
	config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))
	config.Origins = plan.Origins

	api := &writeOnlyServer{svc: testService(), settings: defaultSettings(t), noS3: true}
	_, resp := createWith(t, api, plan, config)

	if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "S3 origins not supported" {
		t.Fatalf("want an S3 support error, got %v", resp.Diagnostics)
	}
	if api.deletes != 1 {
		t.Errorf("deletes = %d, want exactly one rollback", api.deletes)
	}
}

// A create keeps the planned secrets in state, though the API reads them back as "".
func TestCreate_KeepsWriteOnlySecrets(t *testing.T) {
	ctx := context.Background()

	plan := serviceState(settingsWith(t, map[string]any{wireHMACKey: "k1"}))
	plan.Origins = append(plan.Origins, s3Origin("s3cret"))
	config := serviceConfigOf(hclSettings(t, wireHMACKey, types.StringValue("k1")))
	config.Origins = plan.Origins

	api := &writeOnlyServer{svc: testService(), settings: defaultSettings(t)}
	_, resp := createWith(t, api, plan, config)
	if resp.Diagnostics.HasError() {
		t.Fatalf("create: %v", resp.Diagnostics.Errors())
	}
	if api.sentS3 != "s3cret" || api.sentHMAC != "k1" || api.deletes != 0 {
		t.Errorf("sent s3 secret %q, sent hmac key %v, deletes %d; want s3cret, k1, 0", api.sentS3, api.sentHMAC, api.deletes)
	}

	var got cdnServiceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state: %v", diags.Errors())
	}
	if got.Origins[1].S3 == nil || got.Origins[1].S3.SecretAccessKey.ValueString() != "s3cret" {
		t.Errorf("s3 origin = %+v, want the planned secret", got.Origins[1].S3)
	}
	if !got.Settings.Equal(plan.Settings) {
		t.Error("state settings differ from the plan, Terraform would reject the apply")
	}
}
