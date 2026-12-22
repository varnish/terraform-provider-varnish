// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"reflect"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

// cdnDefaultOriginIndex returns the index of the origin marked is_default, or 0.
func cdnDefaultOriginIndex(origins []client.ServiceOrigin) int {
	for i, o := range origins {
		if o.IsDefault {
			return i
		}
	}
	return 0
}

func cdnOriginToAPI(m cdnOriginModel) client.ServiceOrigin {
	o := client.ServiceOrigin{
		Name:             m.Name.ValueString(),
		Host:             m.Host.ValueString(),
		Port:             int(m.Port.ValueInt64()),
		EnableTLS:        m.EnableTLS.ValueBool(),
		HostHeader:       m.HostHeader.ValueString(),
		IsDefault:        m.IsDefault.ValueBool(),
		AllowInsecureTLS: m.AllowInsecureTLS.ValueBool(),
	}
	// http is sent as omitted, which servers without S3 support also accept
	if m.BackendType.ValueString() == client.OriginBackendS3 {
		o.BackendType = client.OriginBackendS3
	}
	if m.S3 != nil {
		o.S3 = cdnOriginS3ToAPI(*m.S3)
	}
	return o
}

func cdnOriginS3ToAPI(m cdnOriginS3Model) *client.ServiceOriginS3 {
	s := &client.ServiceOriginS3{
		Bucket:        m.Bucket.ValueString(),
		Region:        m.Region.ValueString(),
		Provider:      m.Provider.ValueString(),
		AccessKeyID:   m.AccessKeyID.ValueString(),
		IndexDocument: m.IndexDocument.ValueString(),
		ErrorDocument: m.ErrorDocument.ValueString(),
	}
	if !m.ErrorDocumentMaxAge.IsNull() && !m.ErrorDocumentMaxAge.IsUnknown() {
		maxAge := int(m.ErrorDocumentMaxAge.ValueInt64())
		s.ErrorDocumentMaxAge = &maxAge
	}
	return s
}

func cdnOriginsToAPI(ms []cdnOriginModel) []client.ServiceOrigin {
	out := make([]client.ServiceOrigin, 0, len(ms))
	for _, m := range ms {
		out = append(out, cdnOriginToAPI(m))
	}
	return out
}

// cdnOriginToModel maps an origin. prior is the state origin with the same name, or nil.
func cdnOriginToModel(o client.ServiceOrigin, prior *cdnOriginModel) cdnOriginModel {
	m := cdnOriginModel{
		Name:             types.StringValue(o.Name),
		Host:             types.StringValue(o.Host),
		Port:             types.Int64Value(int64(o.Port)),
		EnableTLS:        types.BoolValue(o.EnableTLS),
		HostHeader:       types.StringValue(o.HostHeader),
		IsDefault:        types.BoolValue(o.IsDefault),
		AllowInsecureTLS: types.BoolValue(o.AllowInsecureTLS),
		BackendType:      types.StringValue(o.BackendType),
	}
	// S3 origins have no port
	if o.Port == 0 {
		m.Port = types.Int64Null()
	}
	// older servers do not send it
	if o.BackendType == "" {
		m.BackendType = types.StringValue(client.OriginBackendHTTP)
	}
	if o.S3 != nil {
		var p *cdnOriginS3Model
		if prior != nil {
			p = prior.S3
		}
		m.S3 = cdnOriginS3ToModel(*o.S3, p)
	}
	return m
}

func cdnOriginS3ToModel(s client.ServiceOriginS3, prior *cdnOriginS3Model) *cdnOriginS3Model {
	m := &cdnOriginS3Model{
		Bucket:              types.StringValue(s.Bucket),
		Region:              types.StringValue(s.Region),
		Provider:            types.StringValue(s.Provider),
		AccessKeyID:         nullIfEmpty(s.AccessKeyID),
		SecretWO:            types.StringNull(),
		SecretWOVersion:     types.Int64Null(),
		IndexDocument:       nullIfEmpty(s.IndexDocument),
		ErrorDocument:       nullIfEmpty(s.ErrorDocument),
		ErrorDocumentMaxAge: types.Int64Null(),
	}
	if s.ErrorDocumentMaxAge != nil {
		m.ErrorDocumentMaxAge = types.Int64Value(int64(*s.ErrorDocumentMaxAge))
	}
	// the API has no secret version, and an access key id the config leaves out stays unmanaged
	if prior != nil {
		m.SecretWOVersion = prior.SecretWOVersion
		if prior.AccessKeyID.IsNull() {
			m.AccessKeyID = types.StringNull()
		}
	}
	return m
}

