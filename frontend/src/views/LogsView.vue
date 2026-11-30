<template>
  <div>
    <div class="flex items-center justify-between mb-4">
      <h1 class="text-xl font-bold">Log</h1>
    </div>

    <div class="flex gap-1 border-b border-gray-200 dark:border-slate-700 mb-4">
      <button v-for="t in tabs" :key="t.id" @click="setTab(t.id)"
        class="px-3 py-2 text-sm font-medium -mb-px border-b-2 transition-colors"
        :class="tab === t.id ? 'border-ks-600 text-ks-700 dark:text-ks-300 dark:border-ks-400' : 'border-transparent text-gray-500 hover:text-gray-800 dark:text-slate-400 dark:hover:text-slate-200'">
        {{ t.label }}
      </button>
    </div>

    <AuditLog v-if="tab === 'audit'" />

    <template v-else>
      <!-- Filter -->
      <div class="flex flex-wrap items-center gap-2 mb-3">
        <select v-model="level" class="input w-40" @change="load">
          <option value="debug">Debug und höher</option>
          <option value="info">Info und höher</option>
          <option value="warn">Warnungen und Fehler</option>
          <option value="error">Nur Fehler</option>
        </select>
        <select v-model="minutes" class="input w-40" @change="load">
          <option value="0">Gesamter Puffer</option>
          <option value="15">Letzte 15 Minuten</option>
          <option value="60">Letzte Stunde</option>
          <option value="360">Letzte 6 Stunden</option>
          <option value="1440">Letzte 24 Stunden</option>
        </select>
        <select v-model="limit" class="input w-32" @change="load">
          <option value="200">200 Zeilen</option>
          <option value="500">500 Zeilen</option>
          <option value="1000">1000 Zeilen</option>
          <option value="5000">5000 Zeilen</option>
        </select>
        <input v-model="q" class="input w-64" placeholder="Suchen (Meldung, Benutzer, Pfad, Kanal …)" @keyup.enter="load" />
        <button class="btn-ghost" @click="load">Aktualisieren</button>
        <label class="flex items-center gap-1.5 text-sm cursor-pointer">
          <input type="checkbox" v-model="auto" /> Automatisch (5 s)
        </label>
        <button class="btn-ghost ml-auto" @click="download">Herunterladen</button>
      </div>

      <div class="text-xs text-gray-500 dark:text-slate-400 mb-2">
        {{ entries.length }} angezeigt · {{ buffered }} von {{ capacity }} im Puffer (leert sich beim Neustart; dauerhaft im Journal und auf dem zentralen Syslog-Server)
      </div>

      <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ error }}</div>

      <div class="card overflow-hidden p-0">
        <table class="w-full text-sm">
          <thead>
            <tr class="bg-gray-50 dark:bg-slate-700/60 border-b border-gray-200 dark:border-slate-700 text-left">
              <th class="th w-40">Zeit</th>
              <th class="th w-20">Stufe</th>
              <th class="th">Meldung</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
            <template v-for="e in entries" :key="e.id">
              <tr class="hover:bg-gray-50 dark:hover:bg-slate-700/30 cursor-pointer" @click="toggle(e.id)">
                <td class="td text-xs whitespace-nowrap align-top">{{ fmt(e.time) }}</td>
                <td class="td align-top">
                  <span class="badge" :class="levelClass(e.level)">{{ levelLabel(e.level) }}</span>
                </td>
                <td class="td">
                  <div class="font-medium break-all">{{ e.msg }}</div>
                  <div v-if="summary(e)" class="text-xs text-gray-500 dark:text-slate-400 break-all">{{ summary(e) }}</div>
                </td>
              </tr>
              <tr v-if="open.has(e.id)" class="bg-gray-50 dark:bg-slate-800/60">
                <td colspan="3" class="td">
                  <dl class="grid grid-cols-[10rem_1fr] gap-y-0.5 text-xs font-mono">
                    <template v-for="(v, k) in e.attrs" :key="k">
                      <dt class="text-gray-500 dark:text-slate-400">{{ k }}</dt>
                      <dd class="break-all">{{ v }}</dd>
                    </template>
                  </dl>
                </td>
              </tr>
            </template>
            <tr v-if="!entries.length">
              <td colspan="3" class="td text-center text-gray-400">Keine Meldungen für diesen Filter</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { apiClient } from '../api/index.js'
import AuditLog from '../components/users/AuditLog.vue'

const route = useRoute()
const router = useRouter()
const tabs = [
  { id: 'app', label: 'Anwendung' },
  { id: 'audit', label: 'Benutzer & Anmeldungen' },
]
// Reiter in der URL (?tab=audit): die Kontexthilfe (F1) folgt dem Reiter
const tab = computed(() => (route.query.tab === 'audit' ? 'audit' : 'app'))
function setTab(id) { router.replace({ query: id === 'app' ? {} : { tab: id } }) }

const level = ref('info')
const minutes = ref('0')
const limit = ref('500')
const q = ref('')
const auto = ref(false)
const entries = ref([])
const buffered = ref(0)
const capacity = ref(0)
const error = ref('')
const open = ref(new Set())
let timer = null

const params = () => ({ level: level.value, minutes: minutes.value, limit: limit.value, q: q.value })
const fmt = (ts) => new Date(ts).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'medium' })
const LEVEL_LABEL = { debug: 'Debug', info: 'Info', warn: 'Warnung', error: 'Fehler' }
const levelLabel = (l) => LEVEL_LABEL[l] ?? l
const levelClass = (l) => ({
  error: 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300',
  warn: 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300',
  info: 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300',
  debug: 'bg-gray-100 text-gray-600 dark:bg-slate-700 dark:text-slate-300',
}[l] ?? 'bg-gray-100 text-gray-600')

// Eine Zeile mit den wichtigsten Feldern; alle Felder stehen im aufgeklappten Detail.
function summary(e) {
  const keys = ['user', 'ip', 'channel', 'rule', 'error', 'err']
  return keys.filter((k) => e.attrs?.[k]).map((k) => `${k}=${e.attrs[k]}`).join('  ')
}
function toggle(id) {
  const s = new Set(open.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  open.value = s
}

async function load() {
  if (tab.value !== 'app') return
  error.value = ''
  try {
    const res = await apiClient.get('/api/logs', { params: params() })
    entries.value = res.data.entries
    buffered.value = res.data.buffered
    capacity.value = res.data.capacity
  } catch (e) {
    error.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Log konnte nicht geladen werden'
  }
}

async function download() {
  const res = await apiClient.get('/api/logs', { params: { ...params(), format: 'text' }, responseType: 'blob' })
  const url = URL.createObjectURL(res.data)
  const a = document.createElement('a')
  a.href = url
  a.download = `alarm-core-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '')}.log`
  a.click()
  URL.revokeObjectURL(url)
}

function startStop() {
  clearInterval(timer)
  timer = auto.value ? setInterval(load, 5000) : null
}
watch(auto, startStop)
watch(tab, (t) => { if (t === 'app') load() })
onMounted(load)
onUnmounted(() => clearInterval(timer))
</script>
