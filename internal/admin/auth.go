package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/adminauth"
)

const sessionCookie = "__Host-ploos-admin"
const csrfCookie = "__Host-ploos-admin-login"
const sessionLife = 8 * time.Hour

type session struct {
	expires time.Time
	csrf    string
}

type authentication struct {
	credential adminauth.Credential
	origin     string
	key        []byte
	mu         sync.Mutex
	sessions   map[[32]byte]session
	lastTry    time.Time
	failures   int
	hashing    bool
}

func randomToken() string {
	bytes := make([]byte, 32)
	_, _ = rand.Read(bytes) // Go 1.26 terminates if the system CSPRNG fails.
	return base64.RawURLEncoding.EncodeToString(bytes)
}

func adminCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (a *authentication) sameOrigin(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin == a.origin
	}
	u, err := url.Parse(r.Referer())
	return err == nil && u.Scheme+"://"+u.Host == a.origin
}

func (a *authentication) sign(message string) string {
	mac := hmac.New(sha256.New, a.key)
	_, _ = mac.Write([]byte(message))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *authentication) loginToken(w http.ResponseWriter) string {
	message := strconv.FormatInt(time.Now().Add(15*time.Minute).Unix(), 10) + "." + randomToken()
	token := message + "." + a.sign(message)
	adminCookie(w, csrfCookie, token, 900)
	return token
}

func (a *authentication) validLoginToken(r *http.Request, token string) bool {
	cookie, err := r.Cookie(csrfCookie)
	if err != nil || !hmac.Equal([]byte(cookie.Value), []byte(token)) {
		return false
	}
	expiry, rest, found := strings.Cut(token, ".")
	nonce, signature, signed := strings.Cut(rest, ".")
	until, err := strconv.ParseInt(expiry, 10, 64)
	return found && signed && err == nil && until > time.Now().Unix() &&
		hmac.Equal([]byte(signature), []byte(a.sign(expiry+"."+nonce)))
}

func (a *authentication) verify(password string, now time.Time) (accepted, limited bool) {
	a.mu.Lock()
	if now.Sub(a.lastTry) >= time.Minute {
		a.failures = 0
	}
	if a.hashing || a.failures >= 5 {
		a.mu.Unlock()
		return false, true
	}
	a.hashing, a.lastTry = true, now
	a.mu.Unlock()
	accepted = a.credential.Verify(password)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hashing = false
	if accepted {
		a.failures = 0
	} else {
		a.failures++
	}
	return accepted, false
}

func (a *authentication) issue(w http.ResponseWriter, now time.Time) {
	token := randomToken()
	a.mu.Lock()
	defer a.mu.Unlock()
	// A single operator has one interactive session. Login rotates the token
	// and invalidates the previous session independently of client cookies.
	clear(a.sessions)
	a.sessions[sha256.Sum256([]byte(token))] = session{now.Add(sessionLife), randomToken()}
	adminCookie(w, sessionCookie, token, int(sessionLife.Seconds()))
}

func (a *authentication) lookup(r *http.Request, now time.Time) (session, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || len(cookie.Value) != 43 {
		return session{}, false
	}
	key := sha256.Sum256([]byte(cookie.Value))
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[key]
	if !ok || !now.Before(session.expires) {
		delete(a.sessions, key)
		return session, false
	}
	return session, true
}

func (a *authentication) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, sha256.Sum256([]byte(cookie.Value)))
		a.mu.Unlock()
	}
	adminCookie(w, sessionCookie, "", -1)
}
