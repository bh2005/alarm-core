-- Benutzerverwaltung nach dem gemeinsamen Standard der Werkzeuge: kombinierbare Rollen, Quelle (lokal/LDAP),
-- Sitzungsversion (token_version), Audit-Protokoll und persistente App-Einstellungen
-- (Sitzungsgeheimnis, LDAP/AD).
--
-- Rollen (kommagetrennt in users.roles, kombinierbar):
--   admin   – alles (Benutzer, LDAP, Zertifikat, Kanäle, API-Schlüssel)
--   konfig  – Regeln, Gruppen, Empfänger, Vorlagen, Eskalation, Webhook-Ziele
--   betrieb – Wartungsfenster und Heartbeats pflegen
--   viewer  – Dashboard, Ereignisprotokoll, Statistik lesen
-- Die alte Spalte users.role bleibt als Abwärtskompatibilität bestehen (admin oder viewer).

ALTER TABLE users ADD COLUMN roles         TEXT         NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN full_name     VARCHAR(200) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN email         VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN source        VARCHAR(10)  NOT NULL DEFAULT 'local'; -- 'local' | 'ldap'
ALTER TABLE users ADD COLUMN token_version INT          NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN last_login    TIMESTAMPTZ;

UPDATE users SET roles = role WHERE roles = '';

CREATE TABLE app_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE user_audit (
    id     BIGSERIAL PRIMARY KEY,
    at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    actor  VARCHAR(100) NOT NULL DEFAULT '',
    action VARCHAR(50)  NOT NULL,
    target VARCHAR(100) NOT NULL DEFAULT '',
    detail TEXT         NOT NULL DEFAULT '',
    ip     VARCHAR(64)  NOT NULL DEFAULT ''
);
CREATE INDEX user_audit_at ON user_audit (at DESC);
