package orgs

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// The console's door behind Cloudflare Access (production; J, 2026-12-07 17:30).
//
// With BOOKMEET_CONSOLE=cloudflare the console's own listener is the same loopback
// listener as with "tailnet" (console_tailnet.go), reached through Cloudflare (a tunnel on
// the machine) instead of `tailscale serve`, and the door checks a different stamp:
// Cloudflare Access signs a token for each request it lets through and sends it in
// Cf-Access-Jwt-Assertion. Every request must carry exactly one, and it must
//
//   - be signed (RS256) by one of the team's current keys, read from
//     https://<team>.cloudflareaccess.com/cdn-cgi/access/certs;
//   - name this application's audience tag (BOOKMEET_CF_ACCESS_AUD) and the team as issuer;
//   - not have expired, nor start in the future;
//   - carry an email that is on the console's list (BOOKMEET_OPERATOR_EMAIL,
//     BOOKMEET_CONSOLE_LOGINS).
//
// Anything else is the 404 a missing page gives, exactly like the Tailscale door. The
// token is never logged. docs/agent-notes/operator-console.md.

const cfAccessHeader = "Cf-Access-Jwt-Assertion"

// cfCertsURL is where the team's signing keys are published. A test points it elsewhere.
var cfCertsURL = func(issuer string) string { return issuer + "/cdn-cgi/access/certs" }

// withConsoleHost puts the console on the public listener for one host name only, when
// Cloudflare reaches production there (console.bookmeet.date, Jonah's step 2): with
// BOOKMEET_CONSOLE=cloudflare and BOOKMEET_CONSOLE_HOST set, a request for that host goes
// to the console behind the Cloudflare door and never to the customer app; every other
// host (bookmeet.date, bookmeet.fly.dev) gets the customer app, which has no console. A
// request that names the console's host but skips Cloudflare has no good stamp: 404.
// Anything missing in the configuration leaves the public listener as it was.
func (m *Manager) withConsoleHost(app http.Handler) http.Handler {
	host := consoleHostFromEnv()
	if consoleGateFromEnv() != "cloudflare" || host == "" {
		return app
	}
	if len(consoleLoginsFromEnv()) == 0 {
		m.logger.Error("console: no login is allowed; the console host is off", "host", host)
		return app
	}
	cf, err := cfAccessFromEnv()
	if err != nil {
		m.logger.Error("console: the console host is off", "host", host, "error", err)
		return app
	}
	console := m.cloudflareDoor(m.tailnetRoutes(), cf)
	m.logger.Info("console: served on its own host behind Cloudflare Access", "host", host)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requestHost(r) == host {
			console.ServeHTTP(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}

// consoleHostFromEnv is the console's host name, lower case, without a port.
func consoleHostFromEnv() string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(os.Getenv("BOOKMEET_CONSOLE_HOST"))), ".")
}

func requestHost(r *http.Request) string {
	h := strings.ToLower(r.Host)
	if i := strings.LastIndex(h, ":"); i >= 0 && !strings.Contains(h[i:], "]") {
		h = h[:i]
	}
	return strings.TrimSuffix(h, ".")
}

// consoleGateFromEnv is which stamp the console's door checks.
func consoleGateFromEnv() string {
	return strings.ToLower(strings.TrimSpace(os.Getenv("BOOKMEET_CONSOLE")))
}

type cfAccess struct {
	issuer   string // https://<team>.cloudflareaccess.com
	aud      string
	certsURL string
	client   *http.Client
	now      func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time // when the keys were last read
	tried   time.Time // when a read was last attempted
}

