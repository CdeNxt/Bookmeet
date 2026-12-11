package orgs

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/calnode/calnode/frontend"
	"github.com/calnode/calnode/internal/server"
)

// The console's own door (owner's spec, Part F, "F-access").
//
// With BOOKMEET_CONSOLE=tailnet the program opens a second listener on 127.0.0.1 only.
// It serves the console and nothing else, and is meant to sit behind `tailscale serve` on
// the same machine, which is the only thing that can reach a loopback port. Serve removes
// any Tailscale-User-* header a caller sent and adds its own, so on this listener, and
// only here, the Tailscale-User-Login header is who is asking.
//
// The header on each request is the whole identity. There is no console session and no
// cookie; a customer session, an API key, an AI-app token and a "Sign in as" session are
// never read here (they are taken off the request before a handler sees it). Everyone
// whose login is not on the console's staff list (console_staff.go) gets the 404 a missing
// page gives, for every path; someone on it without a route's permission gets "Not
// allowed" (console_permissions.go).
//
// The public listener never reads the header: nothing in the public router or in an
// organisation's handler looks at it (TestConsoleDoor_publicListenerIgnoresTheHeader).
// docs/agent-notes/operator-console.md.

const (
	// tailnetLoginHeader is set by Tailscale Serve to the requester's login name. It is
	// absent for a tagged device, so a tagged device is refused like anyone else.
	tailnetLoginHeader = "Tailscale-User-Login"
	// consoleWriteHeader must be on every request that could change something. A page on
	// another site cannot add a header of its own to a cross-site request without a
	// preflight, which this listener never answers.
	consoleWriteHeader = "X-BookMeet-Console"

	consoleDefaultPort = "3001"
	consoleHome        = "/admin/console"
)

// ConsoleWanted reports whether the configuration asks for the console's own listener.
// Unset, or any other value, means there is none and the program behaves as before.
func ConsoleWanted() bool {
	switch consoleGateFromEnv() {
	case "tailnet", "cloudflare":
		return true
	}
	return false
}

// ConsoleAddr is where the console listens: always the loopback address, never a public
// one, on BOOKMEET_CONSOLE_PORT (3001 unless set).
func ConsoleAddr() (string, error) {
	port := strings.TrimSpace(os.Getenv("BOOKMEET_CONSOLE_PORT"))
	if port == "" {
		port = consoleDefaultPort
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("BOOKMEET_CONSOLE_PORT %q is not a port", port)
	}
	return net.JoinHostPort("127.0.0.1", port), nil
}

