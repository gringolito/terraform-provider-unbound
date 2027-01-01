package provider

import (
	"crypto/tls"
	"crypto/x509"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/gringolito/terraform-provider-unbound/client"
)

const clientCertificateAdvice = "Set `client_certificate` and `client_key`, or the " + clientCertificateEnv +
	" and " + clientKeyEnv + " environment variables, to a certificate that the service trusts and its key"

// clientCertificateOptions returns how the client authenticates with the configured certificate, if
// any. Its diagnostics never quote either value, because a value in the wrong one may be the key.
func clientCertificateOptions(config providerModel) ([]client.Option, diag.Diagnostics) {
	var diags diag.Diagnostics

	certificate := valueOrEnv(config.ClientCertificate, clientCertificateEnv)
	key := valueOrEnv(config.ClientKey, clientKeyEnv)
	opts := make([]client.Option, 0, 2)
	opts = append(opts, client.WithClientCertificateAdvice(clientCertificateAdvice))

	switch {
	case certificate == "" && key == "":
		return opts, nil
	case key == "":
		diags.AddAttributeError(path.Root("client_key"), "Missing client key",
			"A client certificate is set without its key. Set `client_key` or the "+clientKeyEnv+
				" environment variable.")

		return nil, diags
	case certificate == "":
		diags.AddAttributeError(path.Root("client_certificate"), "Missing client certificate",
			"A client key is set without its certificate. Set `client_certificate` or the "+clientCertificateEnv+
				" environment variable.")

		return nil, diags
	}

	if !x509.NewCertPool().AppendCertsFromPEM([]byte(certificate)) {
		diags.AddAttributeError(path.Root("client_certificate"), "Invalid client certificate",
			"`client_certificate`, or the "+clientCertificateEnv+" environment variable, has no certificate in "+
				"PEM format.")

		return nil, diags
	}

	pair, err := tls.X509KeyPair([]byte(certificate), []byte(key))
	if err != nil {
		diags.AddAttributeError(path.Root("client_key"), "Invalid client key",
			"`client_key`, or the "+clientKeyEnv+" environment variable, must be the private key of the client "+
				"certificate, in PEM format and without a passphrase.")

		return nil, diags
	}

	return append(opts, client.WithClientCertificate(pair)), nil
}
