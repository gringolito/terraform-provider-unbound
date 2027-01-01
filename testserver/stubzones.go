package testserver

import (
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var domainName = regexp.MustCompile(`^(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$`)

type stubZone struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

func (s *Server) handleStubZones(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/stub-zones", s.createStubZone)
	mux.HandleFunc("GET /api/v1/stub-zones/{zoneName}", s.readStubZone)
	mux.HandleFunc("PUT /api/v1/stub-zones/{zoneName}", s.updateStubZone)
	mux.HandleFunc("DELETE /api/v1/stub-zones/{zoneName}", s.deleteStubZone)
}

// DeclareStubZone declares a zone in a file the service doesn't own, so it isn't listed and can't
// be created. The name is in canonical form.
func (s *Server) DeclareStubZone(name, file string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.declaredStubZones[name] = file
}

func (s *Server) createStubZone(w http.ResponseWriter, r *http.Request) {
	var zone stubZone

	if !decode(w, r, &zone) {
		return
	}

	name, invalidName := canonicalName("/name", zone.Name)
	addresses, invalidAddresses := canonicalAddresses(zone.Addresses)

	if invalid := slices.Concat(invalidName, invalidAddresses); invalid != nil {
		failInput(w, invalid)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	file, declared := s.declaredStubZones[name]
	if _, managed := s.stubZones[name]; managed {
		file, declared = "/etc/unbound/unbound-manager.d/stub-zones.conf", true
	}

	if declared {
		fail(w, problem{
			Status: http.StatusConflict,
			Code:   "already_exists",
			Detail: "The entry is already declared.",
			File:   file,
		})

		return
	}

	s.stubZones[name] = addresses
	w.Header().Set("Location", "/api/v1/stub-zones/"+name)
	reply(w, http.StatusCreated, "application/json", stubZone{Name: name, Addresses: addresses})
}

func (s *Server) readStubZone(w http.ResponseWriter, r *http.Request) {
	s.withStubZone(w, r, func(name string) {
		reply(w, http.StatusOK, "application/json", stubZone{Name: name, Addresses: s.stubZones[name]})
	})
}

func (s *Server) updateStubZone(w http.ResponseWriter, r *http.Request) {
	var update struct {
		Addresses []string `json:"addresses"`
	}

	if !decode(w, r, &update) {
		return
	}

	addresses, invalid := canonicalAddresses(update.Addresses)
	if invalid != nil {
		failInput(w, invalid)

		return
	}

	s.withStubZone(w, r, func(name string) {
		s.stubZones[name] = addresses
		reply(w, http.StatusOK, "application/json", stubZone{Name: name, Addresses: addresses})
	})
}

func (s *Server) deleteStubZone(w http.ResponseWriter, r *http.Request) {
	s.withStubZone(w, r, func(name string) {
		delete(s.stubZones, name)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) withStubZone(w http.ResponseWriter, r *http.Request, found func(name string)) {
	name, invalid := canonicalName("zoneName", r.PathValue("zoneName"))
	if invalid != nil {
		failInput(w, invalid)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.stubZones[name]; !exists {
		fail(w, problem{Status: http.StatusNotFound, Code: "not_found", Detail: "The entry doesn't exist."})

		return
	}

	found(name)
}

func canonicalName(field, name string) (string, []inputError) {
	canonical := strings.ToLower(strings.TrimSuffix(name, "."))
	if len(canonical) > 253 || !domainName.MatchString(canonical) {
		return "", []inputError{{Field: field, Message: "Not a domain name."}}
	}

	return canonical, nil
}

func canonicalAddresses(addresses []string) ([]string, []inputError) {
	if len(addresses) == 0 {
		return nil, []inputError{{Field: "/addresses", Message: "Required, as a list of at least one IP address."}}
	}

	var invalid []inputError

	canonical := make([]string, 0, len(addresses))

	for i, address := range addresses {
		field := "/addresses/" + strconv.Itoa(i)
		parsed, err := netip.ParseAddr(address)

		switch {
		case err != nil || parsed.Zone() != "":
			invalid = append(invalid, inputError{Field: field, Message: "Not an IP address."})
		case slices.Contains(canonical, parsed.String()):
			invalid = append(invalid, inputError{Field: field, Message: "Repeats an earlier address."})
		default:
			canonical = append(canonical, parsed.String())
		}
	}

	return canonical, invalid
}
