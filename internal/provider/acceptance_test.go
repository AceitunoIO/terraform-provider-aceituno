package provider_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/client"
)

func accPreCheck(t *testing.T) *client.Client {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1, ACEITUNO_ENDPOINT and ACEITUNO_API_KEY to run the acceptance tests")
	}
	endpoint, key := os.Getenv("ACEITUNO_ENDPOINT"), os.Getenv("ACEITUNO_API_KEY")
	if endpoint == "" || key == "" {
		t.Fatal("ACEITUNO_ENDPOINT and ACEITUNO_API_KEY must be set to run the acceptance tests")
	}
	return client.New(endpoint, key, "acceptance")
}

func TestAccEverythingOfAnAccount(t *testing.T) {
	api := accPreCheck(t)
	name := fmt.Sprintf("tf-acc-%d", time.Now().UnixNano())
	var sourceID, destinationID string

	config := func(sourceName, url string, filter string) string {
		return fmt.Sprintf(`
provider "aceituno" {}

resource "aceituno_source" "stripe" {
  name = %q
}

resource "aceituno_signature_check" "stripe" {
  source_id     = aceituno_source.stripe.id
  provider_name = "stripe"
  secret        = "whsec_acceptance"
}

resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = %q
  %s
}

resource "aceituno_source" "audit" {
  name = "%s-audit"
}

resource "aceituno_destination" "audit" {
  source_id  = aceituno_source.audit.id
  url        = "https://example.com/audit"
  rate_limit = 5
}
`, sourceName, url, filter, sourceName)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if _, err := api.GetSource(context.Background(), sourceID); !client.IsNotFound(err) {
				return fmt.Errorf("the source is still there (%v)", err)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(name, "https://example.com/hooks", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_source.stripe", "name", name),
					resource.TestMatchResourceAttr("aceituno_source.stripe", "ingest_url", regexp.MustCompile(`/ingest/.+`)),
					resource.TestCheckResourceAttr("aceituno_signature_check.stripe", "provider_name", "stripe"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "url", "https://example.com/hooks"),
					resource.TestCheckResourceAttrSet("aceituno_destination.app", "rate_limit"),
					resource.TestCheckResourceAttr("aceituno_destination.audit", "rate_limit", "5"),
					resource.TestCheckResourceAttrSet("aceituno_destination.app", "signing_secret"),
					capture("aceituno_source.stripe", "id", &sourceID),
					capture("aceituno_destination.app", "id", &destinationID),
				),
			},
			{
				Config: config(name+"-live", "https://example.com/v2/hooks", `
  timeout_ms = 5000
  retries    = 2
  filter = {
    field  = "body:type"
    values = ["invoice.paid", "invoice.failed"]
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_source.stripe", "name", name+"-live"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "url", "https://example.com/v2/hooks"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "timeout_ms", "5000"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "retries", "2"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "filter.field", "body:type"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "filter.values.#", "2"),
				),
			},
			{
				Config: config(name+"-live", "https://example.com/v2/hooks", `
  timeout_ms = 5000
  retries    = 2`),
				Check: resource.TestCheckNoResourceAttr("aceituno_destination.app", "filter.field"),
			},
			{
				ResourceName:      "aceituno_source.stripe",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "aceituno_destination.app",
				ImportState:       true,
				ImportStateIdFunc: importID("aceituno_destination.app", "source_id", "id"),
				ImportStateVerify: true,
			},
			{
				ResourceName:            "aceituno_signature_check.stripe",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret"},
			},
		},
	})
}
