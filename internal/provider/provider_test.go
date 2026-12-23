package provider_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/AceitunoIO/terraform-provider-aceituno/internal/provider"
)

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"aceituno": providerserver.NewProtocol6WithError(provider.New("test")()),
}

func providerBlock(api *fakeAPI) string {
	return fmt.Sprintf(`
provider "aceituno" {
  endpoint = %q
  api_key  = %q
}
`, api.url(), testKey)
}

func capture(address, attribute string, into *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		found, ok := state.RootModule().Resources[address]
		if !ok {
			return fmt.Errorf("%s is not in the state", address)
		}
		*into = found.Primary.Attributes[attribute]
		return nil
	}
}

func importID(address string, attributes ...string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		found := state.RootModule().Resources[address].Primary.Attributes
		id := ""
		for i, attribute := range attributes {
			if i > 0 {
				id += "/"
			}
			id += found[attribute]
		}
		return id, nil
	}
}

func TestProviderNeedsAnAPIKey(t *testing.T) {
	t.Setenv("ACEITUNO_API_KEY", "")
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      fmt.Sprintf(`provider "aceituno" { endpoint = %q }`+"\n"+`resource "aceituno_source" "s" { name = "Stripe" }`, api.url()),
			ExpectError: regexp.MustCompile(`(?s)API key.*ACEITUNO_API_KEY`),
		}},
	})
}

func TestProviderReadsTheEnvironment(t *testing.T) {
	api := newFakeAPI(t)
	t.Setenv("ACEITUNO_ENDPOINT", api.url())
	t.Setenv("ACEITUNO_API_KEY", testKey)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: `provider "aceituno" {}` + "\n" + `resource "aceituno_source" "s" { name = "Stripe" }`,
			Check:  resource.TestCheckResourceAttr("aceituno_source.s", "name", "Stripe"),
		}},
	})
}

func TestProviderShowsWhyTheKeyWasRefused(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "aceituno" {
  endpoint = %q
  api_key  = "ace_wrong"
}
resource "aceituno_source" "s" { name = "Stripe" }
`, api.url()),
			ExpectError: regexp.MustCompile(`invalid_api_key`),
		}},
	})
}

func TestSourceLifecycle(t *testing.T) {
	api := newFakeAPI(t)
	var id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(api) + `resource "aceituno_source" "stripe" { name = "Stripe" }`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_source.stripe", "name", "Stripe"),
					resource.TestCheckResourceAttrSet("aceituno_source.stripe", "id"),
					resource.TestCheckResourceAttrSet("aceituno_source.stripe", "created_at"),
					capture("aceituno_source.stripe", "id", &id),
					func(state *terraform.State) error {
						got := state.RootModule().Resources["aceituno_source.stripe"].Primary.Attributes["ingest_url"]
						if want := api.url() + "/ingest/" + id; got != want {
							return fmt.Errorf("ingest_url = %q, want %q", got, want)
						}
						return nil
					},
				),
			},
			{
				Config: providerBlock(api) + `resource "aceituno_source" "stripe" { name = "Stripe live" }`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_source.stripe", "name", "Stripe live"),
					func(state *terraform.State) error {
						if got := state.RootModule().Resources["aceituno_source.stripe"].Primary.ID; got != id {
							return fmt.Errorf("the source was replaced: %s became %s", id, got)
						}
						if names := api.sourceNames(); len(names) != 1 || names[0] != "Stripe live" {
							return fmt.Errorf("sources = %v", names)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "aceituno_source.stripe",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if names := api.sourceNames(); len(names) != 0 {
				return fmt.Errorf("sources left behind: %v", names)
			}
			return nil
		},
	})
}

func TestSourceRemovedOutsideTerraformIsCreatedAgain(t *testing.T) {
	api := newFakeAPI(t)
	config := providerBlock(api) + `resource "aceituno_source" "stripe" { name = "Stripe" }`
	var id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config, Check: capture("aceituno_source.stripe", "id", &id)},
			{
				PreConfig: func() { api.removeSource(id) },
				Config:    config,
				Check: func(*terraform.State) error {
					if names := api.sourceNames(); len(names) != 1 {
						return fmt.Errorf("sources = %v", names)
					}
					return nil
				},
			},
		},
	})
}

func TestRenamingToANameInUseShowsTheReason(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerBlock(api) + `
resource "aceituno_source" "a" { name = "Stripe" }
resource "aceituno_source" "b" { name = "GitHub" }
`},
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "a" { name = "Stripe" }
resource "aceituno_source" "b" { name = "stripe" }
`,
				ExpectError: regexp.MustCompile(`source_name_already_exists`),
			},
		},
	})
}

