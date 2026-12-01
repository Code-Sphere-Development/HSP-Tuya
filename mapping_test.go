package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// capView is a mapped device with access to its capabilities by key.
type capView struct {
	dev  pluginsdk.Device
	caps map[string]capSpec
	id   string
}

func (v capView) get(t *testing.T, key string) capSpec {
	t.Helper()
	s, ok := v.caps[capID(v.id, key)]
	if !ok {
		t.Fatalf("capability %q missing; have %v", key, v.keys())
	}
	return s
}

func (v capView) keys() []string {
	var ks []string
	for _, c := range v.dev.Capabilities {
		ks = append(ks, c.Key)
	}
	return ks
}

// TestMappingTable checks type, hint, diagnostic flag and state of the
// capabilities of every fixture.
func TestMappingTable(t *testing.T) {
	for _, tc := range []struct {
		fx    fixture
		key   string
		typ   string
		hint  string
		diag  bool
		state map[string]any // nil: no state expectation
	}{
		// light: brightness 505 of 10..1000 = 50 %, temp 500 of 0..1000 = 4600 K, color green
		{fxLight(), "light", pluginsdk.TypeLight, "", false,
			map[string]any{"on": true, "brightness": 50.0, "color_temp": 4600.0, "color": "#00ff00"}},
		// socket: three switches with the outlet hint, power with scale 1
		{fxSocket(), "switch_1", pluginsdk.TypeSwitch, "outlet", false, map[string]any{"on": true}},
		{fxSocket(), "switch_2", pluginsdk.TypeSwitch, "outlet", false, map[string]any{"on": false}},
		{fxSocket(), "switch_3", pluginsdk.TypeSwitch, "outlet", false, map[string]any{"on": true}},
		{fxSocket(), "cur_power", pluginsdk.TypeSensor, "", false, map[string]any{"value": 123.4}},
		{fxSocket(), "cur_voltage", pluginsdk.TypeSensor, "", false, map[string]any{"value": 230.5}},
		{fxSocket(), "cur_current", pluginsdk.TypeSensor, "", false, map[string]any{"value": 540.0}},
		{fxSocket(), "add_ele", pluginsdk.TypeSensor, "", false, map[string]any{"value": 1.5}},
		{fxSocket(), "child_lock", pluginsdk.TypeSwitch, "", false, map[string]any{"on": false}},
		{fxSocket(), "countdown_1", pluginsdk.TypeNumber, "", false, map[string]any{"value": 0.0}},
		{fxSocket(), "relay_status", pluginsdk.TypeSelect, "", false, map[string]any{"option": "memory"}},
		// cover: position from percent_state
		{fxCover(), "cover", pluginsdk.TypeCover, "", false, map[string]any{"position": 40.0}},
		// sensors with scale
		{fxTempHumidity(), "va_temperature", pluginsdk.TypeSensor, "temperature", false, map[string]any{"value": 21.5}},
		{fxTempHumidity(), "va_humidity", pluginsdk.TypeSensor, "humidity", false, map[string]any{"value": 55.0}},
		{fxTempHumidity(), "battery_percentage", pluginsdk.TypeSensor, "battery", false, map[string]any{"value": 90.0}},
		// contact, motion and water sensors
		{fxDoor(), "doorcontact_state", pluginsdk.TypeBinarySensor, "door", false, map[string]any{"on": true}},
		{fxDoor(), "battery_state", pluginsdk.TypeSensor, "battery", false, map[string]any{"value": "middle"}},
		{fxMotion(), "pir", pluginsdk.TypeBinarySensor, "motion", false, map[string]any{"on": true}},
		{fxWater(), "watersensor_state", pluginsdk.TypeBinarySensor, "water", false, map[string]any{"on": true}},
		// thermostat
		{fxThermostat(), "climate", pluginsdk.TypeClimate, "", false,
			map[string]any{"mode": "manual", "target_temperature": 21.5, "current_temperature": 19.8}},
		{fxThermostat(), "temp_current", pluginsdk.TypeSensor, "temperature", false, map[string]any{"value": 19.8}},
		// generic data points
		{fxGeneric(), "beep", pluginsdk.TypeSwitch, "", false, map[string]any{"on": true}},
		{fxGeneric(), "volume_set", pluginsdk.TypeNumber, "", false, map[string]any{"value": 40.0}},
		{fxGeneric(), "temp_offset", pluginsdk.TypeNumber, "", false, map[string]any{"value": 1.5}},
		{fxGeneric(), "work_profile", pluginsdk.TypeSelect, "", false, map[string]any{"option": "eco"}},
		{fxGeneric(), "fault_flag", pluginsdk.TypeBinarySensor, "", false, map[string]any{"on": false}},
		{fxGeneric(), "run_time", pluginsdk.TypeSensor, "", false, map[string]any{"value": 120.0}},
		{fxGeneric(), "work_state", pluginsdk.TypeSensor, "", false, map[string]any{"value": "busy"}},
		{fxGeneric(), "fw_version", pluginsdk.TypeSensor, "", false, map[string]any{"value": "1.2.3"}},
		{fxGeneric(), "schedule", pluginsdk.TypeSensor, "", true, map[string]any{"value": `{"a":1}`}},
		{fxGeneric(), "blob", pluginsdk.TypeSensor, "", true, map[string]any{"value": "AQID"}},
		{fxGeneric(), "mystery", pluginsdk.TypeSensor, "", false, map[string]any{"value": 7.0}},
	} {
		t.Run(tc.fx.id()+"/"+tc.key, func(t *testing.T) {
			v, status := mapFixture(t, tc.fx)
			s := v.get(t, tc.key)
			c := s.cap
			if c.Type != tc.typ || c.DisplayHint != tc.hint || c.Diagnostic != tc.diag || c.Key != tc.key {
				t.Errorf("capability = %+v", c)
			}
			if got := s.state(status); !reflect.DeepEqual(got, tc.state) {
				t.Errorf("state = %v, want %v", got, tc.state)
			}
		})
	}
}

