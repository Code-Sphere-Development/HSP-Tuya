package main

import (
	"context"
	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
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
	for code, want := range map[string]string{"foo_3": "Foo 3", "usb1": "Usb 1", "some_unknown_code": "Some unknown code", "7": "7", "_": "_"} {
		if got := humanize(code); got != want {
			t.Errorf("humanize(%q) = %q; want %q", code, got, want)
		}
	}
}

// TestStandardNamesByCategory checks one or two codes of each category in
// both languages, and that numbered variants work for every table code.
func TestStandardNamesByCategory(t *testing.T) {
	cases := []struct{ key, de, en string }{
		{"temp_value_v2", "Farbtemperatur", "Color temperature"},                         // dj
		{"rhythm_mode", "Rhythmus", "Rhythm"},                                            // dd
		{"switch_backlight", "Hintergrundbeleuchtung", "Backlight"},                      // kg
		{"relay_status", "Zustand beim Einschalten", "Power-on behavior"},                // cz
		{"percent_control", "Zielposition", "Target position"},                           // cl
		{"window_check", "Fenstererkennung", "Open window detection"},                    // wk
		{"maxtemp_set", "Maximaltemperatur", "Maximum temperature"},                      // wsdcg
		{"temper_alarm", "Sabotagealarm", "Tamper alarm"},                                // mcs
		{"pir_sensitivity", "Bewegungsempfindlichkeit", "Motion sensitivity"},            // pir
		{"smoke_sensor_value", "Rauchkonzentration", "Smoke concentration"},              // ywbj
		{"watersensor_state", "Wasseralarm", "Water leak"},                               // sj
		{"gas_sensor_status", "Gas", "Gas"},                                              // rqbj
		{"co_value", "CO-Konzentration", "CO concentration"},                             // cobj
		{"near_detection", "Mindestabstand", "Minimum distance"},                         // hps
		{"illuminance_value", "Beleuchtungsstärke", "Illuminance"},                       // ldcg
		{"pm25_value", "Feinstaub PM2.5", "PM2.5"},                                       // pm2.5
		{"voc_state", "VOC-Stufe", "VOC level"},                                          // kqzlbj
		{"anion", "Ionisator", "Ionizer"},                                                // kj
		{"fan_direction", "Lüfterrichtung", "Fan direction"},                             // fs
		{"spray_mode", "Sprühmodus", "Mist mode"},                                        // jsq
		{"dehumidify_set_value", "Ziel-Luftfeuchtigkeit", "Target humidity"},             // cs
		{"suction", "Saugstufe", "Suction"},                                              // sd
		{"heat", "Zusatzheizung", "Auxiliary heating"},                                   // qn/kt
		{"unlock_fingerprint", "Entsperrt per Fingerabdruck", "Unlocked by fingerprint"}, // ms
		{"ptz_control", "Schwenken und Neigen", "Pan and tilt"},                          // sp
		{"manual_feed", "Manuell füttern", "Manual feeding"},                             // cwwsq
		{"water_level", "Wasserstand", "Water level"},                                    // cwysj
		{"windspeed", "Lüfterstufe", "Fan speed"},                                        // kt
	}
	for _, c := range cases {
		if got, ok := capName("de", c.key); !ok || got != c.de {
			t.Errorf("de %s = %q, %v; want %q", c.key, got, ok, c.de)
		}
		if got, ok := capName("en", c.key); !ok || got != c.en {
			t.Errorf("en %s = %q, %v; want %q", c.key, got, ok, c.en)
		}
	}
	// numbered variants work for any known code, not only switches
	for key, want := range map[string]string{"bright_value_2": "Helligkeit 2", "unlock_fingerprint_3": "Entsperrt per Fingerabdruck 3",
		"cur_power1": "Leistung 1", "countdown_set_2": "Timer 2"} {
		if got, ok := capName("de", key); !ok || got != want {
			t.Errorf("capName(de, %q) = %q, %v; want %q", key, got, ok, want)
		}
	}
	t.Logf("%d codes, %d enum labels", len(nameDE), len(enumLabels))
}

