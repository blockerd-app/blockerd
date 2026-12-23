package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/blockerd-app/blockerd/internal/dns"
)

type UpstreamsResponse struct {
	Upstreams []string `json:"upstreams"`
	System    []string `json:"system"`
	Defaults  []string `json:"defaults"`
}

func (s *Server) currentUpstreamsResponse() UpstreamsResponse {
	var ups, sys []string
	if s.DNS != nil {
		ups = s.DNS.GetUpstreams()
		sys = s.DNS.GetSystemDNS()
	} else if saved, ok, err := s.Store.Upstreams(); err == nil && ok {
		ups = saved
	} else {
		ups = append([]string(nil), s.DefaultUpstreams...)
	}
	if ups == nil {
		ups = []string{}
	}
	if sys == nil {
		sys = []string{}
	}
	defs := append([]string(nil), s.DefaultUpstreams...)
	if defs == nil {
		defs = []string{}
	}
	return UpstreamsResponse{
		Upstreams: ups,
		System:    sys,
		Defaults:  defs,
	}
}

func (s *Server) getUpstreams(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.currentUpstreamsResponse())
}

func (s *Server) setUpstreams(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Upstreams []string `json:"upstreams"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, 400, err)
		return
	}
	norm, err := dns.NormalizeUpstreams(body.Upstreams)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if s.DNS != nil {
		for _, u := range norm {
			if s.DNS.IsSelfAddr(u) {
				fail(w, 400, errors.New("upstream "+u+" points to this BlockerD server itself and would cause a DNS loop"))
				return
			}
		}
	}
	var sys []string
	if s.DNS != nil {
		sys = s.DNS.GetSystemDNS()
	}
	if len(norm) == 0 && len(sys) == 0 {
		fail(w, 400, errors.New("at least one custom upstream DNS server is required when no system DNS servers are detected"))
		return
	}
	if err := s.Store.SetUpstreams(norm); err != nil {
		fail(w, 500, err)
		return
	}
	s.bumpPolicyRev()
	if s.DNS != nil {
		s.DNS.SetUpstreams(norm)
	}
	if s.Cache != nil {
		s.Cache.Flush()
	}
	writeJSON(w, s.currentUpstreamsResponse())
}

func (s *Server) resetUpstreams(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.ClearUpstreams(); err != nil {
		fail(w, 500, err)
		return
	}
	s.bumpPolicyRev()
	if s.DNS != nil {
		s.DNS.SetUpstreams(s.DefaultUpstreams)
	}
	if s.Cache != nil {
		s.Cache.Flush()
	}
	writeJSON(w, s.currentUpstreamsResponse())
}
