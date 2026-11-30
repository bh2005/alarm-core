package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bh2005/alarm-core/internal/api"
	"github.com/bh2005/alarm-core/internal/applog"
	"github.com/bh2005/alarm-core/internal/auth"
	ldapauth "github.com/bh2005/alarm-core/internal/auth/ldap"
	"github.com/bh2005/alarm-core/internal/core"
	"github.com/bh2005/alarm-core/internal/db"
	imapin "github.com/bh2005/alarm-core/internal/inbound/imap"
	"github.com/bh2005/alarm-core/internal/notify/asterisk"
	"github.com/bh2005/alarm-core/internal/notify/email"
	"github.com/bh2005/alarm-core/internal/notify/smseagle"
	"github.com/bh2005/alarm-core/internal/notify/teams"
	"github.com/bh2005/alarm-core/internal/notify/webhook"
	"github.com/bh2005/alarm-core/internal/tts/espeak"
)

func main() {
	// Meldungen gehen wie bisher als JSON nach stdout (journald → rsyslog-Weiterleitung) und
	// zusätzlich in einen Ringpuffer für die Admin-Ansicht „Log“.
	logBuffer := applog.NewBuffer(5000)
	logLevel := slog.LevelInfo
	if strings.EqualFold(os.Getenv("ALARM_LOG_LEVEL"), "debug") {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(logBuffer.Handler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))
	slog.SetDefault(logger)

	dsn := getenv("ALARM_DB_DSN", "postgres://alarmcore:alarmcore@localhost:5432/alarmcore")
	listenAddr := getenv("ALARM_LISTEN_ADDR", ":8080")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		logger.Error("db_connect_failed", "error", err.Error())
		os.Exit(1)
	}
	defer pool.Close()

	ruleStore := db.NewRuleStore(pool)
	auditStore := db.NewAuditStore(pool)
	ackStore := db.NewAcknowledgementStore(pool)
	groupStore := db.NewGroupStore(pool)
	userStore := db.NewUserStore(pool)
	channelConfigStore := db.NewChannelConfigStore(pool)
	apiKeyStore := db.NewAPIKeyStore(pool)
	maintenanceStore := db.NewMaintenanceStore(pool)
	heartbeatStore := db.NewHeartbeatStore(pool)
	templateStore := db.NewTemplateStore(pool)
	statsStore := db.NewStatsStore(pool)
	escalationStore := db.NewEscalationStore(pool)
	webhookTargetStore := db.NewWebhookTargetStore(pool)

	if err := bootstrapAdmin(ctx, userStore, logger); err != nil {
		logger.Error("bootstrap_admin_failed", "error", err.Error())
		os.Exit(1)
	}

	settingsStore := db.NewSettingsStore(pool)
	userAuditStore := db.NewUserAuditStore(pool)

	sessionSecret := loadSessionSecret(ctx, settingsStore, logger)
	ldapManager := ldapauth.NewManager(settingsStore, logger)
	if err := ldapManager.Load(ctx); err != nil {
		logger.Warn("ldap_settings_load_failed", "error", err.Error())
	}
	if ldapManager.Directory() != nil {
		logger.Info("ldap_auth_enabled", "servers", len(ldapManager.Get().URLs()))
	}
	if legacy, err := channelConfigStore.Load(ctx, "ldap"); err == nil && legacy != nil && legacy.Enabled {
		logger.Warn("legacy_ldap_channel_ignored",
			"msg", "Die alte LDAP-Konfiguration im Kanäle-Menü wird nicht mehr verwendet — AD/LDAP jetzt unter Benutzer → AD / LDAP einrichten.")
	}
	authService := auth.NewService(userStore, sessionSecret, 12*time.Hour)
	authService.Directory = ldapManager.Directory

	ruleEngine := core.NewRuleEngine(ruleStore)
	if err := ruleEngine.Reload(ctx); err != nil {
		logger.Error("initial_rule_load_failed", "error", err.Error())
		os.Exit(1)
	}
	ruleEngine.StartBackgroundReload(ctx, 60*time.Second, logger)

	recipientStore := db.NewRecipientStore(pool)
	notifiers := buildNotifiers(logger)

	// E-Mail: always registered so SMTP settings saved in the UI (Kanäle → E-Mail) apply immediately.
	// The UI settings win while the channel is enabled there; otherwise SMTP_* from config.env is used.
	emailClient := email.New(emailEnvConfig())
	applyEmailConfig := func(enabled bool, cfg map[string]string) {
		if enabled && strings.TrimSpace(cfg["host"]) != "" {
			emailClient.Reconfigure(emailConfigFromMap(cfg))
		} else {
			emailClient.Reconfigure(emailEnvConfig())
		}
	}
	if cc, err := channelConfigStore.Load(ctx, "email"); err == nil && cc != nil {
		applyEmailConfig(cc.Enabled, cc.Config)
	}
	notifiers[emailClient.Channel()] = emailClient

	// Teams: same pattern (UI settings win while enabled, else TEAMS_WEBHOOK_URL from config.env).
	teamsClient := teams.New(teamsEnvConfig())
	applyTeamsConfig := func(enabled bool, cfg map[string]string) {
		if enabled && strings.TrimSpace(cfg["webhook_url"]) != "" {
			teamsClient.Reconfigure(teams.Config{WebhookURL: cfg["webhook_url"], Format: cfg["format"]})
		} else {
			teamsClient.Reconfigure(teamsEnvConfig())
		}
	}
	if cc, err := channelConfigStore.Load(ctx, "teams"); err == nil && cc != nil {
		applyTeamsConfig(cc.Enabled, cc.Config)
	}
	notifiers[teamsClient.Channel()] = teamsClient
	logger.Info("notifier_registered", "channel", teamsClient.Channel(), "configured", teamsClient.Configured())
	logger.Info("notifier_registered", "channel", emailClient.Channel(), "configured", emailClient.Configured())

	// Register active webhook targets as notifiers.
	if wts, err := webhookTargetStore.ListActive(ctx); err == nil {
		for _, wt := range wts {
			n := webhook.New(webhook.Config{
				Name:         wt.Name,
				URL:          wt.URL,
				Method:       wt.Method,
				Headers:      wt.Headers,
				BodyTemplate: wt.BodyTemplate,
				TimeoutSec:   wt.TimeoutSec,
			})
			notifiers[n.Channel()] = n
			logger.Info("notifier_registered", "channel", n.Channel(), "url", wt.URL)
		}
	}

	events := make(chan core.Event, 100)
	processor := &core.Processor{
		Rules:              ruleEngine,
		Audit:              auditStore,
		Recipients:         recipientStore,
		Notifiers:          notifiers,
		Maintenance:        maintenanceStore,
		Templates:          templateStore,
		AckChecker:         ackStore,
		EscalationPolicies: escalationStore,
		Logger:             logger,
	}
	go processor.Run(ctx, events)

	// Heartbeat expiry checker: fires every 60s and injects an alarm event for
	// each overdue heartbeat that hasn't been alerted in the last hour.
	go runHeartbeatChecker(ctx, heartbeatStore, events, logger)

	// IMAP inbound poller — started if channel "imap" is configured and enabled.
	if imapCfg, err := channelConfigStore.Load(ctx, "imap"); err == nil && imapCfg != nil && imapCfg.Enabled {
		if cfg, err := imapin.ConfigFromMap(imapCfg.Config); err == nil {
			poller := imapin.New(cfg, events, logger)
			go poller.Run(ctx)
			logger.Info("imap_poller_started", "host", cfg.Host, "folder", cfg.Folder)
		} else {
			logger.Warn("imap_config_invalid", "err", err)
		}
	}

	server := api.NewServer(events)
	announcements := api.NewAnnouncementServer(getenv("ASTERISK_SOUNDS_DIR", "/var/lib/asterisk/sounds/custom"))
	acknowledgements := api.NewAcknowledgementServer(ackStore, ackStore)
	sessionServer := api.NewSessionServer(authService)
	sessionServer.Audit = userAuditStore
	sessionServer.Users = userStore
	sessionServer.GroupAdmin = groupStore.IsAnyGroupAdmin
	groupsServer := api.NewGroupsServer(groupStore)
	recipientsServer := api.NewRecipientsServer(recipientStore)
	rulesServer := api.NewRulesServer(ruleStore)
	eventLogServer := api.NewEventLogServer(auditStore)
	usersServer := api.NewUsersServer(userStore, userAuditStore)
	directoryAdmin := &api.DirectoryAdminServer{LDAP: ldapManager, Audit: userAuditStore, Reader: userAuditStore, Logger: logger}
	configServer := api.NewConfigServer(channelConfigStore)
	configServer.Audit = userAuditStore
	configServer.OnChange = func(channel string, enabled bool, cfg map[string]string) bool {
		switch channel {
		case "email":
			applyEmailConfig(enabled, cfg)
			return true
		case "teams":
			applyTeamsConfig(enabled, cfg)
			return true
		}
		return false
	}
	configServer.Test = func(ctx context.Context, channel string, cfg map[string]string, to string) error {
		if channel == "teams" {
			return teams.SendTest(ctx, teams.Config{WebhookURL: cfg["webhook_url"], Format: cfg["format"]})
		}
		return email.SendTest(ctx, emailConfigFromMap(cfg), to)
	}
	certServer := api.NewCertificateServer(channelConfigStore)
	apiKeysServer := api.NewAPIKeysServer(apiKeyStore)
	selfServiceStore := db.NewSelfServiceStore(pool)
	meServer := api.NewMeServer(userStore, selfServiceStore)
	recipientsServer.Users, recipientsServer.Groups, recipientsServer.Audit = userStore, groupStore, userAuditStore
	meServer.Recipients, meServer.Audit = recipientStore, userAuditStore
	meServer.GroupAdmin = groupStore.IsAnyGroupAdmin
	groupsServer.Audit = userAuditStore
	alarmStore := db.NewAlarmStore(pool)
	alarmsServer := api.NewAlarmsServer(alarmStore, ruleStore, groupStore, events)
	alarmsServer.Audit, alarmsServer.Logger = userAuditStore, logger
	reloadRules := func() {
		if err := ruleEngine.Reload(ctx); err != nil {
			logger.Warn("rule_reload_failed", "error", err.Error())
		}
	}
	alarmsServer.OnRulesChanged, rulesServer.OnChange = reloadRules, reloadRules
	maintenanceServer := api.NewMaintenanceServer(maintenanceStore)
	heartbeatsServer := api.NewHeartbeatsServer(heartbeatStore)
	templatesServer := api.NewTemplatesServer(templateStore)
	statsServer := api.NewStatsServer(statsStore)
	dashboardServer := api.NewDashboardServer(auditStore, maintenanceStore, heartbeatStore)
	escalationServer := api.NewEscalationServer(escalationStore)
	webhookTargetsServer := api.NewWebhookTargetsServer(webhookTargetStore)
	inboundSMSServer := api.NewInboundSMSServer(recipientStore, ackStore, logger)
	inboundDTMFServer := api.NewInboundDTMFServer(ackStore, logger)

	apiKey := os.Getenv("ALARM_API_KEY")
	if apiKey == "" {
		logger.Warn("api_key_not_set",
			"msg", "ALARM_API_KEY is not set — /api/* endpoints are unauthenticated. Do not expose this host to the internet.")
	}
	apiAuth := api.CombinedAuthenticator(apiKey, apiKeyStore)
	protect := func(h http.HandlerFunc) http.HandlerFunc {
		return api.RequireAPIKey(apiAuth, h)
	}
	// protectShared: reachable from the UI (session token, needs one of the roles) and from
	// machine clients (API key). read applies to GET/HEAD, write to all other methods.
	protectShared := func(h http.HandlerFunc, read, write []string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if u := sessionServer.SessionUser(r); u != nil {
				need := write
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					need = read
				}
				if !auth.HasAnyRole(u.Roles, need...) {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				h(w, r)
				return
			}
			protect(h)(w, r)
		}
	}

	mux := http.NewServeMux()

	// Machine-to-machine only: webhook ingestion.
	mux.HandleFunc("/api/events", protect(server.HandleWebhook))

	// Heartbeat ping — machine-to-machine, requires API key.
	mux.HandleFunc("/api/heartbeat/", protect(heartbeatsServer.HandlePing))

	// Reachable from both the UI and machine clients.
	mux.HandleFunc("/api/announcements", protectShared(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			announcements.HandleUpload(w, r)
			return
		}
		announcements.HandleList(w, r)
	}, auth.AllRoles, []string{auth.RoleKonfig}))
	mux.HandleFunc("/api/acknowledgements", protectShared(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			acknowledgements.HandleRecord(w, r)
			return
		}
		acknowledgements.HandleList(w, r)
	}, auth.AllRoles, []string{auth.RoleKonfig, auth.RoleBetrieb}))

	// Rollen (kombinierbar): admin = alles. konfig = Regeln/Gruppen/Empfänger/Vorlagen/Eskalation/
	// Webhook-Ziele; betrieb = Wartungsfenster/Heartbeats; viewer = lesen. Siehe internal/auth/roles.go.
	allRoles := auth.AllRoles
	konfig := []string{auth.RoleKonfig}
	betrieb := []string{auth.RoleBetrieb}
	konfigBetrieb := []string{auth.RoleKonfig, auth.RoleBetrieb}
	admin := sessionServer.RequireAdmin
	rw := sessionServer.RequireRoleRW

	// UI login and self-service.
	mux.HandleFunc("/auth/login", sessionServer.HandleLogin)
	mux.HandleFunc("/auth/me", sessionServer.RequireSession(sessionServer.HandleMe))
	mux.HandleFunc("/auth/password", sessionServer.RequireSession(sessionServer.HandlePassword))
	mux.HandleFunc("/auth/profile", sessionServer.RequireSession(meServer.HandleProfile))
	mux.HandleFunc("/api/events/log", sessionServer.RequireAnyRole(eventLogServer.HandleList))
	mux.HandleFunc("/api/dashboard", sessionServer.RequireAnyRole(dashboardServer.HandleDashboard))
	mux.HandleFunc("/api/stats", sessionServer.RequireAnyRole(statsServer.HandleStats))

	// Gruppen: jedes Konto mit Rolle darf lesen; Ändern prüft der Handler (admin/konfig = alle Gruppen,
	// Gruppen-Administrator = nur die eigene Gruppe und ihre Mitglieder).
	mux.HandleFunc("/api/groups", sessionServer.RequireAnyRole(groupsServer.HandleCollection))
	mux.HandleFunc("/api/groups/", sessionServer.RequireAnyRole(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/members"):
			groupsServer.HandleMembers(w, r)
		case strings.Contains(r.URL.Path, "/members/"):
			groupsServer.HandleMemberItem(w, r)
		default:
			groupsServer.HandleItem(w, r)
		}
	}))
	// Empfänger lesen dürfen auch Gruppen-Administratoren (Mitglieder auswählen); ändern nur konfig.
	mux.HandleFunc("/api/recipients/candidates", rw(recipientsServer.HandleCandidates, konfig, konfig))
	mux.HandleFunc("/api/recipients/from-users", rw(recipientsServer.HandleFromUsers, konfig, konfig))
	mux.HandleFunc("/api/recipients", sessionServer.RequireRoleRWOrGroupAdmin(recipientsServer.HandleCollection, konfigBetrieb, konfig))
	mux.HandleFunc("/api/recipients/", sessionServer.RequireRoleRWOrGroupAdmin(recipientsServer.HandleItem, konfigBetrieb, konfig))
	// Alarmbedienfeld: Buttons zum manuellen Auslösen — jedes Konto mit Rolle sieht seine Alarme; ausgelöst
	// werden darf von Administratoren und Mitgliedern der Alarmgruppe (prüft der Handler). Anlegen/Ändern: konfig.
	mux.HandleFunc("/api/alarms/panel", sessionServer.RequireAnyRole(alarmsServer.HandlePanel))
	// Anlegen/Ändern/Löschen: konfig überall, Gruppenadmins nur in ihren Gruppen (prüfen die Handler).
	mux.HandleFunc("/api/alarms/wizard", sessionServer.RequireAnyRole(alarmsServer.HandleWizard))
	mux.HandleFunc("/api/alarms", sessionServer.RequireAnyRole(alarmsServer.HandleCollection))
	mux.HandleFunc("/api/alarms/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/trigger") {
			sessionServer.RequireAnyRole(alarmsServer.HandleTrigger)(w, r)
			return
		}
		sessionServer.RequireAnyRole(alarmsServer.HandleItem)(w, r)
	})
	mux.HandleFunc("/api/rules", rw(rulesServer.HandleCollection, allRoles, konfig))
	mux.HandleFunc("/api/rules/", rw(rulesServer.HandleItem, allRoles, konfig))

	// Benutzerverwaltung, AD/LDAP und Audit: nur Administratoren.
	mux.HandleFunc("/api/users", admin(usersServer.HandleList))
	mux.HandleFunc("/api/users/create", admin(usersServer.HandleCreate))
	mux.HandleFunc("/api/users/", admin(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/active"):
			usersServer.HandleSetActive(w, r)
		case strings.HasSuffix(r.URL.Path, "/roles"):
			usersServer.HandleSetRoles(w, r)
		case strings.HasSuffix(r.URL.Path, "/password"):
			usersServer.HandleResetPassword(w, r)
		case strings.HasSuffix(r.URL.Path, "/revoke-sessions"):
			usersServer.HandleRevokeSessions(w, r)
		case strings.HasSuffix(r.URL.Path, "/profile"):
			usersServer.HandleSetProfile(w, r)
		case strings.HasSuffix(r.URL.Path, "/recipient"):
			usersServer.HandleSetRecipient(w, r)
		default:
			usersServer.HandleDelete(w, r)
		}
	}))
	mux.HandleFunc("/api/ldap", admin(directoryAdmin.HandleLDAP))
	mux.HandleFunc("/api/ldap/test", admin(directoryAdmin.HandleLDAPTest))
	mux.HandleFunc("/api/audit/users", admin(directoryAdmin.HandleAudit))
	mux.HandleFunc("/api/logs", admin(api.NewLogServer(logBuffer).HandleList))

	// Selbstbedienung: jedes Konto mit mindestens einer Rolle.
	mux.HandleFunc("/api/me/absence", sessionServer.RequireAnyRole(meServer.HandleAbsence))
	mux.HandleFunc("/api/me/groups", sessionServer.RequireAnyRole(meServer.HandleGroups))
	mux.HandleFunc("/api/me/groups/", sessionServer.RequireAnyRole(meServer.HandleGroupActive))

	// Kanäle (enthalten Zugangsdaten), Zertifikat und API-Schlüssel: nur Administratoren.
	mux.HandleFunc("/api/config/channels", admin(configServer.HandleChannels))
	mux.HandleFunc("/api/config/channels/", admin(configServer.HandleChannel))
	mux.HandleFunc("/api/certificate/status", admin(certServer.HandleStatus))
	mux.HandleFunc("/api/certificate/issue", admin(certServer.HandleIssue))
	mux.HandleFunc("/api/certificate/renew", admin(certServer.HandleRenew))
	mux.HandleFunc("/api/apikeys", admin(apiKeysServer.HandleCollection))
	mux.HandleFunc("/api/apikeys/", admin(apiKeysServer.HandleItem))

	mux.HandleFunc("/api/maintenance", rw(maintenanceServer.HandleCollection, allRoles, betrieb))
	mux.HandleFunc("/api/maintenance/", rw(maintenanceServer.HandleItem, allRoles, betrieb))

	mux.HandleFunc("/api/heartbeats", rw(heartbeatsServer.HandleCollection, allRoles, betrieb))
	mux.HandleFunc("/api/heartbeats/", rw(heartbeatsServer.HandleItem, allRoles, betrieb))

	mux.HandleFunc("/api/templates", rw(templatesServer.HandleCollection, allRoles, konfig))
	mux.HandleFunc("/api/templates/", rw(templatesServer.HandleItem, allRoles, konfig))

	mux.HandleFunc("/api/escalation-policies", rw(escalationServer.HandleCollection, allRoles, konfig))
	mux.HandleFunc("/api/escalation-policies/", rw(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/steps"):
			escalationServer.HandleSteps(w, r)
		case strings.Contains(path, "/steps/"):
			escalationServer.HandleStepItem(w, r)
		default:
			escalationServer.HandleItem(w, r)
		}
	}, allRoles, konfig))

	// Webhook-Ziele enthalten URLs/Header mit Zugangsdaten: nur Konfiguration (lesen und ändern).
	mux.HandleFunc("/api/webhook-targets", rw(webhookTargetsServer.HandleCollection, konfig, konfig))
	mux.HandleFunc("/api/webhook-targets/", rw(webhookTargetsServer.HandleItem, konfig, konfig))

	// Inbound channels — unauthenticated (called by SMSEagle / Asterisk dialplan).
	mux.HandleFunc("/api/inbound/smseagle", inboundSMSServer.Handle)
	mux.HandleFunc("/api/inbound/dtmf", inboundDTMFServer.Handle)

	mux.HandleFunc("/api/openapi.yaml", api.HandleOpenAPISpec)
	mux.HandleFunc("/api/docs", api.HandleSwaggerUI)

	mux.HandleFunc("/health", api.HealthHandler(map[string]api.HealthChecker{
		"db": func(ctx context.Context) string { return pool.Ping(ctx) },
		"rules": func(ctx context.Context) string {
			rules, err := ruleStore.List(ctx)
			if err != nil {
				return "error: " + err.Error()
			}
			active := 0
			for _, r := range rules {
				if r.Active {
					active++
				}
			}
			return fmt.Sprintf("ok: %d active", active)
		},
		"event_queue": func(_ context.Context) string {
			used := len(events)
			cap := cap(events)
			pct := used * 100 / cap
			if pct >= 90 {
				return fmt.Sprintf("warn: %d/%d (%.0f%%)", used, cap, float64(pct))
			}
			return fmt.Sprintf("ok: %d/%d", used, cap)
		},
		"notifiers": func(_ context.Context) string {
			if len(notifiers) == 0 {
				return "warn: no notifiers configured"
			}
			channels := make([]string, 0, len(notifiers))
			for ch := range notifiers {
				channels = append(channels, ch)
			}
			return fmt.Sprintf("ok: %s", strings.Join(channels, ","))
		},
	}))

	httpServer := &http.Server{Addr: listenAddr, Handler: api.AccessLog(logger, mux)}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}()

	logger.Info("alarm_core_started", "listen_addr", listenAddr)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("http_server_failed", "error", err.Error())
		os.Exit(1)
	}
}

