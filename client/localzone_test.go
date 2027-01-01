package client_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/client"
	"github.com/gringolito/terraform-provider-unbound/testserver"
)

func TestLocalZoneLifecycle(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	c := newClient(t, server.URL, server.CA, server.Token)

	created, err := c.CreateLocalZone(t.Context(), client.LocalZone{Name: "Ads.Example.", Type: "always_nxdomain"})
	require.NoError(t, err)

	canonical := client.LocalZone{Name: "ads.example", Type: "always_nxdomain"}
	assert.Equal(t, canonical, created)

	found, err := c.FindLocalZone(t.Context(), "ADS.example")
	require.NoError(t, err)
	assert.Equal(t, canonical, found)

	updated, err := c.UpdateLocalZone(t.Context(), client.LocalZone{Name: "ads.example", Type: "refuse"})
	require.NoError(t, err)
	assert.Equal(t, client.LocalZone{Name: "ads.example", Type: "refuse"}, updated)

	require.NoError(t, c.DeleteLocalZone(t.Context(), "ads.example"))

	_, err = c.FindLocalZone(t.Context(), "ads.example")
	require.ErrorIs(t, err, client.ErrNotFound)
	require.ErrorIs(t, c.DeleteLocalZone(t.Context(), "ads.example"), client.ErrNotFound)
}

func TestCreateExistingLocalZone(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	c := newClient(t, server.URL, server.CA, server.Token)
	zone := client.LocalZone{Name: "twice.example", Type: "static"}

	_, err := c.CreateLocalZone(t.Context(), zone)
	require.NoError(t, err)

	_, err = c.CreateLocalZone(t.Context(), zone)
	require.ErrorIs(t, err, client.ErrAlreadyExists)
	assert.EqualError(t, err, "client: create local zone twice.example: The entry is already declared.")
}
