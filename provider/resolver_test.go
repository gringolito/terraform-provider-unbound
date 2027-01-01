package provider_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/testserver"
)

func startResolver(t *testing.T, image string) service {
	t.Helper()

	ca, certificate := testserver.NewCA(t)
	tlsKey, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	require.NoError(t, err)

	tokenKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tokenPublicKey, err := x509.MarshalPKIXPublicKey(&tokenKey.PublicKey)
	require.NoError(t, err)

	encode := func(kind string, der []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
	}
	// Without --rm, a resolver that stops while starting keeps its log.
	id := docker(t, "run", "--detach", "--label=terraform-provider-unbound-test", "--publish=127.0.0.1::8443",
		"--env=TLS_CERT="+encode("CERTIFICATE", certificate.Certificate[0]),
		"--env=TLS_KEY="+encode("PRIVATE KEY", tlsKey),
		"--env=TOKEN_KEY="+encode("PUBLIC KEY", tokenPublicKey),
		image)

	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())

		if t.Failed() {
			logs, _ := exec.CommandContext(ctx, "docker", "logs", id).CombinedOutput() //nolint:gosec // Test input.
			t.Logf("resolver log:\n%s", logs)
		}

		assert.NoError(t, exec.CommandContext(ctx, "docker", "rm", "--force", id).Run()) //nolint:gosec // Test input.
	})

	s := newClient(t, "https://"+docker(t, "port", id, "8443/tcp"), ca, signToken(t, tokenKey))

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		response, err := s.requestAPI(t.Context(), http.MethodGet, "/stub-zones", nil)
		if assert.NoError(c, err) {
			assert.NoError(c, response.Body.Close())
			assert.Equal(c, http.StatusOK, response.StatusCode)
		}
	}, time.Minute, 100*time.Millisecond, "the resolver didn't start")

	return s
}

func docker(t *testing.T, args ...string) string {
	t.Helper()

	var stderr strings.Builder

	command := exec.CommandContext(t.Context(), "docker", args...) //nolint:gosec // Test input.
	command.Stderr = &stderr

	output, err := command.Output()
	require.NoError(t, err, "docker %s: %s", args[0], &stderr)

	return strings.TrimSpace(string(output))
}

func signToken(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()

	encode := base64.RawURLEncoding.EncodeToString
	claims := fmt.Sprintf(`{"sub":"acceptance-tests","scope":"unbound:write","exp":%d}`,
		time.Now().Add(time.Hour).Unix())
	signed := encode([]byte(`{"alg":"ES256","typ":"JWT"}`)) + "." + encode([]byte(claims))

	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	require.NoError(t, err)

	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])

	return signed + "." + encode(signature)
}
