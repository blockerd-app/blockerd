package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/blockerd-app/blockerd/internal/store"
)

// Trust model
//
//	admin    the server's admin token OR an SSO session mapped to Admin. Can do everything.
//	readonly an SSO session mapped to Read-Only. Can view the entire portal, cannot mutate.
//	client   a per-client token the server issued when the client enrolled.
//	         Can only act on its own client: its rules, its pause, its own queries.
//	public   /api/discovery, /api/enroll, and /api/auth/* (SSO login/callback/metadata/logout).
//
// With no admin token configured and SSO disabled (loopback-only standalone), everything is admin.
type identity struct {
	admin      bool
	readonly   bool
	sync       bool // read-only replica sync token (only GET /api/sync/bundle)
	client     string
	authMethod string // "token" | "sso" | "none"
	user       *store.SSOSession
}

func (id identity) portalRead() bool {
	return id.admin || id.readonly
}

type ctxKey struct{}

func who(r *http.Request) identity {
	id, _ := r.Context().Value(ctxKey{}).(identity)
	return id
}

func isPublicAPIPath(p string) bool {
	return p == "/api/discovery" || p == "/api/enroll" || strings.HasPrefix(p, "/api/auth/")
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ssoActive := s.Ext != nil && s.Ext.SSOActive != nil && s.Ext.SSOActive(s.effectiveMode())
		requireAuth := s.Token != "" || ssoActive
		id := identity{admin: !requireAuth, authMethod: "none"}
		p := r.URL.Path
		if requireAuth && ((strings.HasPrefix(p, "/api/") && !isPublicAPIPath(p)) || (s.Pprof && strings.HasPrefix(p, "/debug/pprof/"))) {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if got == "" {
				got = r.URL.Query().Get("token") // EventSource cannot set headers
			}
			switch {
			case got == "":
			case s.Token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) == 1:
				id.admin = true
				id.authMethod = "token"
			case s.SyncToken != "" && p == "/api/sync/bundle" && subtle.ConstantTimeCompare([]byte(got), []byte(s.SyncToken)) == 1:
				id.sync = true
				id.authMethod = "token"
			default:
				if s.Store != nil {
					if cid, err := s.Store.ClientByToken(got); err == nil {
						id.client = cid
						id.authMethod = "token"
					}
				}
			}

			// Portal browser SSO session cookie (delegated to Pro extension when active).
			if !id.admin && !id.sync && id.client == "" && ssoActive && s.Ext.AuthCookie != nil {
				if sess, ok := s.Ext.AuthCookie(r); ok {
					id.user = sess.User
					id.authMethod = "sso"
					id.admin = sess.Admin
					id.readonly = sess.ReadOnly
				}
			}

			if !id.admin && !id.readonly && !id.sync && id.client == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	})
}

// admin restricts a handler to full admin access (admin token or SSO Admin role).
func (s *Server) admin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !who(r).admin {
			http.Error(w, "admin access required", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// viewer allows both Admin and Read-Only SSO portal roles (blocks client tokens).
func (s *Server) viewer(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !who(r).portalRead() {
			http.Error(w, "portal access required", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	id := who(r)
	if id.admin || id.readonly {
		role := "admin"
		if id.readonly && !id.admin {
			role = "readonly"
		}
		resp := map[string]any{
			"role": role,
			"mode": s.effectiveMode(),
			"auth": id.authMethod,
		}
		if id.user != nil {
			resp["user"] = map[string]any{
				"email":    id.user.Email,
				"name":     id.user.Name,
				"groups":   id.user.Groups,
				"provider": id.user.Provider,
			}
		}
		writeJSON(w, resp)
		return
	}
	writeJSON(w, map[string]any{
		"role":   "client",
		"mode":   s.effectiveMode(),
		"auth":   "token",
		"client": map[string]string{"id": id.client, "name": s.Store.ClientName(id.client)},
	})
}
