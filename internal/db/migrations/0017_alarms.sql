-- Alarme fuer das Alarmbedienfeld (Buttons zum manuellen Ausloesen) und den Assistenten "Neuer Alarm".
--
-- Ein Alarm ist ein Bedienfeld-Eintrag mit Name, Farbe und Standardtext. Ausgeloest wird er als Event
-- mit Quelle MANUAL und dem Stichwort (keyword); das Routing (Gruppe, Kanaele, Quittierung, Eskalation)
-- bleibt in der Regel (rules.source = 'MANUAL' AND rules.keyword = alarms.keyword) - der Assistent legt beides an.
-- Ausloesen duerfen: Administratoren und Mitglieder der Alarmgruppe (group_id).

CREATE TABLE alarms (
    id          SERIAL PRIMARY KEY,
    name        VARCHAR(100) NOT NULL UNIQUE,
    description TEXT         NOT NULL DEFAULT '',
    keyword     VARCHAR(100) NOT NULL,
    group_id    INT          NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    message     TEXT         NOT NULL DEFAULT '',
    color       VARCHAR(20)  NOT NULL DEFAULT 'red',   -- red | orange | yellow | blue | gray
    confirm     BOOLEAN      NOT NULL DEFAULT TRUE,    -- vor dem Ausloesen nachfragen
    sort_order  INT          NOT NULL DEFAULT 0,
    active      BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX alarms_keyword_lower_idx ON alarms (LOWER(keyword));
CREATE INDEX alarms_group_idx ON alarms (group_id);