func runHeartbeatChecker(ctx context.Context, store *db.HeartbeatStore, events chan<- core.Event, logger *slog.Logger) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			expired, err := store.Expired(ctx)
			if err != nil {
				logger.Error("heartbeat_checker_failed", "error", err.Error())
				continue
			}
			for _, h := range expired {
				logger.Warn("heartbeat_expired", "name", h.Name, "last_seen", h.LastSeen)
				events <- core.Event{
					Source:     h.Source,
					Keyword:    h.Keyword,
					Text:       "Heartbeat-Ausfall: " + h.Name + " — kein Signal seit " + formatLastSeen(h.LastSeen),
					ReceivedAt: time.Now(),
				}
				if err := store.MarkAlerted(ctx, h.ID); err != nil {
					logger.Error("heartbeat_mark_alerted_failed", "id", h.ID, "error", err.Error())
				}
			}
		}
	}
}

func formatLastSeen(t *time.Time) string {
	if t == nil {
		return "unbekannt"
	}
	return t.Format("02.01.2006 15:04:05")
}

func bootstrapAdmin(ctx context.Context, users *db.UserStore, logger *slog.Logger) error {
	count, err := users.Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	username := getenv("ALARM_ADMIN_USERNAME", "admin")
	password := os.Getenv("ALARM_ADMIN_PASSWORD")
	generated := false
	if password == "" {
		// Kein Standardpasswort: ohne Vorgabe wird ein zufälliges erzeugt und einmalig ins Log geschrieben.
		password = randomHex(10)
		generated = true
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if _, err := users.Create(ctx, db.CreateParams{Username: username, PasswordHash: hash, Roles: []string{auth.RoleAdmin}}); err != nil {
		return err
	}
	if generated {
		logger.Warn("admin_user_bootstrapped", "username", username, "password", password,
			"msg", "No users existed yet — created the initial admin account with a generated password. Change it via the UI.")
	} else {
		logger.Warn("admin_user_bootstrapped", "username", username,
			"msg", "No users existed yet — created the initial admin account from ALARM_ADMIN_PASSWORD. Change it via the UI.")
	}
	return nil
}

// loadSessionSecret returns the JWT signing secret: ALARM_SESSION_SECRET if set,
// otherwise a random secret persisted in app_settings so sessions survive restarts.
func loadSessionSecret(ctx context.Context, store *db.SettingsStore, logger *slog.Logger) string {
	if v := os.Getenv("ALARM_SESSION_SECRET"); v != "" {
		return v
	}
	if v, ok, err := store.Get(ctx, "session_secret"); err == nil && ok && v != "" {
		return v
	}
	v := randomHex(32)
	if err := store.Set(ctx, "session_secret", v); err != nil {
		logger.Warn("session_secret_not_persisted",
			"msg", "Sitzungsgeheimnis konnte nicht gespeichert werden — gilt nur bis zum Neustart.", "error", err.Error())
	}
	return v
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().String()))
	}
	return hex.EncodeToString(b)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// emailEnvConfig reads the SMTP_* settings from the environment (config.env).
