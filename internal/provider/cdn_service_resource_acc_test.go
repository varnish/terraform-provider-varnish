// Copyright (c) Varnish Software AB
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/varnish/terraform-provider-varnish/internal/client"
)

func serviceConfig(fqdn, host string) string {
	return fmt.Sprintf(`
resource "varnish_cdn_service" "test" {
  domain {
    fqdn = %[1]q
    tls  = true
  }
  origin {
    name       = "default"
    host       = %[2]q
    port       = 80
    is_default = true
  }
}
`, fqdn, host)
}

func serviceConfigWithSettings(fqdn, host string) string {
	return fmt.Sprintf(`
resource "varnish_cdn_service" "test" {
  domain {
    fqdn = %[1]q
    tls  = true
  }
  origin {
    name       = "default"
    host       = %[2]q
    port       = 80
    is_default = true
  }
  settings = {
    general = {
      uncacheable = true
    }
  }
}
`, fqdn, host)
}

const (
	testS3OriginName      = "s3"
	testS3Bucket          = "tf-acc-test-bucket"
	testS3Region          = "eu-north-1"
	testS3Host            = testS3Bucket + ".s3." + testS3Region + ".amazonaws.com"
	testS3AccessKeyID     = "tf-acc-access-key-id"
	testS3SecretAccessKey = "tf-acc-secret-access-key"
	testLocationKind      = "country"
	testLocationEnv       = "VARNISH_TEST_LOCATION"
)

// serviceConfigWithS3 adds an s3 origin next to the default http origin, with
// credentials at secret version keysVersion, or none when it is 0. Nothing
// probes the bucket on create or update, so a made-up bucket works.
func serviceConfigWithS3(fqdn, host, indexDocument string, keysVersion int) string {
	keys := ""
	if keysVersion > 0 {
		keys = fmt.Sprintf("      access_key_id                = %q\n      secret_access_key_wo         = %q\n"+
			"      secret_access_key_wo_version = %d\n", testS3AccessKeyID, testS3SecretAccessKey, keysVersion)
	}
	return fmt.Sprintf(`
resource "varnish_cdn_service" "test" {
  domain {
    fqdn = %[1]q
    tls  = true
  }
  origin {
    name       = "default"
    host       = %[2]q
    port       = 80
    is_default = true
  }
  origin {
    name         = %[3]q
    host         = %[4]q
    enable_tls   = true
    backend_type = "s3"
    s3 {
      bucket         = %[5]q
      region         = %[6]q
      index_document = %[7]q
%[8]s    }
  }
}
`, fqdn, host, testS3OriginName, testS3Host, testS3Bucket, testS3Region, indexDocument, keys)
}

func serviceConfigWithHSTS(fqdn, host string, hsts bool) string {
	return fmt.Sprintf(`
resource "varnish_cdn_service" "test" {
  domain {
    fqdn = %[1]q
    tls  = true
  }
  origin {
    name       = "default"
    host       = %[2]q
    port       = 80
    is_default = true
  }
  settings = {
    security = {
      hsts = %[3]t
    }
  }
}
`, fqdn, host, hsts)
}

func serviceConfigWithLocations(fqdn, host string, locations ...string) string {
	quoted := make([]string, 0, len(locations))
	for _, l := range locations {
		quoted = append(quoted, strconv.Quote(l))
	}
	return fmt.Sprintf(`
resource "varnish_cdn_service" "test" {
  domain {
    fqdn = %[1]q
    tls  = true
  }
  origin {
    name       = "default"
    host       = %[2]q
    port       = 80
    is_default = true
  }
  locations = [%[3]s]
}
`, fqdn, host, strings.Join(quoted, ", "))
}

const locationsDataSourceConfig = `
data "varnish_cdn_locations" "test" {}
`

