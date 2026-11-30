-- Anmeldenamen sind nicht mehr von der Schreibweise abhaengig (USER01 = user01 = user01@domain).
-- Gespeichert werden sie klein geschrieben; die Suche beim Login vergleicht ohne Beachtung der Gross-/Kleinschreibung.
UPDATE users SET username = LOWER(username) WHERE username <> LOWER(username);
CREATE UNIQUE INDEX users_username_lower_idx ON users (LOWER(username));
