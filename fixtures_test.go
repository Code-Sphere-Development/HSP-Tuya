package main

import (
	"encoding/json"
	"testing"
)

// The fixtures are hand-written after the answers the Tuya documentation
// describes for the standard instruction sets, not recorded from the cloud.

const testLocalKey = "LOCALKEY-must-never-show-up"

type m = map[string]any

func valuesJSON(v m) string {
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func dpDef(code, typ string, values m) m {
	return m{"code": code, "type": typ, "values": valuesJSON(values)}
}

func boolDP(code string) m { return dpDef(code, "Boolean", m{}) }

func intDP(code string, lo, hi, scale, step int, unit string) m {
	return dpDef(code, "Integer", m{"min": lo, "max": hi, "scale": scale, "step": step, "unit": unit})
}

func enumDP(code string, options ...string) m {
	return dpDef(code, "Enum", m{"range": options})
}

// specResult is the result of /specifications.
func specResult(category string, functions, status []m) m {
	toAny := func(in []m) []any {
		out := make([]any, len(in))
		for i, d := range in {
			out[i] = d
		}
		return out
	}
	return m{"category": category, "functions": toAny(functions), "status": toAny(status)}
}

// fixture is a device as the fake cloud serves it.
type fixture struct {
	entry m // device list entry (status as list of {code, value})
	specs m
}

func (f fixture) id() string { return f.entry["id"].(string) }

// newFixture builds a fixture; pairs are code, value, code, value ... (the
// status), writable are the functions, readable the status specifications.
func newFixture(id, name, category, product string, writable, readable []m, pairs ...any) fixture {
	status := []any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		status = append(status, m{"code": pairs[i], "value": pairs[i+1]})
	}
	return fixture{
		entry: m{"id": id, "name": name, "category": category, "product_id": "pid-" + id, "product_name": product,
			"online": true, "uuid": "uuid-" + id, "ip": "203.0.113.7", "sub": false, "local_key": testLocalKey, "status": status},
		specs: specResult(category, writable, readable),
	}
}

func fxLight() fixture {
	colour := dpDef("colour_data_v2", "Json", m{
		"h": m{"min": 0, "max": 360, "scale": 0, "step": 1}, "s": m{"min": 0, "max": 1000, "scale": 0, "step": 1},
		"v": m{"min": 0, "max": 1000, "scale": 0, "step": 1}})
	dps := []m{boolDP("switch_led"), enumDP("work_mode", "white", "colour", "scene"), intDP("bright_value_v2", 10, 1000, 0, 1, ""),
		intDP("temp_value_v2", 0, 1000, 0, 1, ""), colour}
	return newFixture("light1", "Desk lamp", "dj", "Color bulb", dps, dps,
		"switch_led", true, "work_mode", "white", "bright_value_v2", 505, "temp_value_v2", 500,
		"colour_data_v2", `{"h":120,"s":1000,"v":1000}`)
}

func fxSocket() fixture {
	fn := []m{boolDP("switch_1"), boolDP("switch_2"), boolDP("switch_3"), intDP("countdown_1", 0, 86400, 0, 1, "s"),
		boolDP("child_lock"), enumDP("relay_status", "on", "off", "memory")}
	st := append(append([]m{}, fn...), intDP("cur_power", 0, 50000, 1, 1, "W"), intDP("cur_voltage", 0, 5000, 1, 1, "V"),
		intDP("cur_current", 0, 30000, 0, 1, "mA"), intDP("add_ele", 0, 50000000, 3, 1, "kwh"))
	return newFixture("plug1", "Power strip", "cz", "Smart strip", fn, st,
		"switch_1", true, "switch_2", false, "switch_3", true, "countdown_1", 0, "child_lock", false, "relay_status", "memory",
		"cur_power", 1234, "cur_voltage", 2305, "cur_current", 540, "add_ele", 1500)
}

func fxCover() fixture {
	fn := []m{enumDP("control", "open", "stop", "close"), intDP("percent_control", 0, 100, 0, 1, "%")}
	st := append(append([]m{}, fn...), intDP("percent_state", 0, 100, 0, 1, "%"))
	return newFixture("curtain1", "Living room curtain", "cl", "Curtain motor", fn, st,
		"control", "stop", "percent_control", 30, "percent_state", 40)
}