// allOptionsServiceConfig sets every field and every wizard setting at its
// default, to prove the document round-trips without drift.
func allOptionsServiceConfig(fqdn, host string) string {
	return fmt.Sprintf(`
resource "varnish_cdn_service" "test" {
  deployed = true

  domain {
    fqdn      = %[1]q
    subdomain = ""
    tls       = true
  }

  origin {
    name               = "default"
    host               = %[2]q
    port               = 80
    enable_tls         = false
    allow_insecure_tls = false
    host_header        = ""
    is_default         = true
  }

  settings = {
    general = {
      allow_methods                  = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "CONNECT", "OPTIONS", "TRACE"]
      uncacheable                    = false
      enable_cacheable_ttl_override  = true
      cacheable_ttl_override         = "10m"
      enable_error_code_ttl_override = true
      error_code_ttl_override        = "10m"
      uncacheable_ttl                = "1m"
      first_byte_timeout             = "10s"
      websocket                      = "disable"
      allow_body_with_get            = false
      url_decode_reserved            = "enabled"
      max_req_body_size              = "10m"
      chunked_body                   = { action = "deny" }
      sharding                       = { enable = false, hash_source = "url" }
      backend_retry                  = false
      enable_url_rewrite             = false
      url_rewrite                    = "/"
    }

    high_availability = {
      enable_stale_if_error = true
      stale_if_error = {
        keep_stale_duration = "10m"
        stale_revive        = { enable = true, ttl = "1m", grace = "10m" }
      }
    }

    query_params = { remove_query_parameters = { action = "sort" } }

    headers = {
      on_auth_header             = { action = "pass" }
      unset_headers_for_delivery = []
      hash_headers               = []
      set_backend_headers        = []
      set_headers_for_delivery   = []
      true_client_ip             = false
    }

    cookies = {
      on_cookie     = { action = "remove", allow_list = [], allow_wordpress_cookies = false, allow_drupal_cookies = false }
      on_set_cookie = { action = "pass", allow_list = [], deny_list = [] }
    }

    security = {
      https_redirect            = true
      hsts                      = true
      bot_verify_settings       = "enabled"
      enable_hotlink_protection = false
      hotlink_protection        = { friends = [] }
      asn_filter = {
        enable              = false
        allow_verified_bots = true
        action              = "404"
        type                = "country_deny_list"
        country_deny_list   = []
        country_allow_list  = []
        asn_deny_list       = []
        asn_allow_list      = []
      }
      bot_protection = { vpow = false, mode = "both", captcha_ttl = "1h" }
      waf = {
        enable       = false
        mode         = "deny"
        owasp        = false
        atomic       = false
        skip_rule_id = []
        bypass       = { enable = false, acl = [] }
      }
      allow_list = { enable = false, acl = [] }
      deny_list  = { enable = false, action = "403", acl = [] }
      ratelimit = {
        enable              = false
        client_rate         = 2
        client_credit_limit = "1m"
        fetch_rate          = 1
        fetch_credit_limit  = "1m"
      }
    }

    optimisation = {
      imageopt = {
        webp    = true
        quality = 80
        imagetrans = {
          enable             = false
          width_param        = "width"
          height_param       = "height"
          allowed_dimensions = []
          allowed_widths     = []
          allowed_heights    = []
        }
      }
    }

    overrides = []
  }
}
`, fqdn, host)
}

func TestAccService_basic(t *testing.T) {
	fqdn := acctest.RandomWithPrefix("tf-acc") + ".example.com"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: serviceConfig(fqdn, "nginx-1.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("varnish_cdn_service.test", "id"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "domain.0.fqdn", fqdn),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.0.name", "default"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.0.port", "80"),
					resource.TestCheckResourceAttrSet("varnish_cdn_service.test", "origin_secret"),
					resource.TestCheckResourceAttrSet("varnish_cdn_service.test", "status"),
					testAccCheckServiceExists("varnish_cdn_service.test"),
				),
			},
			{
				ResourceName:      "varnish_cdn_service.test",
				ImportState:       true,
				ImportStateVerify: true,
				// verification runs async and can change between reads
				ImportStateVerifyIgnore: []string{
					"domain.0.verified_at",
					"domain.0.status",
				},
			},
		},
	})
}

func TestAccService_updateOriginAndSettings(t *testing.T) {
	fqdn := acctest.RandomWithPrefix("tf-acc") + ".example.com"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: serviceConfig(fqdn, "nginx-1.example.com"),
				Check:  resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.0.host", "nginx-1.example.com"),
			},
			{
				Config: serviceConfigWithSettings(fqdn, "nginx-2.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.0.host", "nginx-2.example.com"),
					testAccCheckWizardSetting("varnish_cdn_service.test", "general.uncacheable", true),
				),
			},
		},
	})
}

func TestAccService_allOptionsIdempotent(t *testing.T) {
	fqdn := acctest.RandomWithPrefix("tf-acc") + ".example.com"
	cfg := allOptionsServiceConfig(fqdn, "nginx-1.example.com")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  testAccCheckServiceExists("varnish_cdn_service.test"),
			},
			{
				Config:   cfg,
				PlanOnly: true,
			},
		},
	})
}

