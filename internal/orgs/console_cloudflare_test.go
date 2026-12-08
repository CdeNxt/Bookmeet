package orgs

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A stand-in Cloudflare Access team: its signing key, the certs address the door reads,
// and a way to sign tokens as Cloudflare would (or as an attacker might).
type cfTeam struct {
	key, other *rsa.PrivateKey
	kid        string
	aud        string
	issuer     string
	certs      *httptest.Server
	reads      atomic.Int32
}

func newCFTeam(t *testing.T) *cfTeam {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	c := &cfTeam{key: key, other: other, kid: "kid-1", aud: "aud-tag-for-the-console"}
	c.certs = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		c.reads.Add(1)
		e := big.NewInt(int64(key.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": c.kid, "kty": "RSA", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(e),
		}}})
	}))
	t.Cleanup(c.certs.Close)
	c.issuer = "https://bookmeet-test.cloudflareaccess.com"
	return c
}

// door is the console behind the Cloudflare door, pointed at this team's certs.
func (c *cfTeam) door(t *testing.T, w *world) http.Handler {
	t.Helper()
	t.Setenv("BOOKMEET_CF_ACCESS_TEAM_DOMAIN", "bookmeet-test")
	t.Setenv("BOOKMEET_CF_ACCESS_AUD", c.aud)
	cf, err := cfAccessFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cf.issuer != c.issuer {
		t.Fatalf("issuer = %s", cf.issuer)
	}
	cf.certsURL = c.certs.URL
	return w.m.cloudflareDoor(w.m.tailnetRoutes(), cf)
}

type cfToken struct {
	alg, kid string
	signer   *rsa.PrivateKey
	claims   map[string]any
}

func (c *cfTeam) good(email string) cfToken {
	return cfToken{alg: "RS256", kid: c.kid, signer: c.key, claims: map[string]any{
		"aud": []string{c.aud}, "iss": c.issuer, "email": email,
		"exp": time.Now().Add(10 * time.Minute).Unix(), "iat": time.Now().Unix(), "nbf": time.Now().Add(-time.Minute).Unix(),
	}}
}

func (tk cfToken) String() string {
	seg := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	head := seg(map[string]string{"alg": tk.alg, "kid": tk.kid, "typ": "JWT"})
	body := seg(tk.claims)
	sum := sha256.Sum256([]byte(head + "." + body))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, tk.signer, crypto.SHA256, sum[:])
	return head + "." + body + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func withToken(token string, more ...map[string]string) map[string]string {
	h := map[string]string{cfAccessHeader: token}
	for _, m := range more {
		for k, v := range m {
			h[k] = v
		}
	}
	return h
}

// With Cloudflare's stamp for the operator, the console answers and says which door.
func TestConsoleCloudflare_answersTheOperator(t *testing.T) {
	w, _, _, _ := doorWorld(t)
	team := newCFTeam(t)
	door := team.door(t, w)

	rec := knock(door, "GET", "/v1/console/whoami", withToken(team.good("Alpha@Example.com").String()))
	if rec.Code != http.StatusOK {
		t.Fatalf("whoami = %d: %s", rec.Code, rec.Body)
	}
	var who struct{ Login, Door string }
	_ = json.Unmarshal(rec.Body.Bytes(), &who)
	if who.Login != "alpha@example.com" || who.Door != "cloudflare" {
		t.Errorf("whoami = %+v", who)
	}
	if rec := knock(door, "GET", "/v1/console/customers", withToken(team.good("alpha@example.com").String())); rec.Code != http.StatusOK {
		t.Errorf("customers = %d", rec.Code)
	}
	// A change still has to come from the console's own page.
	if rec := knock(door, "PUT", "/v1/console/flags", withToken(team.good("alpha@example.com").String())); rec.Code != http.StatusForbidden {
		t.Errorf("a change without the page's header = %d, want 403", rec.Code)
	}
}

