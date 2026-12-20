// Command terraform-provider-miniflux is the Terraform provider for Miniflux
// (miniflux.app), built on the official Go client miniflux.app/v2/client.
package main

import (
	"context"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/sanchpet/terraform-provider-miniflux/internal/provider"
)

// version is set at release time via -ldflags by GoReleaser.
var version = "dev"

func main() {
	if err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/sanchpet/miniflux",
	}); err != nil {
		log.Fatal(err)
	}
}