// consoleLogin is how a login is compared: lower case, no surrounding space.
func consoleLogin(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Console returns the console's own handler and the loopback address it must be served
// on. It reads the configuration when called. An error means there is nothing to serve.
func (m *Manager) Console() (addr string, h http.Handler, err error) {
	if addr, err = ConsoleAddr(); err != nil {
		return "", nil, err
	}
	if !m.someoneMayEnter(m.ctx) {
		return "", nil, errors.New("nobody is on the staff list: set BOOKMEET_OPERATOR_EMAIL")
	}
	if consoleGateFromEnv() == "cloudflare" {
		cf, err := cfAccessFromEnv()
		if err != nil {
			return "", nil, err
		}
		return addr, m.cloudflareDoor(m.tailnetRoutes(), cf), nil
	}
	return addr, m.ConsoleHandler(), nil
}

// ConsoleHandler serves the console's listener behind the Tailscale door.
func (m *Manager) ConsoleHandler() http.Handler {
	return m.tailnetDoor(m.tailnetRoutes())
}

// tailnetRoutes is everything the console's listener answers. Nothing of the customer app
// is here: no sign-in, no /v1 but the console's own, no MCP, no booking pages. A new route
// is added with mux.route and the permissions it needs (console_permissions.go), and into
// the inventory in console_tailnet_test.go.
func (m *Manager) tailnetRoutes() *consoleMux {
	mux := newConsoleMux()
	shell, policy, shellErr := consoleShell()
	if shellErr != nil {
		m.logger.Error("console: the page cannot be built; its data routes still answer", "error", shellErr)
	}
	static := http.StripPrefix("/admin", frontend.Static())

	mux.route("GET /{$}", func(w http.ResponseWriter, r *http.Request, _ consoleViewer) {
		http.Redirect(w, r, consoleHome, http.StatusFound)
	}, onStaff)
	page := func(w http.ResponseWriter, _ *http.Request, _ consoleViewer) {
		if shellErr != nil {
			http.Error(w, "the console page could not be built", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", policy)
		_, _ = w.Write(shell)
	}
	mux.route("GET "+consoleHome, page, onStaff)
	// One customer's page and the Staff page: the same built page, which reads which one
	// from the address.
	mux.route("GET "+consoleHome+"/customers/{id}", page, permCustomersView)
	mux.route("GET "+consoleHome+"/staff", page, permStaffView)
	// Beta signups: names and addresses, so contact details are needed too.
	mux.route("GET "+consoleHome+"/beta", page, permBetaView, permContactsView)
	mux.route("GET /v1/console/beta", m.consoleBeta, permBetaView, permContactsView)
	mux.route("GET /v1/console/beta.csv", m.consoleBetaCSV, permBetaView, permContactsView)
	// Working the list as a queue (beta_queue.go). Inviting also makes an invitation.
	mux.route("POST /v1/console/beta/{id}/invite", m.consoleBetaInvite,
		permBetaView, permContactsView, permBetaEdit, permInvitationsCreate)
	mux.route("PUT /v1/console/beta/{id}", m.consoleBetaEdit, permBetaView, permContactsView, permBetaEdit)
	mux.route("DELETE /v1/console/beta/{id}", m.consoleBetaDelete, permBetaView, permContactsView, permBetaDelete)
	// The built admin app's own files (scripts, styles, the icon): real files only.
	files := func(w http.ResponseWriter, r *http.Request, _ consoleViewer) { static.ServeHTTP(w, r) }
	mux.route("GET /admin/_app/", files, onStaff)
	mux.route("GET /admin/favicon.svg", files, onStaff)

	mux.route("GET /v1/console/whoami", func(w http.ResponseWriter, r *http.Request, who consoleViewer) {
		door, _ := r.Context().Value(consoleDoorKey{}).(string)
		consoleJSON(w, http.StatusOK, map[string]any{"login": who.login, "door": door,
			"owner": who.owner, "permissions": who.permissions(),
			// Told to the owner alone.
			"owner_setting_differs": who.owner && m.ownerSettingDiffers(r.Context())})
	}, onStaff)

	// Reading. What an answer holds is also narrowed by what the viewer may see.
	mux.route("GET /v1/console/customers", m.consoleCustomers, permCustomersView)
	mux.route("GET /v1/console/customers/{id}", m.consoleCustomerPage, permCustomersView)
	mux.route("GET /v1/console/support/log", m.consoleSupportLog, permSupportLogView)
	mux.route("GET /v1/console/flags", m.consoleFlags, permFeaturesView)
	mux.route("GET /v1/console/invitations", m.consoleInvitations, permInvitationsView)
	mux.route("GET /v1/console/staff", m.consoleStaffList, permStaffView)

	// Changing something. The door refuses each of these unless the console's own page
	// sent it (consoleOwnRequest), and each records who did it. Acting on a customer needs
	// seeing customers, and a screen that answers with itself needs seeing that screen.
	mux.route("PUT /v1/console/customers/{id}/people/{user}/flags", m.consoleSetPersonFlag,
		permCustomersView, permFeaturesView, permFeaturesEdit)
	mux.route("PUT /v1/console/customers/{id}/plan", m.consoleSetPlan,
		permCustomersView, permPlansView, permPlansEdit)
	mux.route("POST /v1/console/customers/{id}/people/{user}/reset", m.consoleSendReset,
		permCustomersView, permResetsSend)
	mux.route("POST /v1/console/customers/{id}/people/{user}/support", m.consoleSignInAs,
		permCustomersView, permSignInAsUse)
	// For one account this also needs Customers: view (checked in the handler).
	mux.route("PUT /v1/console/flags", m.consoleSetFlag, permFeaturesView, permFeaturesEdit)
	mux.route("POST /v1/console/invitations", m.consoleInvite, permInvitationsView, permInvitationsCreate)
	mux.route("POST /v1/console/invitations/withdraw", m.consoleWithdrawInvitation,
		permInvitationsView, permInvitationsDelete)
	mux.route("POST /v1/console/staff", m.consoleAddStaff, permStaffView, permStaffAdd)
	mux.route("PUT /v1/console/staff/{id}", m.consoleEditStaff, permStaffView, permStaffEdit)
	mux.route("DELETE /v1/console/staff/{id}", m.consoleRemoveStaff, permStaffView, permStaffRemove)
	mux.route("POST /v1/console/groups", m.consoleAddGroup, permStaffView, permStaffEdit)
	mux.route("PUT /v1/console/groups/{id}", m.consoleEditGroup, permStaffView, permStaffEdit)
	mux.route("DELETE /v1/console/groups/{id}", m.consoleDeleteGroup, permStaffView, permStaffEdit)
	return mux
}

type consoleDoorKey struct{}

// tailnetDoor is the check every request to the console's listener passes, before any
// route is looked up, when Tailscale Serve is in front of it.
func (m *Manager) tailnetDoor(next http.Handler) http.Handler {
	return m.consoleDoor(next, "tailnet", tailnetIdentity, func(r *http.Request) string {
		return clip(strings.Join(r.Header.Values(tailnetLoginHeader), ","), 120)
	})
}

// cloudflareDoor is the same check when Cloudflare Access is in front of it. A refusal
// never logs the token.
func (m *Manager) cloudflareDoor(next http.Handler, cf *cfAccess) http.Handler {
	return m.consoleDoor(next, "cloudflare", cf.identity, func(r *http.Request) string {
		return fmt.Sprintf("%d token(s)", len(r.Header.Values(cfAccessHeader)))
	})
}

// consoleDoor is the one door: who is asking comes from identity, and nobody else gets in.
func (m *Manager) consoleDoor(next http.Handler, door string, identity func(*http.Request) (string, bool), refused func(*http.Request) string) http.Handler {
	m.ensureOwner(m.ctx)
	if os.Getenv("BOOKMEET_CONSOLE_LOGINS") != "" {
		m.logger.Warn("console: BOOKMEET_CONSOLE_LOGINS is no longer read; add people on the console's Staff screen")
	}
	m.logger.Info("console: its own door", "door", door)

	return server.Recover(m.logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login, ok := identity(r)
		var who consoleViewer
		if ok {
			// The staff list is read for every request: someone removed a moment ago is
			// not let in. A list that cannot be read lets nobody in but the owner named in
			// the setting (break-glass, console_staff.go).
			var err error
			if who, ok, err = m.viewer(r.Context(), login); err != nil {
				m.logger.ErrorContext(r.Context(), "console: read the staff list", "error", err)
				ok = false
			}
		}
		if !ok {
			m.logger.WarnContext(r.Context(), "console: refused", "door", door, "method", r.Method, "path", r.URL.Path,
				"presented", refused(r))
			http.NotFound(w, r)
			return
		}
		// Identity is ambient (the browser adds nothing; Serve does), so a request that
		// could change something must show it was made by the console's own page.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !consoleOwnRequest(r) {
			m.logger.WarnContext(r.Context(), "console: refused a request from another origin",
				"login", login, "method", r.Method, "path", r.URL.Path)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		consoleHeaders(w.Header())
		if !strings.HasPrefix(r.URL.Path, "/admin/_app/") {
			m.logger.InfoContext(r.Context(), "console: request", "login", login, "method", r.Method, "path", r.URL.Path)
		}
		// Nothing a customer could hold is ever read here: it does not reach a handler.
		r = r.Clone(context.WithValue(context.WithValue(r.Context(), consoleViewerKey{}, who), consoleDoorKey{}, door))
		r.Header.Del("Cookie")
		r.Header.Del(cfAccessHeader)
		r.Header.Del("Authorization")
		r.Header.Del("X-API-Key")
		next.ServeHTTP(w, r)
	}))
}

// tailnetIdentity is who Tailscale says is asking: exactly one Tailscale-User-Login.
// Whether they are let in is the staff list's to say.
func tailnetIdentity(r *http.Request) (string, bool) {
	values := r.Header.Values(tailnetLoginHeader)
	if len(values) != 1 {
		return "", false
	}
	login := consoleLogin(values[0])
	return login, login != ""
}

// consoleOwnRequest reports whether a request was made by the console's own page: it names
// its origin, the origin is the host it was sent to, and it carries the console's header.
func consoleOwnRequest(r *http.Request) bool {
	if r.Header.Get(consoleWriteHeader) != "1" {
		return false
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host == "" || r.Host == "" {
		return false
	}
	return strings.EqualFold(origin.Host, r.Host)
}

// consoleHeaders are sent with everything the console answers to someone it let in.
func consoleHeaders(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("X-Robots-Tag", "noindex, nofollow")
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

var (
	shellInlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	shellOutsideLink  = regexp.MustCompile(`(?m)^[ \t]*<link[^>]*\shref="https?://[^>]*>[ \t]*\r?\n`)
)

// consoleMarker tells the built admin app that it is running as the console, so it draws
// the console alone. It is a hint for the page; the server decides everything.
const consoleMarker = `<meta name="bookmeet-console" content="tailnet" />`

// consoleShell is the admin app's page as the console serves it: marked as the console,
// with nothing loaded from another site, and a policy that lets only its own files and its
// one inline start-up script run.
func consoleShell() (page []byte, policy string, err error) {
	raw, err := frontend.Shell()
	if err != nil {
		return nil, "", err
	}
	html := shellOutsideLink.ReplaceAllString(string(raw), "")
	if !strings.Contains(html, "</head>") {
		return nil, "", errors.New("the built page has no </head>")
	}
	html = strings.Replace(html, "</head>", "\t"+consoleMarker+"\n\t</head>", 1)
	scripts := []string{"'self'"}
	for _, s := range shellInlineScript.FindAllStringSubmatch(html, -1) {
		sum := sha256.Sum256([]byte(s[1]))
		scripts = append(scripts, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	policy = strings.Join([]string{
		"default-src 'none'",
		"script-src " + strings.Join(scripts, " "),
		// Components set style attributes; there is no way to list those ahead of time.
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data:",
		"font-src 'self'",
		"connect-src 'self'",
		"frame-ancestors 'none'",
		"base-uri 'none'",
		"form-action 'self'",
	}, "; ")
	return []byte(html), policy, nil
}
