<template>
  <div>
    <div class="flex items-center justify-between mb-4">
      <h1 class="text-xl font-bold">Gruppen & Empfänger</h1>
      <div class="flex gap-2">
        <template v-if="tab === 'groups'">
          <button v-if="canConfig" class="btn-primary" @click="openCreateGroup">+ Gruppe</button>
        </template>
        <template v-else-if="canConfig">
          <button class="btn-ghost" @click="fromUsersOpen = true" title="Angemeldete Benutzer (AD/lokal) direkt als Empfänger übernehmen">Aus Benutzern übernehmen</button>
          <button class="btn-primary" @click="openCreateRecipient">+ Empfänger</button>
        </template>
      </div>
    </div>

    <div class="flex gap-1 mb-4">
      <button class="btn-ghost" :class="tab === 'groups' ? '!bg-ks-600 !text-white' : ''" @click="tab = 'groups'">Gruppen</button>
      <button v-if="recipientsVisible" class="btn-ghost" :class="tab === 'recipients' ? '!bg-ks-600 !text-white' : ''" @click="tab = 'recipients'">Empfänger</button>
    </div>

    <div v-if="loadError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ loadError }}</div>

    <!-- Groups tab -->
    <div v-if="tab === 'groups'" class="card overflow-hidden p-0">
      <table class="w-full text-sm">
        <thead>
          <tr class="bg-gray-50 dark:bg-slate-700/60 border-b border-gray-200 dark:border-slate-700 text-left">
            <th class="th">Name</th>
            <th class="th">Beschreibung</th>
            <th class="th text-center">Mitglieder</th>
            <th class="th text-center">Meine Rolle</th>
            <th class="th text-center">Self-Service</th>
            <th class="th w-44"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
          <tr v-if="groups.length === 0"><td colspan="6" class="py-10 text-center text-gray-400">Keine Gruppen</td></tr>
          <tr v-for="g in groups" :key="g.id" class="hover:bg-gray-50 dark:hover:bg-slate-700/30">
            <td class="td font-medium">{{ g.name }}</td>
            <td class="td text-gray-500">{{ g.description }}</td>
            <td class="td text-center">{{ g.member_count }}</td>
            <td class="td text-center">
              <span v-if="g.my_role" class="badge" :class="g.my_role === 'admin' ? 'bg-ks-50 text-ks-700 dark:bg-slate-700 dark:text-ks-300' : 'bg-gray-100 text-gray-600 dark:bg-slate-700 dark:text-slate-300'">
                {{ g.my_role === 'admin' ? 'Gruppen-Admin' : 'Benutzer' }}
              </span>
              <span v-else class="text-gray-300">–</span>
            </td>
            <td class="td text-center">
              <span class="badge" :class="g.self_service ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300' : 'bg-gray-100 text-gray-400 dark:bg-slate-700 dark:text-slate-500'">
                {{ g.self_service ? 'Self-Service' : '–' }}
              </span>
            </td>
            <td class="td text-right whitespace-nowrap">
              <button class="text-ks-600 dark:text-ks-300 hover:underline text-xs mr-2" @click="openMembers(g)">Mitglieder</button>
              <button v-if="canManage(g)" class="text-ks-600 dark:text-ks-300 hover:underline text-xs mr-2" @click="openEditGroup(g)">Edit</button>
              <button v-if="canConfig" class="text-red-600 hover:underline text-xs" @click="removeGroup(g)">Del</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Recipients tab -->
    <div v-else class="card overflow-hidden p-0">
      <table class="w-full text-sm">
        <thead>
          <tr class="bg-gray-50 dark:bg-slate-700/60 border-b border-gray-200 dark:border-slate-700 text-left">
            <th class="th">Name</th>
            <th class="th">Benutzer</th>
            <th class="th">Voice</th>
            <th class="th">Mobile</th>
            <th class="th">E-Mail</th>
            <th class="th text-center">Aktiv</th>
            <th class="th w-28"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
          <tr v-if="recipients.length === 0"><td colspan="7" class="py-10 text-center text-gray-400">Keine Empfänger</td></tr>
          <tr v-for="r in recipients" :key="r.id" class="hover:bg-gray-50 dark:hover:bg-slate-700/30">
            <td class="td font-medium">{{ r.last_name }}, {{ r.first_name }}</td>
            <td class="td">
              <template v-if="r.linked_user">
                <span class="text-xs">{{ r.linked_user }}</span>
                <span class="badge ml-1" :class="r.linked_source === 'ldap' ? 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300' : 'bg-gray-100 text-gray-700 dark:bg-slate-700 dark:text-slate-200'">{{ r.linked_source === 'ldap' ? 'AD' : 'lokal' }}</span>
              </template>
              <span v-else class="text-gray-300">–</span>
            </td>
            <td class="td font-mono text-xs">{{ r.voice }}</td>
            <td class="td font-mono text-xs">{{ r.mobile }}</td>
            <td class="td text-xs">{{ r.email }}</td>
            <td class="td text-center">
              <span class="badge" :class="r.active ? 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300' : 'bg-gray-100 text-gray-500 dark:bg-slate-700 dark:text-slate-400'">{{ r.active ? 'aktiv' : 'inaktiv' }}</span>
            </td>
            <td class="td text-right">
              <template v-if="canConfig">
                <button class="text-ks-600 dark:text-ks-300 hover:underline text-xs mr-2" @click="openEditRecipient(r)">Edit</button>
                <button class="text-red-600 hover:underline text-xs" @click="removeRecipient(r)">Del</button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Group create/edit modal -->
    <div v-if="groupModalOpen" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="groupModalOpen = false">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-md">
        <h2 class="text-lg font-bold mb-4">{{ groupForm.id ? 'Gruppe bearbeiten' : 'Neue Gruppe' }}</h2>
        <form @submit.prevent="saveGroup" class="space-y-3">
          <div><label class="label">Name</label><input v-model="groupForm.name" class="input" required /></div>
          <div><label class="label">Beschreibung</label><input v-model="groupForm.description" class="input" /></div>
          <div class="flex items-center gap-2">
            <input type="checkbox" id="ss" v-model="groupForm.self_service" />
            <label for="ss" class="text-sm">Self-Service (Mitglieder können sich selbst aktiv/inaktiv setzen)</label>
          </div>
          <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ error }}</div>
          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="btn-ghost" @click="groupModalOpen = false">Abbrechen</button>
            <button type="submit" class="btn-primary">Speichern</button>
          </div>
        </form>
      </div>
    </div>

    <!-- Members modal: Mitglieder mit Rolle je Gruppe -->
    <div v-if="membersModalOpen" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="membersModalOpen = false">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-xl max-h-[85vh] flex flex-col">
        <h2 class="text-lg font-bold mb-1">Mitglieder: {{ activeGroup?.name }}</h2>
        <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">
          <strong>Benutzer</strong> wird alarmiert und kann sich selbst aktiv/inaktiv setzen. <strong>Admin</strong> darf diese Gruppe bearbeiten und ihre Mitglieder verwalten — nur diese Gruppe.
        </p>
        <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-2">{{ error }}</div>

        <div class="overflow-y-auto flex-1 border border-gray-200 dark:border-slate-700 rounded-lg">
          <table class="w-full text-sm">
            <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
              <tr v-for="m in members" :key="m.recipient_id">
                <td class="td">{{ m.name }}</td>
                <td class="td w-36">
                  <select v-if="canManage(activeGroup)" class="input py-0.5 text-xs" :value="m.role" @change="setRole(m, $event.target.value)">
                    <option value="user">Benutzer</option>
                    <option value="admin">Admin</option>
                  </select>
                  <span v-else class="badge bg-gray-100 text-gray-600 dark:bg-slate-700 dark:text-slate-300">{{ m.role === 'admin' ? 'Admin' : 'Benutzer' }}</span>
                </td>
                <td class="td w-16 text-right">
                  <button v-if="canManage(activeGroup)" class="text-red-600 hover:underline text-xs" @click="removeMember(m)">entfernen</button>
                </td>
              </tr>
              <tr v-if="!members.length"><td class="td text-center text-gray-400" colspan="3">Keine Mitglieder</td></tr>
            </tbody>
          </table>
        </div>

        <p v-if="canManage(activeGroup) && !addable.length && !addableUsers.length" class="text-xs text-gray-500 dark:text-slate-400 mt-3">
          Es gibt keine weiteren Empfänger oder Benutzer zum Hinzufügen. AD-Benutzer erscheinen, sobald sie sich einmal angemeldet haben.
        </p>
        <div v-if="info" class="text-green-700 dark:text-green-300 text-sm bg-green-50 dark:bg-green-900/30 border border-green-200 dark:border-green-800 rounded-lg px-3 py-2 mt-3">{{ info }}</div>
        <div v-if="canManage(activeGroup)" class="flex items-center gap-2 mt-3">
          <select v-model="addId" class="input flex-1">
            <option :value="null">– Empfänger oder Benutzer hinzufügen –</option>
            <optgroup v-if="addable.length" label="Empfänger">
              <option v-for="r in addable" :key="'r' + r.id" :value="'r:' + r.id">{{ r.last_name }}, {{ r.first_name }}</option>
            </optgroup>
            <optgroup v-if="addableUsers.length" label="Benutzer (noch kein Empfänger — wird automatisch angelegt)">
              <option v-for="u in addableUsers" :key="'u' + u.id" :value="'u:' + u.id">
                {{ u.last_name && u.first_name ? `${u.last_name}, ${u.first_name}` : (u.full_name || u.username) }} ({{ u.username }}{{ u.source === 'ldap' ? ', AD' : '' }})
              </option>
            </optgroup>
          </select>
          <select v-model="addRole" class="input w-28">
            <option value="user">Benutzer</option>
            <option value="admin">Admin</option>
          </select>
          <button class="btn-primary" :disabled="!addId" @click="addMember">Hinzufügen</button>
        </div>
        <div class="flex justify-end pt-4">
          <button class="btn-ghost" @click="membersModalOpen = false">Schließen</button>
        </div>
      </div>
    </div>

    <!-- Recipient create/edit modal -->
    <div v-if="recipientModalOpen" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="recipientModalOpen = false">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-md">
        <h2 class="text-lg font-bold mb-4">{{ recipientForm.id ? 'Empfänger bearbeiten' : 'Neuer Empfänger' }}</h2>
        <form @submit.prevent="saveRecipient" class="space-y-3">
          <div class="grid grid-cols-2 gap-3">
            <div><label class="label">Vorname</label><input v-model="recipientForm.first_name" class="input" required /></div>
            <div><label class="label">Nachname</label><input v-model="recipientForm.last_name" class="input" required /></div>
          </div>
          <div><label class="label">Voice (Rufnummer)</label><input v-model="recipientForm.voice" class="input" /></div>
          <div><label class="label">Mobile (SMS)</label><input v-model="recipientForm.mobile" class="input" /></div>
          <div><label class="label">E-Mail</label><input v-model="recipientForm.email" type="email" class="input" /></div>
          <div class="flex items-center gap-2"><input v-model="recipientForm.active" type="checkbox" id="ract" /><label for="ract" class="text-sm">Aktiv</label></div>
          <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ error }}</div>
          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="btn-ghost" @click="recipientModalOpen = false">Abbrechen</button>
            <button type="submit" class="btn-primary">Speichern</button>
          </div>
        </form>
      </div>
    </div>

    <RecipientsFromUsers v-if="fromUsersOpen" :groups="groups" @close="fromUsersOpen = false" @done="fromUsersOpen = false; load()" />
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { apiClient } from '../api/index.js'
import { useAuthStore } from '../stores/auth.js'
import RecipientsFromUsers from '../components/users/RecipientsFromUsers.vue'