func TestAccService_s3Origin(t *testing.T) {
	fqdn := acctest.RandomWithPrefix("tf-acc") + ".example.com"
	cfg := serviceConfigWithS3(fqdn, "nginx-1.example.com", "index.html", 0)
	cfgKeys := serviceConfigWithS3(fqdn, "nginx-1.example.com", "default.html", 1)
	cfgSameVersion := serviceConfigWithS3(fqdn, "nginx-1.example.com", "home.html", 1)
	cfgNewVersion := serviceConfigWithS3(fqdn, "nginx-1.example.com", "home.html", 2)
	const s3Origin = "origin.1."

	keysAt := func(version string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.access_key_id", testS3AccessKeyID),
			resource.TestCheckNoResourceAttr("varnish_cdn_service.test", s3Origin+"s3.secret_access_key_wo"),
			resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.secret_access_key_wo_version", version),
		)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceDestroyed,
		// write-only attributes
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckServiceExists("varnish_cdn_service.test"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.#", "2"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"name", testS3OriginName),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"host", testS3Host),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"backend_type", client.OriginBackendS3),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"enable_tls", "true"),
					resource.TestCheckNoResourceAttr("varnish_cdn_service.test", s3Origin+"port"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.bucket", testS3Bucket),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.region", testS3Region),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.provider", client.S3ProviderAWS),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.index_document", "index.html"),
					resource.TestCheckNoResourceAttr("varnish_cdn_service.test", s3Origin+"s3.access_key_id"),
				),
			},
			{
				Config:   cfg,
				PlanOnly: true,
			},
			{
				ResourceName:      "varnish_cdn_service.test",
				ImportState:       true,
				ImportStateVerify: true,
				// verification runs async and can change between reads
				ImportStateVerifyIgnore: []string{
					"domain.0.verified_at",
					"domain.0.status",
				},
			},
			{
				Config: cfgKeys,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.index_document", "default.html"),
					keysAt("1"),
				),
			},
			{
				Config:   cfgKeys,
				PlanOnly: true,
			},
			{
				// same version: the secret is not sent again
				Config: cfgSameVersion,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", s3Origin+"s3.index_document", "home.html"),
					keysAt("1"),
				),
			},
			{
				Config:   cfgSameVersion,
				PlanOnly: true,
			},
			{
				Config: cfgNewVersion,
				Check:  keysAt("2"),
			},
			{
				Config:   cfgNewVersion,
				PlanOnly: true,
			},
			{
				Config: serviceConfig(fqdn, "nginx-1.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.#", "1"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "origin.0.backend_type", client.OriginBackendHTTP),
				),
			},
		},
	})
}

func TestAccService_hsts(t *testing.T) {
	fqdn := acctest.RandomWithPrefix("tf-acc") + ".example.com"
	on := serviceConfigWithHSTS(fqdn, "nginx-1.example.com", true)
	off := serviceConfigWithHSTS(fqdn, "nginx-1.example.com", false)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: off,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "settings.security.hsts", "false"),
					testAccCheckWizardSetting("varnish_cdn_service.test", "security.hsts", false),
				),
			},
			{
				Config:   off,
				PlanOnly: true,
			},
			{
				Config: on,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "settings.security.hsts", "true"),
					testAccCheckWizardSetting("varnish_cdn_service.test", "security.hsts", true),
				),
			},
			{
				Config:   on,
				PlanOnly: true,
			},
		},
	})
}

func TestAccService_locations(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance tests skipped unless env %q set", resource.EnvTfAcc)
	}
	testAccPreCheck(t)
	location := testAccLocation(t)
	fqdn := acctest.RandomWithPrefix("tf-acc") + ".example.com"
	chosen := serviceConfigWithLocations(fqdn, "nginx-1.example.com", location)
	unrestricted := serviceConfigWithLocations(fqdn, "nginx-1.example.com")
	var serviceID int

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: locationsDataSourceConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith("data.varnish_cdn_locations.test", "locations.#", func(v string) error {
						if v == "0" {
							return fmt.Errorf("want at least one location, got none")
						}
						return nil
					}),
					resource.TestCheckResourceAttrSet("data.varnish_cdn_locations.test", "locations.0.name"),
					resource.TestCheckResourceAttrSet("data.varnish_cdn_locations.test", "locations.0.kind"),
				),
			},
			{
				Config: unrestricted,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "locations.#", "0"),
					func(s *terraform.State) (err error) {
						serviceID, err = serviceIDFromState(s, "varnish_cdn_service.test")
						return err
					},
				),
			},
			{
				PreConfig: func() { testAccSkipUnlessAvailable(t, serviceID, location) },
				Config:    chosen,
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckServiceExists("varnish_cdn_service.test"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "locations.#", "1"),
					resource.TestCheckTypeSetElemAttr("varnish_cdn_service.test", "locations.*", location),
					resource.TestCheckResourceAttrSet("varnish_cdn_service.test", "location_state"),
				),
			},
			{
				Config:   chosen,
				PlanOnly: true,
			},
			{
				Config: serviceConfig(fqdn, "nginx-1.example.com"),
				Check:  resource.TestCheckResourceAttr("varnish_cdn_service.test", "locations.#", "1"),
			},
			{
				Config:   serviceConfig(fqdn, "nginx-1.example.com"),
				PlanOnly: true,
			},
			{
				Config: chosen,
				// recreate to cover create with locations
				Taint: []string{"varnish_cdn_service.test"},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckServiceExists("varnish_cdn_service.test"),
					resource.TestCheckResourceAttr("varnish_cdn_service.test", "locations.#", "1"),
					resource.TestCheckTypeSetElemAttr("varnish_cdn_service.test", "locations.*", location),
				),
			},
			{
				Config: unrestricted,
				Check:  resource.TestCheckResourceAttr("varnish_cdn_service.test", "locations.#", "0"),
			},
			{
				Config:   unrestricted,
				PlanOnly: true,
			},
		},
	})
}

