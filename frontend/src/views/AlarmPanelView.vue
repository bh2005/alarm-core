<template>
  <div>
    <div class="flex items-center justify-between mb-1">
      <h1 class="text-xl font-bold">Alarmbedienfeld</h1>
      <router-link v-if="auth.canManageAlarms" to="/alarms" class="btn-ghost text-sm">Alarme verwalten</router-link>
    </div>
    <p class="text-sm text-gray-500 dark:text-slate-400 mb-4">
      Alarme per Knopfdruck auslösen.
      <span v-if="admin">Als Administrator sehen Sie alle Alarme.</span>
      <span v-else>Sie sehen die Alarme der Gruppen, in denen Sie Mitglied sind.</span>
    </p>

    <!-- Rückmeldung -->
    <div v-if="done" class="rounded-lg border border-green-300 dark:border-green-700 bg-green-50 dark:bg-green-900/30 text-green-800 dark:text-green-200 px-4 py-3 mb-4 flex items-center justify-between">
      <div><strong>Alarm „{{ done.alarm }}“ ausgelöst</strong> — Gruppe {{ done.group }} wird benachrichtigt ({{ done.time }}).</div>
      <router-link to="/events" class="underline text-sm whitespace-nowrap ml-4">Event-Log ansehen</router-link>
    </div>
    <div v-if="error" class="rounded-lg border border-red-300 dark:border-red-700 bg-red-50 dark:bg-red-900/30 text-red-700 dark:text-red-200 px-4 py-3 mb-4">{{ error }}</div>

    <div v-if="loading" class="text-gray-400 py-10 text-center">Laden…</div>

    <template v-else>
      <div v-if="!alarms.length" class="card text-center py-10 text-sm text-gray-500 dark:text-slate-400">
        <template v-if="!admin && !linked">
          Ihr Benutzerkonto ist noch nicht mit einem Empfänger verknüpft, deshalb gehören Sie zu keiner Alarmgruppe.
          Ein Administrator kann das unter <strong>Gruppen & Empfänger → Aus Benutzern übernehmen</strong> einrichten.
        </template>
        <template v-else-if="auth.canManageAlarms">
          Es gibt noch keine Alarme. <router-link to="/alarms/new" class="text-ks-600 dark:text-ks-300 underline">Mit dem Assistenten einen neuen Alarm anlegen →</router-link>
        </template>
        <template v-else>Für Ihre Gruppen ist noch kein Alarm eingerichtet. Wenden Sie sich an einen Administrator.</template>
      </div>

      <div v-else class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-4">
        <button v-for="a in alarms" :key="a.id" type="button"
          class="rounded-xl shadow p-5 text-left transition focus:outline-none focus:ring-4 focus:ring-offset-2 disabled:opacity-50 disabled:cursor-not-allowed"
          :class="colorClass(a.color)" :disabled="!a.rule_active || busyId === a.id || cool[a.id]" @click="press(a)">
          <div class="flex items-start justify-between gap-2">
            <div class="text-lg font-bold leading-tight">{{ a.name }}</div>
            <svg class="w-6 h-6 flex-shrink-0 opacity-80" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M15 17h5l-1.405-1.405A2.032 2.032 0 0118 14.158V11a6.002 6.002 0 00-4-5.659V5a2 2 0 10-4 0v.341C7.67 6.165 6 8.388 6 11v3.159c0 .538-.214 1.055-.595 1.436L4 17h5m6 0v1a3 3 0 11-6 0v-1m6 0H9"/></svg>
          </div>
          <div v-if="a.description" class="text-sm opacity-90 mt-1">{{ a.description }}</div>
          <div class="text-xs mt-3 opacity-80">Gruppe: {{ a.group_name }}</div>
          <div v-if="!a.rule_active" class="text-xs mt-1 font-semibold">⚠ keine aktive Regel — nicht auslösbar</div>
          <div v-else-if="cool[a.id]" class="text-xs mt-1 font-semibold">ausgelöst …</div>
        </button>
      </div>

      <!-- Letzte Auslösungen -->
      <div v-if="recent.length" class="card mt-6">
        <h2 class="text-sm font-semibold mb-2">Zuletzt manuell ausgelöst</h2>
        <table class="w-full text-sm">
          <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
            <tr v-for="e in recent" :key="e.id">
              <td class="td text-xs whitespace-nowrap">{{ fmt(e.received_at) }}</td>
              <td class="td font-medium">{{ nameOf(e.keyword) }}</td>
              <td class="td text-xs text-gray-500 dark:text-slate-400">{{ e.target_group }}</td>
              <td class="td">
                <span class="badge" :class="statusClass(e.status, e.error_detail)" :title="e.error_detail || ''">{{ statusLabel(e.status, e.error_detail) }}</span>
                <span v-if="e.acknowledged" class="badge bg-green-100 text-green-700 ml-1">quittiert</span>
              </td>
              <td class="td text-xs text-gray-500 dark:text-slate-400">{{ triggeredBy(e) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- Sicherheitsabfrage -->
    <div v-if="pending" class="fixed inset-0 bg-gray-900/60 flex items-center justify-center z-50 p-4" @click.self="pending = null">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-6 w-full max-w-md border-t-8" :class="borderClass(pending.color)">
        <h2 class="text-xl font-bold mb-1">Alarm „{{ pending.name }}“ auslösen?</h2>
        <p class="text-sm text-gray-600 dark:text-slate-300 mb-3">
          Die Gruppe <strong>{{ pending.group_name }}</strong> wird sofort benachrichtigt. Das lässt sich nicht zurücknehmen.
        </p>
        <div v-if="pending.message" class="text-sm bg-gray-50 dark:bg-slate-700 rounded-lg px-3 py-2 mb-3"><span class="text-xs text-gray-500 dark:text-slate-400">Text:</span><br />{{ pending.message }}</div>
        <label class="label">Zusatztext (optional)</label>
        <textarea v-model="extra" rows="2" maxlength="500" class="input mb-4" placeholder="z. B. Ort, Lage, Hinweise für die Alarmierten"></textarea>
        <div class="flex justify-end gap-2">
          <button class="btn-ghost" @click="pending = null">Abbrechen</button>
          <button class="btn-primary !bg-red-600 hover:!bg-red-700" :disabled="busyId === pending.id" @click="fire(pending)">Alarm auslösen</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { apiClient } from '../api/index.js'
import { useAuthStore } from '../stores/auth.js'

const auth = useAuthStore()
const alarms = ref([])
const admin = ref(false)
const linked = ref(true)
const loading = ref(true)
const error = ref('')
const done = ref(null)
const pending = ref(null)
const extra = ref('')
const busyId = ref(null)
const cool = reactive({})
const events = ref([])
let timer = null

const COLORS = {
  red: 'bg-red-600 hover:bg-red-700 text-white focus:ring-red-400',
  orange: 'bg-orange-500 hover:bg-orange-600 text-white focus:ring-orange-300',
  yellow: 'bg-yellow-400 hover:bg-yellow-500 text-gray-900 focus:ring-yellow-300',
  blue: 'bg-blue-600 hover:bg-blue-700 text-white focus:ring-blue-400',
  gray: 'bg-gray-600 hover:bg-gray-700 text-white focus:ring-gray-400',
}
const BORDERS = { red: 'border-red-600', orange: 'border-orange-500', yellow: 'border-yellow-400', blue: 'border-blue-600', gray: 'border-gray-600' }
const colorClass = (c) => COLORS[c] ?? COLORS.red
const borderClass = (c) => BORDERS[c] ?? BORDERS.red

const fmt = (ts) => new Date(ts).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'medium' })
const errText = (e, fb) => (typeof e.response?.data === 'string' ? e.response.data.trim() : fb)
const nameOf = (kw) => alarms.value.find((a) => a.keyword === kw)?.name ?? kw
const STATUS = { DISPATCHED: 'versendet', ERROR: 'Fehler', NO_MATCH: 'keine Regel', MAINTENANCE: 'Wartungsfenster' }
// Mit Fehlerdetail ist "versendet" nur teilweise richtig (ein Kanal ist gescheitert)
const statusLabel = (s, detail) => (s === 'DISPATCHED' && detail ? 'teilweise versendet' : (STATUS[s] ?? s))
const statusClass = (s, detail) => ({
  DISPATCHED: detail
    ? 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
    : 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300',
  ERROR: 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300',
  NO_MATCH: 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300',
  MAINTENANCE: 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300',
}[s] ?? 'bg-gray-100 text-gray-600')
const triggeredBy = (e) => {
  try { return (typeof e.raw_payload === 'string' ? JSON.parse(e.raw_payload) : e.raw_payload)?.triggered_by_name ?? '' } catch { return '' }
}
const recent = computed(() => events.value.filter((e) => e.source === 'MANUAL').slice(0, 6))

