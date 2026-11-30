#!/bin/bash
# Erneuert das alarmserver-Zertifikat (acme.sh unter /opt/alarmserver/acme, laeuft als User alarmserver),
# wenn es in < CERT_MIN_DAYS Tagen ablaeuft. Nginx laedt der Path-Unit alarmserver-cert-reload.path neu.
set -u
ACME_HOME=/opt/alarmserver/acme
CERT=/etc/ssl/alarmserver/fullchain.pem
# Domain: ALARMSERVER_DOMAIN oder der CN des installierten Zertifikats
DOMAIN="${ALARMSERVER_DOMAIN:-$(openssl x509 -noout -subject -in "$CERT" 2>/dev/null | sed -n 's/.*CN *= *//p')}"
[ -n "$DOMAIN" ] || { echo "Domain unbekannt (ALARMSERVER_DOMAIN setzen)"; exit 1; }
MIN_DAYS="${CERT_MIN_DAYS:-30}"
log() { logger -t alarmserver-cert-renew "$*"; echo "$*"; }
if openssl x509 -checkend $((MIN_DAYS*86400)) -noout -in "$CERT" >/dev/null 2>&1; then
  log "Zertifikat noch mehr als ${MIN_DAYS} Tage gueltig ($(openssl x509 -enddate -noout -in $CERT)), nichts zu tun"
  exit 0
fi
before=$(openssl x509 -serial -noout -in "$CERT")
log "Erneuerung startet"
out=$("$ACME_HOME/acme.sh" --home "$ACME_HOME" --renew -d "$DOMAIN" --force --ecc --cert-home "$ACME_HOME/certs" 2>&1); rc=$?
echo "$out" | tail -15
if [ $rc -ne 0 ]; then log "FEHLER: acme.sh --renew rc=$rc"; exit 1; fi
after=$(openssl x509 -serial -noout -in "$CERT")
if [ "$before" = "$after" ]; then log "FEHLER: Zertifikat auf der Platte nicht aktualisiert"; exit 1; fi
log "OK: neues Zertifikat $(openssl x509 -enddate -noout -in $CERT), SAN: $(openssl x509 -noout -ext subjectAltName -in $CERT | tail -1 | tr -s ' ')"
