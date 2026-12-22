// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

func origin(name, host string, def bool) cdnOriginModel {
	return cdnOriginModel{
		Name:             types.StringValue(name),
		Host:             types.StringValue(host),
		Port:             types.Int64Value(0),
		EnableTLS:        types.BoolValue(false),
		HostHeader:       types.StringValue(""),
		IsDefault:        types.BoolValue(def),
		AllowInsecureTLS: types.BoolValue(false),
		BackendType:      types.StringValue(client.OriginBackendHTTP),
	}
}

func dom(fqdn, sub, id string, tls bool, cert int64) cdnDomainModel {
	return cdnDomainModel{
		FQDN:      types.StringValue(fqdn),
		Subdomain: types.StringValue(sub),
		TLS:       types.BoolValue(tls),
		CertID:    types.Int64Value(cert),
		ID:        types.StringValue(id),
	}
}

func TestDefaultOriginIndex(t *testing.T) {
	cases := []struct {
		name string
		in   []client.ServiceOrigin
		want int
	}{
		{"empty", nil, 0},
		{"none default", []client.ServiceOrigin{{Name: "a"}, {Name: "b"}}, 0},
		{"second default", []client.ServiceOrigin{{Name: "a"}, {Name: "b", IsDefault: true}}, 1},
		{"first default", []client.ServiceOrigin{{Name: "a", IsDefault: true}, {Name: "b"}}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cdnDefaultOriginIndex(c.in); got != c.want {
				t.Errorf("cdnDefaultOriginIndex = %d, want %d", got, c.want)
			}
		})
	}
}

func TestOriginsChanged(t *testing.T) {
	a := origin("a", "h1", true)
	b := origin("b", "h2", false)
	bMod := origin("b", "h3", false)

	cases := []struct {
		name        string
		state, plan []cdnOriginModel
		want        bool
	}{
		{"identical", []cdnOriginModel{a, b}, []cdnOriginModel{a, b}, false},
		{"len differs", []cdnOriginModel{a}, []cdnOriginModel{a, b}, true},
		{"host differs", []cdnOriginModel{a, b}, []cdnOriginModel{a, bMod}, true},
		{"both empty", nil, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cdnOriginsChanged(c.state, c.plan); got != c.want {
				t.Errorf("cdnOriginsChanged = %v, want %v", got, c.want)
			}
		})
	}
}

func TestOrderedOrigins(t *testing.T) {
	prior := []cdnOriginModel{origin("b", "hb", false), origin("a", "ha", true)}
	server := []client.ServiceOrigin{
		{Name: "a", Host: "ha", IsDefault: true},
		{Name: "b", Host: "hb"},
		{Name: "c", Host: "hc"},
	}

	got := cdnOrderedOrigins(prior, server)
	wantNames := []string{"b", "a", "c"}
	if len(got) != len(wantNames) {
		t.Fatalf("got %d origins, want %d", len(got), len(wantNames))
	}
	for i, n := range wantNames {
		if got[i].Name.ValueString() != n {
			t.Errorf("origin[%d] = %q, want %q", i, got[i].Name.ValueString(), n)
		}
	}
}

func TestOrderedDomains(t *testing.T) {
	prior := []cdnDomainModel{
		dom("b.example.com", "", "2", false, 0),
		dom("a.example.com", "", "1", false, 0),
	}
	server := []client.Domain{
		{ID: 1, FQDN: "a.example.com"},
		{ID: 2, FQDN: "b.example.com"},
		{ID: 3, FQDN: "c.example.com"},
	}

	got := cdnOrderedDomains(prior, server)
	wantFQDN := []string{"b.example.com", "a.example.com", "c.example.com"}
	if len(got) != len(wantFQDN) {
		t.Fatalf("got %d domains, want %d", len(got), len(wantFQDN))
	}
	for i, f := range wantFQDN {
		if got[i].FQDN.ValueString() != f {
			t.Errorf("domain[%d] = %q, want %q", i, got[i].FQDN.ValueString(), f)
		}
	}
}

