# Alarm-Core

Mandantenfähiges, kanalunabhängiges Alarmierungssystem 

Empfängt Events via HTTP-Webhook, matched sie gegen ein konfigurierbares Regelwerk und alarmiert Zielgruppen über Telefon (Asterisk), SMS (SMSEAGLE), E-Mail oder Microsoft Teams. Vollständig auditiert, mit Wartungsfenstern, Heartbeat-Überwachung, Wiederhol-Benachrichtigung und einer Vue-3-Management-Oberfläche.

---

## Schnellstart (lokale Entwicklung mit Docker)

```bash
# PostgreSQL + Frontend-Dev-Server
docker compose up -d db
cd frontend && npm install && npm run dev

# Backend (Go)
go run ./cmd/alarm-core
```

Umgebungsvariablen aus `deploy/alarm-core.env.example` kopieren und anpassen:

```bash
cp deploy/alarm-core.env.example .env
# .env bearbeiten, dann:
export $(cat .env | xargs)
go run ./cmd/alarm-core
```

Das Frontend läuft auf Port 5173 (Vite Dev), das Backend auf Port 8080.

---

## Architektur

```
HTTP-Webhook  ──►  Processor  ──►  Notifier (voice / sms / email / teams)
                       │
              Wartungsfenster-Check
              Template-Auflösung
              Wiederhol-Benachrichtigung
                       │
                  PostgreSQL
                       │
              Vue 3 Frontend (SPA)
```

Weitere Details: [konzept.md](konzept.md)

---

## Komponenten

| Schicht | Technologie |
|---|---|
| Backend | Go 1.26, `pgx/v5`, `net/http` |
| Datenbank | PostgreSQL 15+, Migrationen in `internal/db/migrations/` |
| Frontend | Vue 3, Vite, Tailwind CSS, Pinia |
| Sprachausgabe | Asterisk AMI + espeak-ng + sox (offline TTS) |
| SMS | SMSEAGLE HTTP-API |
| E-Mail | `net/smtp` gegen internen Smarthost |
| Teams | Incoming Webhook |

---

## Konfiguration (Umgebungsvariablen)

| Variable | Pflicht | Beschreibung |
|---|---|---|
| `DATABASE_URL` | ✓ | PostgreSQL DSN, z.B. `postgres://alarm:pass@localhost/alarmcore` |
| `ALARM_API_KEY` | — | API-Key für Einlieferer; fehlt → unauthentifiziert (Warnung im Log) |
| `ALARM_SESSION_SECRET` | — | Geheimnis für die Sitzungs-Tokens; leer = wird einmalig erzeugt und in der Datenbank gespeichert (Sitzungen überstehen Neustarts) |
| `ALARM_ADMIN_USERNAME` / `ALARM_ADMIN_PASSWORD` | — | Start-Administrator, nur beim allerersten Start (leere Benutzertabelle); ohne Passwort wird ein zufälliges erzeugt und einmalig ins Log geschrieben |
| `ALARM_LOG_LEVEL` | — | `debug` zeigt zusätzlich erfolgreiche Lesezugriffe im Zugriffslog; Default `info` |
| `LISTEN_ADDR` | — | Bind-Adresse, Default `:8080` |
| `ASTERISK_HOST` | — | AMI-Adresse, z.B. `127.0.0.1:5038` |
| `ASTERISK_USER` | — | AMI-Login |
| `ASTERISK_PASS` | — | AMI-Passwort |
| `ASTERISK_CHANNEL_TPL` | — | Channel-Template, Default `PJSIP/{number}` |
| `TTS_ENABLED` | — | `true` aktiviert espeak-ng TTS |
| `SMSEAGLE_BASE_URL` | — | z.B. `http://smseagle.intern` |
| `SMSEAGLE_USER` | — | |
| `SMSEAGLE_PASS` | — | |
| `SMTP_HOST` | — | z.B. `mailrelay.intern:25` |
| `SMTP_FROM` | — | Absenderadresse |
| `SMTP_TLS` | — | `verify` (Standard: STARTTLS, wenn angeboten, mit Zertifikatsprüfung), `insecure` (STARTTLS ohne Prüfung — für Relays, deren Zertifikat nicht zum Namen passt) oder `none` (kein STARTTLS) |