func emailEnvConfig() email.Config {
	return email.Config{
		Host:     os.Getenv("SMTP_HOST"),
		Port:     getenvInt("SMTP_PORT", 587),
		Username: os.Getenv("SMTP_USERNAME"),
		Password: os.Getenv("SMTP_PASSWORD"),
		From:     os.Getenv("SMTP_FROM"),
		TLSMode:  os.Getenv("SMTP_TLS"),
	}
}

// teamsEnvConfig reads TEAMS_WEBHOOK_URL (and optional TEAMS_FORMAT) from the environment.
func teamsEnvConfig() teams.Config {
	return teams.Config{WebhookURL: os.Getenv("TEAMS_WEBHOOK_URL"), Format: os.Getenv("TEAMS_FORMAT")}
}

// emailConfigFromMap converts the settings saved from the UI (channel "email").
func emailConfigFromMap(m map[string]string) email.Config {
	port, err := strconv.Atoi(strings.TrimSpace(m["port"]))
	if err != nil || port <= 0 {
		port = 587
	}
	tlsMode := strings.TrimSpace(m["tls"])
	if tlsMode == "" { // saved before the setting existed: keep the behaviour configured in config.env
		tlsMode = os.Getenv("SMTP_TLS")
	}
	return email.Config{
		Host:     strings.TrimSpace(m["host"]),
		Port:     port,
		Username: strings.TrimSpace(m["username"]),
		Password: m["password"],
		From:     strings.TrimSpace(m["from"]),
		TLSMode:  tlsMode,
	}
}

