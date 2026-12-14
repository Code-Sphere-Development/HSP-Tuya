package main

import (
	"encoding/base64"
	"reflect"
	"testing"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

func specByKey(t *testing.T, specs []capSpec, key string) capSpec {
	t.Helper()
	for _, s := range specs {
		if s.cap.Key == key {
			return s
		}
	}
	t.Fatalf("capability %q missing", key)
	return capSpec{}
}

func hasKey(specs []capSpec, key string) bool {
	for _, s := range specs {
		if s.cap.Key == key {
			return true
		}
	}
	return false
}

var phaseRaw = base64.StdEncoding.EncodeToString([]byte{0x09, 0x01, 0x00, 0x04, 0xD2, 0x00, 0x01, 0x1D})

func TestPhaseValues(t *testing.T) {
	dps := map[string]*dpSpec{"phase_a": {Code: "phase_a", Type: "raw"}, "phase_b": {Code: "phase_b", Type: "raw"}}
	specs := specsFor("zndb", dps, "de")
	// the diagnostic text sensor stays
	if s := specByKey(t, specs, "phase_a"); s.cap.Type != pluginsdk.TypeSensor || !s.cap.Diagnostic {
		t.Errorf("phase_a = %+v", s.cap)
	}
	st := map[string]any{"phase_a": phaseRaw}
	for key, want := range map[string]float64{"phase_a_voltage": 230.5, "phase_a_current": 1.234, "phase_a_power": 285} {
		s := specByKey(t, specs, key)
		if got := s.state(st); !reflect.DeepEqual(got, map[string]any{"value": want}) {
			t.Errorf("%s state = %v, want %v", key, got, want)
		}
		if s.cap.Type != pluginsdk.TypeSensor || s.cap.Diagnostic {
			t.Errorf("%s cap = %+v", key, s.cap)
		}
	}
	if u := specByKey(t, specs, "phase_a_voltage").cap.Attributes["unit"]; u != "V" {
		t.Errorf("unit = %v", u)
	}
	if n := specByKey(t, specs, "phase_b_power").cap.Name; n != "Leistung Phase B" {
		t.Errorf("name = %q", n)
	}
	if n := specByKey(t, specsFor("", dps, "en"), "phase_a_current").cap.Name; n != "Current Phase A" {
		t.Errorf("name = %q", n)
	}
	// no or broken data: no state
	for _, bad := range []map[string]any{{}, {"phase_a": "AQID"}, {"phase_a": "%%%"}, {"phase_a": 5.0}} {
		if got := specByKey(t, specs, "phase_a_power").state(bad); len(got) != 0 {
			t.Errorf("state(%v) = %v", bad, got)
		}
	}
	// only raw phase DPs and only those named so
	other := specsFor("", map[string]*dpSpec{"phase_x": {Code: "phase_x", Type: "raw"}, "phase_c": {Code: "phase_c", Type: "json"}}, "de")
	if hasKey(other, "phase_x_voltage") || hasKey(other, "phase_c_voltage") {
		t.Error("derived from a DP that is no phase value")
	}
}

func TestBitmapBits(t *testing.T) {
	dps := map[string]*dpSpec{"fault": {Code: "fault", Type: "bitmap", Labels: []string{"ov_cr", "", "short_circuit"}}}
	specs := specsFor("", dps, "en")
	if s := specByKey(t, specs, "fault"); s.cap.Type != pluginsdk.TypeSensor || !s.cap.Diagnostic {
		t.Errorf("fault = %+v", s.cap)
	}
	if hasKey(specs, "fault_") {
		t.Error("unlabelled bit became a capability")
	}
	sc := specByKey(t, specs, "fault_short_circuit")
	if sc.cap.Type != pluginsdk.TypeBinarySensor || sc.cap.Name != "Fault: Short circuit" {
		t.Errorf("cap = %+v", sc.cap)
	}
	for in, want := range map[float64][2]bool{0: {false, false}, 1: {true, false}, 4: {false, true}, 5: {true, true}} {
		st := map[string]any{"fault": in}
		for i, key := range []string{"fault_ov_cr", "fault_short_circuit"} {
			got := specByKey(t, specs, key).state(st)
			if !reflect.DeepEqual(got, map[string]any{"on": want[i], "problem": want[i]}) {
				t.Errorf("%s(%v) = %v", key, in, got)
			}
		}
	}
	if got := sc.state(map[string]any{}); len(got) != 0 {
		t.Errorf("state without data = %v", got)
	}
	// without labels nothing is added
	plain := specsFor("", map[string]*dpSpec{"fault": {Code: "fault", Type: "bitmap"}}, "de")
	if len(plain) != 1 {
		t.Errorf("keys without labels: %d capabilities", len(plain))
	}
	if n := specByKey(t, specsFor("", dps, "de"), "fault_ov_cr").cap.Name; n != "Störung: Ov cr" {
		t.Errorf("name = %q", n)
	}
}

// TestDerivedKeysNeverClash: a derived key that equals a DP code is left
// out, and the keys of the existing capabilities stay as they were.
func TestDerivedKeysNeverClash(t *testing.T) {
	base := map[string]*dpSpec{
		"fault":          {Code: "fault", Type: "bitmap", Labels: []string{"a"}},
		"phase_a":        {Code: "phase_a", Type: "raw"},
		"phase_a_power":  {Code: "phase_a_power", Type: "integer", Step: 1},
		"fault_a":        {Code: "fault_a", Type: "integer", Step: 1},
		"switch_1":       {Code: "switch_1", Type: "boolean"},
		"switch_1_extra": {Code: "switch_1_extra", Type: "string"},
	}
	specs := specsFor("", base, "de")
	count := map[string]int{}
	for _, s := range specs {
		count[s.cap.Key]++
	}
	for k, n := range count {
		if n != 1 {
			t.Errorf("key %q occurs %d times", k, n)
		}
	}
	// the DP's own capability keeps the key, the derived one is dropped
	if s := specByKey(t, specs, "phase_a_power"); s.cap.Type != pluginsdk.TypeSensor || s.cap.Name == "Leistung Phase A" {
		t.Errorf("phase_a_power was replaced: %+v", s.cap)
	}
	if s := specByKey(t, specs, "fault_a"); s.cap.Type != pluginsdk.TypeSensor {
		t.Errorf("fault_a was replaced: %+v", s.cap)
	}
	if !hasKey(specs, "phase_a_voltage") || !hasKey(specs, "phase_a_current") {
		t.Error("free derived keys missing")
	}
	// a clash among the existing keys still renames the later one as before
	clash := specsFor("", map[string]*dpSpec{
		"switch_led":   {Code: "switch_led", Type: "boolean", Writable: true},
		"bright_value": {Code: "bright_value", Type: "integer", Writable: true, Max: 1000, Step: 1},
		"light":        {Code: "light", Type: "boolean"},
		"phase_a":      {Code: "phase_a", Type: "raw"},
	}, "de")
	if !hasKey(clash, "dp_light") || !hasKey(clash, "phase_a_voltage") {
		t.Errorf("keys: %v", keysOf(clash))
	}
}

func keysOf(specs []capSpec) []string {
	var ks []string
	for _, s := range specs {
		ks = append(ks, s.cap.Key)
	}
	return ks
}
