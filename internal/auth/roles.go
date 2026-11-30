package auth

// RoleInfo describes a role for the UI (labels and help text).
type RoleInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// RoleCatalog is shown in the user management and the LDAP group mapping.
var RoleCatalog = []RoleInfo{
	{RoleAdmin, "Administrator", "Alles: Benutzer und Rollen, AD/LDAP, Zertifikat, Kanäle, API-Schlüssel, Audit."},
	{RoleKonfig, "Konfiguration", "Regeln, Gruppen, Empfänger, Vorlagen, Eskalationsrichtlinien, Webhook-Ziele und Ansagen pflegen."},
	{RoleBetrieb, "Betrieb", "Wartungsfenster und Heartbeats pflegen; Empfänger und Regeln lesen."},
	{RoleViewer, "Betrachter", "Dashboard, Ereignisprotokoll, Statistik, Wartungsfenster und Heartbeats lesen; eigene Gruppen verwalten."},
}
