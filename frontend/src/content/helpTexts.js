export const helpTexts = {

  '/dashboard': `
## Dashboard

Die NOC-Übersicht zeigt auf einen Blick den aktuellen Alarmzustand.

### Bereiche
- **Aktive Wartungsfenster**: Gelbes Banner, wenn gerade ein Wartungsfenster aktiv ist. Alarme der betroffenen Quelle/Stichwort-Kombination werden in dieser Zeit unterdrückt.
- **Heartbeat-Status**: Kacheln für jeden konfigurierten Monitor — grün (OK), rot (Ausfall), grau (noch nie ein Ping).
- **Offene Alarme**: Events der letzten 24 Stunden, für die noch keine Quittierung eingegangen ist. Diese sollten bearbeitet werden.
- **Letzte 20 Ereignisse**: Vollständige Timeline mit Status und Quittierungshinweis.

### Aktualisierung
Das Dashboard aktualisiert sich nicht automatisch — Schaltfläche **Aktualisieren** oben rechts oder Seite neu laden. Für automatisches Polling kann der Browser-Refresh-Intervall genutzt werden.
`,

  '/': `
## Regeln

Das Regelwerk entscheidet, wer bei welchem Event alarmiert wird. Jede Regel ist eine "Wenn-Dann"-Bedingung.

### Felder
- **Quelle / Stichwort**: muss exakt zum eingehenden Event passen (\`source\`/\`keyword\` aus \`POST /api/events\`)
- **Zeitfenster**: Start-/End-Stunde (0–23), leer = kein Limit. Fenster über Mitternacht nicht möglich — zwei Regeln anlegen (z.B. 17–24 und 0–6)
- **Nur werktags**: schränkt auf Mo–Fr ein
- **Zielgruppe**: Standardgruppe, die alarmiert wird
- **Kanäle**: \`voice\`, \`sms\`, \`email\`, \`teams\` — nur konfigurierte Kanäle wirken
- **Priorität**: bei mehreren passenden Regeln gewinnt der niedrigste Wert
- **Quittierung erwarten**: markiert, dass Empfänger antworten sollen

### Zeitgesteuerter Gruppenplan
Ermöglicht unterschiedliche Zielgruppen je nach Wochentag/Uhrzeit (z.B. Tagschicht Mo–Fr 6–18 Uhr, Bereitschaft sonst). Fallback ist immer die Standardzielgruppe.

### Eskalation
Wenn ein Sprachanruf nicht angenommen wird, können Eskalationskanäle (z.B. SMS an alle) nach einer Wartezeit ausgelöst werden.

### Wiederhol-Benachrichtigung
Wenn **Quittierung erwarten** aktiv ist, kann ein Wiederholintervall (Sekunden) konfiguriert werden. Der Alarm wird erneut ausgelöst, bis jemand quittiert oder die maximale Anzahl erreicht ist.

### Wirksamkeit
Änderungen werden vom laufenden Service alle **60 Sekunden** automatisch neu geladen.
`,

  '/groups': `
## Gruppen & Empfänger

Verwalte Zielgruppen und die Personen darin.

### Gruppen
Eine Gruppe ist ein Name + Beschreibung. Mitglieder werden separat zugeordnet; jedes Mitglied hat eine **Rolle in der Gruppe**:

| Rolle in der Gruppe | Darf |
|---|---|
| **Benutzer** | wird alarmiert; kann sich über **Mein Bereich** selbst aktiv/inaktiv setzen (wenn die Gruppe Selbstverwaltung erlaubt) |
| **Admin** | zusätzlich diese Gruppe bearbeiten und ihre Mitglieder und Rollen verwalten — nur diese Gruppe |

Dieselbe Person kann in Gruppe 1 *Admin* und in Gruppe 2 nur *Benutzer* sein. Die Spalte **Meine Rolle** zeigt Ihre Rolle je Gruppe. Gruppen anlegen und löschen sowie alle Gruppen verwalten dürfen nur Administratoren und die Rolle *Konfiguration*. Die Rolle in der Gruppe gilt über den **Empfänger**, der mit Ihrem Benutzerkonto verknüpft ist.

**Selbstverwaltung**: Wenn eine Gruppe als "Selbstverwaltung erlaubt" markiert ist, können Mitglieder sich über **Mein Bereich** selbst als aktiv/inaktiv setzen (z.B. für Bereitschaft).

### Empfänger
Jede Person kann Rufnummer (\`voice\`), Mobilnummer (\`sms\`) und E-Mail (\`email\`) haben — nur die für die geplanten Kanäle nötigen Felder befüllen. **Inaktive** Empfänger werden bei Alarmierung übersprungen. Die Spalte **Benutzer** zeigt das verknüpfte Anmeldekonto (AD oder lokal).

### Aus Benutzern übernehmen
Statt Empfänger von Hand anzulegen, können angemeldete Benutzer direkt übernommen werden (Schaltfläche **Aus Benutzern übernehmen** im Reiter Empfänger):

1. Benutzer auswählen (Suche, „alle sichtbaren“). Name, E-Mail, Voice und Mobile werden aus dem Profil (bei AD-Konten aus dem Verzeichnis: Vorname, Nachname, Telefon, Mobil) vorbelegt und können noch geändert werden. Rot markierte Felder fehlen.
2. Optional gleich **Gruppen** ankreuzen und je Gruppe die Rolle (*Benutzer* oder *Admin*) wählen.
3. **Übernehmen**: Es wird ein Empfänger angelegt und mit dem Benutzer verknüpft (Voraussetzung für *Mein Bereich*). Gibt es schon einen Empfänger mit gleicher E-Mail oder Mobilnummer, wird verknüpft statt doppelt angelegt. Die Ergebnisliste nennt je Benutzer, was passiert ist.

Die Rufnummern kommen aus dem AD, soweit dort gepflegt. Für SMS und Anruf müssen sie im internationalen Format vorliegen (+49 …).

### Datenschutz
Rufnummern und Namen sind personenbezogene Daten — Empfänger sind nur für Administratoren, die Rolle *Konfiguration*, *Betrieb* und Gruppen-Admins sichtbar.
`,

  '/events': `
## Event-Log

Vollständiger Verlauf aller eingegangenen Events — unabhängig davon, ob eine Regel gegriffen hat.

### Status
| Status | Bedeutung |
|---|---|
| \`DISPATCHED\` | Regel gefunden, Kanäle wurden angestoßen |
| \`NO_MATCH\` | Keine passende Regel gefunden |
| \`MAINTENANCE\` | Alarm wurde durch aktives Wartungsfenster unterdrückt |
| \`ERROR\` | Interner Fehler beim Verarbeiten |

### Quittierungen
Das Häkchen in der Spalte **Quittiert** zeigt, ob mindestens eine Quittierung eingegangen ist. Quittierungen laufen kanalunabhängig über \`POST /api/acknowledgements\`.
`,

  '/announcements': `
## Ansagen

Verwaltung der Sound-Dateien für den \`voice\`-Kanal.

### Statische Ansage
Hochgeladene \`.wav\`-Dateien (8 kHz Mono empfohlen) landen direkt im Asterisk-Sound-Verzeichnis.

### TTS (Text-to-Speech)
Ist TTS serverseitig aktiviert (\`TTS_ENABLED=true\`), wird der Alarmtext per \`espeak-ng\` gesprochen — komplett offline, keine Cloud-API.
`,

  '/users': `
## Benutzerverwaltung

Nur für Admins. Zwei Rollen:

| Rolle | Rechte |
|---|---|
| **admin** | Alles — Regeln, Gruppen, Empfänger, Kanäle, Benutzer, API-Keys verwalten |
| **viewer** | Nur Event-Log ansehen |

### Empfänger-Verknüpfung
Jeder Benutzer kann mit einem Empfänger verknüpft werden. Das ist die Voraussetzung für die Selbstverwaltungs-Funktion ("Mein Bereich") — nur verknüpfte Benutzer können ihre Bereitschaft selbst setzen.

Der erste Admin-Account wird beim ersten Start automatisch aus \`ALARM_ADMIN_USERNAME\`/\`ALARM_ADMIN_PASSWORD\` angelegt.
`,

  '/channels': `
## Kanäle

Konfiguration der Benachrichtigungskanäle. Nicht aktivierte Kanäle werden beim Dispatch ignoriert (Warnung im Log).

### Verfügbare Kanäle
| Kanal | Protokoll | Pflichtfelder |
|---|---|---|
| **voice** | Asterisk AMI | Host, Port, AMI-User, Passwort |
| **sms** / **voice-smseagle** | SMSEagle HTTP | Base-URL + Login/Passwort **oder** API-Key |
| **email** | SMTP | Host, Port, Absender |
| **teams** | Incoming Webhook | Webhook-URL |
| **ldap** | LDAP/AD | Host, Bind-DN, Passwort, User-Base, Filter |

### Sensible Felder
Passwörter und Webhook-URLs werden **nie** im Klartext zurückgegeben — das API liefert \`***\`. Leer lassen beim Speichern erhält den bestehenden Wert.

### LDAP
Wenn LDAP konfiguriert und aktiviert ist, wird bei der Anmeldung zuerst der lokale Benutzer geprüft. Schlägt das fehl, erfolgt ein Fallback auf LDAP/AD. Lokale Admins können sich immer anmelden.
`,

  '/apikeys': `
## API Keys

Maschinenkonten für die Webhook-Ingestion und andere automatisierte Integrationen.

### Wichtig
Der Klartext-Key wird **einmalig** bei der Erstellung angezeigt und danach nie wieder abgerufen — sofort in der Zielanwendung hinterlegen.

### Verwendung
\`\`\`
POST /api/events
X-API-Key: <key>
\`\`\`
oder als Query-Parameter:
\`\`\`
POST /api/events?api_key=<key>
\`\`\`

Deaktivierte Keys werden sofort abgewiesen. Löschen ist unwiderruflich — ggf. neuen Key erstellen und zuerst in den Clients hinterlegen.
`,

  '/maintenance': `
## Wartungsfenster

Unterdrückt Alarme für definierte Zeiträume, z.B. während geplanter Wartungsarbeiten.

### Wirkungsweise
Trifft ein Event in ein aktives Wartungsfenster (und passen Quelle/Stichwort), wird es **nicht** weitergeleitet. Im Event-Log erscheint der Status \`MAINTENANCE\`.

### Filterung
- **Quelle leer**: gilt für alle Quellen
- **Stichwort leer**: gilt für alle Stichworte
- Beide leer: alle Events dieser Zeit werden unterdrückt

### Tipp
Wartungsfenster können auch vorausplanend angelegt werden (z.B. für kommende Nacht) und laufen automatisch ab — kein manuelles Eingreifen nötig.
`,

  '/heartbeats': `
## Heartbeat-Überwachung

Überwacht externe Systeme, die regelmäßig ein Lebenszeichen senden müssen ("Dead Man's Switch").

### Funktionsweise
1. Externes System sendet \`POST /api/heartbeat/{name}\` mit gültigem API-Key
2. Bleibt der nächste Ping nach **Interval + Toleranz** aus, erzeugt Alarm-Core ein Event mit der konfigurierten Quelle und dem Stichwort
3. Dieses Event durchläuft das normale Regelwerk → passende Regel muss existieren!

### Ping-Endpunkt
\`\`\`
POST /api/heartbeat/{name}
X-API-Key: <key>
→ 204 No Content  (OK)
→ 404 Not Found   (Monitor unbekannt oder inaktiv)
\`\`\`

### Status
| Status | Bedeutung |
|---|---|
| **ok** | Letzter Ping innerhalb Interval + Toleranz |
| **dead** | Kein Ping — Alarm bereits ausgelöst |
| **unknown** | Noch kein einziger Ping eingegangen |
| **disabled** | Monitor ist deaktiviert |

### Alarmspam-Schutz
Nach einem Alarm wird frühestens nach **1 Stunde** erneut alarmiert — selbst wenn die Prüfung jede Minute läuft.
`,

  '/templates': `
## Nachrichten-Templates

Kanalspezifische Formatierung der Alarmnachrichten. Ohne Template wird der Rohtext des Events gesendet.

### Platzhalter
| Platzhalter | Bedeutung |
|---|---|
| \`{text}\` | Originaltext des Events |
| \`{source}\` | Quelle (z.B. \`WEBHOOK\`) |
| \`{keyword}\` | Stichwort (z.B. \`F2\`) |
| \`{time}\` | Empfangszeitpunkt (TT.MM.JJJJ HH:MM:SS) |
| \`{group}\` | Name der alarmieren Gruppe |

### Beispiel
**SMS-Template:**
\`\`\`
ALARM [{keyword}] von {source} um {time}: {text} → Gruppe {group}
\`\`\`

**Ergebnis:**
\`\`\`
ALARM [F2] von WEBHOOK um 17.06.2026 14:23:11: Überdruck Tank 3 → Gruppe Bereitschaft
\`\`\`

### Gültige Kanalnamen
\`voice\`, \`voice-smseagle\`, \`sms\`, \`email\`, \`teams\`
`,

  '/stats': `
## Statistiken

Aggregierte Auswertung der letzten **30 Tage**. Nur für Admins.

### Kennzahlen
- **Alarme gesamt**: alle Events mit Status \`DISPATCHED\` oder \`MAINTENANCE\` (kein \`NO_MATCH\`)
- **Quittiert**: Events mit mindestens einer Quittierung
- **Quittierungsrate**: Anteil quittierter Alarme in Prozent

### Diagramme
- **Events pro Tag**: Balkendiagramm — Maus über Balken für genaues Datum/Anzahl
- **Top Stichworte / Quellen**: Häufigkeitsliste mit relativen Balken
- **Kanalnutzung**: welche Kanäle wie oft genutzt wurden

### Nutzung
Statistiken werden bei jedem Aufruf frisch aus der Datenbank berechnet — kein Cache.
`,

  '/escalation-policies': `
## Eskalationspolitiken

Definiert, welche Gruppen **automatisch nachbenachrichtigt** werden, wenn ein Alarm innerhalb einer konfigurierten Zeit nicht quittiert wurde.

### Funktionsweise
1. Eine Regel löst einen Alarm aus und benachrichtigt die Primärgruppe.
2. Bleibt die Quittierung aus, startet die Eskalationspolitik im Hintergrund.
3. Jeder Schritt gibt an: **nach wie vielen Sekunden** (absolut ab Event-Eingang) welche **Gruppe** alarmiert wird.
4. Sobald jemand quittiert, werden alle ausstehenden Schritte abgebrochen.

### Schritte konfigurieren
- **Gruppe**: Die Gruppe, die bei diesem Schritt benachrichtigt wird.
- **Nach (Minuten)**: Absoluter Zeitversatz ab Event-Eingang — nicht relativ zum vorherigen Schritt.
- **Kanäle (optional)**: Überschreibt die Kanäle der auslösenden Regel. Leer lassen = Kanäle aus Regel verwenden.

### Zuweisung
Eine Eskalationspolitik wird **pro Regel** zugewiesen (im Formular der Regel ganz unten). Eine Regel ohne zugewiesene Politik eskaliert nicht automatisch.

### Hinweis
Webhook-Kanäle müssen nach dem Anlegen eines neuen Webhook-Ziels durch einen Backend-Neustart registriert werden, bevor sie hier als Kanal nutzbar sind.
`,

  '/webhook-targets': `
## Webhook-Ziele

Outbound-Webhooks ermöglichen die Integration mit externen Systemen wie **Slack**, **Microsoft Teams** (alternativ zum eingebauten Teams-Kanal), **ServiceNow**, **PagerDuty** oder beliebigen REST-APIs.

### Konfiguration
- **Name**: Kanalname — erscheint in Regel- und Eskalations-Konfiguration (z.B. \`slack\`). Nur Kleinbuchstaben, Zahlen, \`_\`, \`-\`.
- **Anzeigename**: Lesbarer Name für die Oberfläche.
- **URL**: Ziel-URL des Webhooks.
- **HTTP-Methode**: Meist \`POST\`. Manche APIs erwarten \`PUT\`.
- **Body-Template**: JSON-Vorlage mit \`{message}\` als Platzhalter für den Alarmtext. Leer = Standard-JSON mit allen Feldern.
- **Zusatz-Header**: z.B. \`{"Authorization": "Bearer token"}\` für gesicherte Endpoints.

### Platzhalter im Body-Template
\`{message}\`, \`{keyword}\`, \`{source}\`, \`{group}\`, \`{time}\`

### Wichtig: Backend-Neustart
Webhook-Ziele werden **einmalig beim Start** des Backends geladen. Nach dem Anlegen oder Ändern eines Ziels ist ein **Neustart des alarm-core** notwendig, damit der neue Kanal aktiv wird.
`,
  '/users': `
## Benutzer

Hier verwalten Administratoren alle Konten des Alarmservers. Die Seite hat drei Reiter: **Benutzer**, **AD / LDAP** und **Audit**.

### Rollen (kombinierbar)
| Rolle | Darf |
|---|---|
| **Administrator** | Alles: Benutzer, AD/LDAP, Zertifikat, Kanäle, API-Schlüssel, Logs |
| **Konfiguration** | Regeln, Gruppen, Empfänger, Vorlagen, Eskalation, Webhook-Ziele, Ansagen ändern |
| **Betrieb** | Wartungsfenster und Heartbeats pflegen, Alarme quittieren |
| **Betrachter** | Dashboard, Event-Log, Statistik, Wartung und Heartbeats lesen; eigenen Einsatz verwalten |

Rollen lassen sich kombinieren (z. B. Konfiguration + Betrieb). Ein Konto **ohne Rolle** kann sich anmelden, sieht aber nur einen Hinweis zur Freischaltung.

### Aktionen
- **+ Benutzer**: lokales Konto mit Passwort (mindestens 10 Zeichen) und Rollen anlegen.
- **Rollen**: Rollen ändern. Die Sitzungen des Benutzers werden beendet, er meldet sich neu an.
- **Passwort**: nur für lokale Konten. Beendet ebenfalls alle Sitzungen. AD-Passwörter werden im Active Directory geändert.
- **Abmelden**: beendet alle Sitzungen des Benutzers sofort.
- **aktiv / gesperrt**: gesperrte Konten können sich nicht anmelden; bestehende Sitzungen enden sofort.
- **Teilnehmer**: verknüpft das Konto mit einem Empfänger, damit „Mein Bereich“ funktioniert.

### Schutz
Der **letzte aktive Administrator** kann nicht gesperrt, gelöscht oder herabgestuft werden; das eigene Konto kann nicht gesperrt oder gelöscht werden.
Nach 8 Fehlversuchen wird die Adresse für 5 Minuten gesperrt.
`,

  '/users#ldap': `
## AD / LDAP

Anmeldung mit dem Windows-Konto. Lokale Konten funktionieren unabhängig davon weiter und werden **nie** an das AD weitergereicht.

### Einrichten
1. **Server**: \`ldaps://dc1.example.com:636 ldaps://dc2.example.com:636\` (mehrere = Ausfallsicherung).
2. **Base-DN** und **Domain** (UPN-Suffix, z. B. \`example.com\`). Die Anmeldung erfolgt ohne Service-Konto als \`benutzer@domain\`.
3. Unter *Erweitert* das **CA-Zertifikat** der internen CA einfügen (Root- und Zwischenzertifikat der internen CA).
4. **Verbindungstest** mit einem echten Benutzer ausführen: Die Schritte zeigen Bind, Suche und die Gruppen des Benutzers.
5. Einschalten und speichern. Änderungen gelten sofort.

### Rollen aus Gruppen
Pro Rolle eine AD-Gruppe (DN) eintragen — die DNs liefert der Verbindungstest unter „Gruppen des Benutzers“. Sobald eine Gruppe zugeordnet ist, bestimmt das AD die Rollen bei **jeder** Anmeldung. Ohne Zuordnung bleiben von Hand vergebene Rollen erhalten.

### Benutzer ohne passende Gruppe
Standardrollen ankreuzen — oder nichts: Dann wird das Konto angelegt, hat aber **keine Rechte**, bis ein Administrator eine Rolle vergibt. „Administrator“ ist als Standardrolle nicht möglich.
`,

  '/users#audit': `
## Audit

Protokoll aller Anmeldungen und Benutzeränderungen: Anmeldung, Fehlversuche und Sperren, Passwortwechsel, Anlegen/Löschen/Sperren, Rollenänderungen, beendete Sitzungen und Änderungen an den AD-Einstellungen — jeweils mit Zeit, Akteur, Ziel und Adresse.

Mit der Suche lässt sich nach Benutzer, Ziel oder Detail filtern; das Auswahlfeld begrenzt auf eine Aktion. Der Eintrag **Anmeldung fehlgeschlagen** mit vielen Wiederholungen von derselben Adresse deutet auf Rate-Versuche hin.
`,

  '/panel': `
## Alarmbedienfeld

Hier lösen Sie Alarme **per Knopfdruck** aus — zum Beispiel einen Brandalarm oder einen Gasalarm für eine bestimmte Gruppe.

### Wer sieht welche Buttons?
- **Administratoren** sehen alle Alarme und dürfen alle auslösen.
- **Alle anderen** sehen die Alarme der Gruppen, in denen sie Mitglied sind (in jeder Rolle). Dafür muss Ihr Benutzerkonto mit einem Empfänger verknüpft sein (*Gruppen & Empfänger → Aus Benutzern übernehmen*).

### Auslösen
1. Button anklicken.
2. In der **Sicherheitsabfrage** den Alarm bestätigen; optional einen **Zusatztext** (Ort, Lage …) mitgeben.
3. **Alarm auslösen** — die Gruppe wird sofort über die in der Regel festgelegten Kanäle benachrichtigt. Das lässt sich nicht zurücknehmen.

Unter den Buttons steht, welche Alarme zuletzt manuell ausgelöst wurden, mit Status (*versendet*, *Fehler*, *keine Regel*) und ob jemand **quittiert** hat. Ausführliche Details im **Event-Log**.

### Hinweise
- Ein Button mit **⚠ keine aktive Regel** ist gesperrt, weil der Alarm niemanden erreichen würde. Ein Administrator legt die Regel an oder aktiviert sie (*Alarme*).
- Ein mehrfacher Klick innerhalb weniger Sekunden löst nicht doppelt aus.
- Läuft für die Alarmquelle ein **Wartungsfenster**, wird der Alarm unterdrückt und im Event-Log entsprechend vermerkt.
- Jede Auslösung steht mit Benutzer, Zeit und Adresse im **Audit** und im Event-Log.
`,

  '/alarms': `
## Alarme verwalten

Die Buttons des Alarmbedienfelds. Jeder Alarm hat einen Namen, eine Farbe, einen Standardtext und eine **Alarmgruppe**.

- **Alarmgruppe**: Mitglieder dieser Gruppe (und Administratoren) dürfen den Button auslösen.
- **Regel**: Wer wann wie alarmiert wird (Gruppe, Kanäle, Quittierung, Wiederholung, Eskalation), steht in der Regel mit Quelle \`MANUAL\` und demselben **Stichwort**. Fehlt sie oder ist sie aus, ist der Button gesperrt („fehlt ⚠“).
- **Edit** ändert Name, Text, Farbe, Gruppe und Sicherheitsabfrage; das Stichwort bleibt fest.
- **Del** löscht den Button; auf Wunsch auch seine MANUAL-Regel.

Neue Alarme legt der **Assistent** an (Schaltfläche *+ Neuer Alarm*).
`,

  '/alarms/new': `
## Neuer Alarm — Assistent

In fünf Schritten entsteht ein vollständiger Alarm; Button, Gruppe (falls neu) und Regel werden zusammen angelegt und sind sofort aktiv.

1. **Was**: Name, Stichwort (wird vorgeschlagen), Farbe, Alarmtext, Sicherheitsabfrage.
2. **Wer**: Alarmgruppe — vorhandene oder neue — und die Kanäle (z. B. \`sms\`, \`voice\`, \`email\`).
3. **Wie**: Quittierung erwarten, Wiederholung bis zur Quittierung, Eskalation (Richtlinie oder zusätzliche Kanäle nach Wartezeit), Priorität.
4. **Auslöser**: *Button im Bedienfeld* und/oder *automatisch per API/Webhook*. Beim Webhook zeigt der Assistent am Ende den fertigen Aufruf.
5. **Prüfen**: Zusammenfassung und Anlegen.

### Gut zu wissen
- Eine **neue Gruppe** hat zunächst keine Mitglieder — danach unter *Gruppen & Empfänger* Mitglieder aufnehmen, sonst erreicht der Alarm niemanden.
- Der Alarm ist **sofort scharf**: Beim Auslösen gehen echte Benachrichtigungen raus. Zum Ausprobieren eine Testgruppe verwenden.
- Wiederholung und Eskalation setzen **Quittierung erwarten** voraus.
- Das **Stichwort** muss eindeutig sein (Groß-/Kleinschreibung egal).
`,

  '/me': `
## Mein Bereich

Alles, was nur Sie selbst betrifft — an einer Stelle.

### Meine Gruppen
Zeigt alle Gruppen, in denen Sie Mitglied sind, mit **Ihrer Rolle in der Gruppe**: *Benutzer* (Sie werden alarmiert) oder *Gruppen-Admin* (Sie dürfen diese Gruppe und ihre Mitglieder verwalten — Link **verwalten →**).

**Abwesenheit einschalten** setzt Sie in *allen* Gruppen mit Selbstverwaltung auf inaktiv — dort werden Sie nicht alarmiert. **Wieder aktiv setzen** hebt das auf. In einzelnen Gruppen können Sie den Status auch direkt umschalten. Gruppen ohne Selbstverwaltung („zentral gesteuert“) pflegt ein Administrator.

Sehen Sie keine Gruppen, ist Ihr Konto noch nicht mit einem Empfänger verknüpft — ein Administrator erledigt das unter *Gruppen & Empfänger → Aus Benutzern übernehmen*.

### Meine Daten
**Lokale Konten** ändern hier Vor- und Nachname, E-Mail, Telefon und Mobil. Ist ein Empfänger verknüpft, werden Name und Rufnummern dort mit geändert (das sind Ihre Alarm-Kontaktdaten). Für SMS die Mobilnummer im Format +49 … eintragen.

**AD-Konten** sehen ihre Daten nur schreibgeschützt: Sie kommen aus dem Active Directory und werden bei jeder Anmeldung aktualisiert.

### Passwort ändern
Nur für lokale Konten: aktuelles Passwort, dann das neue (mindestens 10 Zeichen, nicht gleich dem Benutzernamen). Alle anderen Sitzungen werden beendet. AD-Konten ändern das Passwort im Active Directory.
`,

  '/no-rights': `
## Keine Berechtigung

Ihr Konto ist angemeldet, hat aber noch keine Rolle. Ein Administrator muss Ihnen unter **Benutzer → Rollen** eine Rolle zuweisen. Danach endet diese Sitzung — bitte neu anmelden.
`,

  '/logs': `
## Log (Administratoren)

Ausführliche Sicht auf den Betrieb des Alarmservers. Reiter **Anwendung**: die Meldungen des Dienstes (Start, Regeln, Benachrichtigungen, Kanäle, Heartbeats, LDAP) und alle fehlerhaften oder ändernden Zugriffe auf die Oberfläche/API.

### Filter
- **Stufe**: ab welcher Schwere angezeigt wird (Debug, Info, Warnung, Fehler).
- **Suche**: Freitext in Meldung und Feldern (z. B. Benutzer, Pfad, Kanal, Fehlertext).
- **Zeitraum** und **Anzahl** begrenzen die Liste; **Automatisch aktualisieren** lädt alle 5 Sekunden neu.
- **Herunterladen** speichert die gefilterte Ansicht als Textdatei.

### Hinweise
Der Puffer hält die letzten 5000 Meldungen im Speicher und leert sich beim Neustart. Dauerhaft liegen die Meldungen im Journal des Servers und werden an den zentralen Syslog-Server weitergeleitet. Anmeldungen und Benutzeränderungen stehen zusätzlich im **Audit**-Reiter.
`,

  '/logs#audit': `
## Audit

Anmeldungen und Benutzeränderungen — siehe die Hilfe unter **Benutzer → Audit**. Hier ist dieselbe Ansicht für die Log-Auswertung eingebunden.
`,
}

export function getHelp(path, tab) {
  return (tab && helpTexts[`${path}#${tab}`]) ?? helpTexts[path] ?? `## ${path}\n\nFür diese Seite gibt es noch keinen speziellen Hilfetext.\n\nDas vollständige **[Handbuch](/handbuch)** enthält alle Informationen.`
}
