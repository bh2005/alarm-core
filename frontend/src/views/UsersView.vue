<template>
  <div>
    <div class="flex items-center justify-between mb-4">
      <h1 class="text-xl font-bold">Benutzer <span v-if="tab === 'users'" class="ml-2 text-sm font-normal text-gray-400 dark:text-slate-500">{{ users.length }}</span></h1>
      <button v-if="tab === 'users'" class="btn-primary" @click="openCreate">+ Benutzer</button>
    </div>

    <!-- Reiter -->
    <div class="flex gap-1 border-b border-gray-200 dark:border-slate-700 mb-4">
      <button v-for="t in tabs" :key="t.id" @click="setTab(t.id)"
        class="px-3 py-2 text-sm font-medium -mb-px border-b-2 transition-colors"
        :class="tab === t.id ? 'border-ks-600 text-ks-700 dark:text-ks-300 dark:border-ks-400' : 'border-transparent text-gray-500 hover:text-gray-800 dark:text-slate-400 dark:hover:text-slate-200'">
        {{ t.label }}
      </button>
    </div>

    <!-- Benutzer -->
    <template v-if="tab === 'users'">
      <div v-if="loadError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ loadError }}</div>
      <div class="card overflow-hidden p-0">
        <table class="w-full text-sm">
          <thead>
            <tr class="bg-gray-50 dark:bg-slate-700/60 border-b border-gray-200 dark:border-slate-700 text-left">
              <th class="th">Benutzer</th>
              <th class="th">Quelle</th>
              <th class="th">Rollen</th>
              <th class="th">Teilnehmer</th>
              <th class="th">Letzte Anmeldung</th>
              <th class="th text-center">Aktiv</th>
              <th class="th w-44"></th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
            <tr v-for="u in users" :key="u.id" class="hover:bg-gray-50 dark:hover:bg-slate-700/30">
              <td class="td">
                <div class="font-medium">{{ u.username }}</div>
                <div v-if="u.full_name || u.email" class="text-xs text-gray-500 dark:text-slate-400">{{ [u.full_name, u.email].filter(Boolean).join(' · ') }}</div>
              </td>
              <td class="td">
                <span class="badge" :class="u.source === 'ldap' ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300' : 'bg-gray-100 text-gray-700 dark:bg-slate-700 dark:text-slate-200'">
                  {{ u.source === 'ldap' ? 'AD' : 'lokal' }}
                </span>
              </td>
              <td class="td">
                <div class="flex flex-wrap gap-1">
                  <span v-for="r in u.roles" :key="r" class="badge bg-ks-50 text-ks-700 dark:bg-slate-700 dark:text-ks-300">{{ roleLabel(r) }}</span>
                  <span v-if="!u.roles.length" class="badge bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300" title="Das Konto kann sich anmelden, sieht aber nur den Hinweis zur Freischaltung">ohne Rechte</span>
                </div>
              </td>
              <td class="td">
                <select class="input py-0.5 text-xs" :value="u.recipient_id ?? ''" @change="setRecipient(u, $event.target.value)">
                  <option value="">– nicht verknüpft –</option>
                  <option v-for="r in recipients" :key="r.id" :value="r.id">{{ r.last_name }}, {{ r.first_name }}</option>
                </select>
              </td>
              <td class="td text-xs text-gray-500 dark:text-slate-400">{{ fmt(u.last_login) }}</td>
              <td class="td text-center">
                <button class="badge cursor-pointer" :class="u.active ? 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300' : 'bg-gray-100 text-gray-500 dark:bg-slate-700 dark:text-slate-400'" @click="toggleActive(u)">
                  {{ u.active ? 'aktiv' : 'gesperrt' }}
                </button>
              </td>
              <td class="td text-right whitespace-nowrap">
                <button class="text-ks-700 dark:text-ks-300 hover:underline text-xs mr-2" @click="openRoles(u)">Rollen</button>
                <button v-if="u.source === 'local'" class="text-ks-700 dark:text-ks-300 hover:underline text-xs mr-2" @click="openPassword(u)">Passwort</button>
                <button class="text-ks-700 dark:text-ks-300 hover:underline text-xs mr-2" title="Alle Sitzungen dieses Benutzers beenden" @click="revoke(u)">Abmelden</button>
                <button class="text-red-600 hover:underline text-xs" @click="remove(u)">Löschen</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Rollenübersicht -->
      <div class="card mt-4">
        <h2 class="text-sm font-semibold mb-2">Rollen (kombinierbar)</h2>
        <dl class="grid grid-cols-[9rem_1fr] gap-y-1.5 text-sm">
          <template v-for="r in roleCatalog" :key="r.id">
            <dt class="font-medium">{{ r.label }}</dt>
            <dd class="text-gray-600 dark:text-slate-300">{{ r.description }}</dd>
          </template>
        </dl>
      </div>
    </template>

    <LdapSettings v-else-if="tab === 'ldap'" :roles="roleCatalog" />
    <AuditLog v-else-if="tab === 'audit'" />

    <!-- Neuer Benutzer -->
    <div v-if="createOpen" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="createOpen = false">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-md">
        <h2 class="text-lg font-bold mb-4">Neuer lokaler Benutzer</h2>
        <form @submit.prevent="create" class="space-y-3">
          <div><label class="label">Benutzername</label><input v-model="form.username" class="input" required /></div>
          <div class="grid grid-cols-2 gap-3">
            <div><label class="label">Name</label><input v-model="form.full_name" class="input" /></div>
            <div><label class="label">E-Mail</label><input v-model="form.email" type="email" class="input" /></div>
          </div>
          <div>
            <label class="label">Passwort</label>
            <input v-model="form.password" type="password" class="input" autocomplete="new-password" required :minlength="minLength" />
            <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Mindestens {{ minLength }} Zeichen.</p>
          </div>
          <RolePicker v-model="form.roles" :roles="roleCatalog" />
          <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ error }}</div>
          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="btn-ghost" @click="createOpen = false">Abbrechen</button>
            <button type="submit" class="btn-primary">Anlegen</button>
          </div>
        </form>
      </div>
    </div>

    <!-- Rollen ändern -->
    <div v-if="rolesTarget" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="rolesTarget = null">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-md">
        <h2 class="text-lg font-bold mb-1">Rollen von {{ rolesTarget.username }}</h2>
        <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">
          Die Sitzungen des Benutzers werden beendet; er meldet sich danach neu an.
          <span v-if="rolesTarget.source === 'ldap'"><br />Sind im Reiter „AD / LDAP“ Gruppen Rollen zugeordnet, überschreibt das Verzeichnis die Rollen bei jeder Anmeldung.</span>
        </p>
        <RolePicker v-model="rolesDraft" :roles="roleCatalog" />
        <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mt-3">{{ error }}</div>
        <div class="flex justify-end gap-2 pt-4">
          <button class="btn-ghost" @click="rolesTarget = null">Abbrechen</button>
          <button class="btn-primary" @click="saveRoles">Speichern</button>
        </div>
      </div>
    </div>

    <!-- Passwort setzen -->
    <div v-if="pwTarget" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="pwTarget = null">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-md">
        <h2 class="text-lg font-bold mb-1">Passwort für {{ pwTarget.username }} setzen</h2>
        <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">Alle Sitzungen des Benutzers werden beendet.</p>
        <form @submit.prevent="savePassword" class="space-y-3">
          <div>
            <label class="label">Neues Passwort</label>
            <input v-model="pwValue" type="password" class="input" autocomplete="new-password" required :minlength="minLength" />
            <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Mindestens {{ minLength }} Zeichen.</p>
          </div>
          <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ error }}</div>
          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="btn-ghost" @click="pwTarget = null">Abbrechen</button>
            <button type="submit" class="btn-primary">Passwort setzen</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { apiClient } from '../api/index.js'