const auth = useAuthStore()
const tab = ref('groups')
const groups = ref([])
const recipients = ref([])
const recipientsVisible = ref(false)
const error = ref('')
const loadError = ref('')

// admin/konfig verwalten alle Gruppen; Gruppen-Admins (Rolle in der Gruppe) nur ihre eigene
const canConfig = computed(() => auth.can('konfig'))
const canManage = (g) => !!g && (canConfig.value || g.my_role === 'admin')

const groupModalOpen = ref(false)
const groupForm = reactive({ id: null, name: '', description: '', self_service: false })

const membersModalOpen = ref(false)
const activeGroup = ref(null)
const members = ref([])
const addId = ref(null)
const addRole = ref('user')
const addable = computed(() => recipients.value.filter((r) => !members.value.some((m) => m.recipient_id === r.id)))
// Benutzer ohne Empfänger (nur admin/konfig dürfen daraus Empfänger anlegen)
const candidates = ref([])
const addableUsers = computed(() => candidates.value.filter((u) => u.active && !u.recipient_id))
const info = ref('')

const recipientModalOpen = ref(false)
const fromUsersOpen = ref(false)
const recipientForm = reactive({ id: null, first_name: '', last_name: '', voice: '', mobile: '', email: '', active: true })

const errText = (e, fb) => (typeof e.response?.data === 'string' ? e.response.data.trim() : fb)

