package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxBody     = 4 << 20
	tokenMargin = 60 * time.Second // a token is renewed this long before it expires
	// minTokenLifetime applies if a token answer has no expire_time; it must
	// exceed tokenMargin or the token would be renewed on every call.
	minTokenLifetime = 5 * time.Minute
	maxTokenLifetime = 30 * 24 * time.Hour
)

// Result codes of the OpenAPI the client reacts to.
const (
	codeTokenExpired  = 1010
	codeTokenInvalid  = 1011
	codeTokenMissing  = 1012
	codeTokenError    = 1400
	codeRateLimit     = 1199
	codeRateLimitAlt  = 1110
	codeBadCommand    = 2008 // command or value not supported by the device
	codeDeviceOffline = 2009
)

// apiError is an error result of the API ({"success": false, "code": ...}).
type apiError struct {
	Code int
	Msg  string
}

func (e *apiError) Error() string {
	if txt := plainError(e.Code); txt != "" {
		return fmt.Sprintf("tuya API error %d: %s", e.Code, txt)
	}
	return fmt.Sprintf("tuya API error %d: %s", e.Code, e.Msg)
}

// rateLimited says the cloud asks to slow down.
func (e *apiError) rateLimited() bool { return e.Code == codeRateLimit || e.Code == codeRateLimitAlt }

// notSubscribed says the cloud project lacks a service (or its subscription ran out).
func (e *apiError) notSubscribed() bool {
	return e.Code >= 28841001 && e.Code <= 28841106
}

// retryWithNewToken says that a fresh token may fix the call.
func (e *apiError) retryWithNewToken() bool {
	switch e.Code {
	case codeTokenExpired, codeTokenInvalid, codeTokenMissing, codeTokenError:
		return true
	}
	return false
}

// plainError explains the codes a user can act on; "" for the others.
func plainError(code int) string {
	switch {
	case code == 1004:
		return "signature invalid (check access ID and secret, and the clock of this machine)"
	case code == 1005:
		return "client ID invalid (check the access ID and the region of the cloud project)"
	case code == 1010:
		return "token expired"
	case code == 1106:
		return "permission denied (the device or account is not linked to the cloud project)"
	case code == 1114:
		return "IP address not allowed (add this machine's IP to the project's allow list)"
	case code == 1199 || code == 1110:
		return "too many requests (polling pauses for one round)"
	case code >= 28841001 && code <= 28841004:
		return "cloud subscription missing or expired (renew it in the Tuya account)"
	case code == 2009:
		return "device is offline"
	case code >= 28841101 && code <= 28841106:
		return "API not subscribed (subscribe it in the cloud project)"
	}
	return ""
}

// validID is what IDs from cloud answers (device IDs, user ID) and refresh
// tokens must look like before they become part of a request path.
var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// clampLifetime turns expire_time (seconds) into a lifetime between
// minTokenLifetime and maxTokenLifetime, whatever the answer says (also
// nothing, tiny or absurdly large values).
func clampLifetime(seconds float64) time.Duration {
	if !(seconds > minTokenLifetime.Seconds()) { // also NaN
		return minTokenLifetime
	}
	if seconds > maxTokenLifetime.Seconds() {
		return maxTokenLifetime
	}
	return time.Duration(seconds) * time.Second
}

// tokenInfo is a granted access token with its refresh token.
type tokenInfo struct {
	access, refresh, uid string
	expires              time.Time
}

// client talks to the Tuya cloud. Neither the access secret nor a token
// ever shows up in an error or a log line.
type client struct {
	base   string
	id     string
	secret string
	http   *http.Client
	now    func() time.Time
	nonce  func() string

	mu     sync.RWMutex // guards tok; never held over network I/O
	tok    tokenInfo
	tokSem chan struct{} // one token request at a time; waiting honours the context
}

