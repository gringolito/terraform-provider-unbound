package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/gringolito/terraform-provider-unbound/provider"
)

var version = "dev"

func main() {
	debug := flag.Bool("debug", false, "set to true to run the provider with support for debuggers like delve")

	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/gringolito/unbound",
		Debug:   *debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
