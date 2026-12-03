package server

import (
	"net/http"

	"github.com/calnode/calnode/internal/handler"
)

// Option adjusts BuildHandler for one organisation of several. With none, BuildHandler
// behaves as it always has: one database, one workspace.
type Option func(*buildOptions)

type buildOptions struct {
	orgID        int64
	names        handler.PublicNames
	platformMail *handler.SMTPConfig
}

// ForOrganisation says which organisation the handler serves and where public names are
// reserved. platformMail, when not nil, is used if the organisation has no mail settings.
func ForOrganisation(id int64, names handler.PublicNames, platformMail *handler.SMTPConfig) Option {
	return func(o *buildOptions) { o.orgID, o.names, o.platformMail = id, names, platformMail }
}

// RouteMux is a ServeMux that remembers what was registered, so the organisation router
// and its isolation suite can be held to the real route table.
type RouteMux struct {
	*http.ServeMux
	patterns []string
}

// HandleFunc registers a handler function and records its pattern.
func (m *RouteMux) HandleFunc(pattern string, fn func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.HandleFunc(pattern, fn)
}

// Handle registers a handler and records its pattern.
func (m *RouteMux) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, h)
}

// Patterns lists every registered route pattern.
func (m *RouteMux) Patterns() []string { return append([]string(nil), m.patterns...) }