func buildNotifiers(logger *slog.Logger) map[string]core.Notifier {
	notifiers := make(map[string]core.Notifier)

	if host := os.Getenv("ASTERISK_HOST"); host != "" {
		var synth core.Synthesizer
		if os.Getenv("TTS_ENABLED") == "true" {
			synth = espeak.New(espeak.Config{
				SoundsDir: getenv("ASTERISK_SOUNDS_DIR", "/var/lib/asterisk/sounds/custom"),
				Voice:     getenv("TTS_VOICE", "de"),
				Speed:     getenvInt("TTS_SPEED", 0),
			})
			logger.Info("tts_enabled", "voice", getenv("TTS_VOICE", "de"))
		}
		client := asterisk.New(asterisk.Config{
			Host:            host,
			Port:            getenvInt("ASTERISK_PORT", 5038),
			Username:        os.Getenv("ASTERISK_AMI_USER"),
			Password:        os.Getenv("ASTERISK_AMI_PASSWORD"),
			Announcement:    getenv("ASTERISK_ANNOUNCEMENT", "alarm-announcement"),
			ChannelTemplate: os.Getenv("ASTERISK_CHANNEL_TEMPLATE"),
			Synthesizer:     synth,
			Logger:          logger,
		})
		notifiers[client.Channel()] = client
		logger.Info("notifier_registered", "channel", client.Channel())
	}

	if baseURL := os.Getenv("SMSEAGLE_BASE_URL"); baseURL != "" {
		cfg := smseagle.Config{
			BaseURL:  baseURL,
			Login:    os.Getenv("SMSEAGLE_LOGIN"),
			Password: os.Getenv("SMSEAGLE_PASSWORD"),
			APIKey:   os.Getenv("SMSEAGLE_API_KEY"),
		}
		client := smseagle.New(cfg)
		notifiers[client.Channel()] = client
		logger.Info("notifier_registered", "channel", client.Channel())

		if os.Getenv("SMSEAGLE_VOICE_ENABLED") == "true" {
			voiceClient := smseagle.NewVoice(cfg)
			notifiers[voiceClient.Channel()] = voiceClient
			logger.Info("notifier_registered", "channel", voiceClient.Channel())
		}
	}

	return notifiers
}
