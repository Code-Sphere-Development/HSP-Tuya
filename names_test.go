package main

import (
	"context"
	"testing"
	"time"
)

func TestCapName(t *testing.T) {
	cases := []struct{ locale, key, want string }{
		{"de", "pump_reset", "Pumpe zurücksetzen"},
		{"en", "pump_reset", "Reset pump"},
		{"de", "filter_life", "Filter-Restlaufzeit"},
		{"de", "uv", "UV-Licht"},
		{"de", "cur_power", "Leistung"},
		{"en", "cur_power", "Power"},
		{"de", "sd_storge", "SD-Speicher"},
		{"en", "siren_switch", "Siren"},
		{"de", "switch", "Schalter"},
		{"de", "switch_1", "Schalter 1"},
		{"de", "switch_2", "Schalter 2"},
		{"en", "switch_2", "Switch 2"},
		{"de", "switch_usb1", "USB 1"},
		{"en", "switch_usb2", "USB 2"},
		{"de", "countdown_1", "Countdown 1"},
		{"", "light", "Licht"},      // empty: German
		{"fr", "light", "Licht"},    // unknown: German
		{"en-US", "light", "Light"}, // region suffix
		{"de", "doorcontact_state", "Tür"},
	}
	for _, c := range cases {
		got, ok := capName(c.locale, c.key)
		if !ok || got != c.want {
			t.Errorf("capName(%q, %q) = %q, %v; want %q", c.locale, c.key, got, ok, c.want)
		}
	}
	for _, key := range []string{"some_unknown_code", "foo_3", "7"} {
		if n, ok := capName("de", key); ok {
			t.Errorf("capName(de, %q) = %q; want unknown", key, n)
		}
	}
}

func TestEveryNameHasBothLanguages(t *testing.T) {
	for k := range nameDE {
		if nameEN[k] == "" {
			t.Errorf("%q has no English name", k)
		}
	}
	for k := range nameEN {
		if nameDE[k] == "" {
			t.Errorf("%q has no German name", k)
		}
	}
}

func capNames(t *testing.T, locale string) map[string]string {
	t.Helper()
	fx := fxSocket()
	e := entryOf(t, fx)
	dev, _ := buildDevice(e, specsOf(t, fx), statusMap(e.Status), locale)
	names := map[string]string{}
	for _, c := range dev.Capabilities {
		names[c.Key] = c.Name
	}
	if dev.Name != "Power strip" {
		t.Errorf("device name changed: %q", dev.Name)
	}
	return names
}

func TestBuildDeviceNamesFollowLocale(t *testing.T) {
	de := capNames(t, "de")
	for k, want := range map[string]string{"switch_1": "Schalter 1", "switch_3": "Schalter 3", "cur_power": "Leistung",
		"child_lock": "Kindersicherung", "countdown_1": "Countdown 1"} {
		if de[k] != want {
			t.Errorf("de %s = %q; want %q", k, de[k], want)
		}
	}
	en := capNames(t, "en")
	if en["switch_2"] != "Switch 2" || en["cur_voltage"] != "Voltage" || en["child_lock"] != "Child lock" {
		t.Errorf("en names: %v", en)
	}
	if capNames(t, "")["switch_1"] != "Schalter 1" || capNames(t, "xx")["switch_1"] != "Schalter 1" {
		t.Error("empty or unknown locale is not German")
	}
}

func TestUnknownCodeKeepsFallbackName(t *testing.T) {
	specs := specsFor("", map[string]*dpSpec{"weird_code": {Code: "weird_code", Type: "boolean"}}, "de")
	if len(specs) != 1 || specs[0].cap.Name != "Weird code" {
		t.Fatalf("specs: %+v", specs)
	}
}

func TestHandlerUsesWelcomeLocale(t *testing.T) {
	for locale, want := range map[string]string{"en": "Switch 1", "de": "Schalter 1", "": "Schalter 1"} {
		api := newFakeAPI(t)
		api.load(fxSocket())
		h := &handler{baseURL: api.srv.URL, pollEvery: time.Hour, locale: locale}
		out := newRecSink()
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		if err := h.start(ctx, out, configJSON(t, nil)); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "first poll", func() bool { return h.cycles.Load() >= 1 })
		dev, ok := out.device("plug1")
		if !ok {
			t.Fatal("device not reported")
		}
		got := ""
		for _, c := range dev.Capabilities {
			if c.Key == "switch_1" {
				got = c.Name
			}
		}
		if got != want {
			t.Errorf("locale %q: name %q; want %q", locale, got, want)
		}
	}
}
