// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

var (
	_ datasource.DataSource              = (*cdnLocationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*cdnLocationsDataSource)(nil)
)

type cdnLocationsDataSource struct {
	client *client.Client
}

// NewCDNLocationsDataSource is the factory for varnish_cdn_locations.
func NewCDNLocationsDataSource() datasource.DataSource { return &cdnLocationsDataSource{} }

type cdnLocationsModel struct {
	Locations []cdnLocationModel `tfsdk:"locations"`
}

type cdnLocationModel struct {
	Name    types.String `tfsdk:"name"`
	Kind    types.String `tfsdk:"kind"`
	Country types.String `tfsdk:"country"`
}

func (d *cdnLocationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cdn_locations"
}

func (d *cdnLocationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The locations a CDN service can be served from. Use the names in varnish_cdn_service.locations.",
		Attributes: map[string]schema.Attribute{
			"locations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Locations to choose from.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":    schema.StringAttribute{Computed: true, Description: "Location name."},
						"kind":    schema.StringAttribute{Computed: true, Description: "region or country."},
						"country": schema.StringAttribute{Computed: true, Description: "ISO 3166-1 alpha-2 code of a country. Null for a region."},
					},
				},
			},
		},
	}
}

func (d *cdnLocationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *cdnLocationsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	refs, err := d.client.ListLocations(ctx)
	if err != nil {
		detail := err.Error()
		if client.IsNotFound(err) {
			detail = locationsUnsupported + ": " + detail
		}
		resp.Diagnostics.AddError("Failed to list locations", detail)
		return
	}

	state := cdnLocationsModel{Locations: make([]cdnLocationModel, 0, len(refs))}
	for _, ref := range refs {
		state.Locations = append(state.Locations, cdnLocationModel{
			Name:    types.StringValue(ref.Name),
			Kind:    nullIfEmpty(ref.Kind),
			Country: nullIfEmpty(ref.Country),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
