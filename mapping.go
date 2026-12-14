package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginutil"
)

// capSpec describes one capability: how it is reported, where its state
// comes from and what a command does.
type capSpec struct {
	cap pluginsdk.Capability // without ExternalID
	// state turns the status (raw values by DP code) into the reported
	// state; DPs the device does not report leave their keys out.
	state func(st map[string]any) map[string]any
	// command turns a core command into DP commands; nil for capabilities
	// without commands.
	command commandFunc
	// values are the enum values of a select or text sensor, for which the
	// plugin sends display labels ("value_labels").
	values []string
}

// commandFunc translates a core command (name and arguments) into DP
// commands. st is the status last read.
type commandFunc func(name string, args map[string]any, st map[string]any) ([]dpCommand, error)

// buildDevice assembles the device from its list entry, its specifications
// (nil if they could not be read) and its current status (nil before the
// first read). Capability names follow the locale; the device name comes
// from the Tuya app and stays as it is. The map holds each capability's spec by external ID.
func buildDevice(entry deviceEntry, specs *specSet, status map[string]any, locale string) (pluginsdk.Device, map[string]capSpec) {
	category := entry.Category
	if category == "" && specs != nil {
		category = specs.Category
	}
	dev := pluginsdk.Device{
		ExternalID:   entry.ID,
		Name:         firstNonEmpty(entry.Name, entry.ProductName, entry.ID),
		Manufacturer: "Tuya",
		Model:        entry.ProductName,
	}
	if entry.UUID != "" {
		dev.Identifiers = []pluginsdk.Identifier{{Kind: "serial", Value: entry.UUID}}
	}
	caps := map[string]capSpec{}
	for _, s := range specsFor(category, mergeDPs(specs, status), locale) {
		s.cap.ExternalID = capID(entry.ID, s.cap.Key)
		dev.Capabilities = append(dev.Capabilities, s.cap)
		caps[s.cap.ExternalID] = s
	}
	return dev, caps
}

// specsFor lists the capabilities of a device with the given category and
// DPs: the known groups first, then every DP left over in the generic way,
// so no data point is lost.
func specsFor(category string, dps map[string]*dpSpec, locale string) []capSpec {
	used := map[string]bool{}
	var specs []capSpec
	for _, group := range []func(string, map[string]*dpSpec, map[string]bool) []capSpec{
		cameraSpecs, lightSpecs, climateSpecs, coverSpecs, switchSpecs, knownSensorSpecs, genericSpecs,
	} {
		specs = append(specs, group(category, dps, used)...)
	}
	localizeNames(specs, locale)
	specs = uniqueKeys(specs)
	return append(specs, derivedSpecs(dps, specs, locale)...)
}

func capID(id, key string) string { return id + "/" + key }

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// signature identifies what was reported for a device, so an unchanged
// device is not reported again.
func signature(dev pluginsdk.Device) string {
	b, err := json.Marshal(dev)
	if err != nil {
		return fmt.Sprintf("%v", dev)
	}
	return string(b)
}

// humanize turns a DP code into a readable name: "child_lock" becomes
// "Child lock"; a trailing number is set off ("usb1" becomes "Usb 1").
func humanize(code string) string {
	base, num := splitNumber(code)
	if base == "" {
		base = code
	}
	s := strings.TrimSpace(strings.ReplaceAll(base, "_", " "))
	if s == "" {
		return code
	}
	r, n := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[n:]
	if num != "" {
		s += " " + num
	}
	return s
}

// firstDP returns the first of codes the device has.
func firstDP(dps map[string]*dpSpec, codes ...string) *dpSpec {
	for _, c := range codes {
		if d := dps[c]; d != nil {
			return d
		}
	}
	return nil
}

// --- status access ---------------------------------------------------------

// statusNum reads a numeric DP of the status.
func statusNum(st map[string]any, code string) (float64, bool) {
	v, ok := st[code]
	if !ok {
		return 0, false
	}
	if _, isStr := v.(string); isStr {
		return 0, false // a number as text is not what an integer DP sends
	}
	return toNumber(v)
}