func TestDiffDomains(t *testing.T) {
	state := []cdnDomainModel{
		dom("keep.example.com", "", "1", false, 0),
		dom("change.example.com", "", "2", false, 0),
		dom("remove.example.com", "", "3", false, 0),
	}
	plan := []cdnDomainModel{
		dom("keep.example.com", "", "", false, 0),
		dom("change.example.com", "", "", true, 0), // tls flipped
		dom("new.example.com", "", "", false, 0),
	}

	got := cdnDiffDomains(state, plan)

	if len(got.toAdd) != 1 || got.toAdd[0].FQDN.ValueString() != "new.example.com" {
		t.Errorf("toAdd = %+v, want [new.example.com]", got.toAdd)
	}
	if len(got.toUpdate) != 1 || got.toUpdate[0].id != 2 {
		t.Errorf("toUpdate = %+v, want [id 2]", got.toUpdate)
	}
	if len(got.toDelete) != 1 || got.toDelete[0] != 3 {
		t.Errorf("toDelete = %+v, want [3]", got.toDelete)
	}
}

func TestDiffDomains_SameFQDNDifferentSubdomain(t *testing.T) {
	// same fqdn, different subdomain: two separate domains
	state := []cdnDomainModel{
		dom("example.com", "www", "1", false, 0),
		dom("example.com", "api", "2", true, 0),
	}
	plan := []cdnDomainModel{
		dom("example.com", "www", "", true, 0), // tls flipped on the www entry
		dom("example.com", "api", "", true, 0), // unchanged
	}

	got := cdnDiffDomains(state, plan)

	if len(got.toAdd) != 0 {
		t.Errorf("toAdd = %+v, want none", got.toAdd)
	}
	if len(got.toDelete) != 0 {
		t.Errorf("toDelete = %+v, want none", got.toDelete)
	}
	if len(got.toUpdate) != 1 || got.toUpdate[0].id != 1 {
		t.Errorf("toUpdate = %+v, want [id 1]", got.toUpdate)
	}
}

func TestDomainFieldsChanged(t *testing.T) {
	base := dom("a.example.com", "sub", "1", false, 5)

	cases := []struct {
		name string
		plan cdnDomainModel
		want bool
	}{
		{"identical", dom("a.example.com", "sub", "1", false, 5), false},
		{"tls changed", dom("a.example.com", "sub", "1", true, 5), true},
		{"cert changed", dom("a.example.com", "sub", "1", false, 9), true},
		{"subdomain changed", dom("a.example.com", "other", "1", false, 5), true},
		{"unknown tls ignored", cdnDomainModel{
			FQDN:      types.StringValue("a.example.com"),
			Subdomain: types.StringValue("sub"),
			TLS:       types.BoolUnknown(),
			CertID:    types.Int64Value(5),
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cdnDomainFieldsChanged(base, c.plan); got != c.want {
				t.Errorf("cdnDomainFieldsChanged = %v, want %v", got, c.want)
			}
		})
	}
}

func TestFindDNSSettings(t *testing.T) {
	settings := []client.DNSSettings{
		{DomainID: 1, Domain: "apex.example.com"},
		{DomainID: 2, Domain: "example.com", Subdomain: "www"},
	}

	cases := []struct {
		name   string
		fqdn   string
		wantID int // -1 means nil
	}{
		{"exact domain", "apex.example.com", 1},
		{"subdomain composite", "www.example.com", 2},
		{"no match", "missing.example.com", -1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := cdnFindDNSSettings(settings, c.fqdn)
			if c.wantID == -1 {
				if got != nil {
					t.Errorf("got %+v, want nil", got)
				}
				return
			}
			if got == nil || got.DomainID != c.wantID {
				t.Errorf("got %+v, want DomainID %d", got, c.wantID)
			}
		})
	}
}