// cfAccessFromEnv reads the team and the audience tag. Both are required: without them
// there is nothing to check a token against, and the console stays shut.
func cfAccessFromEnv() (*cfAccess, error) {
	team := strings.TrimSpace(os.Getenv("BOOKMEET_CF_ACCESS_TEAM_DOMAIN"))
	aud := strings.TrimSpace(os.Getenv("BOOKMEET_CF_ACCESS_AUD"))
	if team == "" || aud == "" {
		return nil, errors.New("set BOOKMEET_CF_ACCESS_TEAM_DOMAIN and BOOKMEET_CF_ACCESS_AUD for the Cloudflare door")
	}
	team = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(team, "https://"), "http://"), "/")
	if !strings.HasSuffix(team, ".cloudflareaccess.com") {
		team += ".cloudflareaccess.com"
	}
	issuer := "https://" + team
	return &cfAccess{issuer: issuer, aud: aud, certsURL: cfCertsURL(issuer),
		client: &http.Client{Timeout: 10 * time.Second}, now: time.Now}, nil
}

type cfClaims struct {
	Aud   json.RawMessage `json:"aud"`
	Iss   string          `json:"iss"`
	Exp   int64           `json:"exp"`
	Nbf   int64           `json:"nbf"`
	Email string          `json:"email"`
}

// identity is the whole authorisation of the console's door under Cloudflare.
func (c *cfAccess) identity(r *http.Request, allowed map[string]bool) (string, bool) {
	values := r.Header.Values(cfAccessHeader)
	if len(values) != 1 {
		return "", false
	}
	claims, err := c.verify(r.Context(), values[0])
	if err != nil {
		return "", false
	}
	login := consoleLogin(claims.Email)
	if login == "" || !allowed[login] {
		return "", false
	}
	return login, true
}

func (c *cfAccess) verify(ctx context.Context, token string) (*cfClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a token")
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodeSegment(parts[0], &head); err != nil {
		return nil, err
	}
	if head.Alg != "RS256" || head.Kid == "" {
		return nil, errors.New("unexpected algorithm")
	}
	key, err := c.key(ctx, head.Kid)
	if err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return nil, errors.New("bad signature")
	}
	var claims cfClaims
	if err := decodeSegment(parts[1], &claims); err != nil {
		return nil, err
	}
	now := c.now().Unix()
	const skew = 30 // seconds of clock difference allowed for nbf only
	switch {
	case claims.Iss != c.issuer:
		return nil, errors.New("wrong issuer")
	case !audienceHas(claims.Aud, c.aud):
		return nil, errors.New("wrong audience")
	case claims.Exp == 0 || now >= claims.Exp:
		return nil, errors.New("expired")
	case claims.Nbf != 0 && claims.Nbf > now+skew:
		return nil, errors.New("not yet valid")
	}
	return &claims, nil
}

func decodeSegment(seg string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// audienceHas reads "aud" as Cloudflare sends it (a list) or as a single string.
func audienceHas(raw json.RawMessage, want string) bool {
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		var one string
		if json.Unmarshal(raw, &one) != nil {
			return false
		}
		list = []string{one}
	}
	for _, a := range list {
		if a == want {
			return true
		}
	}
	return false
}

// key returns the team's signing key with this id. Keys are kept for an hour at most
// (cfKeysLast). They are read again when they are older, or sooner when a token names one
// we do not have (Cloudflare rotates them), but a read is tried at most every 30 seconds,
// so a stream of made-up key ids cannot make us hammer Cloudflare. It fails closed: when
// the keys cannot be read and the ones we hold are past their hour, nothing is accepted.
func (c *cfAccess) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	fresh := func() bool { return c.keys != nil && now.Sub(c.fetched) < cfKeysLast }
	if k, ok := c.keys[kid]; ok && fresh() {
		return k, nil
	}
	if now.Sub(c.tried) >= 30*time.Second {
		c.tried = now
		if keys, err := c.fetch(ctx); err == nil {
			c.keys, c.fetched = keys, now
		}
	}
	if !fresh() {
		return nil, errors.New("no current keys")
	}
	if k, ok := c.keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("unknown key")
}

// cfKeysLast is how long keys read from Cloudflare are trusted without reading them again.
const cfKeysLast = time.Hour

func (c *cfAccess) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.certsURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("certs: %s", res.Status)
	}
	var doc struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "RSA" || k.Kid == "" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return nil, errors.New("certs: no RSA keys")
	}
	return keys, nil
}
