package client

import (
	"context"
	"fmt"
	"net/http"
)

const insecureDomains = "insecure-domains"

// InsecureDomain is a domain that is resolved without DNSSEC validation.
type InsecureDomain struct {
	Name string `json:"name"`
}

// FindInsecureDomain returns ErrNotFound when the service manages no insecure domain with this name.
func (c *Client) FindInsecureDomain(ctx context.Context, name string) (InsecureDomain, error) {
	var domain InsecureDomain

	if err := c.do(ctx, http.MethodGet, http.StatusOK, nil, &domain, insecureDomains, name); err != nil {
		return InsecureDomain{}, fmt.Errorf("client: read insecure domain %s: %w", name, err)
	}

	return domain, nil
}

// CreateInsecureDomain returns the domain as the service wrote it.
func (c *Client) CreateInsecureDomain(ctx context.Context, domain InsecureDomain) (InsecureDomain, error) {
	var created InsecureDomain

	if err := c.do(ctx, http.MethodPost, http.StatusCreated, domain, &created, insecureDomains); err != nil {
		return InsecureDomain{}, fmt.Errorf("client: create insecure domain %s: %w", domain.Name, err)
	}

	return created, nil
}

// DeleteInsecureDomain returns ErrNotFound when there is nothing to delete.
func (c *Client) DeleteInsecureDomain(ctx context.Context, name string) error {
	if err := c.do(ctx, http.MethodDelete, http.StatusNoContent, nil, nil, insecureDomains, name); err != nil {
		return fmt.Errorf("client: delete insecure domain %s: %w", name, err)
	}

	return nil
}
