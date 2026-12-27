package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/provider"
)

// Run "go generate" to format example terraform files and generate the docs
// for the registry/website.

//go:generate terraform fmt -recursive ./examples/
//go:generate go tool tfplugindocs generate -provider-name pulsenote

// version is set by goreleaser at release time.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/pulsenote/pulsenote",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
