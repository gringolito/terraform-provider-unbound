package provider_test

import (
	"crypto/tls"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/gringolito/terraform-provider-unbound/testserver"
)

func clientCertificateProvider(server service, certificate, key string) string {
	return fmt.Sprintf("provider \"unbound\" {\n%s%s%s%s%s}\n",
		attribute("address", server.address), attribute("token", server.token),
		attribute("ca_certificate", server.ca), attribute("client_certificate", certificate),
		attribute("client_key", key))
}

func TestAccProviderClientCertificate(t *testing.T) {
	clearEnvironment(t)

	for _, version := range []struct {
		name    string
		version uint16
	}{{"TLS 1.2", tls.VersionTLS12}, {"TLS 1.3", tls.VersionTLS13}} {
		t.Run(version.name, func(t *testing.T) {
			server := newService(t, testserver.RequireClientCertificate(), testserver.MaxTLSVersion(version.version))
			_, otherCertificate, otherKey := testserver.NewClientCertificate(t)
			zone := stubZoneConfig("certificate.example", "192.0.2.53")
			refused := func(certificate, key, want string) resource.TestStep {
				return resource.TestStep{
					Config:      clientCertificateProvider(server, certificate, key) + zone,
					ExpectError: regexp.MustCompile(want),
				}
			}

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				CheckDestroy:             server.hasStubZone(t, "certificate.example"),
				Steps: []resource.TestStep{
					refused("", "",
						`(?s)requires\s+a\s+client\s+certificate.*client_certificate.*UNBOUND_CLIENT_KEY`),
					refused(otherCertificate, otherKey,
						`(?s)refused\s+the\s+client\s+certificate.*client_certificate`),
					refused(server.clientCertificate, "",
						`(?s)Missing\s+client\s+key.*client_key.*UNBOUND_CLIENT_KEY`),
					refused("", server.clientKey,
						`(?s)Missing\s+client\s+certificate.*client_certificate.*UNBOUND_CLIENT_CERTIFICATE`),
					refused(server.clientKey, server.clientCertificate, `Invalid\s+client\s+certificate`),
					refused(server.clientCertificate, otherKey, `Invalid\s+client\s+key`),
					{
						Config: server.config(zone),
						Check:  server.hasStubZone(t, "certificate.example", "192.0.2.53"),
					},
				},
			})
		})
	}
}

func TestAccProviderClientCertificateFromEnvironment(t *testing.T) {
	clearEnvironment(t)

	server := newService(t, testserver.RequireClientCertificate())
	t.Setenv("UNBOUND_ADDRESS", server.address)
	t.Setenv("UNBOUND_TOKEN", server.token)
	t.Setenv("UNBOUND_CA_CERTIFICATE", server.ca)
	t.Setenv("UNBOUND_CLIENT_CERTIFICATE", server.clientCertificate)
	t.Setenv("UNBOUND_CLIENT_KEY", server.clientKey)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "certificate-environment.example"),
		Steps: []resource.TestStep{{
			Config: stubZoneConfig("certificate-environment.example", "192.0.2.53"),
			Check:  server.hasStubZone(t, "certificate-environment.example", "192.0.2.53"),
		}},
	})
}
