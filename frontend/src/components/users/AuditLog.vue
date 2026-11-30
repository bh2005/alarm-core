<template>
  <div>
    <div class="flex flex-wrap items-center gap-2 mb-3">
      <input v-model="q" class="input w-64" placeholder="Suchen (Benutzer, Ziel, Detail)" @keyup.enter="load" />
      <select v-model="action" class="input w-56" @change="load">
        <option value="">Alle Aktionen</option>
        <option v-for="(label, key) in ACTIONS" :key="key" :value="key">{{ label }}</option>
      </select>
      <button class="btn-ghost" @click="load">Aktualisieren</button>
      <span class="text-xs text-gray-500 dark:text-slate-400 ml-auto">{{ entries.length }} Einträge (neueste zuerst, maximal 200)</span>
    </div>

    <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ error }}</div>

    <div class="card overflow-hidden p-0">
      <table class="w-full text-sm">
        <thead>
          <tr class="bg-gray-50 dark:bg-slate-700/60 border-b border-gray-200 dark:border-slate-700 text-left">
            <th class="th">Zeit</th>
            <th class="th">Von</th>
            <th class="th">Aktion</th>
            <th class="th">Ziel</th>
            <th class="th">Detail</th>
            <th class="th">Adresse</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
          <tr v-for="e in entries" :key="e.id" class="hover:bg-gray-50 dark:hover:bg-slate-700/30">
            <td class="td text-xs whitespace-nowrap">{{ fmt(e.at) }}</td>
            <td class="td">{{ e.actor || '–' }}</td>
            <td class="td">
              <span class="badge" :class="bad(e.action) ? 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300' : 'bg-gray-100 text-gray-700 dark:bg-slate-700 dark:text-slate-200'">
                {{ ACTIONS[e.action] || e.action }}
              </span>
            </td>
            <td class="td">{{ e.target || '–' }}</td>
            <td class="td text-xs text-gray-600 dark:text-slate-300">{{ e.detail }}</td>
            <td class="td text-xs text-gray-500 dark:text-slate-400">{{ e.ip }}</td>
          </tr>
          <tr v-if="!entries.length">
            <td colspan="6" class="td text-center text-gray-400">Keine Einträge</td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { apiClient } from '../../api/index.js'

const ACTIONS = {
  login: 'Anmeldung',
  login_failed: 'Anmeldung fehlgeschlagen',
  login_blocked: 'Anmeldung gesperrt (zu viele Versuche)',
  password_change: 'Eigenes Passwort geändert',
  password_change_failed: 'Passwortwechsel fehlgeschlagen',
  password_reset: 'Passwort zurückgesetzt',
  user_create: 'Benutzer angelegt',
  user_delete: 'Benutzer gelöscht',
  user_activate: 'Benutzer entsperrt',
  user_deactivate: 'Benutzer gesperrt',
  roles_change: 'Rollen geändert',
  sessions_revoke: 'Sitzungen beendet',
  profile_change: 'Profil geändert',
  recipient_link: 'Teilnehmer verknüpft',
  ldap_config: 'AD/LDAP-Einstellungen',
  ldap_test: 'AD/LDAP-Verbindungstest',
}
const BAD = ['login_failed', 'login_blocked', 'password_change_failed', 'user_delete', 'user_deactivate']

const entries = ref([])
const q = ref('')
const action = ref('')
const error = ref('')

const bad = (a) => BAD.includes(a)
const fmt = (ts) => new Date(ts).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'medium' })

async function load() {
  error.value = ''
  try {
    const res = await apiClient.get('/api/audit/users', { params: { q: q.value, action: action.value, limit: 200 } })
    entries.value = res.data.entries
  } catch (e) {
    error.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Audit konnte nicht geladen werden'
  }
}

onMounted(load)
</script>