// TestMappingDeviceFields: identity of the device; local_key and IP never
// reach the device.
func TestMappingDeviceFields(t *testing.T) {
	v, _ := mapFixture(t, fxLight())
	d := v.dev
	if d.ExternalID != "light1" || d.Name != "Desk lamp" || d.Manufacturer != "Tuya" || d.Model != "Color bulb" ||
		!reflect.DeepEqual(d.Identifiers, []pluginsdk.Identifier{{Kind: "serial", Value: "uuid-light1"}}) {
		t.Errorf("device = %+v", d)
	}
	if s := signature(d); strings.Contains(s, testLocalKey) || strings.Contains(s, "203.0.113.7") {
		t.Errorf("device carries local_key or IP: %s", s)
	}
	for _, c := range d.Capabilities {
		if c.ExternalID != capID("light1", c.Key) {
			t.Errorf("external ID %q for key %q", c.ExternalID, c.Key)
		}
	}
	// a name-less device falls back to the product name, then the ID
	e := entryOf(t, fxLight())
	e.Name = ""
	if dev, _ := buildDevice(e, nil, nil, ""); dev.Name != "Color bulb" {
		t.Errorf("name = %q", dev.Name)
	}
	e.ProductName = ""
	if dev, _ := buildDevice(e, nil, nil, ""); dev.Name != "light1" {
		t.Errorf("name = %q", dev.Name)
	}
}

