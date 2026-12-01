package main

import "strings"

// enumLabels are the display labels of enum option values. A key is either
// "code:value" (the meaning depends on the DP) or just the value. Values
// with a trailing number ("level_2", "scene_1") get the label of their base
// and the number ("Stufe 2"). Entries marked "uncertain" are from memory of
// the Tuya documentation. A value without an entry keeps its raw text.
var enumLabels = map[string]namePair{
	// general
	"on": {"An", "On"}, "off": {"Aus", "Off"}, "auto": {"Automatik", "Auto"}, "manual": {"Manuell", "Manual"},
	"low": {"Niedrig", "Low"}, "middle": {"Mittel", "Medium"}, "mid": {"Mittel", "Medium"}, "medium": {"Mittel", "Medium"},
	"high": {"Hoch", "High"}, "strong": {"Stark", "Strong"}, "normal": {"Normal", "Normal"}, "max": {"Maximal", "Maximum"},
	"mute": {"Leise", "Quiet"}, "turbo": {"Turbo", "Turbo"}, "sleep": {"Schlaf", "Sleep"}, "smart": {"Smart", "Smart"},
	"eco": {"Eco", "Eco"}, "comfort": {"Komfort", "Comfort"}, "boost": {"Boost", "Boost"}, "level": {"Stufe", "Level"},
	"alarm": {"Alarm", "Alarm"}, "test": {"Test", "Test"}, "stop": {"Stopp", "Stop"},
	"opened": {"Offen", "Open"}, "closed": {"Geschlossen", "Closed"}, "open": {"Offen", "Open"}, "close": {"Geschlossen", "Closed"},
	"opening": {"Öffnet", "Opening"}, "closing": {"Schließt", "Closing"},
	"forward": {"Vorwärts", "Forward"}, "backward": {"Rückwärts", "Backward"}, "reverse": {"Rückwärts", "Reverse"},
	"turn_left": {"Links drehen", "Turn left"}, "turn_right": {"Rechts drehen", "Turn right"},
	"left": {"Links", "Left"}, "right": {"Rechts", "Right"}, "up": {"Hoch", "Up"}, "down": {"Runter", "Down"},

	// relay_status, light_mode
	"power_on": {"An", "On"}, "power_off": {"Aus", "Off"}, "last": {"Letzter Zustand", "Last state"},
	"memory":          {"Letzter Zustand", "Last state"},
	"light_mode:none": {"Aus", "Off"}, "light_mode:relay": {"Relaiszustand", "Relay state"}, "light_mode:pos": {"Position", "Position"},

	// lights: work_mode
	"white": {"Weiß", "White"}, "colour": {"Farbe", "Color"}, "scene": {"Szene", "Scene"}, "music": {"Musik", "Music"},

	// thermostat, air conditioner and other modes
	"holiday": {"Urlaub", "Holiday"}, "program": {"Programm", "Program"}, "temporary": {"Temporär", "Temporary"},
	"heat": {"Heizen", "Heat"}, "cool": {"Kühlen", "Cool"}, "dry": {"Entfeuchten", "Dry"}, "fan_only": {"Lüften", "Fan only"},
	"cold": {"Kühlen", "Cool"}, "hot": {"Heizen", "Heat"}, "wet": {"Entfeuchten", "Dry"}, "wind": {"Lüften", "Fan only"},
	"nature": {"Natur", "Natural"}, "fast": {"Schnell", "Fast"}, "dry_clothes": {"Wäsche trocknen", "Dry clothes"}, // fast, dry_clothes uncertain
	"temp_unit_convert:c": {"Celsius", "Celsius"}, "temp_unit_convert:f": {"Fahrenheit", "Fahrenheit"},

	// covers
	"control:open": {"Öffnen", "Open"}, "control:close": {"Schließen", "Close"}, "control:stop": {"Stopp", "Stop"},
	"control_back:forward": {"Normal", "Normal"}, "control_back:back": {"Umgekehrt", "Reversed"},

	// robot vacuum
	"gentle": {"Sanft", "Gentle"}, "suction:closed": {"Aus", "Off"}, "cistern:closed": {"Aus", "Off"},
	"chargego": {"Zur Ladestation", "Return to dock"}, "zigzag": {"Zickzack", "Zigzag"}, "wall_follow": {"Wandfolge", "Wall follow"},
	"spiral": {"Spirale", "Spiral"}, "single": {"Einzelraum", "Single room"}, "standby": {"Bereit", "Standby"},
	"zone_clean": {"Zonenreinigung", "Zone cleaning"}, "part_clean": {"Teilreinigung", "Spot cleaning"},
	"cleaning": {"Reinigt", "Cleaning"}, "paused": {"Pausiert", "Paused"}, "goto_charge": {"Fährt zur Ladestation", "Returning to dock"},
	"charging": {"Lädt", "Charging"}, "charge_done": {"Geladen", "Charged"}, "goto_pos": {"Fährt zum Ziel", "Going to target"},
	"pos_arrived": {"Ziel erreicht", "Target reached"}, "pos_unarrive": {"Ziel nicht erreicht", "Target not reached"},

	// camera
	"basic_nightvision:0": {"Automatisch", "Auto"}, "basic_nightvision:1": {"Aus", "Off"}, "basic_nightvision:2": {"An", "On"},
	"record_mode:1": {"Ereignisaufnahme", "Event recording"}, "record_mode:2": {"Daueraufnahme", "Continuous recording"},
	"motion_sensitivity:0": {"Niedrig", "Low"}, "motion_sensitivity:1": {"Mittel", "Medium"}, "motion_sensitivity:2": {"Hoch", "High"},
	"decibel_sensitivity:0": {"Niedrig", "Low"}, "decibel_sensitivity:1": {"Hoch", "High"},
	"basic_anti_flicker:0": {"Aus", "Off"}, "basic_anti_flicker:1": {"50 Hz", "50 Hz"}, "basic_anti_flicker:2": {"60 Hz", "60 Hz"},
	"ptz_control:0": {"Hoch", "Up"}, "ptz_control:1": {"Rechts oben", "Up right"}, "ptz_control:2": {"Rechts", "Right"}, // ptz_control uncertain
	"ptz_control:3": {"Rechts unten", "Down right"}, "ptz_control:4": {"Runter", "Down"}, "ptz_control:5": {"Links unten", "Down left"},
	"ptz_control:6": {"Links", "Left"}, "ptz_control:7": {"Links oben", "Up left"},
	"ir_mode": {"Infrarot", "Infrared"}, "color_mode": {"Farbe", "Color"},

	// sensors and alarms
	"pir:pir": {"Bewegung", "Motion"}, "pir:none": {"Keine Bewegung", "No motion"},
	"none": {"Keine", "None"}, "presence": {"Anwesend", "Present"}, "presence_state:none": {"Abwesend", "Absent"},
	"peaceful": {"Ruhig", "Still"}, "small_move": {"Leichte Bewegung", "Small movement"}, "large_move": {"Starke Bewegung", "Large movement"},
	"great": {"Sehr gut", "Great"}, "good": {"Gut", "Good"}, "mild": {"Mäßig", "Moderate"}, "severe": {"Schlecht", "Poor"},
	"poor": {"Schlecht", "Poor"}, "serious": {"Sehr schlecht", "Very poor"}, "feeding": {"Füttert", "Feeding"},
}

// enumLabel returns the label of an option value of the DP with the given
// code in the locale, and false if there is none (the caller keeps the raw
// value).
func enumLabel(locale, code, value string) (string, bool) {
	en := normalizeLocale(locale) == "en"
	pick := func(key string) (string, bool) {
		p, ok := enumLabels[key]
		switch {
		case !ok:
			return "", false
		case en:
			return p.en, true
		}
		return p.de, true
	}
	base, _ := splitNumber(code)
	for _, c := range []string{code, base} {
		if c == "" {
			continue
		}
		if l, ok := pick(c + ":" + value); ok {
			return l, true
		}
	}
	lv := strings.ToLower(value)
	if l, ok := pick(lv); ok {
		return l, true
	}
	if b, num := splitNumber(lv); b != "" {
		if l, ok := pick(b); ok {
			return l + " " + num, true
		}
	}
	return "", false
}

// optionLabels maps each of the options that has a label to it; nil if no
// option has one.
func optionLabels(locale, code string, options []string) map[string]string {
	var out map[string]string
	for _, o := range options {
		if l, ok := enumLabel(locale, code, o); ok {
			if out == nil {
				out = map[string]string{}
			}
			out[o] = l
		}
	}
	return out
}
