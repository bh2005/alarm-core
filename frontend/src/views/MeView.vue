<template>
  <div class="max-w-4xl">
    <h1 class="text-xl font-bold mb-1">Mein Bereich</h1>
    <p class="text-sm text-gray-500 dark:text-slate-400 mb-4">
      {{ auth.user?.full_name || auth.user?.username }}
      · <span class="badge" :class="isLocal ? 'bg-gray-100 text-gray-700 dark:bg-slate-700 dark:text-slate-200' : 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300'">{{ isLocal ? 'lokales Konto' : 'Active Directory' }}</span>
      <span v-for="r in auth.roleLabels" :key="r" class="badge bg-ks-50 text-ks-700 dark:bg-slate-700 dark:text-ks-300 ml-1">{{ r }}</span>
    </p>

    <!-- Meine Gruppen und Abwesenheit -->
    <div v-if="!auth.noRights" class="card mb-5">
      <div class="flex items-start justify-between gap-3 mb-3">
        <div>
          <h2 class="text-base font-semibold">Meine Gruppen</h2>
          <p class="text-xs text-gray-500 dark:text-slate-400">Ihre Rolle je Gruppe und – wo erlaubt – Ihr Bereitschaftsstatus.</p>
        </div>
        <button v-if="selfServiceCount" class="btn-primary whitespace-nowrap" :class="absent ? '!bg-green-600' : '!bg-amber-600'" :disabled="busy" @click="setAbsence(!absent)">
          {{ absent ? 'Wieder aktiv setzen' : 'Abwesenheit einschalten' }}
        </button>
      </div>

      <div v-if="absent" class="text-sm text-amber-800 dark:text-amber-200 bg-amber-50 dark:bg-amber-900/30 border border-amber-200 dark:border-amber-700 rounded-lg px-3 py-2 mb-3">
        Sie sind <strong>abwesend</strong>: In allen Gruppen mit Selbstverwaltung werden Sie nicht alarmiert.
      </div>
      <div v-if="msg" class="text-sm text-green-700 dark:text-green-300 mb-2">{{ msg }}</div>
      <div v-if="groupError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ groupError }}</div>

      <div v-if="loading" class="text-gray-400 py-6 text-center">Laden…</div>
      <div v-else-if="noRecipient" class="text-sm text-yellow-700 dark:text-yellow-300 bg-yellow-50 dark:bg-yellow-900/20 border border-yellow-200 dark:border-yellow-700 rounded-lg px-3 py-2">
        Ihr Benutzerkonto ist noch nicht mit einem Empfänger verknüpft, deshalb gehören Sie zu keiner Gruppe. Ein Administrator kann das unter <strong>Gruppen & Empfänger → Aus Benutzern übernehmen</strong> einrichten.
      </div>
      <div v-else-if="!groups.length" class="text-sm text-gray-400 dark:text-slate-500 text-center py-6">Sie sind in keiner Gruppe Mitglied.</div>
      <table v-else class="w-full text-sm">
        <thead>
          <tr class="text-left border-b border-gray-200 dark:border-slate-700">
            <th class="th">Gruppe</th><th class="th">Meine Rolle</th><th class="th text-center">Status</th><th class="th w-28"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
          <tr v-for="g in groups" :key="g.id">
            <td class="td">
              <div class="font-medium">{{ g.name }}</div>
              <div v-if="g.description" class="text-xs text-gray-500 dark:text-slate-400">{{ g.description }}</div>
            </td>
            <td class="td">
              <span class="badge" :class="g.role === 'admin' ? 'bg-ks-50 text-ks-700 dark:bg-slate-700 dark:text-ks-300' : 'bg-gray-100 text-gray-600 dark:bg-slate-700 dark:text-slate-300'">
                {{ g.role === 'admin' ? 'Gruppen-Admin' : 'Benutzer' }}
              </span>
            </td>
            <td class="td text-center">
              <button v-if="g.self_service" class="badge cursor-pointer px-3 py-1" :disabled="busy"
                :class="g.active ? 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300' : 'bg-gray-100 text-gray-500 dark:bg-slate-700 dark:text-slate-400'"
                :title="g.active ? 'Klicken: abwesend/inaktiv setzen' : 'Klicken: wieder aktiv setzen'" @click="toggle(g)">
                {{ g.active ? 'Aktiv' : 'Abwesend' }}
              </button>
              <span v-else class="text-xs text-gray-400" title="Der Status dieser Gruppe wird zentral gepflegt">zentral gesteuert</span>
            </td>
            <td class="td text-right">
              <router-link v-if="g.role === 'admin' || auth.can('konfig')" to="/groups" class="text-ks-600 dark:text-ks-300 hover:underline text-xs">verwalten →</router-link>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Meine Daten -->
    <div class="card mb-5">
      <h2 class="text-base font-semibold mb-1">Meine Daten</h2>
      <p v-if="!isLocal" class="text-sm text-gray-600 dark:text-slate-300 mb-3">
        Diese Daten kommen aus dem Active Directory und werden bei jeder Anmeldung aktualisiert. Änderungen nehmen Sie dort vor (Telefonbuch / Benutzerverwaltung des AD).
      </p>
      <p v-else class="text-xs text-gray-500 dark:text-slate-400 mb-3">
        Ist Ihr Konto mit einem Empfänger verknüpft, werden Name und Rufnummern dort mit geändert — das sind Ihre Alarm-Kontaktdaten.
      </p>
      <form class="grid grid-cols-1 sm:grid-cols-2 gap-3" @submit.prevent="saveProfile">
        <div><label class="label">Vorname</label><input v-model="form.given_name" class="input" :disabled="!isLocal" required /></div>
        <div><label class="label">Nachname</label><input v-model="form.surname" class="input" :disabled="!isLocal" required /></div>
        <div class="sm:col-span-2"><label class="label">E-Mail</label><input v-model="form.email" type="email" class="input" :disabled="!isLocal" /></div>
        <div><label class="label">Telefon (Voice)</label><input v-model="form.telephone" class="input" :disabled="!isLocal" /></div>
        <div><label class="label">Mobil (SMS)</label><input v-model="form.mobile" class="input" :disabled="!isLocal" placeholder="+49 …" /></div>
        <div v-if="profileError" class="sm:col-span-2 text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ profileError }}</div>
        <div v-if="profileDone" class="sm:col-span-2 text-green-700 text-sm bg-green-50 border border-green-200 rounded-lg px-3 py-2">Gespeichert.</div>
        <div v-if="isLocal" class="sm:col-span-2 flex justify-end"><button type="submit" class="btn-primary" :disabled="busy">Speichern</button></div>
      </form>
    </div>

    <!-- Passwort -->
    <div class="card">
      <h2 class="text-base font-semibold mb-3">Passwort ändern</h2>
      <p v-if="!isLocal" class="text-sm text-gray-600 dark:text-slate-300">
        Dieses Konto meldet sich über das Active Directory an. Das Passwort wird dort geändert (Windows-Anmeldung bzw. Passwort-Self-Service), nicht im Alarmserver.
      </p>
      <form v-else class="space-y-3 max-w-md" @submit.prevent="submitPassword">
        <div><label class="label">Aktuelles Passwort</label><input v-model="pw.current" type="password" class="input" autocomplete="current-password" required /></div>
        <div>
          <label class="label">Neues Passwort</label>
          <input v-model="pw.next" type="password" class="input" autocomplete="new-password" required :minlength="minLength" />
          <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Mindestens {{ minLength }} Zeichen, nicht gleich dem Benutzernamen.</p>
        </div>
        <div><label class="label">Neues Passwort wiederholen</label><input v-model="pw.again" type="password" class="input" autocomplete="new-password" required /></div>
        <div v-if="pwError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ pwError }}</div>
        <div v-if="pwDone" class="text-green-700 text-sm bg-green-50 border border-green-200 rounded-lg px-3 py-2">Passwort geändert. Alle anderen Sitzungen wurden beendet.</div>
        <div class="flex justify-end"><button type="submit" class="btn-primary" :disabled="busy">Passwort ändern</button></div>
      </form>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { apiClient } from '../api/index.js'