func statusBool(st map[string]any, code string) (bool, bool) {
	b, ok := st[code].(bool)
	return b, ok
}

func statusStr(st map[string]any, code string) (string, bool) {
	s, ok := st[code].(string)
	return s, ok
}

// --- integer scales and percentages ---------------------------------------

// span returns the raw limits of an integer DP; for one without known
// limits, the usual ones of its generation (0-1000 for "_v2" codes, 0-255
// otherwise) or 0 to def when def is set.
func span(d *dpSpec, def float64) (lo, hi float64) {
	switch {
	case d.hasRange():
		return d.Min, d.Max
	case def > 0:
		return 0, def
	case strings.HasSuffix(d.Code, "_v2"):
		return 0, 1000
	}
	return 0, 255
}

// percentOf maps a raw value linearly from the DP's limits to 0-100.
func percentOf(d *dpSpec, def, raw float64) float64 {
	lo, hi := span(d, def)
	return math.Min(math.Max(math.Round((raw-lo)/(hi-lo)*100), 0), 100)
}

// rawOfPercent is the inverse of percentOf.
func rawOfPercent(d *dpSpec, def, pct float64) float64 {
	lo, hi := span(d, def)
	return math.Round(lo + math.Min(math.Max(pct, 0), 100)/100*(hi-lo))
}

// --- light -----------------------------------------------------------------

// The color temperature of a Tuya light runs over its raw range from warm
// to cold; it is shown on this Kelvin range.
const (
	minKelvin = 2700
	maxKelvin = 6500
)

// lightDP are the DPs of a light.
type lightDP struct {
	sw, bright, temp, colour, mode *dpSpec
	sMax, vMax                     float64 // colour_data limits of saturation and value
}

func findLight(dps map[string]*dpSpec) *lightDP {
	sw := dps["switch_led"]
	if sw == nil || sw.Type != "boolean" || !sw.Writable {
		return nil
	}
	l := &lightDP{sw: sw, bright: firstDP(dps, "bright_value_v2", "bright_value"),
		temp: firstDP(dps, "temp_value_v2", "temp_value"), colour: firstDP(dps, "colour_data_v2", "colour_data"),
		mode: dps["work_mode"]}
	if l.colour != nil {
		l.sMax, l.vMax = 255, 255
		if strings.HasSuffix(l.colour.Code, "_v2") {
			l.sMax, l.vMax = 1000, 1000
		}
		for key, dst := range map[string]*float64{"s": &l.sMax, "v": &l.vMax} {
			if sub, ok := l.colour.Values[key].(map[string]any); ok {
				if m, ok := toNumber(sub["max"]); ok && m > 0 {
					*dst = m
				}
			}
		}
	}
	return l
}

func (l *lightDP) codes() []string {
	var codes []string
	for _, d := range []*dpSpec{l.sw, l.bright, l.temp, l.colour, l.mode} {
		if d != nil {
			codes = append(codes, d.Code)
		}
	}
	return codes
}

// colourMode says whether the light currently shows a color (then the
// brightness is the value of colour_data).
func (l *lightDP) colourMode(st map[string]any) bool {
	if l.colour == nil {
		return false
	}
	if l.bright == nil {
		return true
	}
	m, _ := statusStr(st, l.mode.codeOrEmpty())
	return m == "colour"
}

func (d *dpSpec) codeOrEmpty() string {
	if d == nil {
		return ""
	}
	return d.Code
}

// hsv reads colour_data: {"h": 0-360, "s": 0-sMax, "v": 0-vMax}, sent as
// JSON text (or as an object).
func (l *lightDP) hsv(st map[string]any) (h, s, v float64, ok bool) {
	var m map[string]any
	switch raw := st[l.colour.Code].(type) {
	case string:
		if json.Unmarshal([]byte(raw), &m) != nil {
			return 0, 0, 0, false
		}
	case map[string]any:
		m = raw
	default:
		return 0, 0, 0, false
	}
	h, okH := toNumber(m["h"])
	s, okS := toNumber(m["s"])
	v, okV := toNumber(m["v"])
	return h, s, v, okH && okS && okV
}