async function load() {
  try {
    const res = await apiClient.get('/api/alarms/panel')
    alarms.value = res.data.alarms
    admin.value = res.data.admin
    linked.value = res.data.linked
  } catch (e) {
    error.value = errText(e, 'Alarme konnten nicht geladen werden')
  } finally {
    loading.value = false
  }
  loadEvents()
}
async function loadEvents() {
  try { events.value = (await apiClient.get('/api/events/log', { params: { limit: 60 } })).data.events } catch { /* Log ist nur Zusatz */ }
}

function press(a) {
  error.value = ''
  done.value = null
  if (a.confirm) {
    extra.value = ''
    pending.value = a
  } else {
    fire(a)
  }
}

async function fire(a) {
  busyId.value = a.id
  error.value = ''
  try {
    const res = await apiClient.post(`/api/alarms/${a.id}/trigger`, { text: extra.value })
    done.value = { alarm: res.data.alarm, group: res.data.group, time: new Date().toLocaleTimeString('de-DE') }
    cool[a.id] = true
    setTimeout(() => { cool[a.id] = false }, 6000)
    pending.value = null
    extra.value = ''
    setTimeout(loadEvents, 2500)
  } catch (e) {
    pending.value = null
    error.value = errText(e, 'Der Alarm konnte nicht ausgelöst werden')
  } finally {
    busyId.value = null
  }
}

onMounted(() => { load(); timer = setInterval(loadEvents, 15000) })
onUnmounted(() => clearInterval(timer))
</script>