func fxTempHumidity() fixture {
	st := []m{intDP("va_temperature", -200, 600, 1, 1, "°C"), intDP("va_humidity", 0, 100, 0, 1, "%"),
		intDP("battery_percentage", 0, 100, 0, 1, "%")}
	return newFixture("ths1", "Bedroom sensor", "wsdcg", "Temp/humidity", nil, st,
		"va_temperature", 215, "va_humidity", 55, "battery_percentage", 90)
}

func fxDoor() fixture {
	st := []m{boolDP("doorcontact_state"), enumDP("battery_state", "low", "middle", "high")}
	return newFixture("door1", "Front door", "mcs", "Door contact", nil, st, "doorcontact_state", true, "battery_state", "middle")
}

func fxMotion() fixture {
	st := []m{enumDP("pir", "pir", "none"), intDP("battery_percentage", 0, 100, 0, 1, "%")}
	return newFixture("pir1", "Hallway motion", "pir", "PIR", nil, st, "pir", "pir", "battery_percentage", 80)
}

func fxWater() fixture {
	st := []m{enumDP("watersensor_state", "alarm", "normal", "cali")}
	return newFixture("water1", "Basement leak", "sj", "Water sensor", nil, st, "watersensor_state", "alarm")
}

func fxThermostat() fixture {
	fn := []m{boolDP("switch"), intDP("temp_set", 50, 350, 1, 5, "°C"), enumDP("mode", "auto", "manual", "holiday")}
	st := append(append([]m{}, fn...), intDP("temp_current", -200, 800, 1, 1, "°C"))
	return newFixture("therm1", "Bathroom radiator", "wk", "Thermostat", fn, st,
		"switch", true, "temp_set", 215, "mode", "manual", "temp_current", 198)
}

// fxGeneric has data points no known group takes.
func fxGeneric() fixture {
	fn := []m{boolDP("beep"), intDP("volume_set", 0, 100, 0, 1, "%"), intDP("temp_offset", -50, 50, 1, 5, "°C"),
		enumDP("work_profile", "eco", "comfort", "boost")}
	st := append(append([]m{}, fn...), boolDP("fault_flag"), intDP("run_time", 0, 99999, 0, 1, "min"),
		enumDP("work_state", "idle", "busy"), dpDef("fw_version", "String", nil), dpDef("schedule", "Json", nil),
		dpDef("blob", "Raw", nil))
	return newFixture("misc1", "Misc gadget", "kg", "Gadget", fn, st,
		"beep", true, "volume_set", 40, "temp_offset", 15, "work_profile", "eco", "fault_flag", false, "run_time", 120,
		"work_state", "busy", "fw_version", "1.2.3", "schedule", `{"a":1}`, "blob", "AQID", "mystery", 7)
}

func allFixtures() []fixture {
	return []fixture{fxLight(), fxSocket(), fxCover(), fxTempHumidity(), fxDoor(), fxMotion(), fxWater(), fxThermostat(), fxGeneric()}
}

// load puts the fixtures into the fake cloud.
func (f *fakeAPI) load(fxs ...fixture) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, fx := range fxs {
		f.devs = append(f.devs, jsonCopy(fx.entry))
		f.specs[fx.id()] = jsonCopy(fx.specs)
	}
}

// jsonCopy deep-copies a JSON-like value through JSON.
func jsonCopy(v m) m {
	b, _ := json.Marshal(v)
	var out m
	_ = json.Unmarshal(b, &out)
	return out
}

// entryOf decodes the fixture's device list entry like the client does.
func entryOf(t testing.TB, fx fixture) deviceEntry {
	t.Helper()
	b, _ := json.Marshal(fx.entry)
	var e deviceEntry
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// specsOf parses the fixture's specifications like the client does.
func specsOf(t testing.TB, fx fixture) *specSet {
	t.Helper()
	b, _ := json.Marshal(fx.specs)
	set, err := parseSpecifications(b)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func mapFixture(t testing.TB, fx fixture) (capView, map[string]any) {
	t.Helper()
	e := entryOf(t, fx)
	status := statusMap(e.Status)
	dev, caps := buildDevice(e, specsOf(t, fx), status, "en")
	return capView{dev: dev, caps: caps, id: e.ID}, status
}
