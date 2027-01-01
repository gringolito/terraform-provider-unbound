package testserver

import (
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

type accessControlRule struct {
	Network string `json:"network"`
	Action  string `json:"action"`
}

func (s *Server) handleAccessControlRules(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/access-control-rules", s.createAccessControlRule)
	mux.HandleFunc("GET /api/v1/access-control-rules/{address}/{prefixLength}", s.readAccessControlRule)
	mux.HandleFunc("PUT /api/v1/access-control-rules/{address}/{prefixLength}", s.updateAccessControlRule)
	mux.HandleFunc("DELETE /api/v1/access-control-rules/{address}/{prefixLength}", s.deleteAccessControlRule)
}

func (s *Server) createAccessControlRule(w http.ResponseWriter, r *http.Request) {
	var rule accessControlRule

	if !decode(w, r, &rule) {
		return
	}

	network, ok := canonicalNetwork(rule.Network)
	if !ok {
		failInput(w, []inputError{{Field: "/network", Message: "Not a network."}})

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.accessControlRules[network]; exists {
		fail(w, problem{
			Status: http.StatusConflict,
			Code:   "already_exists",
			Detail: "The entry is already declared.",
			File:   "/etc/unbound/unbound-manager.d/access-control-rules.conf",
		})

		return
	}

	s.accessControlRules[network] = rule.Action
	w.Header().Set("Location", "/api/v1/access-control-rules/"+network.String())
	reply(w, http.StatusCreated, "application/json", accessControlRule{Network: network.String(), Action: rule.Action})
}

func (s *Server) readAccessControlRule(w http.ResponseWriter, r *http.Request) {
	s.withAccessControlRule(w, r, func(network netip.Prefix) {
		reply(w, http.StatusOK, "application/json",
			accessControlRule{Network: network.String(), Action: s.accessControlRules[network]})
	})
}

func (s *Server) updateAccessControlRule(w http.ResponseWriter, r *http.Request) {
	var update struct {
		Action string `json:"action"`
	}

	if !decode(w, r, &update) {
		return
	}

	s.withAccessControlRule(w, r, func(network netip.Prefix) {
		s.accessControlRules[network] = update.Action
		reply(w, http.StatusOK, "application/json", accessControlRule{Network: network.String(), Action: update.Action})
	})
}

func (s *Server) deleteAccessControlRule(w http.ResponseWriter, r *http.Request) {
	s.withAccessControlRule(w, r, func(network netip.Prefix) {
		delete(s.accessControlRules, network)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (s *Server) withAccessControlRule(w http.ResponseWriter, r *http.Request, found func(network netip.Prefix)) {
	network, ok := canonicalNetwork(r.PathValue("address") + "/" + r.PathValue("prefixLength"))
	if !ok {
		failInput(w, []inputError{{Field: "address", Message: "Not a network."}})

		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.accessControlRules[network]; !exists {
		fail(w, problem{Status: http.StatusNotFound, Code: "not_found", Detail: "The entry doesn't exist."})

		return
	}

	found(network)
}

func canonicalNetwork(text string) (netip.Prefix, bool) {
	if !strings.Contains(text, "/") {
		address, err := netip.ParseAddr(text)
		if err != nil || address.Zone() != "" {
			return netip.Prefix{}, false
		}

		text += "/" + strconv.Itoa(address.BitLen())
	}

	network, err := netip.ParsePrefix(text)

	return network.Masked(), err == nil
}