func cdnDomainToAPI(m cdnDomainModel, id int) client.Domain {
	return client.Domain{
		ID:        id,
		FQDN:      m.FQDN.ValueString(),
		Subdomain: m.Subdomain.ValueString(),
		TLS:       m.TLS.ValueBool(),
		CertID:    int(m.CertID.ValueInt64()),
	}
}

// cdnDomainCertID returns the certificate attached to a domain. ACME certificates
// map to null so they do not show as drift against an unset cert_id.
func cdnDomainCertID(d client.Domain) types.Int64 {
	if d.CertType == client.CertLocationACME || d.CertID == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(int64(d.CertID))
}

func cdnDomainsToAPI(ms []cdnDomainModel) []client.Domain {
	out := make([]client.Domain, 0, len(ms))
	for _, m := range ms {
		out = append(out, cdnDomainToAPI(m, 0))
	}
	return out
}

func cdnDomainToModel(d client.Domain) cdnDomainModel {
	return cdnDomainModel{
		FQDN:       types.StringValue(d.FQDN),
		Subdomain:  types.StringValue(d.Subdomain),
		TLS:        types.BoolValue(d.TLS),
		CertID:     cdnDomainCertID(d),
		ID:         types.StringValue(strconv.Itoa(d.ID)),
		Status:     types.StringValue(d.Status.String()),
		TXTRecord:  types.StringValue(d.TXTRecord),
		VerifiedAt: timePtrToTF(d.VerifiedAt),
		IsCDN:      types.BoolValue(d.IsCDN),
	}
}

// cdnOrderedOrigins returns origins in prior order by name, then new ones.
func cdnOrderedOrigins(prior []cdnOriginModel, server []client.ServiceOrigin) []cdnOriginModel {
	byName := make(map[string]client.ServiceOrigin, len(server))
	for _, o := range server {
		byName[o.Name] = o
	}

	out := make([]cdnOriginModel, 0, len(server))
	used := make(map[string]bool, len(server))
	for _, p := range prior {
		name := p.Name.ValueString()
		if o, ok := byName[name]; ok && !used[name] {
			out = append(out, cdnOriginToModel(o, &p))
			used[name] = true
		}
	}
	for _, o := range server {
		if !used[o.Name] {
			out = append(out, cdnOriginToModel(o, nil))
			used[o.Name] = true
		}
	}
	return out
}

// cdnDomainKey identifies a domain by fqdn and subdomain.
func cdnDomainKey(fqdn, subdomain string) string { return fqdn + "\x00" + subdomain }

// cdnOrderedDomains returns domains in prior order by fqdn+subdomain, then new
// ones. The generated CDN domain (IsCDN) is skipped.
func cdnOrderedDomains(prior []cdnDomainModel, server []client.Domain) []cdnDomainModel {
	filtered := make([]client.Domain, 0, len(server))
	for _, d := range server {
		if d.IsCDN {
			continue
		}
		filtered = append(filtered, d)
	}
	server = filtered

	byKey := make(map[string]client.Domain, len(server))
	for _, d := range server {
		byKey[cdnDomainKey(d.FQDN, d.Subdomain)] = d
	}

	out := make([]cdnDomainModel, 0, len(server))
	used := make(map[string]bool, len(server))
	for _, p := range prior {
		k := cdnDomainKey(p.FQDN.ValueString(), p.Subdomain.ValueString())
		if d, ok := byKey[k]; ok && !used[k] {
			out = append(out, cdnDomainToModel(d))
			used[k] = true
		}
	}
	for _, d := range server {
		k := cdnDomainKey(d.FQDN, d.Subdomain)
		if !used[k] {
			out = append(out, cdnDomainToModel(d))
			used[k] = true
		}
	}
	return out
}

func cdnHasS3Origin(origins []client.ServiceOrigin) bool {
	for _, o := range origins {
		if o.BackendType == client.OriginBackendS3 {
			return true
		}
	}
	return false
}

