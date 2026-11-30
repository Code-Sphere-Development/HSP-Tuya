package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      string
		want    config
		wantErr string
	}{
		{"defaults", `{"access_id":"id","access_secret":"sec"}`,
			config{Region: "eu", AccessID: "id", AccessSecret: "sec", PollSeconds: 30}, ""},
		{"all fields", `{"region":"us-east","access_id":" id ","access_secret":"sec","poll_seconds":10}`,
			config{Region: "us-east", AccessID: "id", AccessSecret: "sec", PollSeconds: 10}, ""},
		{"empty config", ``, config{}, "required"},
		{"no secret", `{"access_id":"id"}`, config{}, "required"},
		{"no id", `{"access_secret":"sec"}`, config{}, "required"},
		{"blank secret", `{"access_id":"id","access_secret":"  "}`, config{}, "required"},
		{"unknown region", `{"region":"mars","access_id":"id","access_secret":"sec"}`, config{}, "region"},
		{"poll too small", `{"access_id":"id","access_secret":"sec","poll_seconds":9}`, config{}, "poll_seconds"},
		{"poll too large", `{"access_id":"id","access_secret":"sec","poll_seconds":601}`, config{}, "poll_seconds"},
		{"not an object", `[1]`, config{}, "JSON object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseConfig(json.RawMessage(tc.in))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("config = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

// TestParseConfigErrorsHideTheSecret: even a config that is invalid for
// another reason never echoes the secret.
func TestParseConfigErrorsHideTheSecret(t *testing.T) {
	const secret = "TOPSECRETVALUE"
	for _, in := range []string{
		`{"region":"mars","access_id":"id","access_secret":"` + secret + `"}`,
		`{"access_id":"id","access_secret":"` + secret + `","poll_seconds":1}`,
		`{"access_id":"id","access_secret":"` + secret + `","poll_seconds":"x"}`,
	} {
		if _, err := parseConfig(json.RawMessage(in)); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("config %s: err = %v", in, err)
		}
	}
}

func TestBaseURLs(t *testing.T) {
	want := map[string]string{
		"cn": "https://openapi.tuyacn.com", "us": "https://openapi.tuyaus.com", "us-east": "https://openapi-ueaz.tuyaus.com",
		"eu": "https://openapi.tuyaeu.com", "eu-west": "https://openapi-weaz.tuyaeu.com", "in": "https://openapi.tuyain.com",
		"sg": "https://openapi-sg.iotbing.com",
	}
	if len(baseURLs) != len(want) {
		t.Errorf("%d regions, want %d", len(baseURLs), len(want))
	}
	for r, u := range want {
		if baseURLs[r] != u {
			t.Errorf("baseURLs[%s] = %q, want %q", r, baseURLs[r], u)
		}
	}
}
