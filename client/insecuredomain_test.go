package client_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/client"
	"github.com/gringolito/terraform-provider-unbound/testserver"
)

func TestInsecureDomainLifecycle(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	c := newClient(t, server.URL, server.CA, server.Token)

	created, err := c.CreateInsecureDomain(t.Context(), client.InsecureDomain{Name: "Corp.Example."})
	require.NoError(t, err)
	assert.Equal(t, client.InsecureDomain{Name: "corp.example"}, created)

	found, err := c.FindInsecureDomain(t.Context(), "CORP.example")
	require.NoError(t, err)
	assert.Equal(t, client.InsecureDomain{Name: "corp.example"}, found)

	_, err = c.CreateInsecureDomain(t.Context(), client.InsecureDomain{Name: "corp.example"})
	require.ErrorIs(t, err, client.ErrAlreadyExists)
	require.EqualError(t, err, "client: create insecure domain corp.example: The entry is already declared.")

	require.NoError(t, c.DeleteInsecureDomain(t.Context(), "corp.example"))

	_, err = c.FindInsecureDomain(t.Context(), "corp.example")
	require.ErrorIs(t, err, client.ErrNotFound)
	require.ErrorIs(t, c.DeleteInsecureDomain(t.Context(), "corp.example"), client.ErrNotFound)
}