import { ROLE_LABELS } from '../stores/auth.js'
import RolePicker from '../components/users/RolePicker.vue'
import LdapSettings from '../components/users/LdapSettings.vue'
import AuditLog from '../components/users/AuditLog.vue'

const route = useRoute()
const router = useRouter()

const tabs = [
  { id: 'users', label: 'Benutzer' },
  { id: 'ldap', label: 'AD / LDAP' },
  { id: 'audit', label: 'Audit' },
]
// Reiter steht in der URL (?tab=ldap): Lesezeichen, Zurück-Taste und die Kontexthilfe (F1) folgen dem Reiter.
const tab = computed(() => (tabs.some((t) => t.id === route.query.tab) ? route.query.tab : 'users'))
function setTab(id) { router.replace({ query: id === 'users' ? {} : { tab: id } }) }

const users = ref([])
const recipients = ref([])
const roleCatalog = ref([])
const minLength = ref(10)
const loadError = ref('')
const error = ref('')

const createOpen = ref(false)
const form = reactive({ username: '', full_name: '', email: '', password: '', roles: ['viewer'] })
const rolesTarget = ref(null)
const rolesDraft = ref([])
const pwTarget = ref(null)
const pwValue = ref('')

const roleLabel = (r) => ROLE_LABELS[r] ?? r
const fmt = (ts) => (ts ? new Date(ts).toLocaleString('de-DE', { dateStyle: 'short', timeStyle: 'short' }) : '–')
const errText = (e, fallback) => (typeof e.response?.data === 'string' ? e.response.data.trim() : fallback)