func newClient(base, id, secret string) *client {
	return &client{base: base, id: id, secret: secret, now: time.Now, nonce: newNonce, tokSem: make(chan struct{}, 1),
		http: &http.Client{Timeout: 20 * time.Second,
			// The signed headers must never follow a redirect to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// connected says whether the client holds a token. It never waits for a
// token request in progress.
func (c *client) connected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.tok.access != ""
}

// call does a business request (getting a token first if needed) and
// returns the result. An error result that a new token can fix drops the
// token, fetches one and repeats the call exactly once.
func (c *client) call(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, error) {
	retry := true
	for {
		tok, err := c.ensureToken(ctx)
		if err != nil {
			return nil, err
		}
		data, err := c.send(ctx, method, path, query, body, tok.access)
		var ae *apiError
		if errors.As(err, &ae) && ae.retryWithNewToken() && retry {
			retry = false
			c.dropToken(tok.access)
			continue
		}
		return data, err
	}
}

// cachedToken returns the current token if it is valid for longer than the
// renewal margin.
func (c *client) cachedToken() (tokenInfo, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.tok, c.tok.access != "" && c.now().Add(tokenMargin).Before(c.tok.expires)
}

// ensureToken returns a valid token: the current one, a renewed one shortly
// before it expires, or a new one. Token requests are serialized, but the
// state lock is not held while one is in progress; concurrent callers wait
// for it (or for ctx).
func (c *client) ensureToken(ctx context.Context) (tokenInfo, error) {
	if tok, ok := c.cachedToken(); ok {
		return tok, nil
	}
	select {
	case c.tokSem <- struct{}{}:
		defer func() { <-c.tokSem }()
	case <-ctx.Done():
		return tokenInfo{}, ctx.Err()
	}
	if tok, ok := c.cachedToken(); ok { // another call got one meanwhile
		return tok, nil
	}
	c.mu.RLock()
	old := c.tok
	c.mu.RUnlock()
	if validID.MatchString(old.refresh) {
		tok, err := c.requestToken(ctx, "/v1.0/token/"+url.PathEscape(old.refresh), nil)
		if err == nil {
			if tok.uid == "" {
				tok.uid = old.uid // a renewal may leave the user out
			}
			c.setToken(tok)
			return tok, nil
		}
		if ctx.Err() != nil {
			return tokenInfo{}, ctx.Err()
		}
		// the refresh token is no longer accepted: ask for a new grant
	}
	tok, err := c.requestToken(ctx, "/v1.0/token", url.Values{"grant_type": {"1"}})
	if err != nil {
		c.setToken(tokenInfo{})
		return tokenInfo{}, err
	}
	c.setToken(tok)
	return tok, nil
}

func (c *client) setToken(tok tokenInfo) {
	c.mu.Lock()
	c.tok = tok
	c.mu.Unlock()
}

// dropToken forgets the token with access token access, unless a concurrent
// call has replaced it already.
func (c *client) dropToken(access string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tok.access == access {
		c.tok = tokenInfo{}
	}
}

// requestToken gets or renews a token (a call signed without a token).
func (c *client) requestToken(ctx context.Context, path string, query url.Values) (tokenInfo, error) {
	data, err := c.send(ctx, http.MethodGet, path, query, nil, "")
	if err != nil {
		return tokenInfo{}, err
	}
	var res struct {
		AccessToken  string  `json:"access_token"`
		RefreshToken string  `json:"refresh_token"`
		ExpireTime   float64 `json:"expire_time"`
		UID          string  `json:"uid"`
	}
	if json.Unmarshal(data, &res) != nil || res.AccessToken == "" {
		return tokenInfo{}, errors.New("tuya token answer has an unexpected shape")
	}
	lifetime := clampLifetime(res.ExpireTime)
	if res.UID != "" && !validID.MatchString(res.UID) {
		return tokenInfo{}, errors.New("tuya token answer has an invalid user ID")
	}
	return tokenInfo{access: res.AccessToken, refresh: res.RefreshToken, uid: res.UID,
		expires: c.now().Add(lifetime)}, nil
}

// send does one signed request and returns the "result" of the answer.
func (c *client) send(ctx context.Context, method, path string, query url.Values, body any, accessToken string) (json.RawMessage, error) {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	target := canonicalURL(path, query)
	t, nonce := strconv.FormatInt(c.now().UnixMilli(), 10), c.nonce()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("tuya request could not be created")
	}
	// the very text that was signed
	req.URL.RawQuery = strings.TrimPrefix(strings.TrimPrefix(target, path), "?")
	req.Header.Set("client_id", c.id)
	req.Header.Set("sign", sign(c.secret, signParams{ClientID: c.id, AccessToken: accessToken, Time: t, Nonce: nonce,
		Method: method, Path: target, Body: raw}))
	req.Header.Set("sign_method", "HMAC-SHA256")
	req.Header.Set("t", t)
	req.Header.Set("nonce", nonce)
	req.Header.Set("lang", "en")
	if accessToken != "" {
		req.Header.Set("access_token", accessToken)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// A url.Error names the URL, which holds the refresh token on a
		// renewal: report only its cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("tuya request failed: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("tuya request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tuya request failed: HTTP %d", resp.StatusCode)
	}
	var res struct {
		Success bool            `json:"success"`
		Code    int             `json:"code"`
		Msg     string          `json:"msg"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, errors.New("tuya request failed: unreadable answer")
	}
	if !res.Success {
		return nil, &apiError{Code: res.Code, Msg: res.Msg}
	}
	return res.Result, nil
}