Die SMTP-Einstellungen (Server, Port, Anmeldung, Absender, **Verschlüsselung**) lassen sich auch in der Oberfläche unter *Kanäle → E-Mail* setzen, mit Button **Testmail senden** (zeigt den echten Fehler des Mailservers). Ist der Kanal dort aktiviert, gelten diese Werte und sind **sofort** aktiv; sonst gelten die `SMTP_*`-Werte aus `config.env`.
| `TEAMS_WEBHOOK_URL` | — | Incoming-Webhook-URL |

Kanäle werden nur registriert wenn ihre Haupt-Variable gesetzt ist. Unbekannte Kanäle in Regeln erzeugen eine Log-Warnung, keinen Absturz.

---

## Features (v2.0)

- **Regelwerk** — Source + Keyword + Zeitfenster + Wochentag + Priorität; hot-reload alle 60s
- **Wartungsfenster** — unterdrücken Alarme zeitgesteuert ohne Regeländerung; optionaler Source/Keyword-Filter
- **Nachrichten-Templates** — kanalspezifische Texte mit Platzhaltern `{text}` `{source}` `{keyword}` `{time}` `{group}`
- **Wiederhol-Benachrichtigung** — re-alarmiert bis zur Quittierung, konfigurierbares Intervall und Maximum
- **Heartbeat-Überwachung** — Dead-Man's-Switch; externe Systeme pingen `/api/heartbeat/{name}`, Ausfall löst Alarm aus
- **Alarm-Dashboard** — NOC-View mit offenen Alarmen, aktiven Wartungsfenstern und Heartbeat-Status
- **Statistiken** — Events/Tag (30 Tage), Top-Keywords/-Sources, Kanal-Nutzung
- **Vollständige OpenAPI-Dokumentation** — Swagger UI unter `/api/docs`, Spec unter `/api/openapi.yaml`
- **Benutzer, Rollen, AD/LDAP** — kombinierbare Rollen (admin, konfig, betrieb, viewer), Anmeldung lokal oder per Active Directory, Audit, siehe unten
- **Admin-Log** — Anwendungs- und Zugriffslog mit Filter in der Oberfläche (Menü *Log*)
- **API-Keys** — für maschinelle Einlieferer (bcrypt, Plaintext nur bei Erstellung)
- **Dark Mode** — Tailwind `dark:`-Varianten, per Button umschaltbar, persistiert in localStorage
- **Kontexthilfe + Handbuch** — F1 öffnet seitenspezifische Hilfe; vollständiges Handbuch unter `/handbuch`

---

## API (Kurzübersicht)

```
# Events
POST   /api/events                    # Alarm einliefern (API-Key)
GET    /api/events                    # Log abrufen (JWT)

# Quittierung
POST   /api/acknowledgements          # Quittieren
GET    /api/acknowledgements?event_id=N

# Ansagen
GET    /api/announcements             # Sound-Dateien auflisten
POST   /api/announcements             # Upload (multipart)
DELETE /api/announcements/{name}

# Wartungsfenster
GET    /api/maintenance
POST   /api/maintenance
PUT    /api/maintenance/{id}
DELETE /api/maintenance/{id}

# Heartbeats
GET    /api/heartbeats
POST   /api/heartbeats
PUT    /api/heartbeats/{id}
DELETE /api/heartbeats/{id}
POST   /api/heartbeat/{name}          # Ping (API-Key)

# Templates
GET    /api/templates
PUT    /api/templates/{channel}
DELETE /api/templates/{channel}

# Dashboard & Statistiken
GET    /api/dashboard
GET    /api/stats

# Regeln, Gruppen, Empfänger, Benutzer, Kanäle, API-Keys
# → vollständig unter /api/docs (Swagger UI)

# Authentifizierung (Sitzungs-Token als `Authorization: Bearer …`)
POST   /auth/login
GET    /auth/me
POST   /auth/password          # eigenes Passwort ändern (lokale Konten)

# Health
GET    /health
```

---

## Benutzer, Rollen und Log

**Rollen** (kombinierbar, `admin` darf immer alles):

| Rolle | Darf |
|---|---|
| `admin` | Benutzer, AD/LDAP, Zertifikat, Kanäle, API-Keys, Log |
| `konfig` | Regeln, Gruppen, Empfänger, Templates, Eskalation, Webhook-Ziele, Ansagen ändern |
| `betrieb` | Wartungsfenster und Heartbeats pflegen, Alarme quittieren; Regeln/Empfänger lesen |
| `viewer` | Dashboard, Event-Log, Statistik, Wartung und Heartbeats lesen; eigener Einsatz |