async function load() {
  loadError.value = ''
  try {
    const [u, r] = await Promise.all([apiClient.get('/api/users'), apiClient.get('/api/recipients')])
    users.value = u.data.users
    roleCatalog.value = u.data.roles
    minLength.value = u.data.min_password_length || 10
    recipients.value = r.data.recipients
  } catch (e) {
    loadError.value = errText(e, 'Benutzer konnten nicht geladen werden')
  }
}

function openCreate() {
  error.value = ''
  Object.assign(form, { username: '', full_name: '', email: '', password: '', roles: ['viewer'] })
  createOpen.value = true
}

async function create() {
  error.value = ''
  try {
    await apiClient.post('/api/users/create', form)
    createOpen.value = false
    await load()
  } catch (e) {
    error.value = errText(e, 'Anlegen fehlgeschlagen')
  }
}

function openRoles(u) { error.value = ''; rolesTarget.value = u; rolesDraft.value = [...u.roles] }
async function saveRoles() {
  error.value = ''
  try {
    await apiClient.post(`/api/users/${rolesTarget.value.id}/roles`, { roles: rolesDraft.value })
    rolesTarget.value = null
    await load()
  } catch (e) {
    error.value = errText(e, 'Rollen konnten nicht gespeichert werden')
  }
}

function openPassword(u) { error.value = ''; pwTarget.value = u; pwValue.value = '' }
async function savePassword() {
  error.value = ''
  try {
    await apiClient.post(`/api/users/${pwTarget.value.id}/password`, { password: pwValue.value })
    pwTarget.value = null
  } catch (e) {
    error.value = errText(e, 'Passwort konnte nicht gesetzt werden')
  }
}

async function toggleActive(u) {
  try {
    await apiClient.post(`/api/users/${u.id}/active`, { active: !u.active })
  } catch (e) {
    alert(errText(e, 'Änderung fehlgeschlagen'))
  }
  await load()
}

async function revoke(u) {
  if (!confirm(`Alle Sitzungen von "${u.username}" beenden?`)) return
  try { await apiClient.post(`/api/users/${u.id}/revoke-sessions`) } catch (e) { alert(errText(e, 'Fehlgeschlagen')) }
}

async function setRecipient(u, val) {
  const recipientId = val === '' ? null : parseInt(val)
  await apiClient.post(`/api/users/${u.id}/recipient`, { recipient_id: recipientId })
  await load()
}

async function remove(u) {
  if (!confirm(`Benutzer "${u.username}" löschen?`)) return
  try {
    await apiClient.delete(`/api/users/${u.id}`)
  } catch (e) {
    alert(errText(e, 'Löschen fehlgeschlagen'))
  }
  await load()
}

watch(tab, (t) => { if (t === 'users') load() })
onMounted(load)
</script>
