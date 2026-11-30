package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// config is the plugin configuration (plugin/schema.json), with defaults
// applied.
type config struct {
	Region       string
	AccessID     string
	AccessSecret string
	PollSeconds  int
}

const (
	defaultRegion      = "eu"
	defaultPollSeconds = 30
)

// baseURLs maps the regions (data centers of the cloud project) to the
// address of the OpenAPI.
var baseURLs = map[string]string{
	"cn":      "https://openapi.tuyacn.com",
	"us":      "https://openapi.tuyaus.com",
	"us-east": "https://openapi-ueaz.tuyaus.com",
	"eu":      "https://openapi.tuyaeu.com",
	"eu-west": "https://openapi-weaz.tuyaeu.com",
	"in":      "https://openapi.tuyain.com",
	"sg":      "https://openapi-sg.iotbing.com",
}

// parseConfig validates the configuration. The errors never contain the
// access secret.
func parseConfig(raw json.RawMessage) (config, error) {
	var in struct {
		Region       string `json:"region"`
		AccessID     string `json:"access_id"`
		AccessSecret string `json:"access_secret"`
		PollSeconds  *int   `json:"poll_seconds"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return config{}, errors.New("configuration is not a JSON object of the expected shape")
		}
	}
	c := config{Region: strings.TrimSpace(in.Region), AccessID: strings.TrimSpace(in.AccessID),
		AccessSecret: strings.TrimSpace(in.AccessSecret), PollSeconds: defaultPollSeconds}
	if c.AccessID == "" || c.AccessSecret == "" {
		return config{}, errors.New("configuration: access_id and access_secret are required")
	}
	if c.Region == "" {
		c.Region = defaultRegion
	}
	if _, ok := baseURLs[c.Region]; !ok {
		return config{}, errors.New("configuration: region must be one of cn, us, us-east, eu, eu-west, in, sg")
	}
	if p := in.PollSeconds; p != nil {
		if *p < 10 || *p > 600 {
			return config{}, errors.New("configuration: poll_seconds must be between 10 and 600")
		}
		c.PollSeconds = *p
	}
	return c, nil
}

func (c config) pollEvery() time.Duration { return time.Duration(c.PollSeconds) * time.Second }