Ein Konto **ohne Rolle** kann sich anmelden, sieht aber nur einen Hinweis zur Freischaltung. Die Rollen werden bei jeder Anfrage aus der Datenbank gelesen; Rollenänderung, Sperren, Passwortwechsel und „Abmelden“ erhöhen `users.token_version` und beenden bestehende Sitzungen sofort. Der letzte aktive Administrator und das eigene Konto sind vor Sperren/Löschen geschützt; nach 8 fehlgeschlagenen Anmeldungen wird die Adresse für 5 Minuten gesperrt.

**AD/LDAP** wird in der Oberfläche gepflegt (*Benutzer → AD / LDAP*, standardmäßig aus, Änderungen gelten sofort): Anmeldung als `benutzer@domain` ohne Service-Konto oder mit Service-Konto, mehrere Server mit Ausfallsicherung, eigene CA, verschachtelte Gruppen, Zuordnung AD-Gruppe → Rolle, Standardrollen, automatische Anlage, Verbindungstest mit Schritt-für-Schritt-Protokoll. Lokale Konten werden nie an das AD weitergereicht. Ist mindestens eine Gruppe einer Rolle zugeordnet, bestimmt das Verzeichnis die Rollen bei jeder Anmeldung; ohne Zuordnung bleiben von Hand vergebene Rollen erhalten.

