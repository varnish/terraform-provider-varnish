// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// An http origin must encode as before, so APIs without S3 support accept it.
func TestServiceOrigin_S3Encoding(t *testing.T) {
	httpOrigin, err := json.Marshal(ServiceOrigin{Name: "o", Host: "h", Port: 443})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, key := range []string{"backendType", `"s3"`} {
		if strings.Contains(string(httpOrigin), key) {
			t.Errorf("http origin carries %s: %s", key, httpOrigin)
		}
	}

	zero := 0
	s3Origin, err := json.Marshal(ServiceOrigin{
		Name: "b", Host: "bucket.s3.eu-north-1.amazonaws.com", BackendType: OriginBackendS3,
		S3: &ServiceOriginS3{Bucket: "bucket", Region: "eu-north-1", Provider: S3ProviderAWS, ErrorDocumentMaxAge: &zero},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{`"backendType":"s3"`, `"errorDocumentMaxAge":0`} {
		if !strings.Contains(string(s3Origin), want) {
			t.Errorf("s3 origin lacks %s: %s", want, s3Origin)
		}
	}
	// an empty secret is omitted, which tells the API to keep the stored one
	if strings.Contains(string(s3Origin), "secretAccessKey") {
		t.Errorf("an empty secret must be omitted: %s", s3Origin)
	}

	var back ServiceOrigin
	if err := json.Unmarshal([]byte(`{"name":"b","backendType":"s3","s3":{"bucket":"bucket","region":"r","provider":"gcp",`+
		`"accessKeyId":"K","indexDocument":"index.html","errorDocumentMaxAge":30}}`), &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.S3 == nil || back.S3.AccessKeyID != "K" || back.S3.Provider != S3ProviderGCP ||
		back.S3.ErrorDocumentMaxAge == nil || *back.S3.ErrorDocumentMaxAge != 30 {
		t.Errorf("decoded = %+v %+v", back, back.S3)
	}
}

func TestServiceLocations_RequestShape(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotBody = nil
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		if r.URL.Path == "/api/v1/cdn/locations" {
			_, _ = w.Write([]byte(`[{"name":"Europe","kind":"region"},{"name":"Sweden","kind":"country","country":"SE"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"locations":[{"name":"Sweden","kind":"country","country":"SE"}],"state":"migrating","available":[]}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	ctx := context.Background()

	got, err := c.GetServiceLocations(ctx, 7)
	if err != nil {
		t.Fatalf("GetServiceLocations: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/v1/cdn/services/7/locations" {
		t.Errorf("got %s %s", gotMethod, gotPath)
	}
	if len(got.Locations) != 1 || got.Locations[0].Name != "Sweden" || got.State != "migrating" {
		t.Errorf("locations = %+v", got)
	}

	// nil must go out as [], which removes the restriction
	if _, err := c.SetServiceLocations(ctx, 7, nil); err != nil {
		t.Fatalf("SetServiceLocations: %v", err)
	}
	if gotMethod != http.MethodPut || gotPath != "/api/v1/cdn/services/7/locations" || string(gotBody["locations"]) != "[]" {
		t.Errorf("got %s %s %s", gotMethod, gotPath, gotBody["locations"])
	}

	refs, err := c.ListLocations(ctx)
	if err != nil {
		t.Fatalf("ListLocations: %v", err)
	}
	names := []string{}
	for _, r := range refs {
		names = append(names, r.Name)
	}
	if !slices.Equal(names, []string{"Europe", "Sweden"}) || refs[1].Country != "SE" {
		t.Errorf("refs = %+v", refs)
	}
}

func TestCreateService_SendsLocationsOnlyWhenSet(t *testing.T) {
	var gotBody map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(Service{ID: 7})
	}))
	defer srv.Close()
	c := newTestClient(srv)

	if _, err := c.CreateService(context.Background(), ServiceWizard{}); err != nil {
		t.Fatalf("CreateService: %v", err)
	}
	if _, ok := gotBody["locations"]; ok {
		t.Error("no locations must leave the key out, for APIs without location support")
	}

	if _, err := c.CreateService(context.Background(), ServiceWizard{Locations: []string{"Sweden"}}); err != nil {
		t.Fatalf("CreateService: %v", err)
	}
	if string(gotBody["locations"]) != `["Sweden"]` {
		t.Errorf("locations = %s", gotBody["locations"])
	}
}

// Only APIs with S3 support send backendType on origins.
func TestS3Support(t *testing.T) {
	for name, c := range map[string]struct {
		body      string
		supported bool
	}{
		"with backendType":    {`{"origins":[{"name":"o","backendType":"http"}]}`, true},
		"without backendType": {`{"origins":[{"name":"o"}]}`, false},
		"no origins":          {`{"origins":[]}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()

			supported, err := newTestClient(srv).S3Support(context.Background(), 7)
			if err != nil {
				t.Fatalf("S3Support: %v", err)
			}
			if supported != c.supported {
				t.Errorf("supported = %v, want %v", supported, c.supported)
			}
			if gotPath != "/api/v1/cdn/services/7" {
				t.Errorf("path = %q", gotPath)
			}
		})
	}
}
