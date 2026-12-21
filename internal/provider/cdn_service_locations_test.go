// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

const locationsPath = servicesPath + "/7/locations"

// locationsServer serves the locations endpoint with status, or a stored choice
// that PUT replaces. It counts requests by method.
func locationsServer(t *testing.T, status int, calls map[string]int) *cdnServiceResource {
	t.Helper()
	chosen := client.ServiceLocations{Locations: []client.LocationRef{{Name: "Sweden", Kind: "country"}}, State: "settled"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != locationsPath {
			http.NotFound(w, r)
			return
		}
		calls[r.Method]++
		if status != http.StatusOK {
			http.Error(w, `{"error":"x"}`, status)
			return
		}
		if r.Method == http.MethodPut {
			var in struct {
				Locations []string `json:"locations"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				t.Errorf("decode: %v", err)
			}
			chosen.Locations = nil
			for _, n := range in.Locations {
				// the API answers with its own spelling
				chosen.Locations = append(chosen.Locations, client.LocationRef{Name: strings.ToUpper(n[:1]) + strings.ToLower(n[1:])})
			}
			chosen.State = "migrating"
		}
		_, _ = w.Write([]byte(mustJSON(t, chosen)))
	}))
	t.Cleanup(srv.Close)
	return &cdnServiceResource{client: client.New(client.Config{Endpoint: srv.URL, AccessToken: "t"})}
}

func stringSet(t *testing.T, names ...string) types.Set {
	t.Helper()
	// a nil slice would give a null set
	if names == nil {
		names = []string{}
	}
	s, diags := types.SetValueFrom(context.Background(), types.StringType, names)
	if diags.HasError() {
		t.Fatalf("set: %v", diags.Errors())
	}
	return s
}

func setNames(t *testing.T, s types.Set) []string {
	t.Helper()
	names, diags := tfSetToStrings(context.Background(), s)
	if diags.HasError() {
		t.Fatalf("names: %v", diags.Errors())
	}
	slices.Sort(names)
	return names
}

// The configured spelling is kept when the API matched it case-insensitively.
func TestLocationsFromAPI_KeepsSpelling(t *testing.T) {
	ctx := context.Background()
	locs := &client.ServiceLocations{
		Locations: []client.LocationRef{{Name: "Sweden"}, {Name: "Norway"}},
		State:     "settled",
	}

	set, state, diags := cdnLocationsFromAPI(ctx, stringSet(t, "sweden"), locs)
	if diags.HasError() {
		t.Fatalf("cdnLocationsFromAPI: %v", diags.Errors())
	}
	if got := setNames(t, set); !slices.Equal(got, []string{"Norway", "sweden"}) {
		t.Errorf("locations = %v, want [Norway sweden]", got)
	}
	if state.ValueString() != "settled" {
		t.Errorf("state = %v", state)
	}

	// no location support: an empty set
	set, state, diags = cdnLocationsFromAPI(ctx, types.SetNull(types.StringType), nil)
	if diags.HasError() || set.IsNull() || len(set.Elements()) != 0 || !state.IsNull() {
		t.Errorf("unsupported = %v, %v, %v; want an empty set and a null state", set, state, diags)
	}
}

func TestRefreshLocations(t *testing.T) {
	ctx := context.Background()

	t.Run("read", func(t *testing.T) {
		r := locationsServer(t, http.StatusOK, map[string]int{})
		m := cdnServiceModel{Locations: stringSet(t, "SWEDEN")}
		if diags := r.refreshLocations(ctx, 7, &m); diags.HasError() {
			t.Fatalf("refresh: %v", diags.Errors())
		}
		if got := setNames(t, m.Locations); !slices.Equal(got, []string{"SWEDEN"}) || m.LocationState.ValueString() != "settled" {
			t.Errorf("locations = %v, state = %v", got, m.LocationState)
		}
	})

	t.Run("API without location support", func(t *testing.T) {
		r := locationsServer(t, http.StatusNotFound, map[string]int{})
		var m cdnServiceModel // legacy state: no locations
		diags := r.refreshLocations(ctx, 7, &m)
		if len(diags) != 0 {
			t.Fatalf("want no diagnostics, got %v", diags)
		}
		if m.Locations.IsNull() || len(m.Locations.Elements()) != 0 || !m.LocationState.IsNull() {
			t.Errorf("locations = %v, state = %v; want an empty set and null", m.Locations, m.LocationState)
		}
	})

	t.Run("failure keeps state", func(t *testing.T) {
		r := locationsServer(t, http.StatusInternalServerError, map[string]int{})
		m := cdnServiceModel{Locations: stringSet(t, "Sweden")}
		diags := r.refreshLocations(ctx, 7, &m)
		if diags.HasError() || len(diags.Warnings()) != 1 {
			t.Fatalf("want one warning, got %v", diags)
		}
		if got := setNames(t, m.Locations); !slices.Equal(got, []string{"Sweden"}) {
			t.Errorf("locations = %v, want the prior value", got)
		}
	})
}

func TestApplyLocations(t *testing.T) {
	ctx := context.Background()
	empty := stringSet(t)

	t.Run("changed", func(t *testing.T) {
		calls := map[string]int{}
		r := locationsServer(t, http.StatusOK, calls)
		plan := cdnServiceModel{Locations: stringSet(t, "norway"), LocationState: types.StringUnknown()}
		state := cdnServiceModel{Locations: stringSet(t, "Sweden"), LocationState: types.StringValue("settled")}
		var applied cdnServiceModel
		if diags := r.applyLocations(ctx, 7, plan, state, &applied); diags.HasError() {
			t.Fatalf("apply: %v", diags.Errors())
		}
		if calls[http.MethodPut] != 1 {
			t.Errorf("calls = %v, want one PUT", calls)
		}
		if !applied.Locations.Equal(plan.Locations) || applied.LocationState.ValueString() != "migrating" {
			t.Errorf("applied = %v, %v; want the planned spelling and migrating", applied.Locations, applied.LocationState)
		}
	})

	t.Run("unchanged", func(t *testing.T) {
		calls := map[string]int{}
		r := locationsServer(t, http.StatusOK, calls)
		m := cdnServiceModel{Locations: stringSet(t, "Sweden"), LocationState: types.StringValue("settled")}
		applied := m
		if diags := r.applyLocations(ctx, 7, m, m, &applied); diags.HasError() {
			t.Fatalf("apply: %v", diags.Errors())
		}
		if len(calls) != 0 {
			t.Errorf("calls = %v, want none", calls)
		}
	})

	t.Run("unknown plan reads", func(t *testing.T) {
		calls := map[string]int{}
		r := locationsServer(t, http.StatusOK, calls)
		plan := cdnServiceModel{Locations: types.SetUnknown(types.StringType), LocationState: types.StringUnknown()}
		state := cdnServiceModel{Locations: types.SetNull(types.StringType)}
		var applied cdnServiceModel
		if diags := r.applyLocations(ctx, 7, plan, state, &applied); diags.HasError() {
			t.Fatalf("apply: %v", diags.Errors())
		}
		if calls[http.MethodGet] != 1 || calls[http.MethodPut] != 0 {
			t.Errorf("calls = %v, want one GET", calls)
		}
		if got := setNames(t, applied.Locations); !slices.Equal(got, []string{"Sweden"}) {
			t.Errorf("locations = %v", got)
		}
	})

	t.Run("failure summary per branch", func(t *testing.T) {
		r := locationsServer(t, http.StatusInternalServerError, map[string]int{})
		state := cdnServiceModel{Locations: types.SetNull(types.StringType)}
		cases := map[string]struct {
			plan cdnServiceModel
			want string
		}{
			"read":   {cdnServiceModel{Locations: types.SetUnknown(types.StringType)}, locationsReadFailed},
			"update": {cdnServiceModel{Locations: stringSet(t, "Sweden")}, locationsUpdateFailed},
		}
		for name, c := range cases {
			var applied cdnServiceModel
			diags := r.applyLocations(ctx, 7, c.plan, state, &applied)
			if !diags.HasError() || diags.Errors()[0].Summary() != c.want {
				t.Errorf("%s: diags = %v, want summary %q", name, diags, c.want)
			}
		}
	})

	t.Run("API without location support", func(t *testing.T) {
		r := locationsServer(t, http.StatusNotFound, map[string]int{})
		state := cdnServiceModel{Locations: types.SetNull(types.StringType)}

		var applied cdnServiceModel
		diags := r.applyLocations(ctx, 7, cdnServiceModel{Locations: stringSet(t, "Sweden")}, state, &applied)
		if !diags.HasError() || !strings.Contains(diags.Errors()[0].Detail(), "does not support service locations") {
			t.Fatalf("want a clear error for non-empty locations, got %v", diags)
		}
		if got := diags.Errors()[0].Summary(); got != locationsUnsupportedSummary {
			t.Errorf("summary = %q, want %q", got, locationsUnsupportedSummary)
		}

		diags = r.applyLocations(ctx, 7, cdnServiceModel{Locations: empty}, state, &applied)
		if diags.HasError() || !applied.Locations.Equal(empty) {
			t.Errorf("an empty set must apply cleanly: %v, %v", diags, applied.Locations)
		}
	})
}

func TestLocationsDataSource(t *testing.T) {
	ctx := context.Background()
	d := &cdnLocationsDataSource{client: apiClient(t, map[string]string{
		"/api/v1/cdn/locations": `[{"name":"Europe","kind":"region"},{"name":"Sweden","kind":"country","country":"SE"}]`,
	})}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	resp := &datasource.ReadResponse{State: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}
	d.Read(ctx, datasource.ReadRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("read: %v", resp.Diagnostics.Errors())
	}

	var got cdnLocationsModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state: %v", diags.Errors())
	}
	if len(got.Locations) != 2 || got.Locations[0].Name.ValueString() != "Europe" || !got.Locations[0].Country.IsNull() ||
		got.Locations[1].Country.ValueString() != "SE" || got.Locations[1].Kind.ValueString() != "country" {
		t.Errorf("locations = %+v", got.Locations)
	}
}

// createServer serves a service create. The service locations endpoint answers
// with locationsStatus, the location list only 404s with it unless listOK. It
// records the create payload and deletes.
type createServer struct {
	locationsStatus int
	listOK          bool
	payload         client.ServiceWizard
	deletes         int
}

func (s *createServer) resource(t *testing.T) *cdnServiceResource {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == servicesPath && r.Method == http.MethodPost:
			if err := json.NewDecoder(r.Body).Decode(&s.payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(mustJSON(t, client.Service{ID: 7})))
		case r.URL.Path == servicesPath+"/7" && r.Method == http.MethodDelete:
			s.deletes++
		case r.URL.Path == servicesPath+"/7":
			_, _ = w.Write([]byte(mustJSON(t, testService())))
		case r.URL.Path == servicesPath+"/7/wizard/settings":
			_, _ = w.Write([]byte(wizardDefaultSettings))
		case r.URL.Path == locationsPath && s.locationsStatus == http.StatusOK:
			_, _ = w.Write([]byte(`{"locations":[{"name":"Sweden","kind":"country"}],"state":"settled"}`))
		case r.URL.Path == locationsPath:
			http.Error(w, `{"error":"x"}`, s.locationsStatus)
		case r.URL.Path == "/api/v1/cdn/locations" && (s.listOK || s.locationsStatus != http.StatusNotFound):
			_, _ = w.Write([]byte(`[{"name":"Sweden","kind":"country"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &cdnServiceResource{client: client.New(client.Config{Endpoint: srv.URL, AccessToken: "t"})}
}

func TestCreate_Locations(t *testing.T) {
	ctx := context.Background()

	cases := map[string]struct {
		status    int
		listOK    bool
		locations types.Set // planned; null means not configured
		wantErr   string    // error summary
		created   bool      // false: refused before the create call
	}{
		"spelling kept":                  {http.StatusOK, false, stringSet(t, "sweden"), "", true},
		"API without location support":   {http.StatusNotFound, false, stringSet(t, "sweden"), locationsUnsupportedSummary, false},
		"list only, no service endpoint": {http.StatusNotFound, true, stringSet(t, "sweden"), locationsUnsupportedSummary, true},
		"read error, configured":         {http.StatusInternalServerError, false, stringSet(t, "sweden"), locationsReadFailed, true},
		"read error, not configured":     {http.StatusInternalServerError, false, types.SetNull(types.StringType), "", true},
		"no support, not configured":     {http.StatusNotFound, false, types.SetNull(types.StringType), "", true},
		"empty set on an API without it": {http.StatusNotFound, false, stringSet(t), "", true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			api := &createServer{locationsStatus: c.status, listOK: c.listOK}
			r := api.resource(t)

			plan := serviceState(settingsWith(t, nil))
			plan.Locations = c.locations
			config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))
			config.Locations = c.locations
			if c.locations.IsNull() {
				plan.Locations = types.SetUnknown(types.StringType)
			}
			plan.LocationState = types.StringUnknown()

			resp := &resource.CreateResponse{State: nullState(t, r), Identity: nullIdentity(t, r)}
			r.Create(ctx, resource.CreateRequest{
				Plan:     planOf(t, r, plan),
				Config:   tfsdk.Config(planOf(t, r, config)),
				Identity: nullIdentity(t, r),
			}, resp)

			wantErr := c.wantErr != ""
			if resp.Diagnostics.HasError() != wantErr {
				t.Fatalf("error = %v, want %q", resp.Diagnostics.Errors(), c.wantErr)
			}
			if wantErr && resp.Diagnostics.Errors()[0].Summary() != c.wantErr {
				t.Errorf("summary = %q, want %q", resp.Diagnostics.Errors()[0].Summary(), c.wantErr)
			}
			if wantDeletes := map[bool]int{true: 1, false: 0}[wantErr && c.created]; api.deletes != wantDeletes {
				t.Errorf("deletes = %d, want %d (rollback only on error after create)", api.deletes, wantDeletes)
			}
			var wantPayload []string
			if c.created {
				wantPayload, _ = tfSetToStrings(ctx, c.locations)
			}
			if !slices.Equal(api.payload.Locations, wantPayload) {
				t.Errorf("create payload locations = %v, want %v", api.payload.Locations, wantPayload)
			}
			if wantErr {
				return
			}

			var got cdnServiceModel
			if diags := resp.State.Get(ctx, &got); diags.HasError() {
				t.Fatalf("state: %v", diags.Errors())
			}
			switch {
			case c.status == http.StatusOK:
				if !got.Locations.Equal(c.locations) || got.LocationState.ValueString() != "settled" {
					t.Errorf("locations = %v, state = %v; want the configured spelling and settled", got.Locations, got.LocationState)
				}
			case c.status == http.StatusInternalServerError:
				if len(resp.Diagnostics.Warnings()) != 1 || !got.Locations.IsNull() {
					t.Errorf("want one warning and null locations, got %v, %v", resp.Diagnostics.Warnings(), got.Locations)
				}
			default:
				if got.Locations.IsNull() || len(got.Locations.Elements()) != 0 {
					t.Errorf("locations = %v, want an empty set", got.Locations)
				}
			}
		})
	}
}

// location_state keeps its state value only while locations do not change.
func TestModifyPlan_LocationState(t *testing.T) {
	ctx := context.Background()
	r := &cdnServiceResource{}

	state := serviceState(settingsWith(t, nil))
	state.Locations = stringSet(t, "Sweden")
	state.LocationState = types.StringValue("settled")
	config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))

	for name, c := range map[string]struct {
		locations types.Set
		wantKept  bool
	}{
		"unchanged": {stringSet(t, "Sweden"), true},
		"changed":   {stringSet(t, "Norway"), false},
	} {
		t.Run(name, func(t *testing.T) {
			plan := state
			plan.Locations = c.locations
			plan.LocationState = types.StringUnknown()

			req := resource.ModifyPlanRequest{
				State:  tfsdk.State(planOf(t, r, state)),
				Plan:   planOf(t, r, plan),
				Config: tfsdk.Config(planOf(t, r, config)),
			}
			resp := &resource.ModifyPlanResponse{Plan: req.Plan}
			r.ModifyPlan(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan: %v", resp.Diagnostics.Errors())
			}

			var got types.String
			resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(cdnLocationStateAttrName), &got)...)
			if c.wantKept && got.ValueString() != "settled" {
				t.Errorf("location_state = %v, want the state value", got)
			}
			if !c.wantKept && !got.IsUnknown() {
				t.Errorf("location_state = %v, want unknown", got)
			}
		})
	}
}

// Blank names and names that differ only in case are rejected.
func TestValidateLocations(t *testing.T) {
	r := &cdnServiceResource{}
	for name, c := range map[string]struct {
		locations types.Set
		want      string
	}{
		"valid":     {stringSet(t, "Sweden", "Norway"), ""},
		"blank":     {stringSet(t, "Sweden", " "), "must not be empty"},
		"case dupe": {stringSet(t, "Sweden", "sweden"), "same location"},
		"unset":     {types.SetNull(types.StringType), ""},
	} {
		t.Run(name, func(t *testing.T) {
			config := serviceConfigOf(types.ObjectNull(cdnSettingsObjectType().AttrTypes))
			config.Locations = c.locations
			var diags diag.Diagnostics
			cdnValidateLocations(context.Background(), tfsdk.Config(planOf(t, r, config)), &diags)
			if c.want == "" {
				if diags.HasError() {
					t.Errorf("unexpected error: %v", diags.Errors())
				}
				return
			}
			if !diags.HasError() || !strings.Contains(diags.Errors()[0].Detail(), c.want) {
				t.Errorf("errors = %v, want one mentioning %q", diags.Errors(), c.want)
			}
		})
	}
}
