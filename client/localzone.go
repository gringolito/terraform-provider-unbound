package client

import (
	"context"
	"fmt"
	"net/http"
)

const localZones = "local-zones"

// LocalZone says how the resolver treats a name before asking any other server.
type LocalZone struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// FindLocalZone returns ErrNotFound when the service manages no local zone with this name.
func (c *Client) FindLocalZone(ctx context.Context, name string) (LocalZone, error) {
	var zone LocalZone

	if err := c.do(ctx, http.MethodGet, http.StatusOK, nil, &zone, localZones, name); err != nil {
		return LocalZone{}, fmt.Errorf("client: read local zone %s: %w", name, err)
	}

	return zone, nil
}

// CreateLocalZone returns the zone as the service wrote it.
func (c *Client) CreateLocalZone(ctx context.Context, zone LocalZone) (LocalZone, error) {
	var created LocalZone

	if err := c.do(ctx, http.MethodPost, http.StatusCreated, zone, &created, localZones); err != nil {
		return LocalZone{}, fmt.Errorf("client: create local zone %s: %w", zone.Name, err)
	}

	return created, nil
}

// UpdateLocalZone changes the type of the zone with this name.
func (c *Client) UpdateLocalZone(ctx context.Context, zone LocalZone) (LocalZone, error) {
	var updated LocalZone

	in := struct {
		Type string `json:"type"`
	}{zone.Type}

	if err := c.do(ctx, http.MethodPut, http.StatusOK, in, &updated, localZones, zone.Name); err != nil {
		return LocalZone{}, fmt.Errorf("client: update local zone %s: %w", zone.Name, err)
	}

	return updated, nil
}

// DeleteLocalZone returns ErrNotFound when there is nothing to delete.
func (c *Client) DeleteLocalZone(ctx context.Context, name string) error {
	if err := c.do(ctx, http.MethodDelete, http.StatusNoContent, nil, nil, localZones, name); err != nil {
		return fmt.Errorf("client: delete local zone %s: %w", name, err)
	}

	return nil
}
