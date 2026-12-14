# HSP-Tuya

Tuya-Plugin für HomeSphere. Es bildet Tuya- und Smart-Life-Geräte über die **Tuya-Cloud-OpenAPI** (Tuya IoT Development
Platform) ab. Plugin-ID: `tuya`. Eine lokale Steuerung (LAN-Protokoll) gibt es in v0.1 nicht.

## Was es kann

Jede Funktion (Data Point, DP) eines Geräts wird abgebildet:

| DP-Codes | Funktion |
|---|---|
| `switch_led` mit `bright_value(_v2)`, `temp_value(_v2)`, `colour_data(_v2)`, `work_mode` | Licht (an/aus, Helligkeit 0–100 %, Farbtemperatur 2700–6500 K, Farbe) |
| `switch`, `switch_1` … `switch_n`, `switch_usb1` … | Schalter (bei Steckdosen mit Hint `outlet`) |
| `control`, `percent_control`, `percent_state` | Rollladen (auf, zu, stopp, Position) |
| `temp_set`, `mode`, `switch` (Kategorie `wk`/`wkf`) | Thermostat |
| `cur_power`, `cur_voltage`, `cur_current`, `add_ele` | Leistung, Spannung, Strom, Energie |
| `va_temperature`, `temp_current`, `va_humidity`, `humidity_value`, `battery_percentage`, `battery_state` | Temperatur, Feuchte, Batterie |
| `doorcontact_state`, `pir`, `presence_state`, `watersensor_state`, `smoke_sensor_status`, `smoke_sensor_state`, `co_state` | Tür-, Bewegungs-, Wasser-, Rauch-, CO-Melder |

Alle übrigen DPs werden generisch abgebildet: schreibbar Boolean als Schalter, Integer als Zahl (min/max/step/Einheit), Enum als
Auswahl; nur lesbar als Binärsensor, Sensor oder Text-Sensor. Json-, Raw- und unbekannte DPs erscheinen als
**Diagnose-Funktion** mit dem Rohwert (der Kern legt sie deaktiviert an). Ganzzahlen werden mit `scale` umgerechnet.
Zusätzlich werden gepackte Werte einzeln gemeldet (die Diagnose-Funktion bleibt): `phase_a`/`phase_b`/`phase_c` (Raw, Base64 mit
8 Byte: Spannung 2 Byte in 0,1 V, Strom 3 Byte in mA, Leistung 3 Byte in W, Annahme nach Tuyas Standard für Energiemessgeräte) ergeben
`<code>_voltage` (V), `<code>_current` (A) und `<code>_power` (W); jedes benannte Bit eines Bitmap-DPs (z. B. `fault`) ergibt einen
Binärsensor `<code>_<label>`, der bei gesetztem Bit „Problem“ meldet. Ein abgeleiteter Schlüssel, der schon vergeben ist, entfällt.
Die Namen der Funktionen folgen der Systemsprache von HomeSphere (Deutsch oder Englisch, Standard Deutsch), z. B. `pump_reset` →
„Pumpe zurücksetzen“. Die Tabelle (`names.go`, `names_std.go`) deckt Tuyas Standard-Befehlssätze der gängigen Kategorien ab (Licht,
Streifen, Schalter, Steckdose, Rollo, Thermostat, Klima-, Luft- und Wassersensoren, Melder, Luftreiniger, Ventilator,
Luftbefeuchter, Entfeuchter, Saugroboter, Heizung, Schloss, Kamera, Futterautomat, Trinkbrunnen), damit Geräte schon bei der
Einrichtung sinnvolle Namen haben. Nummerierte Varianten bekommen bei jedem bekannten Code eine Nummer („Schalter 2“, „USB 1“,
„Helligkeit 2“). Unbekannte DP-Codes behalten den lesbaren Namen aus dem Code („child_lock_2“ → „Child lock 2“).