// Everything that is not a good stamp for someone on the list is the same 404, on every
// address: Maya's list (note 46) and a few more.
func TestConsoleCloudflare_refusesEveryoneElse(t *testing.T) {
	w, _, _, _ := doorWorld(t)
	team := newCFTeam(t)
	door := team.door(t, w)

	forged := team.good("alpha@example.com")
	forged.signer = team.other
	wrongAud := team.good("alpha@example.com")
	wrongAud.claims["aud"] = []string{"another-application"}
	audString := team.good("alpha@example.com")
	audString.claims["aud"] = "another-application"
	expired := team.good("alpha@example.com")
	expired.claims["exp"] = time.Now().Add(-time.Second).Unix()
	noExpiry := team.good("alpha@example.com")
	delete(noExpiry.claims, "exp")
	future := team.good("alpha@example.com")
	future.claims["nbf"] = time.Now().Add(10 * time.Minute).Unix()
	wrongIssuer := team.good("alpha@example.com")
	wrongIssuer.claims["iss"] = "https://someone-else.cloudflareaccess.com"
	wrongEmail := team.good("mallory@example.com")
	noEmail := team.good("")
	hs := team.good("alpha@example.com")
	hs.alg = "HS256"
	unknownKid := team.good("alpha@example.com")
	unknownKid.kid = "kid-made-up"
	good := team.good("alpha@example.com").String()
	parts := strings.Split(good, ".")
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"alpha@example.com","aud":["`+team.aud+`"],"iss":"`+team.issuer+`","exp":9999999999}`)) + "." + parts[2]
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"kid-1"}`)) + "." + parts[1] + "."

	cases := map[string]map[string]string{
		"no header":                     nil,
		"a Tailscale login instead":     asLogin("alpha@example.com"),
		"empty token":                   withToken(""),
		"garbage":                       withToken("not-a-token"),
		"signed by another key":         withToken(forged.String()),
		"wrong audience":                withToken(wrongAud.String()),
		"wrong audience as a string":    withToken(audString.String()),
		"expired":                       withToken(expired.String()),
		"no expiry":                     withToken(noExpiry.String()),
		"not valid yet":                 withToken(future.String()),
		"wrong issuer":                  withToken(wrongIssuer.String()),
		"wrong email":                   withToken(wrongEmail.String()),
		"no email":                      withToken(noEmail.String()),
		"HS256":                         withToken(hs.String()),
		"alg none":                      withToken(none),
		"unknown key":                   withToken(unknownKid.String()),
		"claims swapped under the sig":  withToken(tampered),
		"good token, customer's cookie": withToken(wrongEmail.String(), asSession(w.tenants[2].session)),
	}
	for name, headers := range cases {
		for _, p := range doorProbes() {
			if rec := knock(door, p.method, p.path, headers); rec.Code != http.StatusNotFound {
				t.Errorf("%s: %s %s = %d, want 404", name, p.method, p.path, rec.Code)
			}
		}
	}
	// Two stamps at once is not one person.
	r := httptest.NewRequest("GET", "https://"+doorHost+"/v1/console/whoami", nil)
	r.Header.Add(cfAccessHeader, good)
	r.Header.Add(cfAccessHeader, good)
	rec := httptest.NewRecorder()
	door.ServeHTTP(rec, r)
	if rec.Code != http.StatusNotFound {
		t.Errorf("two tokens = %d, want 404", rec.Code)
	}
	// Made-up key ids do not make the door read Cloudflare's keys again and again.
	if n := team.reads.Load(); n > 2 {
		t.Errorf("the certs were read %d times", n)
	}
}

// A request that does not come through Cloudflare (bookmeet.fly.dev, the public app) gets
// nothing of the console, even with a good stamp on it: the public listener never reads it.
func TestConsoleCloudflare_publicListenerIgnoresTheStamp(t *testing.T) {
	w, _, _, two := doorWorld(t)
	team := newCFTeam(t)
	stamp := withToken(team.good("alpha@example.com").String())
	if rec := w.do("GET", "/v1/console/whoami", nil, stamp); rec.Code != http.StatusNotFound {
		t.Errorf("public whoami with a good stamp = %d, want 404", rec.Code)
	}
	for _, p := range publicConsoleProbes(two) {
		if rec := w.do(p.method, p.path, nil, withToken(stamp[cfAccessHeader], ownPage)); rec.Code != http.StatusNotFound {
			t.Errorf("public %s %s with a good stamp = %d, want 404", p.method, p.path, rec.Code)
		}
	}
	if rec := w.do("GET", "/v1/users/me", nil, stamp); rec.Code != http.StatusUnauthorized {
		t.Errorf("public /v1/users/me with only a stamp = %d, want 401", rec.Code)
	}
}

// Without the team or the audience there is nothing to check a stamp against: no console.
func TestConsoleCloudflare_nothingWithoutConfiguration(t *testing.T) {
	for _, env := range [][2]string{{"", "aud"}, {"team", ""}} {
		t.Setenv("BOOKMEET_CF_ACCESS_TEAM_DOMAIN", env[0])
		t.Setenv("BOOKMEET_CF_ACCESS_AUD", env[1])
		if _, err := cfAccessFromEnv(); err == nil {
			t.Errorf("team %q, audience %q: configured", env[0], env[1])
		}
	}
	t.Setenv("BOOKMEET_CONSOLE", "cloudflare")
	t.Setenv("BOOKMEET_OPERATOR_EMAIL", "alpha@example.com")
	t.Setenv("BOOKMEET_CF_ACCESS_TEAM_DOMAIN", "")
	if !ConsoleWanted() {
		t.Error("BOOKMEET_CONSOLE=cloudflare is not a console")
	}
	w := newWorld(t)
	if _, _, err := w.m.Console(); err == nil {
		t.Error("the Cloudflare door opened with no team configured")
	}
}

