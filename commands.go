package main

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginutil"
)

// The core's commands per capability type are those of the contract
// (sdk/go/contract/commands.json); the functions below translate them to DP
// commands. Raw values are computed with the DP's scale and limited to its
// limits.

func invalidArgs(format string, args ...any) error {
	return pluginsdk.Errorf("invalid_args", format, args...)
}

func unsupported(name string) error { return invalidArgs("unsupported command %q", name) }

// argNumber reads a numeric argument.
func argNumber(args map[string]any, key string) (float64, error) {
	if f, ok := toNumber(args[key]); ok {
		return f, nil
	}
	return 0, invalidArgs("argument %q must be a number", key)
}

func argString(args map[string]any, key string) (string, error) {
	if s, ok := args[key].(string); ok && s != "" {
		return s, nil
	}
	return "", invalidArgs("argument %q must be a text", key)
}

// switchCommand handles turn_on, turn_off and toggle for a boolean DP.
func switchCommand(code string) commandFunc {
	return func(name string, _ map[string]any, st map[string]any) ([]dpCommand, error) {
		on, _ := statusBool(st, code)
		switch name {
		case "turn_on":
			return []dpCommand{{code, true}}, nil
		case "turn_off":
			return []dpCommand{{code, false}}, nil
		case "toggle":
			return []dpCommand{{code, !on}}, nil
		}
		return nil, unsupported(name)
	}
}

// numberCommand handles set_value; the value is limited to the DP's range.
func numberCommand(d *dpSpec) commandFunc {
	return func(name string, args map[string]any, _ map[string]any) ([]dpCommand, error) {
		if name != "set_value" {
			return nil, unsupported(name)
		}
		v, err := argNumber(args, "value")
		if err != nil {
			return nil, err
		}
		raw, err := d.rawValue(v)
		if err != nil {
			return nil, err
		}
		return []dpCommand{{d.Code, raw}}, nil
	}
}

// selectCommand handles select_option; only the DP's range is allowed.
func selectCommand(d *dpSpec) commandFunc {
	return func(name string, args map[string]any, _ map[string]any) ([]dpCommand, error) {
		if name != "select_option" {
			return nil, unsupported(name)
		}
		opt, err := argString(args, "option")
		if err != nil {
			return nil, err
		}
		if !d.inRange(opt) {
			return nil, invalidArgs("%q is not an option of %s", opt, d.Code)
		}
		return []dpCommand{{d.Code, opt}}, nil
	}
}

// coverCommand handles open, close, stop and set_position. A cover with
// only a position DP opens to 100 and closes to 0 and cannot stop.
func coverCommand(cv *coverDP) commandFunc {
	return func(name string, args map[string]any, _ map[string]any) ([]dpCommand, error) {
		word := map[string]string{"open": "open", "close": "close", "stop": "stop"}[name]
		switch {
		case word != "" && cv.control != nil:
			if !cv.control.inRange(word) {
				return nil, invalidArgs("the cover does not support %q", name)
			}
			return []dpCommand{{cv.control.Code, word}}, nil
		case (name == "open" || name == "close") && cv.pctControl != nil:
			pct := 0.0
			if name == "open" {
				pct = 100
			}
			return []dpCommand{{cv.pctControl.Code, int64(rawOfPercent(cv.pctControl, 100, pct))}}, nil
		case name == "stop":
			return nil, invalidArgs("the cover does not support %q", name)
		case name == "set_position":
			if cv.pctControl == nil {
				return nil, invalidArgs("the cover has no position control")
			}
			v, err := argNumber(args, "value")
			if err != nil {
				return nil, err
			}
			return []dpCommand{{cv.pctControl.Code, int64(rawOfPercent(cv.pctControl, 100, v))}}, nil
		}
		return nil, unsupported(name)
	}
}