async function load() {
  loadError.value = ''
  try {
    groups.value = (await apiClient.get('/api/groups')).data.groups
  } catch (e) {
    loadError.value = errText(e, 'Gruppen konnten nicht geladen werden')
  }
  if (canConfig.value) {
    try { candidates.value = (await apiClient.get('/api/recipients/candidates')).data.users } catch { candidates.value = [] }
  }
  // Empfänger sehen nur konfig, betrieb und Gruppen-Admins; für andere antwortet der Server mit 403
  try {
    recipients.value = (await apiClient.get('/api/recipients')).data.recipients
    recipientsVisible.value = true
  } catch {
    recipientsVisible.value = false
    recipients.value = []
    if (tab.value === 'recipients') tab.value = 'groups'
  }
}

function openCreateGroup() {
  Object.assign(groupForm, { id: null, name: '', description: '', self_service: false })
  error.value = ''
  groupModalOpen.value = true
}
function openEditGroup(g) {
  Object.assign(groupForm, { ...g })
  error.value = ''
  groupModalOpen.value = true
}
async function saveGroup() {
  error.value = ''
  try {
    if (groupForm.id) {
      await apiClient.put(`/api/groups/${groupForm.id}`, { name: groupForm.name, description: groupForm.description, self_service: groupForm.self_service })
    } else {
      await apiClient.post('/api/groups', { name: groupForm.name, description: groupForm.description })
    }
    groupModalOpen.value = false
    await load()
  } catch (e) {
    error.value = errText(e, 'Speichern fehlgeschlagen')
  }
}
async function removeGroup(g) {
  if (!confirm(`Gruppe "${g.name}" löschen?`)) return
  await apiClient.delete(`/api/groups/${g.id}`)
  await load()
}