func lightSpecs(_ string, dps map[string]*dpSpec, used map[string]bool) []capSpec {
	l := findLight(dps)
	if l == nil {
		return nil
	}
	for _, c := range l.codes() {
		used[c] = true
	}
	attrs := map[string]any{}
	var modes []string
	if l.temp != nil {
		modes = append(modes, "color_temp")
		attrs["min_kelvin"], attrs["max_kelvin"] = minKelvin, maxKelvin
	}
	if l.colour != nil {
		modes = append(modes, "hs")
	}
	if len(modes) > 0 {
		attrs["color_modes"] = modes
	}
	c := pluginsdk.Capability{Key: "light", Name: "Light", Type: pluginsdk.TypeLight, ConfirmsState: true}
	if len(attrs) > 0 {
		c.Attributes = attrs
	}
	return []capSpec{{cap: c, command: lightCommand(l), state: func(st map[string]any) map[string]any {
		out := map[string]any{}
		if on, ok := statusBool(st, l.sw.Code); ok {
			out["on"] = on
		}
		h, s, v, hsvOK := 0.0, 0.0, 0.0, false
		if l.colour != nil {
			h, s, v, hsvOK = l.hsv(st)
		}
		if hsvOK && l.colourMode(st) {
			out["brightness"] = math.Round(v / l.vMax * 100)
		} else if raw, ok := statusNum(st, l.bright.codeOrEmpty()); ok && l.bright != nil {
			out["brightness"] = percentOf(l.bright, 0, raw)
		}
		if raw, ok := statusNum(st, l.temp.codeOrEmpty()); ok && l.temp != nil {
			out["color_temp"] = kelvinOf(l.temp, raw)
		}
		if hsvOK {
			out["color"] = pluginutil.HSToHex(h, s/l.sMax*100)
		}
		return out
	}}}
}

// kelvinOf maps the raw color temperature (warm to cold) to Kelvin.
func kelvinOf(d *dpSpec, raw float64) float64 {
	lo, hi := span(d, 0)
	frac := math.Min(math.Max((raw-lo)/(hi-lo), 0), 1)
	return math.Round(minKelvin + frac*(maxKelvin-minKelvin))
}

// rawOfKelvin is the inverse of kelvinOf; Kelvin outside the range is
// limited to it.
func rawOfKelvin(d *dpSpec, kelvin float64) float64 {
	lo, hi := span(d, 0)
	frac := (math.Min(math.Max(kelvin, minKelvin), maxKelvin) - minKelvin) / (maxKelvin - minKelvin)
	return math.Round(lo + frac*(hi-lo))
}

// --- climate ---------------------------------------------------------------

// thermostatCategories are the categories of Tuya thermostats (wk, wkf).
var thermostatCategories = map[string]bool{"wk": true, "wkf": true}

type climateDP struct {
	set, mode, sw, current *dpSpec
}

func climateSpecs(category string, dps map[string]*dpSpec, used map[string]bool) []capSpec {
	set := dps["temp_set"]
	if !thermostatCategories[category] || set == nil || set.Type != "integer" {
		return nil
	}
	cl := &climateDP{set: set, mode: dps["mode"], sw: dps["switch"], current: dps["temp_current"]}
	if cl.mode != nil && cl.mode.Type != "enum" {
		cl.mode = nil
	}
	if cl.sw != nil && cl.sw.Type != "boolean" {
		cl.sw = nil
	}
	used["temp_set"] = true
	if cl.mode != nil {
		used["mode"] = true
	}
	if cl.sw != nil {
		used["switch"] = true
	}
	modes := []string{}
	if cl.sw != nil {
		modes = append(modes, "off")
	}
	if cl.mode != nil {
		modes = append(modes, cl.mode.Range...)
	}
	attrs := map[string]any{"modes": modes, "temperature_step": set.Step / set.factor()}
	if set.hasRange() {
		attrs["min_temperature"], attrs["max_temperature"] = set.display(set.Min), set.display(set.Max)
	}
	return []capSpec{{
		cap:     pluginsdk.Capability{Key: "climate", Name: "Thermostat", Type: pluginsdk.TypeClimate, ConfirmsState: true, Attributes: attrs},
		command: climateCommand(cl),
		state: func(st map[string]any) map[string]any {
			out := map[string]any{}
			if on, ok := statusBool(st, cl.sw.codeOrEmpty()); ok && !on {
				out["mode"] = "off"
			} else if m, ok := statusStr(st, cl.mode.codeOrEmpty()); ok {
				out["mode"] = m
			}
			if raw, ok := statusNum(st, set.Code); ok {
				out["target_temperature"] = set.display(raw)
			}
			if cl.current != nil {
				if raw, ok := statusNum(st, cl.current.Code); ok {
					out["current_temperature"] = cl.current.display(raw)
				}
			}
			return out
		},
	}}
}

