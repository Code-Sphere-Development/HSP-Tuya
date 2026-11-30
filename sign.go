package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
)

// signParams are the parts of a request the Tuya signature covers.
type signParams struct {
	ClientID    string
	AccessToken string // empty for the token calls
	Time        string // 13 digits, milliseconds
	Nonce       string
	Method      string
	Path        string // path with the sorted query (see canonicalURL)
	Body        []byte // empty for GET
	// Headers is the block of signature headers ("key:value\n" per header);
	// the plugin sends none, so it is empty. The parameter exists so the
	// documented test vector, which uses two, can be checked.
	Headers string
}

// sign computes the signature of a request:
//
//	stringToSign = METHOD \n sha256hex(body) \n headers \n URL
//	str          = client_id [+ access_token] + t + nonce + stringToSign
//	sign         = HEX(HMAC-SHA256(str, secret)), upper case
func sign(secret string, p signParams) string {
	sum := sha256.Sum256(p.Body)
	stringToSign := p.Method + "\n" + hex.EncodeToString(sum[:]) + "\n" + p.Headers + "\n" + p.Path
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(p.ClientID + p.AccessToken + p.Time + p.Nonce + stringToSign))
	return strings.ToUpper(hex.EncodeToString(mac.Sum(nil)))
}

// canonicalURL is the path followed by the query: keys sorted, every value
// of a key (in order), pairs joined with "&", keys and values escaped. Commas
// stay as they are (a device_ids list). send uses exactly this text as the
// query of the request, so the signed and the sent URL cannot differ.
func canonicalURL(path string, query url.Values) string {
	if len(query) == 0 {
		return path
	}
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var pairs []string
	for _, k := range keys {
		for _, v := range query[k] {
			pairs = append(pairs, escapeQuery(k)+"="+escapeQuery(v))
		}
	}
	return path + "?" + strings.Join(pairs, "&")
}

func escapeQuery(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "%2C", ",")
}

// newNonce is a random UUID (version 4) without dashes.
func newNonce() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return hex.EncodeToString(b[:])
}
