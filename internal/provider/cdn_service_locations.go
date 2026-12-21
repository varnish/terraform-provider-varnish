// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

const locationsUnsupported = "the API does not support service locations"

var errLocationsUnsupported = errors.New(locationsUnsupported + ": remove locations from the configuration, or set it to []")

const (
	locationsReadFailed         = "Failed to read service locations"
	locationsUpdateFailed       = "Failed to update service locations"
	locationsUnsupportedSummary = "Service locations not supported"
)

// locationsSummary is the error summary for err, or fallback for an API failure.
func locationsSummary(err error, fallback string) string {
	if errors.Is(err, errLocationsUnsupported) {
		return locationsUnsupportedSummary
	}
	return fallback
}

// getLocations reads the locations of a service. It returns nil, nil when the
// API has no location support.
func (r *cdnServiceResource) getLocations(ctx context.Context, id int) (*client.ServiceLocations, error) {
	locs, err := r.client.GetServiceLocations(ctx, id)
	if client.IsNotFound(err) {
		return nil, nil
	}
	return locs, err
}

// refreshLocations reads the locations into state. A failure is a warning that
// keeps the prior value, like a failed settings refresh.
func (r *cdnServiceResource) refreshLocations(ctx context.Context, id int, state *cdnServiceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	locs, err := r.getLocations(ctx, id)
	if err != nil {
		diags.AddWarning(locationsReadFailed,
			fmt.Sprintf("service %d: %v. Keeping the locations recorded in state.", id, err))
		if state.Locations.IsNull() || state.Locations.IsUnknown() {
			state.Locations = types.SetNull(types.StringType)
		}
		return diags
	}

	state.Locations, state.LocationState, diags = cdnLocationsFromAPI(ctx, state.Locations, locs)
	return diags
}

// applyLocations writes planned locations that differ from state, or reads them
// when the plan does not know them, into applied.
func (r *cdnServiceResource) applyLocations(ctx context.Context, id int, plan, state cdnServiceModel, applied *cdnServiceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	var locs *client.ServiceLocations
	var err error
	summary := locationsReadFailed

	switch {
	case !plan.Locations.IsUnknown() && !plan.Locations.Equal(state.Locations):
		names, d := tfSetToStrings(ctx, plan.Locations)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		summary = locationsUpdateFailed
		locs, err = r.client.SetServiceLocations(ctx, id, names)
		if client.IsNotFound(err) {
			err = nil
			if len(names) > 0 {
				err = errLocationsUnsupported
			}
		}
	case plan.Locations.IsUnknown() || plan.LocationState.IsUnknown():
		locs, err = r.getLocations(ctx, id)
	default:
		return diags
	}
	if err != nil {
		diags.AddError(locationsSummary(err, summary), fmt.Sprintf("service %d: %v", id, err))
		return diags
	}

	var d diag.Diagnostics
	applied.Locations, applied.LocationState, d = cdnLocationsFromAPI(ctx, plan.Locations, locs)
	diags.Append(d...)
	return diags
}

// cdnValidateLocations rejects blank names and names that differ only in case,
// which the API drops, so the apply would end with an inconsistent result.
func cdnValidateLocations(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) {
	at := path.Root(cdnLocationsAttrName)
	var set types.Set
	diags.Append(config.GetAttribute(ctx, at, &set)...)
	if diags.HasError() || set.IsNull() || set.IsUnknown() {
		return
	}

	seen := map[string]string{}
	for _, e := range set.Elements() {
		name, ok := knownString(e)
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			diags.AddAttributeError(at, "Invalid location", "location names must not be empty.")
			continue
		}
		if other, dup := seen[key]; dup {
			diags.AddAttributeError(at, "Duplicate location",
				fmt.Sprintf("%q and %q name the same location: names match case-insensitively.", other, name))
			continue
		}
		seen[key] = name
	}
}

// cdnLocationsFromAPI maps the chosen locations, keeping the prior spelling of
// names the API matched case-insensitively. Nil locs (no API support) is an empty set.
func cdnLocationsFromAPI(ctx context.Context, prior types.Set, locs *client.ServiceLocations) (types.Set, types.String, diag.Diagnostics) {
	if locs == nil {
		set, diags := types.SetValueFrom(ctx, types.StringType, []string{})
		return set, types.StringNull(), diags
	}

	spelled, diags := tfSetToStrings(ctx, prior)
	names := make([]string, 0, len(locs.Locations))
	for _, ref := range locs.Locations {
		name := ref.Name
		for _, p := range spelled {
			// the API trims names before matching
			if strings.EqualFold(strings.TrimSpace(p), ref.Name) {
				name = p
				break
			}
		}
		names = append(names, name)
	}

	set, d := types.SetValueFrom(ctx, types.StringType, names)
	diags.Append(d...)
	return set, nullIfEmpty(locs.State), diags
}