Auch die Optionen von Auswahl-Funktionen und Thermostat-Modi werden übersetzt (`names_enum.go`, z. B. `relay_status`:
`power_on`/`power_off`/`last` → „An“/„Aus“/„Letzter Zustand“). Die Attribute der Funktion behalten die Rohwerte in `options`
bzw. `modes` (für Befehle) und tragen die Bezeichnungen zusätzlich in `value_labels` (auch bei lesbaren Enum-Sensoren) bzw. `mode_labels` (Wert → Bezeichnung);
unbekannte Werte erscheinen nur mit ihrem Rohwert. Gerätenamen kommen aus der Tuya-App und bleiben unverändert.

Ist ein Gerät offline oder der Abruf schlägt fehl, sind seine Funktionen „nicht verfügbar“.

## Installation

In HomeSphere unter **Verwaltung → Erweiterungen → Plugins → Von GitHub installieren** die Repo-URL
`https://github.com/Code-Sphere-Development/HSP-Tuya` eintragen. HomeSphere lädt das Paket des neuesten Releases für die
eigene Plattform (linux/amd64, linux/arm64 oder darwin/arm64 für die Entwicklung auf dem Mac), installiert es deaktiviert und sucht danach alle 6 Stunden nach neuen
Releases; aktualisiert wird auf Klick. Die Pakete sind nicht signiert: nur aus diesem Repo installieren.

Von Hand: das passende Archiv `tuya-<version>-linux-<arch>.tar.gz` aus den Releases in ein eigenes Verzeichnis `tuya/`
entpacken und dem Kern mit `--plugin-dir` geben (siehe Betriebsdoku von HomeSphere).

## Einrichtung

