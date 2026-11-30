<template>
  <div class="max-w-2xl space-y-4">
    <h1 class="text-xl font-bold mb-2">Zertifikat</h1>

    <div class="card">
      <div class="flex items-center justify-between mb-3">
        <span class="font-semibold text-sm">TLS-Zertifikat (ACME · interne step-CA)</span>
        <button class="btn-ghost text-xs py-1 px-2" @click="loadStatus">↻ Aktualisieren</button>
      </div>

      <div v-if="loading" class="text-gray-400 py-6 text-center text-sm">Laden…</div>
      <div v-else-if="status" class="space-y-1">
        <div class="flex text-xs gap-2">
          <span class="text-gray-400 dark:text-slate-500 w-32 flex-shrink-0">CA-URL</span>
          <span class="font-mono break-all text-gray-700 dark:text-slate-300">{{ status.ca_url }}</span>
        </div>
        <template v-if="status.cert_exists">
          <div class="flex text-xs gap-2">
            <span class="text-gray-400 dark:text-slate-500 w-32 flex-shrink-0">Domain</span>
            <span class="font-mono text-gray-700 dark:text-slate-200">{{ status.domain }}</span>
          </div>
          <div class="flex text-xs gap-2">
            <span class="text-gray-400 dark:text-slate-500 w-32 flex-shrink-0">Aussteller</span>
            <span class="font-mono break-all text-gray-700 dark:text-slate-300">{{ status.issuer }}</span>
          </div>
          <div class="flex text-xs gap-2 items-center">
            <span class="text-gray-400 dark:text-slate-500 w-32 flex-shrink-0">Gültig bis</span>
            <span class="font-mono text-gray-700 dark:text-slate-200">{{ status.not_after }}</span>
            <span v-if="status.days_remaining !== undefined" class="badge" :class="badgeClass">
              {{ status.days_remaining >= 0 ? `noch ${status.days_remaining} Tage` : 'abgelaufen' }}
            </span>
          </div>
        </template>
        <p v-else class="text-sm text-gray-400 italic pt-1">Noch kein Zertifikat ausgestellt.</p>
        <p v-if="!status.acme_sh_available" class="text-xs text-amber-600 dark:text-amber-400 pt-1">
          acme.sh wurde auf dem Server nicht gefunden — den acme.sh-Client unter /opt/alarmserver/acme auf dem Host installieren.
        </p>
      </div>
    </div>

    <div class="card">
      <span class="font-semibold text-sm block mb-3">Zertifikat anfordern / erneuern</span>
      <form @submit.prevent="issue" class="space-y-3">
        <div>
          <label class="label">Domain (CN)</label>
          <input v-model="domain" class="input font-mono" placeholder="alarm.example.org" />
        </div>
        <div>
          <label class="label">ACME-CA-URL</label>
          <input v-model="caUrl" class="input font-mono" placeholder="https://ca.example.org/acme/acme/directory" />
        </div>
        <div>
          <label class="label">Account-E-Mail</label>
          <input v-model="email" class="input font-mono" placeholder="admin@example.org" />
        </div>
        <div class="flex items-center gap-2 pt-1 flex-wrap">
          <button type="submit" class="btn-primary" :disabled="busy || !domain || !caUrl">
            {{ issuing ? 'Fordere an…' : 'Zertifikat anfordern' }}
          </button>
          <button type="button" class="btn-ghost" :disabled="busy || !status?.cert_exists" @click="renew">
            {{ renewing ? 'Erneuere…' : 'Jetzt erneuern' }}
          </button>
        </div>
        <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 dark:bg-red-900/20 dark:border-red-800 dark:text-red-400">{{ error }}</div>
        <p v-if="ok" class="text-sm text-green-600 dark:text-green-400 font-medium">✓ Erfolgreich — Nginx wurde neu geladen</p>
      </form>
    </div>

    <pre v-if="log" class="bg-gray-900 text-green-400 text-xs rounded-lg p-3 overflow-x-auto whitespace-pre-wrap max-h-64 overflow-y-auto">{{ log }}</pre>

    <div class="bg-amber-50 dark:bg-amber-900/20 border border-amber-200 dark:border-amber-800/40 rounded-lg px-4 py-3 text-sm text-amber-800 dark:text-amber-300">
      Ausstellung läuft per ACME HTTP-01 über einen eigenen Webroot (<code class="font-mono">/var/www/acme-challenge</code>),
      getrennt vom eigentlichen SPA-Root — Nginx wird nach Erfolg automatisch neu geladen.
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { apiClient } from '../api/index.js'

const status   = ref(null)
const loading  = ref(true)
const domain   = ref('')
const email    = ref('')
const caUrl    = ref('')
const issuing  = ref(false)
const renewing = ref(false)
const ok       = ref(false)
const error    = ref('')
const log      = ref('')

const busy = computed(() => issuing.value || renewing.value)

const badgeClass = computed(() => {
  const d = status.value?.days_remaining
  if (d === undefined || d === null) return ''
  if (d <= 7)  return 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
  if (d <= 30) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/40 dark:text-yellow-300'
  return 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300'
})

async function loadStatus() {
  loading.value = true
  try {
    const res = await apiClient.get('/api/certificate/status')
    status.value = res.data
    if (res.data.domain) domain.value = res.data.domain
    if (res.data.ca_url && !caUrl.value) caUrl.value = res.data.ca_url
  } catch {
    status.value = null
  } finally {
    loading.value = false
  }
}

async function issue() {
  error.value = ''; ok.value = false; log.value = ''; issuing.value = true
  try {
    const res = await apiClient.post('/api/certificate/issue', {
      domain: domain.value.trim(),
      email: email.value.trim() || undefined,
      ca_url: caUrl.value.trim() || undefined,
    })
    ok.value = true
    log.value = res.data.log || ''
    await loadStatus()
  } catch (e) {
    error.value = e.response?.data || 'Zertifikat-Anforderung fehlgeschlagen'
    log.value = typeof e.response?.data === 'string' ? e.response.data : ''
  } finally {
    issuing.value = false
  }
}

async function renew() {
  error.value = ''; ok.value = false; log.value = ''; renewing.value = true
  try {
    const res = await apiClient.post('/api/certificate/renew')
    ok.value = true
    log.value = res.data.log || ''
    await loadStatus()
  } catch (e) {
    error.value = e.response?.data || 'Erneuerung fehlgeschlagen'
    log.value = typeof e.response?.data === 'string' ? e.response.data : ''
  } finally {
    renewing.value = false
  }
}

onMounted(loadStatus)
</script>