// TestNothingIsLost: every DP of every fixture ends up in a capability
// (as its code or as a known group's key).
func TestNothingIsLost(t *testing.T) {
	group := map[string]string{"switch_led": "light", "work_mode": "light", "bright_value_v2": "light", "temp_value_v2": "light",
		"colour_data_v2": "light", "control": "cover", "percent_control": "cover", "percent_state": "cover",
		"temp_set": "climate", "mode": "climate", "switch": "climate"}
	for _, fx := range allFixtures() {
		v, status := mapFixture(t, fx)
		have := map[string]bool{}
		for _, k := range v.keys() {
			have[k] = true
		}
		for code := range mergeDPs(specsOf(t, fx), status) {
			if !have[code] && !have[group[code]] {
				t.Errorf("%s: DP %q has no capability (have %v)", fx.id(), code, v.keys())
			}
		}
	}
}

func TestLightAttributes(t *testing.T) {
	v, _ := mapFixture(t, fxLight())
	got := v.get(t, "light").cap
	want := map[string]any{"color_modes": []string{"color_temp", "hs"}, "min_kelvin": minKelvin, "max_kelvin": maxKelvin}
	if !got.ConfirmsState || !reflect.DeepEqual(got.Attributes, want) {
		t.Errorf("light = %+v", got)
	}
}

func TestLightInColourModeReportsValueAsBrightness(t *testing.T) {
	v, status := mapFixture(t, fxLight())
	status["work_mode"] = "colour"
	status["colour_data_v2"] = `{"h":0,"s":1000,"v":250}`
	st := v.get(t, "light").state(status)
	if st["brightness"] != 25.0 || st["color"] != "#ff0000" {
		t.Errorf("state = %v", st)
	}
}

// TestBrightnessUsesMinMax: min 10 / max 1000 map to 0 / 100 %, linearly.
func TestBrightnessUsesMinMax(t *testing.T) {
	v, status := mapFixture(t, fxLight())
	for raw, want := range map[float64]float64{10: 0, 1000: 100, 505: 50, 257.5: 25} {
		status["bright_value_v2"] = raw
		if got := v.get(t, "light").state(status)["brightness"]; got != want {
			t.Errorf("raw %v: brightness %v, want %v", raw, got, want)
		}
	}
	// color temperature: warm end and cold end
	for raw, want := range map[float64]float64{0: 2700, 1000: 6500} {
		status["temp_value_v2"] = raw
		if got := v.get(t, "light").state(status)["color_temp"]; got != want {
			t.Errorf("raw %v: color_temp %v, want %v", raw, got, want)
		}
	}
}

func TestOldGenerationLightDefaults(t *testing.T) {
	fn := []m{boolDP("switch_led"), dpDef("bright_value", "Integer", nil), dpDef("colour_data", "String", nil)}
	fx := newFixture("old1", "Old bulb", "dj", "Bulb", fn, fn, "switch_led", false, "bright_value", 255, "colour_data", `{"h":240,"s":255,"v":255}`)
	v, status := mapFixture(t, fx)
	st := v.get(t, "light").state(status)
	if !reflect.DeepEqual(st, map[string]any{"on": false, "brightness": 100.0, "color": "#0000ff"}) {
		t.Errorf("state = %v", st)
	}
}

func TestMultiSocketHasNoLightOrSensorNoise(t *testing.T) {
	v, _ := mapFixture(t, fxSocket())
	if _, ok := v.caps[capID("plug1", "light")]; ok {
		t.Error("socket has a light")
	}
	if got, want := v.keys(), []string{"switch_1", "switch_2", "switch_3", "cur_power", "cur_voltage", "cur_current", "add_ele",
		"child_lock", "countdown_1", "relay_status"}; !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
}

// TestNumberAndSelectAttributes: limits and step are display values.
func TestNumberAndSelectAttributes(t *testing.T) {
	v, _ := mapFixture(t, fxGeneric())
	if got, want := v.get(t, "temp_offset").cap.Attributes, (map[string]any{"min": -5.0, "max": 5.0, "step": 0.5, "unit": "°C"}); !reflect.DeepEqual(got, want) {
		t.Errorf("temp_offset attributes = %v", got)
	}
	if got, want := v.get(t, "volume_set").cap.Attributes, (map[string]any{"min": 0.0, "max": 100.0, "step": 1.0, "unit": "%"}); !reflect.DeepEqual(got, want) {
		t.Errorf("volume_set attributes = %v", got)
	}
	if got := v.get(t, "work_profile").cap.Attributes["options"]; !reflect.DeepEqual(got, []string{"eco", "comfort", "boost"}) {
		t.Errorf("options = %v", got)
	}
	if got := v.get(t, "run_time").cap.Attributes["unit"]; got != "min" {
		t.Errorf("run_time unit = %v", got)
	}
}