// --- cover -----------------------------------------------------------------

type coverDP struct {
	control, pctControl, pctState *dpSpec
}

func coverSpecs(_ string, dps map[string]*dpSpec, used map[string]bool) []capSpec {
	cv := &coverDP{control: dps["control"], pctControl: dps["percent_control"], pctState: dps["percent_state"]}
	if cv.control != nil && cv.control.Type != "enum" {
		cv.control = nil
	}
	if cv.pctControl != nil && cv.pctControl.Type != "integer" {
		cv.pctControl = nil
	}
	if cv.pctState != nil && cv.pctState.Type != "integer" {
		cv.pctState = nil
	}
	if cv.control == nil && cv.pctControl == nil {
		return nil
	}
	for _, d := range []*dpSpec{cv.control, cv.pctControl, cv.pctState} {
		if d != nil {
			used[d.Code] = true
		}
	}
	pos := cv.pctState
	if pos == nil {
		pos = cv.pctControl
	}
	return []capSpec{{
		cap:     pluginsdk.Capability{Key: "cover", Name: "Cover", Type: pluginsdk.TypeCover},
		command: coverCommand(cv),
		state: func(st map[string]any) map[string]any {
			out := map[string]any{}
			if pos != nil {
				if raw, ok := statusNum(st, pos.Code); ok {
					out["position"] = percentOf(pos, 100, raw)
				}
			}
			return out
		},
	}}
}

// --- switches --------------------------------------------------------------

// switchCode matches switch, switch_1 ... switch_n and switch_usb1 ...
var switchCode = regexp.MustCompile(`^switch(_usb)?(_?[0-9]+)?$`)

// outletCategories are the categories of sockets and power strips.
var outletCategories = map[string]bool{"cz": true, "pc": true}

func switchSpecs(category string, dps map[string]*dpSpec, used map[string]bool) []capSpec {
	outlet := outletCategories[category] || dps["cur_power"] != nil
	var specs []capSpec
	for _, code := range sortedCodes(dps) {
		d := dps[code]
		if used[code] || !switchCode.MatchString(code) || d.Type != "boolean" || !d.Writable {
			continue
		}
		used[code] = true
		s := boolSwitch(d)
		if outlet {
			s.cap.DisplayHint = "outlet"
		}
		specs = append(specs, s)
	}
	return specs
}

// boolSwitch is a switch for a writable boolean DP.
func boolSwitch(d *dpSpec) capSpec {
	return capSpec{
		cap:     pluginsdk.Capability{Key: d.Code, Name: humanize(d.Code), Type: pluginsdk.TypeSwitch, ConfirmsState: true},
		command: switchCommand(d.Code),
		state: func(st map[string]any) map[string]any {
			if on, ok := statusBool(st, d.Code); ok {
				return map[string]any{"on": on}
			}
			return map[string]any{}
		},
	}
}

// --- known sensors ---------------------------------------------------------

type sensorDef struct{ code, name, unit, hint string }

// knownSensors are numeric sensors with a fixed unit and hint.
var knownSensors = []sensorDef{
	{"cur_power", "Power", "W", ""},
	{"cur_voltage", "Voltage", "V", ""},
	{"cur_current", "Current", "mA", ""},
	{"add_ele", "Energy", "kWh", ""},
	{"va_temperature", "Temperature", "°C", "temperature"},
	{"temp_current", "Temperature", "°C", "temperature"},
	{"va_humidity", "Humidity", "%", "humidity"},
	{"humidity_value", "Humidity", "%", "humidity"},
	{"battery_percentage", "Battery", "%", "battery"},
}