1. Auf [iot.tuya.com](https://iot.tuya.com) ein **Cloud-Projekt** anlegen (Rechenzentrum passend zur Region des App-Kontos wählen)
   und die API-Dienste „Authorization Token Management“, „Device Status Notification“ und „IoT Core“ bzw. „Smart Home Basic Service“
   abonnieren.
2. Unter *Devices → Link App Account* das **Smart-Life-/Tuya-Konto** per QR-Code aus der App verknüpfen; die Geräte erscheinen
   im Projekt.
3. *Access ID* und *Access Secret* des Projekts kopieren.
4. In der Verwaltung unter Plugins → Tuya konfigurieren:
   - `region`: `cn`, `us`, `us-east`, `eu` (Standard), `eu-west`, `in` oder `sg` – das Rechenzentrum des Projekts,
   - `access_id` und `access_secret` (das Secret versiegelt der Kern; es wird nie geloggt),
   - `poll_seconds`: Abfrageintervall, 10–600, Standard 30.

Die Plugin-Aktionen (nur Administratoren) sind `status` (verbunden, Anzahl Geräte, letzter Fehler im Klartext, letzte
erfolgreiche Abfrage) und `refresh` (sofort neu abfragen). Der Status wird in Blöcken zu 20 Geräten abgefragt, die
Geräteliste alle 10 Minuten.

**Wichtig: Das Cloud-Abo des kostenlosen Testkontingents läuft ab und muss etwa alle 6 Monate im Tuya-Konto verlängert
werden.** Danach melden die Abfragen die Fehlercodes 28841001–28841004 („Cloud-Abo fehlt/abgelaufen“); das Plugin zeigt das im
Status an und versucht es beim nächsten Intervall erneut. Weitere Klartext-Fehler: 1004 (Signatur), 1005 (Client-ID), 1106
(Gerät/Konto nicht verknüpft), 1114 (IP nicht freigegeben), 1199/1110 (zu viele Anfragen: eine Runde Pause).

## Kamera

Tuya-Kameras (Kategorie `sp`, z. B. LSC Smart Connect) erhalten die Funktion „Kamera“; HomeSphere zeigt damit das Live-Bild.
Das Plugin fordert dafür bei Tuya eine zeitlich begrenzte Stream-URL an (`POST /v1.0/devices/{id}/stream/actions/allocate`,
zuerst RTSP, bei Fehler HLS) und reicht sie an den Kern weiter. Die URL wird nie geloggt.

- **Voraussetzung:** Im Cloud-Projekt muss der Dienst „IoT Video Live Stream“ abonniert sein (Cloud > Cloud Services). Ohne
  Abo meldet das Plugin „not_subscribed“ mit einem Klartext-Hinweis. Wie die übrigen Dienste kann auch dieses Abo ablaufen.
- **Grenzen:** Der Stream läuft über die Tuya-Cloud, nicht lokal: spürbare Latenz (bei HLS mehrere Sekunden), ohne Internet
  kein Bild. Die URL ist nur kurz gültig; das Plugin meldet sie nach 5 Minuten als abgelaufen, der Kern holt dann bei Bedarf
  eine neue. Der Kern nimmt für RTSP nur `rtsp://` an, bei `rtsps://` bleibt nur HLS (nur `https://`).
- **Nicht unterstützt:** Kameras, die nur per P2P arbeiten (z. B. Petlibro), liefern über diese API keine URL.
- Der genaue Aufbau von Anfrage und Antwort ist nur teilweise aus Tuyas Dokumentation belegt (Pfad ja, Antwortfeld `url` und
  Fehlercodes angenommen); Anpassung in `allocateStream` (`api.go`).

## Grenzen (v0.1)

- Nur Cloud, kein LAN-Protokoll; ohne Internet keine Werte und keine Steuerung.
- Keine Szenen/Automationen der Tuya-App; Kameras nur als Live-Bild (siehe „Kamera“).
- Die Abbildung folgt den Standard-DP-Codes; Geräte mit herstellerspezifischen Codes erscheinen über die generische Abbildung.
- Die Position von Rollläden wird unverändert übernommen (0–100); bei Geräten mit umgekehrter Richtung ist sie gespiegelt.
- Der `local_key` der Geräte wird nie gespeichert, geloggt oder gemeldet.

## Entwicklung

Das Plugin nutzt das Go-SDK `github.com/Code-Sphere-Development/HomeSphere/sdk/go`. `go.mod` pinnt eine feste Version; zum
Entwickeln gegen den lokalen Kern-Checkout wird dessen SDK über ein (gitignoriertes) `go.work` eingebunden:

```
go 1.27

use .

replace github.com/Code-Sphere-Development/HomeSphere/sdk/go => <Pfad zum HomeSphere-Checkout>/sdk/go
```

(`replace` statt `use`: Mit `use` löst Go die in `go.mod` gepinnte SDK-Version trotzdem über den privaten Modulpfad auf und
scheitert ohne Zugriff darauf.)

Die Tests sprechen nie die echte Cloud an: ein `httptest`-Server bildet die API nach (`helpers_test.go`) und prüft dabei die
Signatur jeder Anfrage.

Aufbau: `sign.go` (Signatur), `client.go` (Token, Aufrufe, Fehlercodes), `api.go` (Endpunkte, ID-Prüfung), `dp.go`
(Spezifikationen, Skalierung), `mapping.go` (Funktionen), `commands.go` (Befehle auf DP-Befehle), `bridge.go` (Geräte und
Zustände melden), `poll.go` (Abfrageschleife), `main.go` (Handler), `actions.go`, `config.go`.

## Release erstellen

1. Version in `plugin/plugin.yaml` erhöhen (SemVer), committen und pushen.
2. Tag `v<version>` setzen und pushen: `git tag v0.1.1 && git push origin v0.1.1`.
3. Der Workflow `.github/workflows/release.yml` testet, baut die Pakete für linux/amd64 und linux/arm64 und hängt sie an
   das Release. Er braucht das Repo-Secret `HOMESPHERE_READ_TOKEN`: ein Fine-grained Token mit `Contents: read` nur auf
   `Code-Sphere-Development/HomeSphere` (für das SDK).

## Make-Targets

- `make build` baut `plugin/plugin-tuya` (statisch, `CGO_ENABLED=0`).
- `make test` führt `go test ./...` aus.
- `make check` baut und prüft das Paket per `$(SMARTHOME) market pack`.
- `make package` erzeugt `dist/tuya-<version>-<os>-<arch>.tar.gz` je Eintrag in `PLATFORMS`.
