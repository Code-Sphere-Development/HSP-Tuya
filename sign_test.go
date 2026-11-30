package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// TestSignDocVector is the example of the Tuya documentation "Sign
// Requests for Cloud Authorization", with its two signature headers.
func TestSignDocVector(t *testing.T) {
	got := sign("4OHBOnWOqaEC1mWXOpVL3yV50s0qGSRC", signParams{
		ClientID: "1KAD46OrT9HafiKdsXeg", Time: "1588925778000", Nonce: "5138cc3a9033d69856923fd07b491173",
		Method: "GET", Path: "/v1.0/token?grant_type=1",
		Headers: "area_id:29a33e8796834b1efa6\ncall_id:8afdb70ab2ed11eb85290242ac130003\n",
	})
	if want := "9E48A3E93B302EEECC803C7241985D0A34EB944F40FB573C7B5C2A82158AF13E"; got != want {
		t.Errorf("sign = %s, want %s", got, want)
	}
}

// hmacHex recomputes a signature from the finished string, independent of
// sign.
func hmacHex(secret, str string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(str))
	return strings.ToUpper(hex.EncodeToString(m.Sum(nil)))
}

func TestSignComposition(t *testing.T) {
	const secret, id, tok, ts, nonce = "sec", "cid", "atok", "1700000000000", "abc"
	body := []byte(`{"commands":[{"code":"switch_1","value":true}]}`)
	bodySum := sha256.Sum256(body)
	for _, tc := range []struct {
		name string
		p    signParams
		want string
	}{
		{"token call: empty body is sha256 of nothing, no access_token",
			signParams{ClientID: id, Time: ts, Nonce: nonce, Method: "GET", Path: "/v1.0/token?grant_type=1"},
			hmacHex(secret, id+ts+nonce+"GET\n"+emptySHA256+"\n\n/v1.0/token?grant_type=1")},
		{"business call: access_token between client_id and t",
			signParams{ClientID: id, AccessToken: tok, Time: ts, Nonce: nonce, Method: "GET", Path: "/v1.0/devices/d1/status"},
			hmacHex(secret, id+tok+ts+nonce+"GET\n"+emptySHA256+"\n\n/v1.0/devices/d1/status")},
		{"POST with a body",
			signParams{ClientID: id, AccessToken: tok, Time: ts, Nonce: nonce, Method: "POST", Path: "/v1.0/devices/d1/commands", Body: body},
			hmacHex(secret, id+tok+ts+nonce+"POST\n"+hex.EncodeToString(bodySum[:])+"\n\n/v1.0/devices/d1/commands")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sign(secret, tc.p); got != tc.want {
				t.Errorf("sign = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestCanonicalURL(t *testing.T) {
	for _, tc := range []struct {
		path  string
		query url.Values
		want  string
	}{
		{"/v1.0/devices/d1/status", nil, "/v1.0/devices/d1/status"},
		{"/v1.0/token", url.Values{"grant_type": {"1"}}, "/v1.0/token?grant_type=1"},
		{"/v1.0/x", url.Values{"k": {"a b", "c&d"}, "a/b": {"1"}}, "/v1.0/x?a%2Fb=1&k=a+b&k=c%26d"},
		{"/v1.0/devices", url.Values{"page_no": {"1"}, "device_ids": {"a,b"}, "a": {"x"}}, "/v1.0/devices?a=x&device_ids=a,b&page_no=1"},
	} {
		if got := canonicalURL(tc.path, tc.query); got != tc.want {
			t.Errorf("canonicalURL(%q, %v) = %q, want %q", tc.path, tc.query, got, tc.want)
		}
	}
}

func TestNonce(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{32}$`)
	a, b := newNonce(), newNonce()
	if !re.MatchString(a) || a == b {
		t.Errorf("nonces %q %q", a, b)
	}
}
