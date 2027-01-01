package testserver

import "net/http"

type localZone struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// The types aren't checked here: Conform fails the test for one the specification doesn't list.
func (s *Server) handleLocalZones(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/local-zones", s.createLocalZone)
	mux.HandleFunc("GET /api/v1/local-zones/{zoneName}", s.readLocalZone)
	mux.HandleFunc("PUT /api/v1/local-zones/{zoneName}", s.updateLocalZone)
	mux.HandleFunc("DELETE /api/v1/local-zones/{zoneName}", s.deleteLocalZone)
}

func (s *Server) createLocalZone(w http.ResponseWriter, r *http.Request) {
	var zone localZone

	if !decode(w, r, &zone) {
		return
	}

	name, invalid := canonicalName("/name", zone.Name)
	if invalid != nil {
		failInput(w, invalid)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.localZones[name]; exists {
		fail(w, problem{
			Status: http.StatusConflict,
			Code:   "already_exists",
			Detail: "The entry is already declared.",
			File:   "/etc/unbound/unbound-manager.d/local-zones.conf",
		})

		return
	}

	s.localZones[name] = zone.Type
	w.Header().Set("Location", "/api/v1/local-zones/"+name)
	reply(w, http.StatusCreated, "application/json", localZone{Name: name, Type: zone.Type})
}

func (s *Server) readLocalZone(w http.ResponseWriter, r *http.Request) {
	s.withLocalZone(w, r, func(name string) {
		reply(w, http.StatusOK, "application/json", localZone{Name: name, Type: s.localZones[name]})
	})
}

func (s *Server) updateLocalZone(w http.ResponseWriter, r *http.Request) {
	var update struct {
		Type string `json:"type"`
	}

	if !decode(w, r, &update) {
		return
	}

	s.withLocalZone(w, r, func(name string) {
		s.localZones[name] = update.Type
		reply(w, http.StatusOK, "application/json", localZone{Name: name, Type: update.Type})
	})
}

func (s *Server) deleteLocalZone(w http.ResponseWriter, r *http.Request) {
	s.withLocalZone(w, r, func(name string) {
		delete(s.localZones, name)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) withLocalZone(w http.ResponseWriter, r *http.Request, found func(name string)) {
	name, invalid := canonicalName("zoneName", r.PathValue("zoneName"))
	if invalid != nil {
		failInput(w, invalid)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.localZones[name]; !exists {
		fail(w, problem{Status: http.StatusNotFound, Code: "not_found", Detail: "The entry doesn't exist."})

		return
	}

	found(name)
}