type binaryDef struct{ code, name, hint string }

// knownBinary are the alarm and contact sensors.
var knownBinary = []binaryDef{
	{"doorcontact_state", "Door", "door"},
	{"pir", "Motion", "motion"},
	{"presence_state", "Presence", "motion"},
	{"watersensor_state", "Water leak", "water"},
	{"smoke_sensor_status", "Smoke", "smoke"},
	{"smoke_sensor_state", "Smoke state", "smoke"},
	{"co_state", "CO", "co"},
}

func knownSensorSpecs(_ string, dps map[string]*dpSpec, used map[string]bool) []capSpec {
	var specs []capSpec
	for _, def := range knownSensors {
		if d := dps[def.code]; d != nil && !used[def.code] && d.Type == "integer" {
			used[def.code] = true
			specs = append(specs, numericSensor(d, def.name, def.unit, def.hint, false))
		}
	}
	if d := dps["battery_state"]; d != nil && !used["battery_state"] && (d.Type == "enum" || d.Type == "string") {
		used["battery_state"] = true
		s := textSensor(d, false)
		s.cap.Name, s.cap.DisplayHint = "Battery state", "battery"
		specs = append(specs, s)
	}
	for _, def := range knownBinary {
		if d := dps[def.code]; d != nil && !used[def.code] {
			used[def.code] = true
			s := binarySensor(d)
			s.cap.Name, s.cap.DisplayHint = def.name, def.hint
			specs = append(specs, s)
		}
	}
	return specs
}

// --- generic mapping -------------------------------------------------------

// genericSpecs maps every DP no known group took, by type and
// writability, so nothing is lost: what cannot be shown properly becomes a
// diagnostic sensor with the raw value.
func genericSpecs(_ string, dps map[string]*dpSpec, used map[string]bool) []capSpec {
	var specs []capSpec
	for _, code := range sortedCodes(dps) {
		if used[code] {
			continue
		}
		d := dps[code]
		switch {
		case d.Type == "boolean" && d.Writable:
			specs = append(specs, boolSwitch(d))
		case d.Type == "boolean":
			specs = append(specs, binarySensor(d))
		case d.Type == "integer" && d.Writable:
			specs = append(specs, numberCapability(d))
		case d.Type == "integer":
			specs = append(specs, numericSensor(d, humanize(code), d.Unit, "", false))
		case d.Type == "enum" && d.Writable && len(d.Range) > 0:
			specs = append(specs, selectCapability(d))
		case d.Type == "enum" || d.Type == "string":
			specs = append(specs, textSensor(d, false))
		default: // json, raw, bitmap, unknown types
			specs = append(specs, textSensor(d, true))
		}
	}
	return specs
}

// uniqueKeys makes all capability keys of a device distinct, in order: the
// first one keeps its key (the grouped light, cover and climate come before
// the generic DPs), a later clash gets "dp_" in front and, if that is taken
// too, a number behind. Nothing is dropped and no key is reused.
func uniqueKeys(specs []capSpec) []capSpec {
	taken := map[string]bool{}
	for i := range specs {
		key := specs[i].cap.Key
		if taken[key] {
			cand := "dp_" + key
			for n := 2; taken[cand]; n++ {
				cand = fmt.Sprintf("dp_%s_%d", key, n)
			}
			key = cand
		}
		taken[key] = true
		specs[i].cap.Key = key
	}
	return specs
}

func numericSensor(d *dpSpec, name, unit, hint string, diag bool) capSpec {
	var attrs map[string]any
	if unit != "" {
		attrs = map[string]any{"unit": unit}
	}
	return capSpec{
		cap: pluginsdk.Capability{Key: d.Code, Name: name, Type: pluginsdk.TypeSensor, DisplayHint: hint, Diagnostic: diag, Attributes: attrs},
		state: func(st map[string]any) map[string]any {
			if raw, ok := statusNum(st, d.Code); ok {
				return map[string]any{"value": d.display(raw)}
			}
			return map[string]any{}
		},
	}
}

