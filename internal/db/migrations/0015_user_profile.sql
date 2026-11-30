-- Profildaten der Benutzer (aus AD/LDAP uebernommen oder von Hand gepflegt), damit Benutzer direkt
-- als Empfaenger uebernommen werden koennen (Gruppen & Empfaenger -> "Aus Benutzern uebernehmen").
--   given_name/surname : Vor- und Nachname (AD: givenName / sn)
--   telephone          : Festnetz/Durchwahl      (AD: telephoneNumber) -> Empfaenger "voice"
--   mobile             : Mobilnummer             (AD: mobile)          -> Empfaenger "mobile" (SMS)

ALTER TABLE users ADD COLUMN given_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN surname    VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN telephone  VARCHAR(40)  NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN mobile     VARCHAR(40)  NOT NULL DEFAULT '';

-- Rolle je Gruppenmitgliedschaft: 'user' (Standard) oder 'admin' (Gruppen-Administrator).
-- Ein Gruppen-Administrator darf genau diese Gruppe bearbeiten und ihre Mitglieder/Rollen verwalten.
-- Gilt ueber den Empfaenger, der mit dem Benutzerkonto verknuepft ist (users.recipient_id).
ALTER TABLE group_members ADD COLUMN role VARCHAR(10) NOT NULL DEFAULT 'user';