// testLocationName keeps a location name safe to put in an HCL string.
var testLocationName = regexp.MustCompile(`^[A-Za-z0-9 _.-]+$`)

// testAccLocation picks the env override, else the first country, else the first location.
func testAccLocation(t *testing.T) string {
	if name := os.Getenv(testLocationEnv); name != "" {
		if !testLocationName.MatchString(name) {
			t.Fatalf("%s %q must match %s", testLocationEnv, name, testLocationName)
		}
		return name
	}
	locations, err := testAccClient().ListLocations(context.Background())
	if client.IsNotFound(err) {
		t.Skip("the API has no location support: skipping the locations test")
	}
	if err != nil {
		t.Fatalf("failed to list locations: %v", err)
	}
	locations = slices.DeleteFunc(locations, func(l client.LocationRef) bool { return !testLocationName.MatchString(l.Name) })
	if len(locations) == 0 {
		t.Skip("the API lists no locations to choose: skipping the locations test")
	}
	for _, l := range locations {
		if l.Kind == testLocationKind {
			return l.Name
		}
	}
	return locations[0].Name
}

// testAccSkipUnlessAvailable skips when the API would refuse to serve the service from location now.
func testAccSkipUnlessAvailable(t *testing.T, serviceID int, location string) {
	locs, err := testAccClient().GetServiceLocations(context.Background(), serviceID)
	if err != nil {
		t.Fatalf("failed to read the locations of service %d: %v", serviceID, err)
	}
	if locs.Reason != "" {
		t.Skipf("service %d cannot choose locations (%q): skipping the locations test", serviceID, locs.Reason)
	}
	available := slices.ContainsFunc(locs.Available, func(a client.LocationAvailability) bool {
		return a.Available && strings.EqualFold(a.Name, strings.TrimSpace(location))
	})
	if !available {
		t.Skipf("location %q is not available now: skipping the locations test, or set %s to another location", location, testLocationEnv)
	}
}

// testAccCheckServiceExists confirms the service exists in the API.
func testAccCheckServiceExists(resourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := serviceIDFromState(s, resourceName)
		if err != nil {
			return err
		}
		if _, err := testAccClient().GetService(context.Background(), id); err != nil {
			return fmt.Errorf("service %d not found via the API: %w", id, err)
		}
		return nil
	}
}

// testAccCheckWizardSetting confirms a wizard field has the expected value in the API.
func testAccCheckWizardSetting(resourceName, dottedPath string, want any) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := serviceIDFromState(s, resourceName)
		if err != nil {
			return err
		}
		got, err := getWizardSettingFromAPI(id, dottedPath)
		if err != nil {
			return err
		}
		if !jsonEqual(got, want) {
			return fmt.Errorf("wizard %s = %v, want %v", dottedPath, got, want)
		}
		return nil
	}
}

// testAccCheckServiceDestroyed verifies every service in prior state is gone.
func testAccCheckServiceDestroyed(s *terraform.State) error {
	for name, rs := range s.RootModule().Resources {
		if rs.Type != "varnish_cdn_service" {
			continue
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("%s: invalid id %q", name, rs.Primary.ID)
		}
		_, err = testAccClient().GetService(context.Background(), id)
		if err == nil {
			return fmt.Errorf("service %d still exists after destroy", id)
		}
		if !client.IsNotFound(err) {
			return fmt.Errorf("unexpected error checking destroyed service %d: %w", id, err)
		}
	}
	return nil
}

func serviceIDFromState(s *terraform.State, resourceName string) (int, error) {
	rs, ok := s.RootModule().Resources[resourceName]
	if !ok {
		return 0, fmt.Errorf("resource %s not found in state", resourceName)
	}
	return strconv.Atoi(rs.Primary.ID)
}
