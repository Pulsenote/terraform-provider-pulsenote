package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// testAccProtoV6ProviderFactories runs the provider in-process for both the
// unit tests (against fakeAPI) and the acceptance tests (against a real API).
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"pulsenote": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccPreCheck skips an acceptance test unless an API key is configured.
// resource.Test already skips without TF_ACC; this keeps `TF_ACC=1 go test`
// from failing on a machine with no key.
func testAccPreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("PULSENOTE_API_KEY") == "" {
		t.Skip("PULSENOTE_API_KEY not set; acceptance tests need a real Pulsenote account")
	}
}