import { useAuthStore } from '../stores/auth.js'

const auth = useAuthStore()
const minLength = 10
const isLocal = computed(() => (auth.user?.source ?? 'local') === 'local')
const errText = (e, fb) => (typeof e.response?.data === 'string' ? e.response.data.trim() : fb)

const busy = ref(false)
const loading = ref(true)
const noRecipient = ref(false)
const groups = ref([])
const msg = ref('')
const groupError = ref('')

const selfServiceCount = computed(() => groups.value.filter((g) => g.self_service).length)
// abwesend = es gibt Selbstverwaltungs-Gruppen und in allen ist man inaktiv
const absent = computed(() => selfServiceCount.value > 0 && groups.value.filter((g) => g.self_service).every((g) => !g.active))

async function loadGroups() {
  if (auth.noRights) { loading.value = false; return }
  loading.value = true
  noRecipient.value = false
  try {
    groups.value = (await apiClient.get('/api/me/groups')).data.groups
  } catch (e) {
    if (e.response?.status === 403) noRecipient.value = true
    else groupError.value = errText(e, 'Gruppen konnten nicht geladen werden')
  } finally {
    loading.value = false
  }
}

async function setAbsence(on) {
  busy.value = true
  msg.value = ''
  groupError.value = ''
  try {
    const res = await apiClient.post('/api/me/absence', { absent: on })
    msg.value = on ? `Abwesenheit eingeschaltet (${res.data.groups_changed} Gruppen).` : `Wieder aktiv (${res.data.groups_changed} Gruppen).`
    await loadGroups()
  } catch (e) {
    groupError.value = errText(e, 'Status konnte nicht geändert werden')
  } finally {
    busy.value = false
  }
}

