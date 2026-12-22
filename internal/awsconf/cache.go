package awsconf

import (
	"crypto/sha1" //nolint:gosec // the AWS CLI names its cache files by SHA-1
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Token is a login's cached token, as the AWS CLI wrote it.
type Token struct {
	StartURL    string    `json:"startUrl"`
	Region      string    `json:"region"`
	AccessToken string    `json:"accessToken"`
	Expires     time.Time `json:"-"`
	Refreshable bool      `json:"-"` // it has a refresh token (an sso-session's)
}

// CacheDir is home's SSO cache.
func CacheDir(home string) string { return filepath.Join(home, ".aws", "sso", "cache") }

// cacheFile is where the AWS CLI keeps l's token: the SHA-1 of its
// session's name, or of the start URL for a legacy profile.
func cacheFile(home string, l Login) string {
	key := l.Name
	if key == "" {
		key = l.StartURL
	}
	h := sha1.Sum([]byte(key)) //nolint:gosec // the CLI's naming, not a secret
	return filepath.Join(CacheDir(home), hex.EncodeToString(h[:])+".json")
}

// CachedToken is l's token in home's SSO cache; ok false when it has
// none (never logged in, or logged out).
func CachedToken(home string, l Login) (Token, bool) {
	if t, ok := readToken(cacheFile(home, l)); ok {
		return t, true
	}
	if l.StartURL == "" {
		return Token{}, false
	}
	// Named otherwise (another CLI's naming): the newest with its start URL.
	fs, _ := filepath.Glob(filepath.Join(CacheDir(home), "*.json"))
	var best Token
	found := false
	for _, f := range fs {
		if t, ok := readToken(f); ok && strings.TrimRight(t.StartURL, "/") == strings.TrimRight(l.StartURL, "/") && t.AccessToken != "" && (!found || t.Expires.After(best.Expires)) {
			best, found = t, true
		}
	}
	return best, found
}

func readToken(path string) (Token, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Token{}, false
	}
	var raw struct {
		Token
		ExpiresAt    string `json:"expiresAt"`
		RefreshToken string `json:"refreshToken"`
	}
	if json.Unmarshal(b, &raw) != nil || raw.AccessToken == "" {
		return Token{}, false
	}
	t := raw.Token
	t.Refreshable = raw.RefreshToken != ""
	t.Expires = parseExpiry(raw.ExpiresAt)
	return t, true
}

// parseExpiry reads the CLI's expiresAt: RFC 3339 (v2), or with a UTC
// suffix (v1).
func parseExpiry(s string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05UTC", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// State is a login's state at now.
type State struct {
	LoggedIn bool      // a token is cached
	Expires  time.Time // when it runs out
	Valid    bool      // cached and not run out, or renewing itself
	// Renews is an sso-session's: the CLI renews its token (an hour's)
	// as it runs out, until the portal's session ends, which the cache
	// doesn't say; Expires is only the token's.
	Renews bool
}

// LoginState is l's state in home at now.
func LoginState(home string, l Login, now time.Time) State {
	t, ok := CachedToken(home, l)
	if !ok {
		return State{}
	}
	return State{LoggedIn: true, Expires: t.Expires, Valid: t.Refreshable || t.Expires.After(now), Renews: t.Refreshable}
}