// climateCommand handles set_mode ("off" switches the thermostat off, any
// other mode on) and set_target_temperature.
func climateCommand(cl *climateDP) commandFunc {
	return func(name string, args map[string]any, _ map[string]any) ([]dpCommand, error) {
		switch name {
		case "set_mode":
			mode, err := argString(args, "mode")
			if err != nil {
				return nil, err
			}
			if mode == "off" {
				if cl.sw == nil {
					return nil, invalidArgs("the thermostat cannot be switched off")
				}
				return []dpCommand{{cl.sw.Code, false}}, nil
			}
			if cl.mode == nil || !cl.mode.inRange(mode) {
				return nil, invalidArgs("%q is not a mode of the thermostat", mode)
			}
			cmds := []dpCommand{{cl.mode.Code, mode}}
			if cl.sw != nil {
				cmds = append([]dpCommand{{cl.sw.Code, true}}, cmds...)
			}
			return cmds, nil
		case "set_target_temperature":
			v, err := argNumber(args, "value")
			if err != nil {
				return nil, err
			}
			raw, err := cl.set.rawValue(v)
			if err != nil {
				return nil, err
			}
			return []dpCommand{{cl.set.Code, raw}}, nil
		}
		return nil, unsupported(name)
	}
}

// lightCommand handles turn_on, turn_off, toggle, set_brightness,
// set_color_temp and set_color. Setting brightness, color temperature or
// color also turns the light on; a brightness of 0 turns it off.
func lightCommand(l *lightDP) commandFunc {
	return func(name string, args map[string]any, st map[string]any) ([]dpCommand, error) {
		on := dpCommand{l.sw.Code, true}
		switch name {
		case "turn_on", "turn_off", "toggle":
			return switchCommand(l.sw.Code)(name, args, st)
		case "set_brightness":
			pct, err := argNumber(args, "value")
			if err != nil {
				return nil, err
			}
			pct = math.Min(math.Max(pct, 0), 100)
			switch {
			case pct == 0:
				return []dpCommand{{l.sw.Code, false}}, nil
			case l.colourMode(st):
				h, s, _, _ := l.hsv(st)
				return []dpCommand{on, l.colourCommand(h, s, math.Round(pct/100*l.vMax))}, nil
			case l.bright != nil:
				return []dpCommand{on, {l.bright.Code, int64(rawOfPercent(l.bright, 0, pct))}}, nil
			}
			return nil, invalidArgs("the light has no brightness control")
		case "set_color_temp":
			if l.temp == nil {
				return nil, invalidArgs("the light has no color temperature control")
			}
			k, err := argNumber(args, "kelvin")
			if err != nil {
				return nil, err
			}
			return l.withMode(on, "white", dpCommand{l.temp.Code, int64(rawOfKelvin(l.temp, k))}), nil
		case "set_color":
			if l.colour == nil {
				return nil, invalidArgs("the light has no color control")
			}
			hex, err := argString(args, "rgb")
			if err != nil || !pluginutil.HexColor.MatchString(hex) {
				return nil, invalidArgs("argument \"rgb\" must be a color like #rrggbb")
			}
			h, s := hexToHS(hex)
			v := l.vMax
			if _, _, cur, ok := l.hsv(st); ok && cur > 0 {
				v = cur // keep the brightness the light has
			}
			return l.withMode(on, "colour", l.colourCommand(h, math.Round(s*l.sMax), v)), nil
		}
		return nil, unsupported(name)
	}
}

// withMode returns on and cmd, with the work mode set to mode in between
// if the light has one that allows it.
func (l *lightDP) withMode(on dpCommand, mode string, cmd dpCommand) []dpCommand {
	cmds := []dpCommand{on}
	if l.mode != nil && l.mode.inRange(mode) {
		cmds = append(cmds, dpCommand{l.mode.Code, mode})
	}
	return append(cmds, cmd)
}

// colourCommand sets colour_data; Tuya takes it as JSON text.
func (l *lightDP) colourCommand(h, s, v float64) dpCommand {
	b, _ := json.Marshal(map[string]int{"h": int(math.Round(h)), "s": int(math.Round(s)), "v": int(math.Round(v))})
	return dpCommand{l.colour.Code, string(b)}
}

// hexToHS converts "#rrggbb" to hue (0-360) and saturation (0-1).
func hexToHS(hex string) (h, s float64) {
	var c [3]int
	_, _ = fmt.Sscanf(hex, "#%02x%02x%02x", &c[0], &c[1], &c[2])
	r, g, b := float64(c[0])/255, float64(c[1])/255, float64(c[2])/255
	maxC, minC := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	d := maxC - minC
	if maxC == 0 || d == 0 {
		return 0, 0
	}
	switch maxC {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, d / maxC
}
