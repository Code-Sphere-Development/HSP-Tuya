package main

// Names of Tuya's standard instruction sets (DP codes by category), so a
// device gets sensible names when it is set up for the first time. They are
// merged into nameDE and nameEN at start; a code that names.go already
// lists keeps its entry there. The standard codes differ a little between
// product generations; entries marked "uncertain" come from memory of the
// Tuya documentation and may not exist on every device. A code a device
// does not have is simply never used.
type namePair struct{ de, en string }

var standardNames = map[string]namePair{
	// shared by many categories
	"mode": {"Modus", "Mode"}, "work_mode": {"Betriebsmodus", "Work mode"}, "work_state": {"Arbeitszustand", "Work state"},
	"status": {"Status", "Status"}, "level": {"Stufe", "Level"}, "speed": {"Geschwindigkeit", "Speed"},
	"sensitivity": {"Empfindlichkeit", "Sensitivity"}, "lock": {"Sperre", "Lock"}, "sleep": {"Schlafmodus", "Sleep mode"},
	"eco": {"Eco-Modus", "Eco mode"}, "swing": {"Schwenken", "Swing"}, "power": {"Ein/Aus", "Power"},
	"countdown_set": {"Timer", "Timer"}, "countdown_left": {"Timer-Restzeit", "Timer remaining"},
	"temp_unit_convert": {"Temperatureinheit", "Temperature unit"},
	"temper_alarm":      {"Sabotagealarm", "Tamper alarm"}, "alarm_switch": {"Alarm", "Alarm"},
	"alarm_volume": {"Alarmlautstärke", "Alarm volume"}, "alarm_time": {"Alarmdauer", "Alarm duration"},
	"muffling": {"Alarm stummschalten", "Mute alarm"}, "self_checking": {"Selbsttest", "Self-test"},
	"checking_result": {"Testergebnis", "Test result"}, "charge_state": {"Ladezustand", "Charging state"},
	"temp_set": {"Solltemperatur", "Target temperature"}, "temp_set_f": {"Solltemperatur (°F)", "Target temperature (°F)"},
	"temp_current_f": {"Temperatur (°F)", "Temperature (°F)"},
	"humidity":       {"Luftfeuchtigkeit", "Humidity"}, "temp": {"Temperatur", "Temperature"},
	"humidity_current": {"Luftfeuchtigkeit", "Humidity"}, "humidity_set": {"Ziel-Luftfeuchtigkeit", "Target humidity"},
	"temp_indoor": {"Raumtemperatur", "Room temperature"}, "humidity_indoor": {"Raumluftfeuchtigkeit", "Room humidity"},
	"switch_backlight": {"Hintergrundbeleuchtung", "Backlight"}, "backlight_switch": {"Hintergrundbeleuchtung", "Backlight"},
	"factory_reset": {"Werkseinstellungen", "Factory reset"}, "light": {"Licht", "Light"}, "control": {"Steuerung", "Control"},
	"anion": {"Ionisator", "Ionizer"},

	// dj light, dd strip
	"bright_value": {"Helligkeit", "Brightness"}, "bright_value_v2": {"Helligkeit", "Brightness"},
	"temp_value": {"Farbtemperatur", "Color temperature"}, "temp_value_v2": {"Farbtemperatur", "Color temperature"},
	"colour_data": {"Farbe", "Color"}, "colour_data_v2": {"Farbe", "Color"},
	"scene_data": {"Szene", "Scene"}, "scene_data_v2": {"Szene", "Scene"}, "music_data": {"Musik", "Music"},
	"control_data": {"Steuerdaten", "Control data"}, "rhythm_mode": {"Rhythmus", "Rhythm"},
	"sleep_mode": {"Einschlafmodus", "Sleep mode"}, "wakeup_mode": {"Aufwachmodus", "Wake-up mode"},
	"power_memory": {"Speicher beim Einschalten", "Power-on memory"}, "do_not_disturb": {"Nicht stören", "Do not disturb"},
	"cycle_timing": {"Zeitplan", "Schedule"}, "random_timing": {"Zufallszeit", "Random timer"},
	"switch_gradient": {"Sanftes Ein- und Ausschalten", "Gradual on/off"}, "remote_switch": {"Fernbedienung", "Remote control"},
	"flash_scene": {"Blitzszene", "Flash scene"},                                                           // uncertain (flash_scene_1..4)
	"light_pixel": {"Pixelanzahl", "Pixel count"}, "lightpixel_number_set": {"Pixelanzahl", "Pixel count"}, // uncertain
	"light_length": {"Streifenlänge", "Strip length"}, "led_type": {"LED-Typ", "LED type"}, // uncertain
	"dreamlightscene_mode": {"Dream-Szene", "Dream scene"}, // uncertain

	// kg, cz, pc switch, plug, power strip
	"test_bit":          {"Testwert", "Test bit"},                   // uncertain
	"power_consumption": {"Energieverbrauch", "Energy consumption"}, // uncertain
	"online_state":      {"Online-Status", "Online state"},          // uncertain

	// cl curtain
	"percent_control": {"Zielposition", "Target position"}, "percent_state": {"Position", "Position"},
	"position": {"Position", "Position"}, "control_back": {"Laufrichtung umkehren", "Reverse direction"},
	"control_back_mode": {"Laufrichtung", "Direction"},                                                      // uncertain
	"situation_set":     {"Endlagen", "End positions"}, "border": {"Endlagen-Einstellung", "Limit setting"}, // uncertain
	"time_total": {"Gesamtlaufzeit", "Total run time"}, "tr_timecon": {"Laufzeit", "Run time"}, // uncertain
	"motor_steering": {"Motorrichtung", "Motor direction"}, // uncertain

	// wk, wkf thermostat and radiator valve
	"upper_temp": {"Obere Temperaturgrenze", "Upper temperature limit"}, "lower_temp": {"Untere Temperaturgrenze", "Lower temperature limit"},
	"window_check": {"Fenstererkennung", "Open window detection"}, "window_state": {"Fensterzustand", "Window state"},
	"valve_state": {"Ventil", "Valve"}, "frost": {"Frostschutz", "Frost protection"}, "holiday_set": {"Urlaub", "Holiday"},
	"program": {"Zeitprogramm", "Program"}, "week_program": {"Wochenprogramm", "Weekly program"},
	"week_program_13": {"Wochenprogramm", "Weekly program"},                                                                                    // uncertain
	"temp_correction": {"Temperaturkorrektur", "Temperature offset"}, "temperature_calibration": {"Temperaturkorrektur", "Temperature offset"}, // uncertain
	"floor_temp": {"Bodentemperatur", "Floor temperature"}, "sensor_choose": {"Temperaturfühler", "Sensor selection"}, // uncertain
	"check_self": {"Selbsttest", "Self-test"}, "away_preset_temp": {"Abwesenheitstemperatur", "Away temperature"}, // uncertain
	"comfort_temp": {"Komforttemperatur", "Comfort temperature"}, "eco_temp": {"Eco-Temperatur", "Eco temperature"}, // uncertain

	// wsdcg temperature and humidity sensor
	"maxtemp_set": {"Maximaltemperatur", "Maximum temperature"}, "minitemp_set": {"Minimaltemperatur", "Minimum temperature"},
	"maxhum_set": {"Maximale Luftfeuchtigkeit", "Maximum humidity"}, "minihum_set": {"Minimale Luftfeuchtigkeit", "Minimum humidity"},
	"temp_alarm": {"Temperaturalarm", "Temperature alarm"}, "hum_alarm": {"Feuchtealarm", "Humidity alarm"},
	"temp_periodic_report": {"Temperatur-Meldeintervall", "Temperature report interval"},
	"hum_periodic_report":  {"Feuchte-Meldeintervall", "Humidity report interval"},
	"temp_sensitivity":     {"Temperatur-Empfindlichkeit", "Temperature sensitivity"},
	"hum_sensitivity":      {"Feuchte-Empfindlichkeit", "Humidity sensitivity"},

	// pir, hps, ldcg motion, presence and light sensors
	"pir_sensitivity": {"Bewegungsempfindlichkeit", "Motion sensitivity"}, "pir_delay": {"Nachlaufzeit", "Hold time"},
	"pir_time": {"Nachlaufzeit", "Hold time"}, "bright_state": {"Helligkeitsstufe", "Brightness level"},
	"near_detection": {"Mindestabstand", "Minimum distance"}, "far_detection": {"Maximalabstand", "Maximum distance"},
	"target_dis_closest": {"Entfernung zum Ziel", "Distance to target"}, "none_delay_time": {"Abwesenheitsverzögerung", "Absence delay"},
	"detection_distance_max": {"Maximale Reichweite", "Maximum range"}, "detection_distance_min": {"Minimale Reichweite", "Minimum range"}, // uncertain
	"illuminance_value": {"Beleuchtungsstärke", "Illuminance"}, "bright_sensitivity": {"Helligkeits-Empfindlichkeit", "Brightness sensitivity"}, // uncertain

	// ywbj smoke, sj water, rqbj gas, cobj CO
	"smoke_sensor_value": {"Rauchkonzentration", "Smoke concentration"},
	"gas_sensor_status":  {"Gas", "Gas"}, "gas_sensor_state": {"Gaszustand", "Gas state"}, "gas_sensor_value": {"Gaskonzentration", "Gas concentration"},
	"preheat": {"Aufwärmphase", "Preheating"}, "ch4_value": {"Methan", "Methane"}, // uncertain
	"co_status": {"CO", "CO"}, "co_value": {"CO-Konzentration", "CO concentration"},

	// pm2.5, kqzlbj air quality
	"pm25_value": {"Feinstaub PM2.5", "PM2.5"}, "pm25_state": {"Feinstaub-Stufe", "PM2.5 level"}, "pm25": {"Feinstaub PM2.5", "PM2.5"},
	"pm10": {"Feinstaub PM10", "PM10"}, "pm1": {"Feinstaub PM1", "PM1"}, "pm10_value": {"Feinstaub PM10", "PM10"}, // pm10_value uncertain
	"co2_value": {"CO₂", "CO2"}, "co2_state": {"CO₂-Stufe", "CO2 level"}, "co2": {"CO₂", "CO2"}, "eco2": {"eCO₂", "eCO2"},
	"voc_value": {"VOC", "VOC"}, "voc_state": {"VOC-Stufe", "VOC level"}, "voc": {"VOC", "VOC"}, "tvoc": {"TVOC", "TVOC"},
	"ch2o_value": {"Formaldehyd", "Formaldehyde"}, "ch2o_state": {"Formaldehyd-Stufe", "Formaldehyde level"},
	"air_quality_index": {"Luftqualitätsindex", "Air quality index"}, "air_quality": {"Luftqualität", "Air quality"},
	"maxco2_set": {"CO₂-Grenzwert", "CO2 limit"}, // uncertain

	// kj air purifier, fs fan, jsq humidifier, cs dehumidifier, kt air conditioner, qn heater
	"filter": {"Filter", "Filter"}, "fan_speed": {"Lüfterstufe", "Fan speed"}, "fan_speed_enum": {"Lüfterstufe", "Fan speed"},
	"fan_speed_percent": {"Lüftergeschwindigkeit", "Fan speed"}, "fan_direction": {"Lüfterrichtung", "Fan direction"},
	"switch_horizontal": {"Horizontal schwenken", "Swing horizontally"}, "switch_vertical": {"Vertikal schwenken", "Swing vertically"},
	"fan_beep": {"Tastenton", "Key beep"}, "windspeed": {"Lüfterstufe", "Fan speed"}, "wind_speed": {"Lüfterstufe", "Fan speed"},
	"swing_3d": {"3D-Schwenken", "3D swing"}, "heat": {"Zusatzheizung", "Auxiliary heating"}, // uncertain
	"sleep_mode_switch": {"Schlafmodus", "Sleep mode"}, // uncertain
	"switch_spray":      {"Sprühnebel", "Mist"}, "spray_mode": {"Sprühmodus", "Mist mode"}, "water_state": {"Wasserzustand", "Water state"},
	"dehumidify_set_value": {"Ziel-Luftfeuchtigkeit", "Target humidity"}, "dehumidify_set_enum": {"Ziel-Luftfeuchtigkeit", "Target humidity"},
	"defrost": {"Abtauen", "Defrost"}, "tank": {"Wassertank", "Water tank"}, // uncertain
	"humidity_value_set": {"Ziel-Luftfeuchtigkeit", "Target humidity"}, // uncertain

	// sd robot vacuum
	"switch_go": {"Reinigung", "Cleaning"}, "power_go": {"Reinigung starten", "Start cleaning"}, "pause": {"Pause", "Pause"},
	"switch_charge": {"Zur Ladestation", "Return to dock"}, "direction_control": {"Fahrtrichtung", "Drive direction"},
	"suction": {"Saugstufe", "Suction"}, "cistern": {"Wasserstufe", "Water level setting"}, "seek": {"Roboter suchen", "Find robot"},
	"clean_area": {"Gereinigte Fläche", "Cleaned area"}, "clean_time": {"Reinigungsdauer", "Cleaning time"},
	"edge_brush": {"Seitenbürste", "Side brush"}, "roll_brush": {"Hauptbürste", "Main brush"},
	"electricity_left": {"Akku", "Battery"}, "clean_record": {"Reinigungsprotokoll", "Cleaning record"}, // uncertain
	"path_data": {"Fahrweg", "Path data"}, "map_clean": {"Kartenreinigung", "Map cleaning"}, "carpet_clean_prefer": {"Teppichmodus", "Carpet mode"}, // uncertain
	"voice_data": {"Sprachpaket", "Voice data"}, "volume_set": {"Lautstärke", "Volume"}, // uncertain

	// ms lock (read-only states)
	"unlock_fingerprint": {"Entsperrt per Fingerabdruck", "Unlocked by fingerprint"}, "unlock_password": {"Entsperrt per Code", "Unlocked by passcode"},
	"unlock_card": {"Entsperrt per Karte", "Unlocked by card"}, "unlock_face": {"Entsperrt per Gesicht", "Unlocked by face"},
	"unlock_key": {"Entsperrt per Schlüssel", "Unlocked by key"}, "unlock_temporary": {"Entsperrt per Einmalcode", "Unlocked by temporary code"},
	"unlock_dynamic": {"Entsperrt per dynamischem Code", "Unlocked by dynamic code"}, "unlock_ble": {"Entsperrt per Bluetooth", "Unlocked by Bluetooth"},
	"unlock_app": {"Entsperrt per App", "Unlocked by app"}, "unlock_phone_remote": {"Fernentsperrung", "Remote unlock"},
	"alarm_lock": {"Schlossalarm", "Lock alarm"}, "closed_opened": {"Türzustand", "Door state"},
	"lock_motor_state": {"Riegelzustand", "Bolt state"}, "residual_electricity": {"Batterie", "Battery"},
	"doorbell": {"Türklingel", "Doorbell"}, "reverse_lock": {"Von innen verriegelt", "Locked from inside"},
	"hijack": {"Bedrohungsalarm", "Duress alarm"}, "open_inside": {"Von innen geöffnet", "Opened from inside"}, // last three uncertain

	// sp camera settings
	"basic_device_volume": {"Lautstärke", "Volume"}, "basic_indicator": {"Statusanzeige", "Status indicator"}, "basic_wdr": {"WDR", "WDR"},
	"ptz_control": {"Schwenken und Neigen", "Pan and tilt"}, "ptz_stop": {"Schwenken stoppen", "Stop pan and tilt"},
	"ptz_calibration": {"Schwenkbereich kalibrieren", "Calibrate pan and tilt"}, "motion_tracking": {"Bewegungsverfolgung", "Motion tracking"},
	"cruise_switch": {"Rundgang", "Cruise"}, "cruise_mode": {"Rundgangmodus", "Cruise mode"}, "cruise_time_mode": {"Rundgang-Zeitmodus", "Cruise time mode"},
	"cruise_time": {"Rundgang-Zeit", "Cruise time"}, "pir_switch": {"PIR-Sensor", "PIR sensor"},
	"wireless_batterylock": {"Akku-Sperre", "Battery lock"}, "wireless_lowpower": {"Energiesparschwelle", "Low-power threshold"},
	"wireless_electricity": {"Akkustand", "Battery level"}, "wireless_powermode": {"Stromversorgung", "Power supply"},
	"wireless_awake": {"Kamera wach halten", "Keep camera awake"}, "ipc_object_outline": {"Objektumrandung", "Object outline"},
	"floodlight_switch": {"Flutlicht", "Floodlight"}, "floodlight_lightness": {"Flutlicht-Helligkeit", "Floodlight brightness"},
	"zoom_control": {"Zoom", "Zoom"}, "zoom_stop": {"Zoom stoppen", "Stop zoom"}, "sd_umount": {"SD-Karte auswerfen", "Eject SD card"},
	"device_restart": {"Neustart", "Restart"}, "ipc_work_mode": {"Betriebsmodus", "Work mode"}, // last four uncertain

	// cwwsq pet feeder
	"manual_feed": {"Manuell füttern", "Manual feeding"}, "feed_state": {"Fütterungsstatus", "Feeding state"},
	"feed_report": {"Gefütterte Portionen", "Portions fed"}, "meal_plan": {"Fütterungsplan", "Meal plan"},
	"quick_feed": {"Schnellfütterung", "Quick feed"}, "voice_times": {"Sprachwiederholungen", "Voice repeats"},
	"food_weight": {"Futtermenge", "Food amount"}, "slow_feed": {"Langsame Fütterung", "Slow feed"}, "voice_switch": {"Tonansage", "Voice announcement"}, // last three uncertain
}

func init() {
	for k, p := range standardNames {
		if _, ok := nameDE[k]; !ok {
			nameDE[k] = p.de
		}
		if _, ok := nameEN[k]; !ok {
			nameEN[k] = p.en
		}
	}
}