// On production Cloudflare reaches the public app for the console's own host name: that
// host is the console behind the door and nothing else; every other host is the customer
// app, which has no console, whatever stamp a request carries.
func TestConsoleCloudflare_ownHostOnThePublicListener(t *testing.T) {
	w, _, _, two := doorWorld(t)
	team := newCFTeam(t)
	old := cfCertsURL
	cfCertsURL = func(string) string { return team.certs.URL }
	t.Cleanup(func() { cfCertsURL = old })
	t.Setenv("BOOKMEET_CONSOLE", "cloudflare")
	t.Setenv("BOOKMEET_CONSOLE_HOST", "Console.BookMeet.example")
	t.Setenv("BOOKMEET_CF_ACCESS_TEAM_DOMAIN", "bookmeet-test")
	t.Setenv("BOOKMEET_CF_ACCESS_AUD", team.aud)
	h := w.m.Handler()
	send := func(host, method, path string, headers map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://"+host+path, nil)
		r.RemoteAddr = "203.0.113.9:4000"
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	stamp := withToken(team.good("alpha@example.com").String())

	if rec := send("console.bookmeet.example", "GET", "/v1/console/whoami", stamp); rec.Code != http.StatusOK {
		t.Fatalf("console host with a good stamp = %d: %s", rec.Code, rec.Body)
	}
	if rec := send("console.bookmeet.example:443", "GET", "/v1/console/customers", stamp); rec.Code != http.StatusOK {
		t.Errorf("console host with a port = %d", rec.Code)
	}
	// The console's host without Cloudflare's stamp (someone sending that Host to Fly's
	// address directly) is the 404 on everything, the customer app included.
	for _, p := range doorProbes() {
		if rec := send("console.bookmeet.example", p.method, p.path, asSession(two.session)); rec.Code != http.StatusNotFound {
			t.Errorf("console host, no stamp: %s %s = %d, want 404", p.method, p.path, rec.Code)
		}
	}
	// Every other host is the customer app: no console there, stamp or not.
	for _, host := range []string{"bookmeet.example", "bookmeet.fly.dev"} {
		if rec := send(host, "GET", "/v1/console/whoami", stamp); rec.Code != http.StatusNotFound {
			t.Errorf("%s whoami with a good stamp = %d, want 404", host, rec.Code)
		}
		if rec := send(host, "GET", "/healthz", nil); rec.Code != http.StatusOK {
			t.Errorf("%s /healthz = %d: the customer app should answer", host, rec.Code)
		}
	}
	// Without the host setting the public listener is as it was.
	t.Setenv("BOOKMEET_CONSOLE_HOST", "")
	h = w.m.Handler()
	if rec := send("console.bookmeet.example", "GET", "/v1/console/whoami", stamp); rec.Code != http.StatusNotFound {
		t.Errorf("no host configured: whoami = %d, want 404", rec.Code)
	}
}

// When Cloudflare's keys cannot be read, the door fails closed: a good token is refused,
// and keys held from before stop counting after their hour. The email is compared without
// regard to case.
func TestConsoleCloudflare_failsClosedWithoutKeys(t *testing.T) {
	w, _, _, _ := doorWorld(t)
	team := newCFTeam(t)
	t.Setenv("BOOKMEET_CF_ACCESS_TEAM_DOMAIN", "bookmeet-test")
	t.Setenv("BOOKMEET_CF_ACCESS_AUD", team.aud)
	cf, err := cfAccessFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now()
	cf.now = func() time.Time { return clock }
	door := w.m.cloudflareDoor(w.m.tailnetRoutes(), cf)
	whoami := func(email string) int {
		tk := team.good(email)
		tk.claims["exp"] = clock.Add(10 * time.Minute).Unix()
		tk.claims["nbf"] = clock.Add(-time.Minute).Unix()
		return knock(door, "GET", "/v1/console/whoami", withToken(tk.String())).Code
	}

	// Cloudflare unreachable from the start: nothing gets in.
	cf.certsURL = "http://127.0.0.1:1/certs"
	if got := whoami("alpha@example.com"); got != http.StatusNotFound {
		t.Errorf("no keys readable: whoami = %d, want 404", got)
	}
	// Keys readable: in, and the email's case does not matter.
	cf.certsURL = team.certs.URL
	clock = clock.Add(time.Minute) // past the 30-second retry spacing
	if got := whoami("ALPHA@Example.COM"); got != http.StatusOK {
		t.Fatalf("keys readable: whoami = %d, want 200", got)
	}
	// Cloudflare goes away: the held keys still count within their hour...
	cf.certsURL = "http://127.0.0.1:1/certs"
	clock = clock.Add(30 * time.Minute)
	if got := whoami("alpha@example.com"); got != http.StatusOK {
		t.Errorf("within the hour: whoami = %d, want 200", got)
	}
	// ...and not after it.
	clock = clock.Add(31 * time.Minute)
	if got := whoami("alpha@example.com"); got != http.StatusNotFound {
		t.Errorf("keys past their hour and unreadable: whoami = %d, want 404", got)
	}
	// Cloudflare back: in again.
	cf.certsURL = team.certs.URL
	clock = clock.Add(time.Minute)
	if got := whoami("alpha@example.com"); got != http.StatusOK {
		t.Errorf("keys readable again: whoami = %d, want 200", got)
	}
}