// textSensor reports the value as text; for json, raw and other types that
// is its JSON form.
func textSensor(d *dpSpec, diag bool) capSpec {
	return capSpec{
		cap:    pluginsdk.Capability{Key: d.Code, Name: humanize(d.Code), Type: pluginsdk.TypeSensor, Diagnostic: diag},
		values: enumValues(d),
		state: func(st map[string]any) map[string]any {
			v, ok := st[d.Code]
			if !ok || v == nil {
				return map[string]any{}
			}
			if s, isStr := v.(string); isStr {
				return map[string]any{"value": s}
			}
			b, err := json.Marshal(v)
			if err != nil {
				return map[string]any{}
			}
			return map[string]any{"value": string(b)}
		},
	}
}

// offWords are the texts of enum and string DPs that mean "not triggered".
var offWords = map[string]bool{"": true, "normal": true, "none": true, "0": true, "false": true, "off": true,
	"closed": true, "clear": true, "no_alarm": true, "noalarm": true, "safe": true, "dry": true, "idle": true}

// binarySensor reports a boolean, a number or an alarm text as on/off.
func binarySensor(d *dpSpec) capSpec {
	return capSpec{
		cap: pluginsdk.Capability{Key: d.Code, Name: humanize(d.Code), Type: pluginsdk.TypeBinarySensor},
		state: func(st map[string]any) map[string]any {
			switch v := st[d.Code].(type) {
			case bool:
				return map[string]any{"on": v}
			case float64:
				return map[string]any{"on": v != 0}
			case string:
				return map[string]any{"on": !offWords[strings.ToLower(strings.TrimSpace(v))]}
			}
			return map[string]any{}
		},
	}
}

func numberCapability(d *dpSpec) capSpec {
	attrs := map[string]any{"step": d.Step / d.factor()}
	if d.hasRange() {
		attrs["min"], attrs["max"] = d.display(d.Min), d.display(d.Max)
	}
	if d.Unit != "" {
		attrs["unit"] = d.Unit
	}
	return capSpec{
		cap:     pluginsdk.Capability{Key: d.Code, Name: humanize(d.Code), Type: pluginsdk.TypeNumber, ConfirmsState: true, Attributes: attrs},
		command: numberCommand(d),
		state: func(st map[string]any) map[string]any {
			if raw, ok := statusNum(st, d.Code); ok {
				return map[string]any{"value": d.display(raw)}
			}
			return map[string]any{}
		},
	}
}

func selectCapability(d *dpSpec) capSpec {
	return capSpec{
		cap: pluginsdk.Capability{Key: d.Code, Name: humanize(d.Code), Type: pluginsdk.TypeSelect, ConfirmsState: true,
			Attributes: map[string]any{"options": append([]string(nil), d.Range...)}},
		command: selectCommand(d),
		values:  append([]string(nil), d.Range...),
		state: func(st map[string]any) map[string]any {
			if s, ok := statusStr(st, d.Code); ok {
				return map[string]any{"option": s}
			}
			return map[string]any{}
		},
	}
}

// --- camera ----------------------------------------------------------------

// cameraCategories are the Tuya categories of IP cameras ("sp": smart
// camera).
var cameraCategories = map[string]bool{"sp": true}

// cameraSpecs gives a camera the "camera" function for live view (see
// Stream). It has no state of its own and no commands; the camera's DPs
// stay with the other groups.
func cameraSpecs(category string, _ map[string]*dpSpec, _ map[string]bool) []capSpec {
	if !cameraCategories[category] {
		return nil
	}
	return []capSpec{{
		cap:   pluginsdk.Capability{Key: "camera", Name: "Camera", Type: pluginsdk.TypeCamera},
		state: func(map[string]any) map[string]any { return map[string]any{} },
	}}
}

// enumValues are the allowed values of an enum DP, nil for other types.
func enumValues(d *dpSpec) []string {
	if d.Type != "enum" {
		return nil
	}
	return append([]string(nil), d.Range...)
}
