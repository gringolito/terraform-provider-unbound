package provider_test

import (
	"archive/zip"
	"cmp"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/testserver"
)

// workspace is a directory where the Terraform CLI runs a locally built provider, as a user would.
type workspace struct {
	dir string
	env []string
}

func newWorkspace(t *testing.T, binaries, config string, env ...string) workspace {
	t.Helper()

	dir := t.TempDir()
	cliConfig := filepath.Join(t.TempDir(), "terraform.rc")
	require.NoError(t, os.WriteFile(cliConfig, []byte(`provider_installation {
  dev_overrides {
    "gringolito/unbound" = "`+filepath.ToSlash(binaries)+`"
  }
  direct {}
}
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte(config), 0o600))

	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "TF_") && !strings.HasPrefix(variable, "UNBOUND_") {
			env = append(env, variable)
		}
	}

	return workspace{dir: dir, env: append(env,
		"TF_CLI_CONFIG_FILE="+cliConfig,
		"TF_LOG=TRACE",
		"TF_LOG_PATH="+filepath.Join(dir, "terraform.log"),
		"TF_IN_AUTOMATION=1",
		"CHECKPOINT_DISABLE=1",
	)}
}

func (w workspace) terraform(t *testing.T, args ...string) (string, error) {
	t.Helper()

	binary := cmp.Or(os.Getenv("TF_ACC_TERRAFORM_PATH"), "terraform")
	command := exec.CommandContext(t.Context(), binary, append(args, "-no-color")...) //nolint:gosec // Test input.
	command.Dir = w.dir
	command.Env = w.env

	output, err := command.CombinedOutput()

	return string(output), err
}

func (w workspace) read(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(w.dir, name)) //nolint:gosec // Test input.
	require.NoError(t, err)

	return string(content)
}

// unzip returns the decompressed content of a saved plan, where a search of the file would miss it.
func (w workspace) unzip(t *testing.T, name string) string {
	t.Helper()

	archive, err := zip.OpenReader(filepath.Join(w.dir, name))
	require.NoError(t, err)

	defer func() { _ = archive.Close() }()

	var content strings.Builder

	for _, file := range archive.File {
		reader, err := file.Open()
		require.NoError(t, err)

		_, err = io.Copy(&content, reader) //nolint:gosec // Written by Terraform a moment ago.
		require.NoError(t, err)
		require.NoError(t, reader.Close())
	}

	return content.String()
}

func TestAccCredentialsStaySecret(t *testing.T) {
	t.Parallel()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run when TF_ACC is set")
	}

	binaries := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", //nolint:gosec // Test input.
		"-o", filepath.Join(binaries, "terraform-provider-unbound"), "github.com/gringolito/terraform-provider-unbound")
	output, err := build.CombinedOutput()
	require.NoError(t, err, string(output))

	for _, source := range []struct{ name, token, key string }{
		{name: "environment variables", token: "UNBOUND_TOKEN", key: "UNBOUND_CLIENT_KEY"}, //nolint:gosec // Variable names.
		{name: "ephemeral variables", token: "TF_VAR_token", key: "TF_VAR_client_key"},     //nolint:gosec // Variable names.
	} {
		t.Run(source.name, func(t *testing.T) {
			t.Parallel()

			testCredentialsStaySecret(t, binaries, source.token, source.key)
		})
	}
}

// secrets returns the token and every line of the key's base64, which a leak keeps whole even where
// it escapes the line breaks.
func secrets(t *testing.T, token, key string) []string {
	t.Helper()

	lines := strings.Split(strings.TrimSpace(key), "\n")
	require.Greater(t, len(lines), 2)

	return append(lines[1:len(lines)-1], token)
}

// assertSecret doesn't use assert.NotContains, which would print the secret and all that was searched.
func assertSecret(t *testing.T, secrets []string, searched, where string) {
	t.Helper()

	for _, secret := range secrets {
		if strings.Contains(searched, secret) {
			t.Errorf("a credential is in the %s", where)

			return
		}
	}
}

func testCredentialsStaySecret(t *testing.T, binaries, tokenVariable, keyVariable string) {
	server := newService(t, testserver.RequireClientCertificate())
	hidden := secrets(t, server.token, server.clientKey)
	config := func(addresses ...string) string {
		return `
terraform {
  required_providers {
    unbound = { source = "gringolito/unbound" }
  }
}

variable "token" {
  type      = string
  ephemeral = true
  default   = null
}

variable "client_key" {
  type      = string
  ephemeral = true
  default   = null
}

provider "unbound" {
  address            = "` + server.address + `"
  token              = var.token
  client_key         = var.client_key
  ca_certificate     = <<-EOT
` + server.ca + `EOT
  client_certificate = <<-EOT
` + server.clientCertificate + `EOT
}
` + stubZoneConfig("secret.example", addresses...)
	}
	w := newWorkspace(t, binaries, config("192.0.2.53"),
		tokenVariable+"="+server.token, keyVariable+"="+server.clientKey)

	// Every place a user can see is searched after each command, so that a later one can't
	// overwrite a leak.
	run := func(args ...string) string {
		t.Helper()

		output, err := w.terraform(t, args...)
		require.NoError(t, err, "terraform %s", args[0])
		assertSecret(t, hidden, output, "output of terraform "+args[0])

		return output
	}
	apply := func() {
		t.Helper()

		assert.Contains(t, run("plan", "-out=tfplan"), "secret.example")

		plan := w.unzip(t, "tfplan")
		assert.Contains(t, plan, "secret.example")
		assertSecret(t, hidden, plan, "saved plan")
		assertSecret(t, hidden, run("show", "-json", "tfplan"), "saved plan as JSON")

		run("apply", "tfplan")

		state := w.read(t, "terraform.tfstate")
		assert.Contains(t, state, "secret.example")
		assertSecret(t, hidden, state, "state")
	}

	apply()
	require.NoError(t, server.hasStubZone(t, "secret.example", "192.0.2.53")(nil))

	require.NoError(t, os.WriteFile(filepath.Join(w.dir, "main.tf"), []byte(config("192.0.2.54")), 0o600))
	apply()
	require.NoError(t, server.hasStubZone(t, "secret.example", "192.0.2.54")(nil))

	// Deleting a zone that is already gone succeeds.
	server.send(t, http.MethodDelete, "/secret.example", nil, http.StatusNoContent)
	run("destroy", "-auto-approve", "-refresh=false")

	// A refused change puts the service's answer in the output and the log.
	server.send(t, http.MethodPost, "",
		map[string]any{"name": "secret.example", "addresses": []string{"192.0.2.1"}}, http.StatusCreated)

	refused, err := w.terraform(t, "apply", "-auto-approve")
	require.Error(t, err)
	assert.Contains(t, refused, "The entry is already declared.")
	assertSecret(t, hidden, refused, "output of a refused apply")

	// A key that isn't the certificate's is refused without being quoted.
	_, _, otherKey := testserver.NewClientCertificate(t)
	hidden = append(hidden, secrets(t, server.token, otherKey)...)
	w.env = append(w.env, keyVariable+"="+otherKey)

	invalid, err := w.terraform(t, "plan")
	require.Error(t, err)
	assert.Contains(t, invalid, "Invalid client key")
	assertSecret(t, hidden, invalid, "output about an invalid key")

	log := w.read(t, "terraform.log")
	assert.Contains(t, log, "[TRACE]")

	for _, request := range []string{"method=POST", "method=GET", "method=PUT", "method=DELETE"} {
		assert.Contains(t, log, request, "the provider's own entries are in the log")
	}

	assertSecret(t, hidden, log, "log")
}
