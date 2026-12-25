package localdns

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/miekg/dns"
)

// API is the admin interface. It has no authentication of its own: mount it
// behind the same token check as the rest of your /api routes.
//
//	GET    /records        list records
//	POST   /records        add {"name","type","value","ttl","comment"}   -> 201 + the record
//	DELETE /records/{id}   remove                                        -> 204
//	GET    /config         conditional forwarding / mDNS settings
//	PUT    /config         replace them                                  -> the saved settings
//	POST   /test           live forwarding test {"name","type"}          -> TestResult
type API struct{ l *Local }

func NewAPI(l *Local) *API { return &API{l} }

const maxBody = 64 << 10

// Handler expects the mount prefix to be stripped:
//
//	mux.Handle("/api/local-dns/", http.StripPrefix("/api/local-dns", protect(localdns.NewAPI(l).Handler())))
func (a *API) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.Trim(r.URL.Path, "/")
		switch {
		case p == "records":
			switch r.Method {
			case http.MethodGet:
				a.listRecords(w)
			case http.MethodPost:
				a.addRecord(w, r)
			default:
				methodNotAllowed(w, "GET, POST")
			}
		case strings.HasPrefix(p, "records/") && !strings.Contains(p[len("records/"):], "/"):
			if r.Method != http.MethodDelete {
				methodNotAllowed(w, "DELETE")
				return
			}
			a.deleteRecord(w, strings.TrimPrefix(p, "records/"))
		case p == "config":
			switch r.Method {
			case http.MethodGet:
				writeJSON(w, http.StatusOK, a.l.Config())
			case http.MethodPut:
				a.putConfig(w, r)
			default:
				methodNotAllowed(w, "GET, PUT")
			}
		case p == "test":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, "POST")
				return
			}
			a.test(w, r)
		default:
			writeErr(w, http.StatusNotFound, "not found")
		}
	})
}

// test runs a live conditional forwarding lookup: {"name":"git.corp.example.com","type":"A"}.
// IP addresses are converted to their reverse PTR name automatically.
func (a *API) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	qtype := dns.TypeA
	if t, ok := dns.StringToType[strings.ToUpper(strings.TrimSpace(in.Type))]; ok {
		qtype = t
	}
	if ip := net.ParseIP(name); ip != nil {
		if arpa, err := dns.ReverseAddr(ip.String()); err == nil {
			name, qtype = arpa, dns.TypePTR
		}
	}
	writeJSON(w, http.StatusOK, a.l.Test(name, qtype))
}

func (a *API) listRecords(w http.ResponseWriter) {
	recs := a.l.Records()
	if recs == nil {
		recs = []Record{} // JSON [] rather than null
	}
	writeJSON(w, http.StatusOK, recs)
}

func (a *API) addRecord(w http.ResponseWriter, r *http.Request) {
	var in Record
	if !decode(w, r, &in) {
		return
	}
	in.ID = "" // IDs are assigned by the server
	rec, err := a.l.AddRecord(in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (a *API) deleteRecord(w http.ResponseWriter, id string) {
	if err := a.l.DeleteRecord(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) putConfig(w http.ResponseWriter, r *http.Request) {
	var in Config
	if !decode(w, r, &in) {
		return
	}
	if err := a.l.SetConfig(in); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.l.Config())
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body is too large")
		} else {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return false
	}
	return true
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrConflict):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "could not save: "+err.Error())
	}
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
