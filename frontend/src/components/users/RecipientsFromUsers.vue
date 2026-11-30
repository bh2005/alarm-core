<template>
  <div class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="$emit('close')">
    <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-5xl max-h-[88vh] flex flex-col">
      <h2 class="text-lg font-bold mb-1">Empfänger aus Benutzern übernehmen</h2>
      <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">
        Wählen Sie angemeldete Benutzer (Active Directory oder lokal). Name, E-Mail und Rufnummern werden aus dem Profil vorbelegt und können geändert werden.
        Der Benutzer wird mit dem neuen Empfänger verknüpft (nötig für „Mein Bereich“). Existiert schon ein Empfänger mit gleicher E-Mail oder Mobilnummer, wird verknüpft statt doppelt angelegt.
      </p>

      <div v-if="!results" class="flex flex-col min-h-0 flex-1">
        <div class="flex items-center gap-3 mb-2">
          <input v-model="q" class="input w-64" placeholder="Suchen (Name, Benutzer, E-Mail)" />
          <label class="flex items-center gap-1.5 text-sm cursor-pointer">
            <input type="checkbox" v-model="onlyFree" /> nur noch nicht übernommene
          </label>
          <span class="ml-auto text-xs text-gray-500 dark:text-slate-400">{{ selectedCount }} ausgewählt</span>
        </div>

        <div class="overflow-y-auto border border-gray-200 dark:border-slate-700 rounded-lg flex-1 min-h-[12rem]">
          <table class="w-full text-sm">
            <thead class="sticky top-0 bg-gray-50 dark:bg-slate-700">
              <tr class="text-left">
                <th class="th w-8"><input type="checkbox" :checked="allVisibleSelected" @change="toggleAll($event.target.checked)" title="Alle sichtbaren auswählen" /></th>
                <th class="th">Benutzer</th>
                <th class="th">Vorname</th>
                <th class="th">Nachname</th>
                <th class="th">Voice</th>
                <th class="th">Mobile (SMS)</th>
                <th class="th">E-Mail</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
              <tr v-for="u in visible" :key="u.id" :class="u.recipient_id ? 'opacity-60' : ''">
                <td class="td"><input type="checkbox" :disabled="!!u.recipient_id || !u.active" v-model="sel[u.id]" /></td>
                <td class="td">
                  <div class="font-medium">{{ u.username }}</div>
                  <span class="badge" :class="u.source === 'ldap' ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300' : 'bg-gray-100 text-gray-700 dark:bg-slate-700 dark:text-slate-200'">{{ u.source === 'ldap' ? 'AD' : 'lokal' }}</span>
                  <span v-if="!u.active" class="badge bg-gray-100 text-gray-500 ml-1">gesperrt</span>
                </td>
                <template v-if="u.recipient_id">
                  <td colspan="5" class="td text-xs text-gray-500 dark:text-slate-400">bereits übernommen als Empfänger „{{ u.recipient_name || ('#' + u.recipient_id) }}“</td>
                </template>
                <template v-else>
                  <td class="td"><input v-model="rows[u.id].first_name" class="input py-0.5 text-xs" :class="missing(u, 'first_name')" /></td>
                  <td class="td"><input v-model="rows[u.id].last_name" class="input py-0.5 text-xs" :class="missing(u, 'last_name')" /></td>
                  <td class="td"><input v-model="rows[u.id].voice" class="input py-0.5 text-xs font-mono" /></td>
                  <td class="td"><input v-model="rows[u.id].mobile" class="input py-0.5 text-xs font-mono" placeholder="für SMS nötig" /></td>
                  <td class="td"><input v-model="rows[u.id].email" class="input py-0.5 text-xs" /></td>
                </template>
              </tr>
              <tr v-if="!visible.length"><td colspan="7" class="td text-center text-gray-400">Keine Benutzer</td></tr>
            </tbody>
          </table>
        </div>

        <!-- Gruppen mit Rolle -->
        <div class="mt-3">
          <div class="text-sm font-medium mb-1">Gleich in Gruppen aufnehmen (gilt für alle Ausgewählten)</div>
          <div class="flex flex-wrap gap-x-5 gap-y-1.5">
            <div v-for="g in groups" :key="g.id" class="flex items-center gap-1.5 text-sm">
              <input type="checkbox" :id="'g' + g.id" v-model="mem[g.id].on" />
              <label :for="'g' + g.id" class="cursor-pointer">{{ g.name }}</label>
              <select v-model="mem[g.id].role" class="input py-0 text-xs w-28" :disabled="!mem[g.id].on">
                <option value="user">Benutzer</option>
                <option value="admin">Admin</option>
              </select>
            </div>
            <span v-if="!groups.length" class="text-xs text-gray-400">Noch keine Gruppen</span>
          </div>
          <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">
            „Admin“ darf die Gruppe bearbeiten und ihre Mitglieder verwalten; „Benutzer“ wird nur alarmiert und kann sich selbst aktiv/inaktiv setzen. Unterschiedliche Rollen je Gruppe pro Person lassen sich danach unter <em>Mitglieder</em> einstellen.
          </p>
        </div>

        <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mt-3">{{ error }}</div>
        <div class="flex justify-end gap-2 pt-3">
          <button class="btn-ghost" @click="$emit('close')">Abbrechen</button>
          <button class="btn-primary" :disabled="!selectedCount || busy" @click="submit">{{ busy ? 'Übernehme …' : `Übernehmen (${selectedCount})` }}</button>
        </div>
      </div>

      <!-- Ergebnis -->
      <div v-else class="flex flex-col min-h-0 flex-1">
        <div class="overflow-y-auto border border-gray-200 dark:border-slate-700 rounded-lg flex-1">
          <table class="w-full text-sm">
            <thead class="bg-gray-50 dark:bg-slate-700"><tr class="text-left"><th class="th">Benutzer</th><th class="th">Ergebnis</th><th class="th">Hinweis</th></tr></thead>
            <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
              <tr v-for="r in results" :key="r.user_id + r.status">
                <td class="td font-medium">{{ r.username || ('#' + r.user_id) }}</td>
                <td class="td">
                  <span class="badge" :class="{ 'bg-green-100 text-green-700': r.status === 'created', 'bg-blue-100 text-blue-700': r.status === 'linked', 'bg-amber-100 text-amber-700': r.status === 'skipped' }">
                    {{ { created: 'angelegt', linked: 'verknüpft', skipped: 'übersprungen' }[r.status] }}
                  </span>
                </td>
                <td class="td text-xs text-gray-600 dark:text-slate-300">{{ r.message }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="flex justify-end pt-3"><button class="btn-primary" @click="$emit('done')">Fertig</button></div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { apiClient } from '../../api/index.js'

const props = defineProps({ groups: { type: Array, default: () => [] } })
defineEmits(['close', 'done'])

const users = ref([])
const rows = reactive({})   // user id -> editierbare Empfängerfelder
const sel = reactive({})    // user id -> ausgewählt
const mem = reactive({})    // group id -> { on, role }
const q = ref('')
const onlyFree = ref(true)
const error = ref('')
const busy = ref(false)
const results = ref(null)

props.groups.forEach((g) => { mem[g.id] = { on: false, role: 'user' } })

const visible = computed(() => {
  const n = q.value.trim().toLowerCase()
  return users.value.filter((u) => {
    if (onlyFree.value && u.recipient_id) return false
    if (!n) return true
    return [u.username, u.full_name, u.email, u.first_name, u.last_name].some((x) => (x || '').toLowerCase().includes(n))
  })
})
const selectable = computed(() => visible.value.filter((u) => !u.recipient_id && u.active))
const selectedCount = computed(() => users.value.filter((u) => sel[u.id] && !u.recipient_id).length)
const allVisibleSelected = computed(() => selectable.value.length > 0 && selectable.value.every((u) => sel[u.id]))
function toggleAll(on) { selectable.value.forEach((u) => { sel[u.id] = on }) }
// Pflichtfelder (ohne Namen kann kein Empfänger angelegt werden) rot markieren
const missing = (u, f) => (!rows[u.id]?.[f] ? 'border-red-400' : '')

async function load() {
  try {
    const res = await apiClient.get('/api/recipients/candidates')
    users.value = res.data.users
    res.data.users.forEach((u) => {
      rows[u.id] = { first_name: u.first_name, last_name: u.last_name, voice: u.voice, mobile: u.mobile, email: u.email }
    })
  } catch (e) {
    error.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Benutzer konnten nicht geladen werden'
  }
}

async function submit() {
  busy.value = true
  error.value = ''
  try {
    const items = users.value.filter((u) => sel[u.id] && !u.recipient_id).map((u) => ({ user_id: u.id, ...rows[u.id] }))
    const memberships = Object.entries(mem).filter(([, m]) => m.on).map(([gid, m]) => ({ group_id: Number(gid), role: m.role }))
    const res = await apiClient.post('/api/recipients/from-users', { items, memberships })
    results.value = res.data.results
  } catch (e) {
    error.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Übernahme fehlgeschlagen'
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
