package handler

// The beta signup form on the homepage carries the time the page was written, signed, so
// that POST /beta (internal/orgs/beta.go) can refuse a form sent faster than a person
// fills one in. It is not a secret and names nobody. The key is the service's own, the
// same for every organisation: the page belongs to the service.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var betaStampKey atomic.Pointer[[]byte]

func init() {
	// Until a key is set, one that lasts as long as the process.
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	betaStampKey.Store(&b)
}

// SetBetaStampKey derives the signing key from the service's secret, so that a page opened
// before a restart still sends.
func SetBetaStampKey(secret string) {
	if secret == "" {
		return
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("bookmeet beta form"))
	b := mac.Sum(nil)
	betaStampKey.Store(&b)
}

func betaSignature(seconds string) string {
	mac := hmac.New(sha256.New, *betaStampKey.Load())
	mac.Write([]byte(seconds))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// BetaStamp is the value the form carries for a page written at that moment.
func BetaStamp(at time.Time) string {
	s := strconv.FormatInt(at.Unix(), 10)
	return s + "." + betaSignature(s)
}

// BetaStampTime reads a stamp this service signed.
func BetaStampTime(stamp string) (time.Time, bool) {
	s, sig, ok := strings.Cut(stamp, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(betaSignature(s))) {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(n, 0), true
}