func TestDomainCertID(t *testing.T) {
	cases := []struct {
		name string
		in   client.Domain
		want types.Int64
	}{
		{"managed cert", client.Domain{CertID: 5, CertType: client.CertLocationDB}, types.Int64Value(5)},
		// The CDN's own certificate is not a managed input.
		{"acme cert", client.Domain{CertID: 5, CertType: client.CertLocationACME}, types.Int64Null()},
		{"no cert", client.Domain{}, types.Int64Null()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cdnDomainCertID(c.in); !got.Equal(c.want) {
				t.Errorf("cdnDomainCertID = %v, want %v", got, c.want)
			}
		})
	}
}

// An unresolved cert_id must not detach the domain's certificate when an
// unrelated field changes.
func TestDiffDomains_UnknownCertKeepsState(t *testing.T) {
	state := []cdnDomainModel{dom("a.example.com", "", "1", false, 5)}
	plan := []cdnDomainModel{{
		FQDN:      types.StringValue("a.example.com"),
		Subdomain: types.StringValue(""),
		TLS:       types.BoolValue(true),
		CertID:    types.Int64Unknown(),
	}}

	got := cdnDiffDomains(state, plan)
	if len(got.toUpdate) != 1 {
		t.Fatalf("toUpdate = %v, want one domain", got.toUpdate)
	}
	if !got.toUpdate[0].plan.CertID.Equal(types.Int64Value(5)) {
		t.Errorf("cert_id = %v, want the one in state", got.toUpdate[0].plan.CertID)
	}
}

func s3Origin(secret string) cdnOriginModel {
	o := origin("bucket", "assets.s3.eu-north-1.amazonaws.com", false)
	o.Port = types.Int64Null()
	o.EnableTLS = types.BoolValue(true)
	o.BackendType = types.StringValue(client.OriginBackendS3)
	o.S3 = &cdnOriginS3Model{
		Bucket:              types.StringValue("assets"),
		Region:              types.StringValue("eu-north-1"),
		Provider:            types.StringValue(client.S3ProviderAWS),
		AccessKeyID:         types.StringValue("AKID"),
		SecretWO:            nullIfEmpty(secret),
		SecretWOVersion:     types.Int64Null(),
		IndexDocument:       types.StringValue("index.html"),
		ErrorDocument:       types.StringValue("/404.html"),
		ErrorDocumentMaxAge: types.Int64Value(0),
	}
	return o
}

// An S3 origin survives a write and a read. The secret version, which the API
// does not have, is kept from state.
func TestOriginS3RoundTrip(t *testing.T) {
	planned := s3Origin("")
	planned.S3.SecretWOVersion = types.Int64Value(1)

	sent := cdnOriginToAPI(planned)
	if sent.BackendType != client.OriginBackendS3 || sent.S3 == nil || sent.S3.SecretAccessKey != "" ||
		sent.S3.ErrorDocumentMaxAge == nil || *sent.S3.ErrorDocumentMaxAge != 0 || sent.Port != 0 {
		t.Fatalf("sent = %+v %+v", sent, sent.S3)
	}

	read := sent
	got := cdnOrderedOrigins([]cdnOriginModel{planned}, []client.ServiceOrigin{read})
	if len(got) != 1 || !reflect.DeepEqual(got[0], planned) {
		t.Errorf("read back %+v %+v, want %+v %+v", got[0], got[0].S3, planned, planned.S3)
	}

	// import: no state to take the version from
	imported := cdnOrderedOrigins(nil, []client.ServiceOrigin{read})
	if !imported[0].S3.SecretWO.IsNull() || !imported[0].S3.SecretWOVersion.IsNull() || imported[0].S3.AccessKeyID.ValueString() != "AKID" {
		t.Errorf("imported s3 = %+v", imported[0].S3)
	}

	// an access key id the config leaves out stays unmanaged
	unmanaged := s3Origin("")
	unmanaged.S3.AccessKeyID = types.StringNull()
	got = cdnOrderedOrigins([]cdnOriginModel{unmanaged}, []client.ServiceOrigin{read})
	if !got[0].S3.AccessKeyID.IsNull() {
		t.Errorf("access_key_id = %v, want null", got[0].S3.AccessKeyID)
	}
}