func TestClimateAttributes(t *testing.T) {
	v, _ := mapFixture(t, fxThermostat())
	want := map[string]any{"modes": []string{"off", "auto", "manual", "holiday"}, "temperature_step": 0.5,
		"min_temperature": 5.0, "max_temperature": 35.0,
		"mode_labels": map[string]string{"off": "Off", "auto": "Auto", "manual": "Manual", "holiday": "Holiday"}}
	if got := v.get(t, "climate").cap.Attributes; !reflect.DeepEqual(got, want) {
		t.Errorf("attributes = %v, want %v", got, want)
	}
	if _, ok := v.caps[capID("therm1", "switch")]; ok {
		t.Error("the thermostat's switch is also reported as a plain switch")
	}
	// switched off wins over the mode
	_, status := mapFixture(t, fxThermostat())
	status["switch"] = false
	if got := v.get(t, "climate").state(status)["mode"]; got != "off" {
		t.Errorf("mode = %v", got)
	}
}

// TestSwitchWithoutThermostatCategory: temp_set outside wk/wkf does not
// make a climate; the DPs are mapped generically.
func TestSwitchWithoutThermostatCategory(t *testing.T) {
	fx := fxThermostat()
	fx.entry["category"] = "kg"
	fx.specs["category"] = "kg"
	v, _ := mapFixture(t, fx)
	if _, ok := v.caps[capID("therm1", "climate")]; ok {
		t.Error("climate for a non-thermostat category")
	}
	for _, k := range []string{"switch", "temp_set", "mode"} {
		v.get(t, k)
	}
}

// TestBinaryWords: alarm texts and numbers become on/off.
func TestBinaryWords(t *testing.T) {
	s := binarySensor(&dpSpec{Code: "x"})
	for in, want := range map[any]bool{true: true, false: false, "alarm": true, "ALARM": true, "normal": false, "none": false,
		"pir": true, "": false, 1.0: true, 0.0: false} {
		if got := s.state(map[string]any{"x": in}); got["on"] != want {
			t.Errorf("%v -> %v, want %v", in, got, want)
		}
	}
	if got := s.state(map[string]any{}); len(got) != 0 {
		t.Errorf("missing value reported %v", got)
	}
}

func TestSmokeAndCO(t *testing.T) {
	st := []m{enumDP("smoke_sensor_status", "alarm", "normal"), enumDP("smoke_sensor_state", "1", "0"), boolDP("co_state"), boolDP("presence_state")}
	fx := newFixture("alarm1", "Smoke", "ywbj", "Smoke detector", nil, st,
		"smoke_sensor_status", "normal", "smoke_sensor_state", "1", "co_state", true, "presence_state", false)
	v, status := mapFixture(t, fx)
	for key, want := range map[string]struct {
		hint string
		on   bool
	}{"smoke_sensor_status": {"smoke", false}, "smoke_sensor_state": {"smoke", true}, "co_state": {"co", true}, "presence_state": {"motion", false}} {
		s := v.get(t, key)
		if s.cap.Type != pluginsdk.TypeBinarySensor || s.cap.DisplayHint != want.hint || s.state(status)["on"] != want.on {
			t.Errorf("%s: %+v state %v", key, s.cap, s.state(status))
		}
	}
}

