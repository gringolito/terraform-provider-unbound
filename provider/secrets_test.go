package provider_test

import (
	"archive/zip"
	"cmp"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func buildProvider(t *testing.T) string {
	t.Helper()

	binaries := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", //nolint:gosec // Test input.
		"-o", filepath.Join(binaries, "terraform-provider-unbound"), "github.com/gringolito/terraform-provider-unbound")
	output, err := build.CombinedOutput()
	require.NoError(t, err, string(output))

	return binaries
}

// cliConfig is a configuration for a workspace, where the token comes from UNBOUND_TOKEN or the
// token variable.
func (s service) cliConfig(resources string) string {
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

provider "unbound" {
  address        = "` + s.address + `"
  token          = var.token
  ca_certificate = <<-EOT
` + s.ca + `EOT
}
` + resources
}

func TestAccTokenStaysSecret(t *testing.T) {
	t.Parallel()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run when TF_ACC is set")
	}

	binaries := buildProvider(t)

	for _, source := range []struct{ name, variable string }{
		{name: "environment variable", variable: "UNBOUND_TOKEN"},
		{name: "ephemeral variable", variable: "TF_VAR_token"},
	} {
		t.Run(source.name, func(t *testing.T) {
			t.Parallel()

			testTokenStaysSecret(t, binaries, source.variable)
		})
	}
}

func testTokenStaysSecret(t *testing.T, binaries, variable string) {
	server := newService(t)
	config := func(addresses ...string) string {
		return server.cliConfig(stubZoneConfig("secret.example", addresses...))
	}
	w := newWorkspace(t, binaries, config("192.0.2.53"), variable+"="+server.token)

	// Every place a user can see is searched after each command, so that a later one can't
	// overwrite a leak.
	run := func(args ...string) string {
		t.Helper()

		output, err := w.terraform(t, args...)
		require.NoError(t, err, "terraform %s", args[0])
		assert.NotContains(t, output, server.token, "output of terraform %s", args[0])

		return output
	}
	apply := func() {
		t.Helper()

		assert.Contains(t, run("plan", "-out=tfplan"), "secret.example")

		plan := w.unzip(t, "tfplan")
		assert.Contains(t, plan, "secret.example")
		assert.NotContains(t, plan, server.token, "saved plan")
		assert.NotContains(t, run("show", "-json", "tfplan"), server.token)

		run("apply", "tfplan")

		state := w.read(t, "terraform.tfstate")
		assert.Contains(t, state, "secret.example")
		assert.NotContains(t, state, server.token, "state")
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
	assert.NotContains(t, refused, server.token, "output of a refused apply")

	wrongToken := "wrong-token-" + rand.Text()

	for _, other := range []struct{ token, reason string }{
		// Terraform may wrap the sentence anywhere.
		{token: wrongToken, reason: `isn't\s+valid`},
		{token: server.readOnlyToken, reason: `Missing scope: unbound:write`},
	} {
		as := w
		as.env = append(slices.Clone(w.env), variable+"="+other.token)

		refused, err := as.terraform(t, "apply", "-auto-approve")
		require.Error(t, err)
		assert.Regexp(t, other.reason, refused)
		assert.NotContains(t, refused, other.token, "output of a refused apply")
	}

	log := w.read(t, "terraform.log")
	assert.Contains(t, log, "[TRACE]")

	for _, request := range []string{"method=POST", "method=GET", "method=PUT", "method=DELETE"} {
		assert.Contains(t, log, request, "the provider's own entries are in the log")
	}

	// Not assert.NotContains, which would print the whole log.
	for _, token := range []struct{ name, value string }{
		{"write", server.token}, {"wrong", wrongToken}, {"read-only", server.readOnlyToken},
	} {
		if strings.Contains(log, token.value) {
			t.Errorf("the %s token is in the log", token.name)
		}
	}
}