// A 0.2.0 http origin, read from an API that may not send backendType, keeps its shape.
func TestOriginLegacyHTTP(t *testing.T) {
	legacy := origin("o", "origin.example.com", true)
	legacy.Port = types.Int64Value(443)
	legacy.BackendType = types.StringNull()

	for _, backendType := range []string{"", client.OriginBackendHTTP} {
		server := []client.ServiceOrigin{{Name: "o", Host: "origin.example.com", Port: 443, IsDefault: true, BackendType: backendType}}
		got := cdnOrderedOrigins([]cdnOriginModel{legacy}, server)
		if got[0].BackendType.ValueString() != client.OriginBackendHTTP || got[0].S3 != nil || got[0].Port.ValueInt64() != 443 {
			t.Errorf("backendType %q: origin = %+v", backendType, got[0])
		}
		if cdnOriginsChanged([]cdnOriginModel{legacy}, got) {
			t.Errorf("backendType %q: a refresh of a legacy origin must not count as an origin change", backendType)
		}
	}

	if sent := cdnOriginToAPI(legacy); sent.BackendType != "" || sent.S3 != nil {
		t.Errorf("an http origin must be sent without backendType and s3: %+v", sent)
	}
}

func TestOriginsChangedS3(t *testing.T) {
	a, b := s3Origin("x"), s3Origin("x")
	if cdnOriginsChanged([]cdnOriginModel{a}, []cdnOriginModel{b}) {
		t.Error("equal S3 origins in separate structs must not count as changed")
	}
	b.S3.Region = types.StringValue("eu-west-1")
	if !cdnOriginsChanged([]cdnOriginModel{a}, []cdnOriginModel{b}) {
		t.Error("a region change must count as changed")
	}
}

func TestCheckOrigin(t *testing.T) {
	httpNoPort := origin("o", "h", true)
	httpNoPort.Port = types.Int64Null()
	httpWithS3 := origin("o", "h", true)
	httpWithS3.S3 = s3Origin("").S3
	s3NoBlock := s3Origin("")
	s3NoBlock.S3 = nil
	s3Port := s3Origin("")
	s3Port.Port = types.Int64Value(443)
	s3NoTLS := s3Origin("")
	s3NoTLS.EnableTLS = types.BoolValue(false)
	s3Upper := s3Origin("")
	s3Upper.S3.Bucket = types.StringValue("Assets")
	s3Upper.Host = types.StringValue("Assets.s3.eu-north-1.amazonaws.com")
	s3WrongHost := s3Origin("")
	s3WrongHost.Host = types.StringValue("other.s3.eu-north-1.amazonaws.com")
	s3SecretOnly := s3Origin("x")
	s3SecretOnly.S3.AccessKeyID = types.StringNull()
	unknownType := httpNoPort
	unknownType.BackendType = types.StringUnknown()
	s3MaxAgeOnly := s3Origin("x")
	s3MaxAgeOnly.S3.ErrorDocument = types.StringNull()
	s3NoBucket := s3Origin("x")
	s3NoBucket.S3.Bucket = types.StringNull()
	s3NoRegion := s3Origin("x")
	s3NoRegion.S3.Region = types.StringNull()
	s3UnknownBucket := s3Origin("x")
	s3UnknownBucket.S3.Bucket = types.StringUnknown()
	s3UnknownBucket.S3.Region = types.StringUnknown()

	cases := map[string]struct {
		o    cdnOriginModel
		want string
	}{
		"http":            {origin("o", "h", true), ""},
		"http no port":    {httpNoPort, "port is required"},
		"http with s3":    {httpWithS3, "requires backend_type"},
		"s3":              {s3Origin("x"), ""},
		"s3 no block":     {s3NoBlock, "requires an s3 block"},
		"s3 port":         {s3Port, "must not set port"},
		"s3 no tls":       {s3NoTLS, "enable_tls"},
		"s3 upper case":   {s3Upper, "lower case"},
		"s3 wrong host":   {s3WrongHost, "virtual-hosted"},
		"s3 secret only":  {s3SecretOnly, "requires access_key_id"},
		"unknown backend": {unknownType, ""},
		"s3 max age only": {s3MaxAgeOnly, "requires error_document"},
		"s3 no bucket":    {s3NoBucket, "s3 bucket is required"},
		"s3 no region":    {s3NoRegion, "s3 region is required"},
		"s3 unknown":      {s3UnknownBucket, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			problems := strings.Join(cdnCheckOrigin(c.o), " ")
			if c.want == "" && problems != "" {
				t.Errorf("unexpected problems: %s", problems)
			}
			if !strings.Contains(problems, c.want) {
				t.Errorf("problems %q do not mention %q", problems, c.want)
			}
		})
	}
}