const destinationConfig = `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/hooks"
}
`

func TestDestinationLifecycle(t *testing.T) {
	api := newFakeAPI(t)
	var sourceID, id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(api) + destinationConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_destination.app", "url", "https://example.com/hooks"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "rate_limit", "10"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "max_concurrency", "5"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "timeout_ms", "10000"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "retries", "6"),
					resource.TestCheckResourceAttrPair("aceituno_destination.app", "source_id", "aceituno_source.stripe", "id"),
					resource.TestCheckResourceAttrSet("aceituno_destination.app", "created_at"),
					resource.TestMatchResourceAttr("aceituno_destination.app", "signing_secret", regexp.MustCompile(`^whsec_dst`)),
					resource.TestCheckNoResourceAttr("aceituno_destination.app", "filter.field"),
					capture("aceituno_source.stripe", "id", &sourceID),
					capture("aceituno_destination.app", "id", &id),
				),
			},
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id       = aceituno_source.stripe.id
  url             = "https://example.com/v2/hooks"
  rate_limit      = 20
  max_concurrency = 8
  timeout_ms      = 5000
  retries         = 2
  filter = {
    field  = "body:type"
    values = ["invoice.paid", "invoice.failed"]
  }
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_destination.app", "url", "https://example.com/v2/hooks"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "rate_limit", "20"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "max_concurrency", "8"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "timeout_ms", "5000"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "retries", "2"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "filter.field", "body:type"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "filter.values.#", "2"),
					func(state *terraform.State) error {
						if got := state.RootModule().Resources["aceituno_destination.app"].Primary.ID; got != id {
							return fmt.Errorf("the destination was replaced: %s became %s", id, got)
						}
						if filter := api.filterOf(sourceID, id); filter == nil || filter.Field != "body:type" {
							return fmt.Errorf("filter on the server = %+v", filter)
						}
						return nil
					},
				),
			},
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id       = aceituno_source.stripe.id
  url             = "https://example.com/v2/hooks"
  rate_limit      = 20
  max_concurrency = 8
  timeout_ms      = 5000
  retries         = 2
  filter = {
    field  = "body:type"
    values = ["invoice.paid"]
  }
}
`,
				Check: resource.TestCheckResourceAttr("aceituno_destination.app", "filter.values.#", "1"),
			},
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id       = aceituno_source.stripe.id
  url             = "https://example.com/v2/hooks"
  rate_limit      = 20
  max_concurrency = 8
  timeout_ms      = 5000
  retries         = 2
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("aceituno_destination.app", "filter.field"),
					func(*terraform.State) error {
						if filter := api.filterOf(sourceID, id); filter != nil {
							return fmt.Errorf("the filter stayed on the server: %+v", filter)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "aceituno_destination.app",
				ImportState:       true,
				ImportStateIdFunc: importID("aceituno_destination.app", "source_id", "id"),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAFilterFieldNeedsABodyOrHeaderPrefix(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/hooks"
  filter = {
    field  = "type"
    values = ["invoice.paid"]
  }
}
`,
			ExpectError: regexp.MustCompile(`(?s)body:.*header:`),
		}},
	})
}

func TestAHeaderFilterFieldMustBeLowercase(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/hooks"
  filter = {
    field  = "header:X-GitHub-Event"
    values = ["push"]
  }
}
`,
			ExpectError: regexp.MustCompile(`(?s)lowercase`),
		}},
	})
}

func TestAFilterValueMustNotHaveSpacesAroundIt(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/hooks"
  filter = {
    field  = "body:type"
    values = [" invoice.paid"]
  }
}
`,
			ExpectError: regexp.MustCompile(`(?s)spaces`),
		}},
	})
}

func TestDestinationKeepsTheServerLimitsWhenTheyAreNotSet(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerBlock(api) + destinationConfig},
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "https://example.com/other"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_destination.app", "url", "https://example.com/other"),
					resource.TestCheckResourceAttr("aceituno_destination.app", "rate_limit", "10"),
				),
			},
		},
	})
}

func TestTwoDestinationsOfOneSource(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + destinationConfig + `
resource "aceituno_destination" "backup" {
  source_id = aceituno_source.stripe.id
  url       = "https://backup.example.com/hooks"
}
`,
			Check: resource.TestCheckResourceAttr("aceituno_destination.backup", "url", "https://backup.example.com/hooks"),
		}},
	})
}

