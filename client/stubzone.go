package client

import (
	"context"
	"fmt"
	"net/http"
)

const stubZones = "stub-zones"

// StubZone is a zone whose queries go to specific servers.
type StubZone struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// FindStubZone returns ErrNotFound when the service manages no stub zone with this name.
func (c *Client) FindStubZone(ctx context.Context, name string) (StubZone, error) {
	var zone StubZone

	if err := c.do(ctx, http.MethodGet, http.StatusOK, nil, &zone, stubZones, name); err != nil {
		return StubZone{}, fmt.Errorf("client: read stub zone %s: %w", name, err)
	}

	return zone, nil
}

// CreateStubZone returns the zone as the service wrote it.
func (c *Client) CreateStubZone(ctx context.Context, zone StubZone) (StubZone, error) {
	var created StubZone

	if err := c.do(ctx, http.MethodPost, http.StatusCreated, zone, &created, stubZones); err != nil {
		return StubZone{}, fmt.Errorf("client: create stub zone %s: %w", zone.Name, err)
	}

	return created, nil
}

// UpdateStubZone changes the servers of the zone with this name.
func (c *Client) UpdateStubZone(ctx context.Context, zone StubZone) (StubZone, error) {
	var updated StubZone

	in := struct {
		Addresses []string `json:"addresses"`
	}{zone.Addresses}

	if err := c.do(ctx, http.MethodPut, http.StatusOK, in, &updated, stubZones, zone.Name); err != nil {
		return StubZone{}, fmt.Errorf("client: update stub zone %s: %w", zone.Name, err)
	}

	return updated, nil
}

// DeleteStubZone returns ErrNotFound when there is nothing to delete.
func (c *Client) DeleteStubZone(ctx context.Context, name string) error {
	if err := c.do(ctx, http.MethodDelete, http.StatusNoContent, nil, nil, stubZones, name); err != nil {
		return fmt.Errorf("client: delete stub zone %s: %w", name, err)
	}

	return nil
}
