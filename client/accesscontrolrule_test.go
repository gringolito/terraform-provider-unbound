package client_test

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/client"
	"github.com/gringolito/terraform-provider-unbound/testserver"
)

func TestAccessControlRuleLifecycle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		network netip.Prefix
	}{
		{name: "IPv4", network: netip.MustParsePrefix("10.0.0.0/8")},
		{name: "IPv6", network: netip.MustParsePrefix("2001:db8::/32")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := testserver.Start(t)
			c := newClient(t, server.URL, server.CA, server.Token)
			rule := client.AccessControlRule{Network: test.network, Action: "allow"}

			created, err := c.CreateAccessControlRule(t.Context(), rule)
			require.NoError(t, err)
			assert.Equal(t, rule, created)

			_, err = c.CreateAccessControlRule(t.Context(), rule)
			require.ErrorIs(t, err, client.ErrAlreadyExists)

			rule.Action = "refuse"
			updated, err := c.UpdateAccessControlRule(t.Context(), rule)
			require.NoError(t, err)
			assert.Equal(t, rule, updated)

			found, err := c.FindAccessControlRule(t.Context(), test.network)
			require.NoError(t, err)
			assert.Equal(t, rule, found)

			require.NoError(t, c.DeleteAccessControlRule(t.Context(), test.network))

			_, err = c.FindAccessControlRule(t.Context(), test.network)
			require.ErrorIs(t, err, client.ErrNotFound)
			_, err = c.UpdateAccessControlRule(t.Context(), rule)
			require.ErrorIs(t, err, client.ErrNotFound)
			require.ErrorIs(t, c.DeleteAccessControlRule(t.Context(), test.network), client.ErrNotFound)
		})
	}
}