// An API without S3 support stores an S3 origin as http.
func TestCheckS3Origins(t *testing.T) {
	planned := cdnOriginsToAPI([]cdnOriginModel{origin("o", "h", true), s3Origin("x")})

	stored := cdnOriginsToAPI([]cdnOriginModel{origin("o", "h", true), s3Origin("")})
	if err := cdnCheckS3Origins(planned, stored); err != nil {
		t.Errorf("stored as S3: %v", err)
	}

	stored[1].BackendType, stored[1].S3 = "", nil
	err := cdnCheckS3Origins(planned, stored)
	if err == nil || !strings.Contains(err.Error(), `"bucket"`) {
		t.Errorf("stored as http: err = %v, want one naming the origin", err)
	}
}

// The secret is sent for a new origin, a new access key id or a new secret
// version. Otherwise it is left out and the API keeps the stored one.
func TestS3SecretsToSend(t *testing.T) {
	withVersion := func(secret string, version types.Int64) cdnOriginModel {
		o := s3Origin(secret)
		o.S3.SecretWOVersion = version
		return o
	}
	v1, v2 := types.Int64Value(1), types.Int64Value(2)
	state := []cdnOriginModel{withVersion("", v1)}
	newKey := withVersion("S1", v1)
	newKey.S3.AccessKeyID = types.StringValue("K2")

	cases := map[string]struct {
		config     cdnOriginModel
		state      []cdnOriginModel
		wantSecret string
		wantSent   bool
	}{
		"same version":     {withVersion("S1", v1), state, "", false},
		"no version":       {withVersion("S1", types.Int64Null()), []cdnOriginModel{s3Origin("")}, "", false},
		"version bumped":   {withVersion("S2", v2), state, "S2", true},
		"version added":    {withVersion("S1", v1), []cdnOriginModel{s3Origin("")}, "S1", true},
		"version removed":  {withVersion("S1", types.Int64Null()), state, "S1", true},
		"new key id":       {newKey, state, "S1", true},
		"no state origin":  {withVersion("S1", v1), []cdnOriginModel{origin("bucket", "h", true)}, "S1", true},
		"create":           {withVersion("S1", v1), nil, "S1", true},
		"no secret config": {withVersion("", v2), state, "", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			secrets := cdnS3SecretsToSend([]cdnOriginModel{c.config}, c.state)
			got, sent := secrets[c.config.Name.ValueString()]
			if sent != c.wantSent || got != c.wantSecret {
				t.Errorf("sent %v %q, want %v %q", sent, got, c.wantSent, c.wantSecret)
			}

			origins := cdnOriginsToAPI([]cdnOriginModel{c.config})
			cdnSetS3Secrets(origins, secrets)
			if origins[0].S3.SecretAccessKey != c.wantSecret {
				t.Errorf("payload secret = %q, want %q", origins[0].S3.SecretAccessKey, c.wantSecret)
			}
		})
	}
}
