package testserver

import "net/http"

type insecureDomain struct {
	Name string `json:"name"`
}

func (s *Server) handleInsecureDomains(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/insecure-domains", s.createInsecureDomain)
	mux.HandleFunc("GET /api/v1/insecure-domains/{domainName}", s.readInsecureDomain)
	mux.HandleFunc("DELETE /api/v1/insecure-domains/{domainName}", s.deleteInsecureDomain)
}

func (s *Server) createInsecureDomain(w http.ResponseWriter, r *http.Request) {
	var domain insecureDomain

	if !decode(w, r, &domain) {
		return
	}

	name, invalid := canonicalName("/name", domain.Name)
	if invalid != nil {
		failInput(w, invalid)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.insecureDomains[name] {
		fail(w, problem{
			Status: http.StatusConflict,
			Code:   "already_exists",
			Detail: "The entry is already declared.",
			File:   "/etc/unbound/unbound-manager.d/insecure-domains.conf",
		})

		return
	}

	s.insecureDomains[name] = true
	w.Header().Set("Location", "/api/v1/insecure-domains/"+name)
	reply(w, http.StatusCreated, "application/json", insecureDomain{Name: name})
}

func (s *Server) readInsecureDomain(w http.ResponseWriter, r *http.Request) {
	s.withInsecureDomain(w, r, func(name string) {
		reply(w, http.StatusOK, "application/json", insecureDomain{Name: name})
	})
}

func (s *Server) deleteInsecureDomain(w http.ResponseWriter, r *http.Request) {
	s.withInsecureDomain(w, r, func(name string) {
		delete(s.insecureDomains, name)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) withInsecureDomain(w http.ResponseWriter, r *http.Request, found func(name string)) {
	name, invalid := canonicalName("domainName", r.PathValue("domainName"))
	if invalid != nil {
		failInput(w, invalid)

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.insecureDomains[name] {
		fail(w, problem{Status: http.StatusNotFound, Code: "not_found", Detail: "The entry doesn't exist."})

		return
	}

	found(name)
}