async function loadMembers() {
  members.value = (await apiClient.get(`/api/groups/${activeGroup.value.id}/members`)).data.members
}
async function openMembers(g) {
  activeGroup.value = g
  error.value = ''
  info.value = ''
  addId.value = null
  addRole.value = 'user'
  await loadMembers()
  membersModalOpen.value = true
}
async function addMember() {
  error.value = ''
  info.value = ''
  try {
    const [kind, rawId] = String(addId.value).split(':')
    if (kind === 'u') {
      // Benutzer ohne Empfänger: Empfänger anlegen, verknüpfen und mit der Rolle in diese Gruppe aufnehmen
      const res = await apiClient.post('/api/recipients/from-users', {
        items: [{ user_id: Number(rawId) }],
        memberships: [{ group_id: activeGroup.value.id, role: addRole.value }],
      })
      const r = res.data.results[0]
      if (r.status === 'skipped') {
        const hint = r.message.includes('Name') ? ' — im Reiter Empfänger über „Aus Benutzern übernehmen“ lässt sich der Name eintragen.' : ''
        error.value = `${r.username}: ${r.message}${hint}`
        return
      }
      info.value = `${r.username}: ${r.message}`
    } else {
      await apiClient.post(`/api/groups/${activeGroup.value.id}/members`, { recipient_id: Number(rawId), role: addRole.value })
    }
    addId.value = null
    await loadMembers()
    await load()
  } catch (e) {
    error.value = errText(e, 'Hinzufügen fehlgeschlagen')
  }
}
async function setRole(m, role) {
  error.value = ''
  try {
    await apiClient.post(`/api/groups/${activeGroup.value.id}/members`, { recipient_id: m.recipient_id, role })
  } catch (e) {
    error.value = errText(e, 'Rolle konnte nicht geändert werden')
  }
  await loadMembers()
}
async function removeMember(m) {
  error.value = ''
  try {
    await apiClient.delete(`/api/groups/${activeGroup.value.id}/members/${m.recipient_id}`)
  } catch (e) {
    error.value = errText(e, 'Entfernen fehlgeschlagen')
  }
  await loadMembers()
  await load()
}

function openCreateRecipient() {
  Object.assign(recipientForm, { id: null, first_name: '', last_name: '', voice: '', mobile: '', email: '', active: true })
  error.value = ''
  recipientModalOpen.value = true
}
function openEditRecipient(r) {
  Object.assign(recipientForm, { ...r })
  error.value = ''
  recipientModalOpen.value = true
}
async function saveRecipient() {
  error.value = ''
  try {
    if (recipientForm.id) {
      await apiClient.put(`/api/recipients/${recipientForm.id}`, recipientForm)
    } else {
      await apiClient.post('/api/recipients', recipientForm)
    }
    recipientModalOpen.value = false
    await load()
  } catch (e) {
    error.value = errText(e, 'Speichern fehlgeschlagen')
  }
}
async function removeRecipient(r) {
  if (!confirm(`Empfänger "${r.first_name} ${r.last_name}" löschen?`)) return
  await apiClient.delete(`/api/recipients/${r.id}`)
  await load()
}

onMounted(load)
</script>