func TestADestinationSecretRotatedOutsideTerraformIsRead(t *testing.T) {
	api := newFakeAPI(t)
	var sourceID, id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(api) + destinationConfig,
				Check: resource.ComposeTestCheckFunc(
					capture("aceituno_source.stripe", "id", &sourceID),
					capture("aceituno_destination.app", "id", &id),
				),
			},
			{
				PreConfig: func() { api.rotateSecret(sourceID, id) },
				Config:    providerBlock(api) + destinationConfig,
				Check:     resource.TestCheckResourceAttr("aceituno_destination.app", "signing_secret", "whsec_rotated"),
			},
		},
	})
}

func TestDestinationRemovedOutsideTerraformIsCreatedAgain(t *testing.T) {
	api := newFakeAPI(t)
	var sourceID, id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(api) + destinationConfig,
				Check: resource.ComposeTestCheckFunc(
					capture("aceituno_source.stripe", "id", &sourceID),
					capture("aceituno_destination.app", "id", &id),
				),
			},
			{
				PreConfig: func() { api.removeDestination(sourceID, id) },
				Config:    providerBlock(api) + destinationConfig,
				Check: func(state *terraform.State) error {
					newID := state.RootModule().Resources["aceituno_destination.app"].Primary.ID
					if newID == id || api.destinationOf(sourceID, newID) == nil {
						return fmt.Errorf("the destination was not created again (old %s, new %s)", id, newID)
					}
					return nil
				},
			},
		},
	})
}

func TestAnInvalidDestinationURLShowsTheReason(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_destination" "app" {
  source_id = aceituno_source.stripe.id
  url       = "http://example.com/plain"
}
`,
			ExpectError: regexp.MustCompile(`invalid_url`),
		}},
	})
}

func TestSignatureCheckLifecycle(t *testing.T) {
	api := newFakeAPI(t)
	var sourceID string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_signature_check" "stripe" {
  source_id     = aceituno_source.stripe.id
  provider_name = "stripe"
  secret        = "whsec_1"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("aceituno_signature_check.stripe", "provider_name", "stripe"),
					resource.TestCheckResourceAttrPair("aceituno_signature_check.stripe", "id", "aceituno_source.stripe", "id"),
					capture("aceituno_source.stripe", "id", &sourceID),
					func(*terraform.State) error {
						if got := api.checkOf(sourceID); got != "stripe" {
							return fmt.Errorf("check on the server = %q", got)
						}
						return nil
					},
				),
			},
			{
				Config: providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_signature_check" "stripe" {
  source_id     = aceituno_source.stripe.id
  provider_name = "github"
  secret        = "whsec_2"
}
`,
				Check: func(*terraform.State) error {
					if got := api.checkOf(sourceID); got != "github" {
						return fmt.Errorf("check on the server = %q", got)
					}
					return nil
				},
			},
			{
				ResourceName:            "aceituno_signature_check.stripe",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret"},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if got := api.checkOf(sourceID); got != "" {
				return fmt.Errorf("check left behind: %q", got)
			}
			return nil
		},
	})
}

func TestAnUnknownSignatureProviderIsRejectedBeforeAnyCall(t *testing.T) {
	api := newFakeAPI(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `
resource "aceituno_source" "s" { name = "Stripe" }
resource "aceituno_signature_check" "s" {
  source_id     = aceituno_source.s.id
  provider_name = "paypal"
  secret        = "x"
}
`,
			ExpectError: regexp.MustCompile(`(?s)provider_name.*stripe.*github.*shopify`),
		}},
	})
}

func TestSignatureCheckRemovedOutsideTerraformIsSetAgain(t *testing.T) {
	api := newFakeAPI(t)
	config := providerBlock(api) + `
resource "aceituno_source" "stripe" { name = "Stripe" }
resource "aceituno_signature_check" "stripe" {
  source_id     = aceituno_source.stripe.id
  provider_name = "stripe"
  secret        = "whsec_1"
}
`
	var sourceID string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config, Check: capture("aceituno_source.stripe", "id", &sourceID)},
			{
				PreConfig: func() { api.mu.Lock(); delete(api.checks, sourceID); api.mu.Unlock() },
				Config:    config,
				Check: func(*terraform.State) error {
					if got := api.checkOf(sourceID); got != "stripe" {
						return fmt.Errorf("check on the server = %q", got)
					}
					return nil
				},
			},
		},
	})
}