async function toggle(g) {
  busy.value = true
  msg.value = ''
  groupError.value = ''
  try {
    await apiClient.post(`/api/me/groups/${g.id}/active`, { active: !g.active })
    await loadGroups()
  } catch (e) {
    groupError.value = errText(e, 'Status konnte nicht geändert werden')
  } finally {
    busy.value = false
  }
}

// Stammdaten
const form = reactive({ given_name: '', surname: '', email: '', telephone: '', mobile: '' })
const profileError = ref('')
const profileDone = ref(false)
function fillForm() {
  const u = auth.user || {}
  Object.assign(form, { given_name: u.given_name || '', surname: u.surname || '', email: u.email || '', telephone: u.telephone || '', mobile: u.mobile || '' })
}
async function saveProfile() {
  profileError.value = ''
  profileDone.value = false
  busy.value = true
  try {
    await auth.updateProfile({ ...form })
    fillForm()
    profileDone.value = true
    await loadGroups()
  } catch (e) {
    profileError.value = errText(e, 'Speichern fehlgeschlagen')
  } finally {
    busy.value = false
  }
}

// Passwort
const pw = reactive({ current: '', next: '', again: '' })
const pwError = ref('')
const pwDone = ref(false)
async function submitPassword() {
  pwError.value = ''
  pwDone.value = false
  if (pw.next !== pw.again) { pwError.value = 'Die beiden neuen Passwörter stimmen nicht überein.'; return }
  busy.value = true
  try {
    await auth.changePassword(pw.current, pw.next)
    Object.assign(pw, { current: '', next: '', again: '' })
    pwDone.value = true
  } catch (e) {
    pwError.value = errText(e, 'Passwort konnte nicht geändert werden')
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  try { await auth.fetchMe() } catch { /* 401 → Interceptor */ }
  fillForm()
  await loadGroups()
})
</script>
