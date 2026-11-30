package main

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// TestCommandTranslation: core commands become DP commands with raw
// values (scale, step and limits applied).
func TestCommandTranslation(t *testing.T) {
	type cmds = []dpCommand
	for _, tc := range []struct {
		name string
		fx   fixture
		key  string
		cmd  string
		args map[string]any
		want cmds
	}{
		// light
		{"turn_on", fxLight(), "light", "turn_on", nil, cmds{{"switch_led", true}}},
		{"turn_off", fxLight(), "light", "turn_off", nil, cmds{{"switch_led", false}}},
		{"toggle on->off", fxLight(), "light", "toggle", nil, cmds{{"switch_led", false}}},
		{"brightness 50 % of 10..1000", fxLight(), "light", "set_brightness", map[string]any{"value": 50.0},
			cmds{{"switch_led", true}, {"bright_value_v2", int64(505)}}},
		{"brightness 100 %", fxLight(), "light", "set_brightness", map[string]any{"value": 100.0},
			cmds{{"switch_led", true}, {"bright_value_v2", int64(1000)}}},
		{"brightness over 100 is limited", fxLight(), "light", "set_brightness", map[string]any{"value": 250.0},
			cmds{{"switch_led", true}, {"bright_value_v2", int64(1000)}}},
		{"brightness 0 turns off", fxLight(), "light", "set_brightness", map[string]any{"value": 0.0}, cmds{{"switch_led", false}}},
		{"color temp 4600 K", fxLight(), "light", "set_color_temp", map[string]any{"kelvin": 4600.0},
			cmds{{"switch_led", true}, {"work_mode", "white"}, {"temp_value_v2", int64(500)}}},
		{"color temp above range is limited", fxLight(), "light", "set_color_temp", map[string]any{"kelvin": 9000.0},
			cmds{{"switch_led", true}, {"work_mode", "white"}, {"temp_value_v2", int64(1000)}}},
		{"color temp below range is limited", fxLight(), "light", "set_color_temp", map[string]any{"kelvin": 1500.0},
			cmds{{"switch_led", true}, {"work_mode", "white"}, {"temp_value_v2", int64(0)}}},
		{"color green keeps the brightness", fxLight(), "light", "set_color", map[string]any{"rgb": "#00ff00"},
			cmds{{"switch_led", true}, {"work_mode", "colour"}, {"colour_data_v2", `{"h":120,"s":1000,"v":1000}`}}},
		{"color orange", fxLight(), "light", "set_color", map[string]any{"rgb": "#ff8000"},
			cmds{{"switch_led", true}, {"work_mode", "colour"}, {"colour_data_v2", `{"h":30,"s":1000,"v":1000}`}}},
		{"color white has no saturation", fxLight(), "light", "set_color", map[string]any{"rgb": "#ffffff"},
			cmds{{"switch_led", true}, {"work_mode", "colour"}, {"colour_data_v2", `{"h":0,"s":0,"v":1000}`}}},
		// switches
		{"socket on", fxSocket(), "switch_2", "turn_on", nil, cmds{{"switch_2", true}}},
		{"socket toggle", fxSocket(), "switch_1", "toggle", nil, cmds{{"switch_1", false}}},
		{"generic switch off", fxGeneric(), "beep", "turn_off", nil, cmds{{"beep", false}}},
		// numbers: scale, step and limits
		{"number with scale 1", fxGeneric(), "temp_offset", "set_value", map[string]any{"value": 1.5}, cmds{{"temp_offset", int64(15)}}},
		{"number above max", fxGeneric(), "temp_offset", "set_value", map[string]any{"value": 99.0}, cmds{{"temp_offset", int64(50)}}},
		{"number below min", fxGeneric(), "temp_offset", "set_value", map[string]any{"value": -99.0}, cmds{{"temp_offset", int64(-50)}}},
		{"number off the step", fxGeneric(), "temp_offset", "set_value", map[string]any{"value": 1.6}, cmds{{"temp_offset", int64(15)}}},
		{"number 150 of 0..100", fxGeneric(), "volume_set", "set_value", map[string]any{"value": 150.0}, cmds{{"volume_set", int64(100)}}},
		// select
		{"select option", fxGeneric(), "work_profile", "select_option", map[string]any{"option": "boost"}, cmds{{"work_profile", "boost"}}},
		// cover
		{"cover open", fxCover(), "cover", "open", nil, cmds{{"control", "open"}}},
		{"cover close", fxCover(), "cover", "close", nil, cmds{{"control", "close"}}},
		{"cover stop", fxCover(), "cover", "stop", nil, cmds{{"control", "stop"}}},
		{"cover position", fxCover(), "cover", "set_position", map[string]any{"value": 70.0}, cmds{{"percent_control", int64(70)}}},
		{"cover position limited", fxCover(), "cover", "set_position", map[string]any{"value": 120.0}, cmds{{"percent_control", int64(100)}}},
		// climate
		{"target temperature", fxThermostat(), "climate", "set_target_temperature", map[string]any{"value": 22.0}, cmds{{"temp_set", int64(220)}}},
		{"target temperature snaps to the step", fxThermostat(), "climate", "set_target_temperature", map[string]any{"value": 21.6}, cmds{{"temp_set", int64(215)}}},
		{"target temperature limited", fxThermostat(), "climate", "set_target_temperature", map[string]any{"value": 60.0}, cmds{{"temp_set", int64(350)}}},
		{"mode off", fxThermostat(), "climate", "set_mode", map[string]any{"mode": "off"}, cmds{{"switch", false}}},
		{"mode auto", fxThermostat(), "climate", "set_mode", map[string]any{"mode": "auto"}, cmds{{"switch", true}, {"mode", "auto"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, status := mapFixture(t, tc.fx)
			got, err := v.get(t, tc.key).command(tc.cmd, tc.args, status)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("commands = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestToggleUsesTheCurrentState(t *testing.T) {
	v, status := mapFixture(t, fxLight())
	status["switch_led"] = false
	got, _ := v.get(t, "light").command("toggle", nil, status)
	if !reflect.DeepEqual(got, []dpCommand{{"switch_led", true}}) {
		t.Errorf("toggle = %v", got)
	}
}

func TestBrightnessInColourModeSetsTheValue(t *testing.T) {
	v, status := mapFixture(t, fxLight())
	status["work_mode"] = "colour"
	status["colour_data_v2"] = `{"h":200,"s":800,"v":1000}`
	got, err := v.get(t, "light").command("set_brightness", map[string]any{"value": 50.0}, status)
	want := []dpCommand{{"switch_led", true}, {"colour_data_v2", `{"h":200,"s":800,"v":500}`}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %v, %v; want %v", got, err, want)
	}
}

// TestCoverWithPositionOnly: open and close go to 100 and 0, stop is not
// possible.
func TestCoverWithPositionOnly(t *testing.T) {
	fn := []m{intDP("percent_control", 0, 100, 0, 1, "%")}
	v, status := mapFixture(t, newFixture("blind1", "Blind", "cl", "Blind", fn, fn, "percent_control", 10))
	c := v.get(t, "cover")
	for cmd, want := range map[string]int64{"open": 100, "close": 0} {
		got, err := c.command(cmd, nil, status)
		if err != nil || !reflect.DeepEqual(got, []dpCommand{{"percent_control", want}}) {
			t.Errorf("%s = %v, %v", cmd, got, err)
		}
	}
	if _, err := c.command("stop", nil, status); err == nil {
		t.Error("stop without a control DP")
	}
	if st := c.state(status); st["position"] != 10.0 {
		t.Errorf("state = %v", st)
	}
}

// TestCommandErrors: wrong commands and arguments are invalid_args.
func TestCommandErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		fx   fixture
		key  string
		cmd  string
		args map[string]any
	}{
		{"unknown light command", fxLight(), "light", "explode", nil},
		{"brightness without value", fxLight(), "light", "set_brightness", nil},
		{"brightness as text", fxLight(), "light", "set_brightness", map[string]any{"value": "high"}},
		{"bad color", fxLight(), "light", "set_color", map[string]any{"rgb": "red"}},
		{"switch with set_value", fxSocket(), "switch_1", "set_value", nil},
		{"enum value outside the range", fxGeneric(), "work_profile", "select_option", map[string]any{"option": "turbo"}},
		{"select without option", fxGeneric(), "work_profile", "select_option", nil},
		{"number command on a select", fxGeneric(), "work_profile", "set_value", map[string]any{"value": 1.0}},
		{"number without value", fxGeneric(), "volume_set", "set_value", nil},
		{"unknown mode", fxThermostat(), "climate", "set_mode", map[string]any{"mode": "turbo"}},
		{"unknown cover command", fxCover(), "cover", "tilt", nil},
		{"cover position without value", fxCover(), "cover", "set_position", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, status := mapFixture(t, tc.fx)
			_, err := v.get(t, tc.key).command(tc.cmd, tc.args, status)
			var pe *pluginsdk.Error
			if !errors.As(err, &pe) || pe.Code != "invalid_args" {
				t.Errorf("err = %v, want invalid_args", err)
			}
		})
	}
}

// TestLightWithoutOptionalDPs: a light with only a switch rejects what it
// cannot do.
func TestLightWithoutOptionalDPs(t *testing.T) {
	fn := []m{boolDP("switch_led")}
	v, status := mapFixture(t, newFixture("l2", "Plain", "dj", "Plain", fn, fn, "switch_led", true))
	c := v.get(t, "light")
	if c.cap.Attributes != nil {
		t.Errorf("attributes = %v", c.cap.Attributes)
	}
	for cmd, args := range map[string]map[string]any{"set_brightness": {"value": 50.0}, "set_color_temp": {"kelvin": 3000.0}, "set_color": {"rgb": "#ff0000"}} {
		if _, err := c.command(cmd, args, status); err == nil {
			t.Errorf("%s accepted", cmd)
		}
	}
}

func TestSensorsTakeNoCommands(t *testing.T) {
	v, _ := mapFixture(t, fxTempHumidity())
	if v.get(t, "va_temperature").command != nil {
		t.Error("a sensor has a command")
	}
}

func TestHexToHS(t *testing.T) {
	for hex, want := range map[string][2]float64{"#ff0000": {0, 1}, "#00ff00": {120, 1}, "#0000ff": {240, 1}, "#ffff00": {60, 1},
		"#ff00ff": {300, 1}, "#000000": {0, 0}, "#808080": {0, 0}, "#800000": {0, 1}} {
		if h, s := hexToHS(hex); h != want[0] || s != want[1] {
			t.Errorf("%s -> %v, %v; want %v", hex, h, s, want)
		}
	}
}

// TestHugeValueWithoutLimitsIsRefused: no range, no clamp: the conversion
// to an integer must not overflow.
func TestHugeValueWithoutLimitsIsRefused(t *testing.T) {
	fn := []m{dpDef("free_val", "Integer", nil)}
	v, status := mapFixture(t, newFixture("n1", "N", "kg", "N", fn, fn, "free_val", 1))
	c := v.get(t, "free_val")
	for _, in := range []float64{1e300, -1e300, 1e17} {
		_, err := c.command("set_value", map[string]any{"value": in}, status)
		var pe *pluginsdk.Error
		if !errors.As(err, &pe) || pe.Code != "invalid_args" {
			t.Errorf("set_value %v: err = %v", in, err)
		}
	}
	if got, err := c.command("set_value", map[string]any{"value": 42.0}, status); err != nil || !reflect.DeepEqual(got, []dpCommand{{"free_val", int64(42)}}) {
		t.Errorf("42 = %v, %v", got, err)
	}
}