// cdnS3SecretsToSend returns the configured S3 secrets to write, by origin name.
// A secret is sent unless state has the origin with the same access key id and
// secret version. The API keeps the stored secret when it gets "".
func cdnS3SecretsToSend(config, state []cdnOriginModel) map[string]string {
	prior := make(map[string]*cdnOriginS3Model, len(state))
	for _, o := range state {
		if o.S3 != nil {
			prior[o.Name.ValueString()] = o.S3
		}
	}

	out := map[string]string{}
	for _, o := range config {
		if o.S3 == nil || o.S3.SecretWO.IsNull() || o.S3.SecretWO.IsUnknown() {
			continue
		}
		name := o.Name.ValueString()
		if p, ok := prior[name]; ok && p.AccessKeyID.Equal(o.S3.AccessKeyID) && p.SecretWOVersion.Equal(o.S3.SecretWOVersion) {
			continue
		}
		out[name] = o.S3.SecretWO.ValueString()
	}
	return out
}

// cdnSetS3Secrets writes secrets into the S3 origins they belong to.
func cdnSetS3Secrets(origins []client.ServiceOrigin, secrets map[string]string) {
	for i := range origins {
		if s, ok := secrets[origins[i].Name]; ok && origins[i].S3 != nil {
			origins[i].S3.SecretAccessKey = s
		}
	}
}

// cdnCheckS3Origins reports an S3 origin the API stored as http, which an API
// without S3 support does with the fields it does not know.
func cdnCheckS3Origins(planned, stored []client.ServiceOrigin) error {
	byName := make(map[string]client.ServiceOrigin, len(stored))
	for _, o := range stored {
		byName[o.Name] = o
	}
	for _, p := range planned {
		if p.BackendType != client.OriginBackendS3 {
			continue
		}
		if o, ok := byName[p.Name]; !ok || o.BackendType != client.OriginBackendS3 || o.S3 == nil {
			return fmt.Errorf("the API does not support S3 origins: origin %q was not stored as an S3 origin", p.Name)
		}
	}
	return nil
}

// cdnOriginsChanged reports whether the desired origin set differs from state.
func cdnOriginsChanged(state, plan []cdnOriginModel) bool {
	// DeepEqual, since S3 is a pointer
	return !reflect.DeepEqual(cdnOriginsToAPI(state), cdnOriginsToAPI(plan))
}

type cdnDomainUpdate struct {
	id   int
	plan cdnDomainModel
}

type cdnDomainPlan struct {
	toAdd    []cdnDomainModel
	toUpdate []cdnDomainUpdate
	toDelete []int
}

// cdnDiffDomains diffs plan and state domains by fqdn+subdomain into adds,
// deletes and tls/cert_id updates. A subdomain change is a delete plus an add.
func cdnDiffDomains(state, plan []cdnDomainModel) cdnDomainPlan {
	type stateEntry struct {
		id int
		m  cdnDomainModel
	}
	stateByKey := make(map[string]stateEntry, len(state))
	for _, s := range state {
		id, _ := strconv.Atoi(s.ID.ValueString())
		stateByKey[cdnDomainKey(s.FQDN.ValueString(), s.Subdomain.ValueString())] = stateEntry{id: id, m: s}
	}

	var out cdnDomainPlan
	planKeys := make(map[string]bool, len(plan))
	for _, p := range plan {
		k := cdnDomainKey(p.FQDN.ValueString(), p.Subdomain.ValueString())
		planKeys[k] = true
		s, ok := stateByKey[k]
		if !ok {
			out.toAdd = append(out.toAdd, p)
			continue
		}
		if cdnDomainFieldsChanged(s.m, p) {
			// never send an unknown cert_id as 0: with TLS on, the API reads that
			// as "detach and issue ACME"
			if p.CertID.IsUnknown() {
				p.CertID = s.m.CertID
			}
			out.toUpdate = append(out.toUpdate, cdnDomainUpdate{id: s.id, plan: p})
		}
	}
	for _, s := range state {
		if !planKeys[cdnDomainKey(s.FQDN.ValueString(), s.Subdomain.ValueString())] {
			id, _ := strconv.Atoi(s.ID.ValueString())
			out.toDelete = append(out.toDelete, id)
		}
	}
	return out
}

// cdnDomainFieldsChanged reports whether mutable domain fields differ. Unknown values count as unchanged.
func cdnDomainFieldsChanged(state, plan cdnDomainModel) bool {
	if !plan.TLS.IsUnknown() && plan.TLS != state.TLS {
		return true
	}
	if !plan.Subdomain.IsUnknown() && plan.Subdomain != state.Subdomain {
		return true
	}
	// cert_id is only managed when set
	if !plan.CertID.IsUnknown() && !plan.CertID.IsNull() && plan.CertID != state.CertID {
		return true
	}
	return false
}
