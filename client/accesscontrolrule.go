package client

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
)

const accessControlRules = "access-control-rules"

// AccessControlRule is what Unbound does with the queries of the clients in a network.
type AccessControlRule struct {
	Network netip.Prefix `json:"network"`
	Action  string       `json:"action"`
}

func accessControlRuleSegments(network netip.Prefix) []string {
	return []string{accessControlRules, network.Addr().String(), strconv.Itoa(network.Bits())}
}

// FindAccessControlRule returns ErrNotFound when the service manages no rule for exactly this network.
func (c *Client) FindAccessControlRule(ctx context.Context, network netip.Prefix) (AccessControlRule, error) {
	var rule AccessControlRule

	err := c.do(ctx, http.MethodGet, http.StatusOK, nil, &rule, accessControlRuleSegments(network)...)
	if err != nil {
		return AccessControlRule{}, fmt.Errorf("client: read access control rule %s: %w", network, err)
	}

	return rule, nil
}

// CreateAccessControlRule returns the rule as the service wrote it.
func (c *Client) CreateAccessControlRule(ctx context.Context, rule AccessControlRule) (AccessControlRule, error) {
	var created AccessControlRule

	if err := c.do(ctx, http.MethodPost, http.StatusCreated, rule, &created, accessControlRules); err != nil {
		return AccessControlRule{}, fmt.Errorf("client: create access control rule %s: %w", rule.Network, err)
	}

	return created, nil
}

// UpdateAccessControlRule changes the action of the rule for this network.
func (c *Client) UpdateAccessControlRule(ctx context.Context, rule AccessControlRule) (AccessControlRule, error) {
	var updated AccessControlRule

	in := struct {
		Action string `json:"action"`
	}{rule.Action}

	err := c.do(ctx, http.MethodPut, http.StatusOK, in, &updated, accessControlRuleSegments(rule.Network)...)
	if err != nil {
		return AccessControlRule{}, fmt.Errorf("client: update access control rule %s: %w", rule.Network, err)
	}

	return updated, nil
}

// DeleteAccessControlRule returns ErrNotFound when there is nothing to delete.
func (c *Client) DeleteAccessControlRule(ctx context.Context, network netip.Prefix) error {
	err := c.do(ctx, http.MethodDelete, http.StatusNoContent, nil, nil, accessControlRuleSegments(network)...)
	if err != nil {
		return fmt.Errorf("client: delete access control rule %s: %w", network, err)
	}

	return nil
}