**Anmeldename:** Groß-/Kleinschreibung, `@domain` und `DOMAIN\` werden ignoriert (`USER01` = `user01@example.com`); Namen werden klein gespeichert (Migration `0016_username_lowercase.sql`, eindeutiger Index auf `LOWER(username)`). Lokale Konten werden nie an das AD weitergereicht; ein AD-Konto, dessen Anmeldename vom `sAMAccountName` abweicht, findet sein bestehendes Konto über den vom Verzeichnis gemeldeten Kontonamen.

**Rolle je Gruppe:** Jede Gruppenmitgliedschaft hat die Rolle `user` oder `admin` (`group_members.role`). Ein Gruppen-Admin darf genau diese Gruppe bearbeiten und ihre Mitglieder und Rollen verwalten; Gruppen anlegen/löschen und alle Gruppen verwalten dürfen nur `admin` und `konfig`. Dieselbe Person kann in Gruppe 1 Admin und in Gruppe 2 nur Benutzer sein. Die Rolle gilt über den Empfänger, der mit dem Benutzerkonto verknüpft ist (`users.recipient_id`).

**Empfänger aus Benutzern übernehmen:** Unter *Gruppen & Empfänger → Empfänger → Aus Benutzern übernehmen* werden angemeldete Benutzer (AD oder lokal) direkt als Empfänger angelegt und verknüpft, optional gleich mit Gruppen und Rolle je Gruppe. Name, E-Mail, Telefon und Mobil kommen aus dem Profil (AD: `givenName`, `sn`, `mail`, `telephoneNumber`, `mobile`, bei jeder Anmeldung aktualisiert) und sind vor dem Übernehmen änderbar; gleiche E-Mail oder Mobilnummer eines vorhandenen Empfängers wird verknüpft statt doppelt angelegt (`GET /api/recipients/candidates`, `POST /api/recipients/from-users`).

## Alarmbedienfeld und Assistent

**Alarmbedienfeld** (`/panel`): Buttons zum **manuellen Auslösen** von Alarmen. Auslösen dürfen Administratoren (alle Alarme) und Mitglieder der Alarmgruppe des Alarms (jede Gruppenrolle, über den mit dem Konto verknüpften Empfänger). Ablauf: Button → Sicherheitsabfrage (optionaler Zusatztext) → `POST /api/alarms/{id}/trigger`. Der Alarm wird als Ereignis mit Quelle `MANUAL` und dem Stichwort des Alarms in die normale Verarbeitung eingespeist — Regel, Kanäle, Quittierung, Wiederholung, Eskalation und Wartungsfenster gelten wie bei jedem anderen Ereignis. Dem Text wird „ausgelöst von …“ angehängt, Benutzer und Adresse stehen in den Rohdaten des Event-Logs und im Audit. Ohne aktive Regel (`MANUAL` + Stichwort) ist der Button gesperrt (409); ein zweiter Klick binnen 5 Sekunden löst nicht doppelt aus (429).

**Alarme verwalten** (`/alarms`, Rolle `konfig`/`admin`) und der **Assistent „Neuer Alarm“** (`/alarms/new`, `POST /api/alarms/wizard`): legt in einem Schritt Button, Alarmgruppe (falls neu) und die Regel(n) an — wahlweise für den Bedienfeld-Button (`MANUAL`) und/oder die automatische Auslösung per API (`WEBHOOK`, mit fertigem `curl`-Beispiel). Bei einem Fehler wird alles zurückgerollt; Regeln wirken sofort (die Regel-Engine lädt nach jeder Änderung neu statt erst nach 60 s). Tabelle `alarms` (Migration `0017_alarms.sql`); das Stichwort ist eindeutig (ohne Beachtung der Schreibweise) und nach dem Anlegen fest.

**Audit und Log:** `user_audit` protokolliert Anmeldungen, Fehlversuche und alle Benutzeränderungen (Reiter *Audit*). Das Menü *Log* zeigt die letzten 5000 Anwendungs- und Zugriffsmeldungen (Ringpuffer im Speicher, `GET /api/logs`, nur Administratoren; Geheimnisse werden nicht gepuffert). Dauerhaft schreibt der Dienst nach stdout (journald).

**Migrationen:** `0014_user_management.sql` (Spalten `roles`, `full_name`, `email`, `source`, `token_version`, `last_login`; Tabellen `app_settings`, `user_audit`) `0015_user_profile.sql` (`given_name`, `surname`, `telephone`, `mobile`; `group_members.role`), `0016_username_lowercase.sql` und `0017_alarms.sql`. Die alte Spalte `users.role` bleibt für Rollbacks erhalten.

---

## Deployment (Produktion, Debian 13)

### Voraussetzungen und Build

- Debian 13, Root-Zugriff und Internetzugang (oder ein HTTP-Proxy; `setup.sh` fragt danach).
- Das Binary `alarm-core` ist **nicht** im Repository enthalten. `setup.sh` prüft das gleich am Anfang und baut es auf Wunsch
  aus dem Quellcode (installiert dafür bei Bedarf `golang-go`). Es wird gebaut, bevor PostgreSQL und Asterisk installiert werden.
- `go.mod` verlangt Go 1.26. Debian 13 liefert eine ältere Version; die Go-Toolchain lädt die passende Version automatisch nach
  (`GOTOOLCHAIN=auto`, benötigt Internet oder den Proxy). Alternativ ein aktuelles Go von <https://go.dev/dl/> installieren.

Manuell bauen (auf dem Zielrechner, im Repo-Verzeichnis):

```bash
go build -o deploy/alarm-core ./cmd/alarm-core
# auf einem anderen Rechner bauen: GOOS=linux GOARCH=amd64 go build -o deploy/alarm-core ./cmd/alarm-core
```

*English:* the `alarm-core` binary is not shipped in the repository. `setup.sh` checks for it first and can build it from source
(it installs `golang-go` if needed). `go.mod` requires Go 1.26; the Go toolchain downloads it automatically if the packaged Go is older.

### Installation

```bash
cd deploy
sudo bash setup.sh
```

`setup.sh` ist ein interaktiver Assistent der alle Optionen abfragt und die drei Install-Scripts (`install-postgres.sh`, `install-asterisk.sh`, `install-alarm-core.sh`) aufruft.

**Wichtig:** Asterisk wird aus dem Quellcode gebaut — das Debian-13-Paket existiert in main nicht mehr.

---

## Repo-Struktur

```
alarmserver/
├── cmd/alarm-core/main.go          — Wiring + HTTP-Server
├── internal/
│   ├── core/                       — Interfaces, RuleEngine, Processor
│   ├── db/                         — PostgreSQL-Stores + migrations/
│   ├── api/                        — HTTP-Handler
│   ├── notify/                     — asterisk / smseagle / email / teams
│   └── tts/espeak/                 — Offline-TTS
├── frontend/                       — Vue 3 + Vite + Tailwind
├── deploy/                         — Installations-Scripts + systemd-Unit
└── konzept.md                      — Vollständige technische Dokumentation
```

---


