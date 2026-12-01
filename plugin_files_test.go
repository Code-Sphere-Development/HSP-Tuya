package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The core validates the manifest itself (make check runs market pack).
// These tests check what market pack does not: the admin-only declarations,
// the configuration schema and the texts.

func readTexts(t *testing.T) map[string]map[string]string {
	t.Helper()
	texts := map[string]map[string]string{}
	for _, lang := range []string{"de", "en"} {
		b, err := os.ReadFile(filepath.Join("plugin", "i18n", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		tx := map[string]string{}
		if err := json.Unmarshal(b, &tx); err != nil {
			t.Fatal(err)
		}
		texts[lang] = tx
	}
	return texts
}

// TestManifestAdminOnly: every action is admin-only and the expected
// actions are declared.
func TestManifestAdminOnly(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("plugin", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		ID           string            `yaml:"id"`
		Name         map[string]string `yaml:"name"`
		Version      string            `yaml:"version"`
		Protocol     int               `yaml:"protocol"`
		Executable   string            `yaml:"executable"`
		ConfigSchema string            `yaml:"config_schema"`
		Translations string            `yaml:"translations"`
		Builtin      bool              `yaml:"builtin"`
		Needs        []any             `yaml:"needs"`
		UI           struct {
			Pages   []any `yaml:"pages"`
			Actions []struct {
				ID  string `yaml:"id"`
				Min string `yaml:"min"`
			} `yaml:"actions"`
		} `yaml:"ui"`
	}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "tuya" || m.Name["de"] != "Tuya" || m.Name["en"] != "Tuya" || !semverRe.MatchString(m.Version) || m.Protocol != 1 ||
		m.Executable != "plugin-tuya" || m.ConfigSchema != "schema.json" || m.Translations != "i18n" || m.Builtin || len(m.Needs) != 0 {
		t.Errorf("manifest = %+v", m)
	}
	if len(m.UI.Pages) != 0 {
		t.Errorf("pages = %v, the configuration form of the core is enough", m.UI.Pages)
	}
	got := map[string]bool{}
	for _, a := range m.UI.Actions {
		got[a.ID] = true
		if a.Min != "admin" {
			t.Errorf("action %s: min %q, want admin", a.ID, a.Min)
		}
	}
	for _, want := range []string{"status", "refresh"} {
		if !got[want] {
			t.Errorf("action %s missing", want)
		}
	}
	if len(got) != 2 {
		t.Errorf("actions = %v", got)
	}
}

type schemaProp struct {
	Type    string   `json:"type"`
	Format  string   `json:"format"`
	Title   string   `json:"title"`
	Enum    []string `json:"enum"`
	Default any      `json:"default"`
	Min     *float64 `json:"minimum"`
	Max     *float64 `json:"maximum"`
}

// TestSchema: required fields, password format, ranges and defaults agree
// with parseConfig, and every title has a text in both languages.
func TestSchema(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("plugin", "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Required   []string              `json:"required"`
		Properties map[string]schemaProp `json:"properties"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Required) != 2 || s.Required[0] != "access_id" || s.Required[1] != "access_secret" {
		t.Errorf("required = %v", s.Required)
	}
	p := s.Properties
	if p["access_secret"].Format != "password" || p["access_id"].Type != "string" {
		t.Errorf("access_id/access_secret = %+v %+v", p["access_id"], p["access_secret"])
	}
	if r := p["region"]; !reflect.DeepEqual(r.Enum, []string{"cn", "us", "us-east", "eu", "eu-west", "in", "sg"}) || r.Default != "eu" {
		t.Errorf("region = %+v", r)
	}
	for name, want := range map[string][3]float64{"poll_seconds": {10, 600, 30}} {
		pr := p[name]
		if pr.Type != "integer" || pr.Min == nil || pr.Max == nil || *pr.Min != want[0] || *pr.Max != want[1] || pr.Default != want[2] {
			t.Errorf("%s = %+v", name, pr)
		}
	}
	if len(p) != 4 {
		t.Errorf("%d properties, want 4", len(p))
	}
	for name, pr := range p {
		for lang, tx := range readTexts(t) {
			if pr.Title == "" || tx[pr.Title] == "" {
				t.Errorf("%s: no %s text for title %q", name, lang, pr.Title)
			}
		}
	}
}

// TestTextsComplete: German and English have the same keys, none empty.
func TestTextsComplete(t *testing.T) {
	texts := readTexts(t)
	for k, v := range texts["de"] {
		if v == "" || texts["en"][k] == "" {
			t.Errorf("en lacks %s", k)
		}
	}
	for k, v := range texts["en"] {
		if v == "" || texts["de"][k] == "" {
			t.Errorf("de lacks %s", k)
		}
	}
}

// semverRe is the version form the Makefile and the release workflow accept.
var semverRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$`)