func TestEnumLabels(t *testing.T) {
	cases := []struct{ locale, code, value, want string }{
		{"de", "relay_status", "power_on", "An"},
		{"de", "relay_status", "power_off", "Aus"},
		{"de", "relay_status", "last", "Letzter Zustand"},
		{"en", "relay_status", "last", "Last state"},
		{"de", "light_mode", "none", "Aus"},
		{"de", "light_mode", "relay", "Relaiszustand"},
		{"de", "work_mode", "colour", "Farbe"},
		{"de", "work_mode", "scene_2", "Szene 2"}, // numbered value
		{"en", "work_mode", "scene_2", "Scene 2"},
		{"de", "mode", "holiday", "Urlaub"},
		{"de", "fan_speed_enum", "mid", "Mittel"},
		{"de", "fan_speed_enum", "HIGH", "Hoch"}, // case-insensitive
		{"de", "humidifier_level", "level_3", "Stufe 3"},
		{"de", "suction", "gentle", "Sanft"},
		{"de", "suction", "closed", "Aus"},
		{"de", "status", "closed", "Geschlossen"},
		{"de", "basic_nightvision", "0", "Automatisch"},
		{"en", "basic_nightvision", "2", "On"},
		{"de", "record_mode", "2", "Daueraufnahme"},
		{"de", "motion_sensitivity", "2", "Hoch"},
		{"de", "decibel_sensitivity", "0", "Niedrig"},
		{"de", "control", "open", "Öffnen"},
		{"de", "control", "stop", "Stopp"},
		{"en", "control", "close", "Close"},
		{"de", "control_1", "close", "Schließen"}, // numbered code
		{"fr", "relay_status", "power_on", "An"},  // unknown locale: German
	}
	for _, c := range cases {
		if got, ok := enumLabel(c.locale, c.code, c.value); !ok || got != c.want {
			t.Errorf("enumLabel(%q, %q, %q) = %q, %v; want %q", c.locale, c.code, c.value, got, ok, c.want)
		}
	}
	for _, v := range []string{"weird", "5", "1h", ""} {
		if l, ok := enumLabel("de", "some_code", v); ok {
			t.Errorf("enumLabel(some_code, %q) = %q; want unknown", v, l)
		}
	}
	for k, p := range enumLabels {
		if p.de == "" || p.en == "" {
			t.Errorf("enum label %q misses a language", k)
		}
	}
}

// TestSelectOptionLabelsReachTheCore: the select capability carries the
// raw options and the labels of those that have one.
func TestTextSensorEnumGetsValueLabels(t *testing.T) {
	dps := map[string]*dpSpec{"work_state": {Code: "work_state", Type: "enum", Range: []string{"opening", "weird"}}}
	specs := specsFor("", dps, "de")
	l, _ := specs[0].cap.Attributes["value_labels"].(map[string]string)
	if specs[0].cap.Type != pluginsdk.TypeSensor || l["opening"] != "Öffnet" || len(l) != 1 {
		t.Errorf("text sensor: %+v", specs[0].cap)
	}
}

func TestSelectOptionLabelsReachTheCore(t *testing.T) {
	dps := map[string]*dpSpec{
		"relay_status": {Code: "relay_status", Type: "enum", Writable: true, Range: []string{"power_on", "power_off", "last"}},
		"odd_enum":     {Code: "odd_enum", Type: "enum", Writable: true, Range: []string{"a", "b"}},
		"work_profile": {Code: "work_profile", Type: "enum", Writable: true, Range: []string{"eco", "custom"}},
	}
	for locale, want := range map[string]string{"de": "Letzter Zustand", "en": "Last state"} {
		specs := specsFor("", dps, locale)
		got := map[string]map[string]string{}
		for _, s := range specs {
			l, _ := s.cap.Attributes["value_labels"].(map[string]string)
			got[s.cap.Key] = l
			if opts, _ := s.cap.Attributes["options"].([]string); len(opts) == 0 {
				t.Errorf("%s lost its options", s.cap.Key)
			}
		}
		if got["relay_status"]["last"] != want || got["relay_status"]["power_on"] == "" {
			t.Errorf("%s relay_status labels: %v", locale, got["relay_status"])
		}
		if got["odd_enum"] != nil {
			t.Errorf("%s: labels for unknown values: %v", locale, got["odd_enum"])
		}
		if got["work_profile"]["eco"] != "Eco" || len(got["work_profile"]) != 1 {
			t.Errorf("%s work_profile labels: %v", locale, got["work_profile"])
		}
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