// TestSpecificationParsing: tolerant values, scale as power of ten.
func TestSpecificationParsing(t *testing.T) {
	set, err := parseSpecifications([]byte(`{"category":"x","functions":[
		{"code":"a","type":"Integer","values":"{\"min\":\"5\",\"max\":100,\"scale\":2}"},
		{"code":"b","type":"Integer","values":"not json"},
		{"code":"c","type":"enum","values":"{\"range\":[\"x\",\"y\"]}"},
		{"code":"d","type":"Boolean"}],
		"status":[{"code":"a","type":"Integer","values":"{\"min\":0,\"max\":1}"},{"code":"e","type":"Bitmap","values":"{\"label\":[\"l\"]}"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	a := set.DPs["a"]
	if a.Min != 5 || a.Max != 100 || a.Scale != 2 || a.Step != 1 || !a.Writable || a.display(1234) != 12.34 || a.toRaw(0.01) != 5 || a.toRaw(99) != 100 {
		t.Errorf("a = %+v", a)
	}
	if b := set.DPs["b"]; b.hasRange() || b.Scale != 0 || b.toRaw(7.4) != 7 {
		t.Errorf("b = %+v", b)
	}
	if c := set.DPs["c"]; c.Type != "enum" || !reflect.DeepEqual(c.Range, []string{"x", "y"}) {
		t.Errorf("c = %+v", c)
	}
	if e := set.DPs["e"]; e.Writable || e.Type != "bitmap" {
		t.Errorf("e = %+v", e)
	}
	if _, err := parseSpecifications([]byte(`[1]`)); err == nil {
		t.Error("a list is not specifications")
	}
}

// TestStepSnapping: the raw value follows the step from the minimum.
func TestStepSnapping(t *testing.T) {
	d := &dpSpec{Code: "t", Type: "integer", Min: 50, Max: 350, Step: 5, Scale: 1}
	for in, want := range map[float64]float64{21.5: 215, 21.6: 215, 21.8: 220, 2: 50, 99: 350} {
		if got := d.toRaw(in); got != want {
			t.Errorf("toRaw(%v) = %v, want %v", in, got, want)
		}
	}
}

// TestKeyCollisionsKeepEveryDP: DPs named light, dp_light and the light's
// switch_led are three capabilities with distinct keys, and each command
// reaches its own DP.
func TestKeyCollisionsKeepEveryDP(t *testing.T) {
	fx := fxLight()
	fx.specs["functions"] = append(fx.specs["functions"].([]any), boolDP("light"), boolDP("dp_light"), boolDP("dp_light_2"))
	fx.entry["status"] = append(fx.entry["status"].([]any), m{"code": "light", "value": true}, m{"code": "dp_light", "value": false},
		m{"code": "dp_light_2", "value": true})
	v, status := mapFixture(t, fx)
	seen := map[string]bool{}
	for _, c := range v.dev.Capabilities {
		if seen[c.ExternalID] {
			t.Errorf("duplicate external ID %s", c.ExternalID)
		}
		seen[c.ExternalID] = true
	}
	if len(v.dev.Capabilities) != 4 { // the grouped light and three generic switches
		t.Fatalf("keys = %v", v.keys())
	}
	if v.get(t, "light").cap.Type != pluginsdk.TypeLight {
		t.Error("the grouped light lost its key")
	}
	// the DPs sort as dp_light, dp_light_2, light: the first two keep their codes
	cmdCode := func(key string) string {
		t.Helper()
		got, err := v.get(t, key).command("turn_on", nil, status)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %v, %v", key, got, err)
		}
		return got[0].Code
	}
	if got := cmdCode("light"); got != "switch_led" {
		t.Errorf("light -> %s", got)
	}
	if got := cmdCode("dp_light"); got != "dp_light" {
		t.Errorf("dp_light -> %s", got)
	}
	if got := cmdCode("dp_light_2"); got != "dp_light_2" {
		t.Errorf("dp_light_2 -> %s", got)
	}
	if got := cmdCode("dp_light_3"); got != "light" {
		t.Errorf("dp_light_3 -> %s", got)
	}
}
