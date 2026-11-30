<template>
  <div>
    <div class="flex items-center justify-between mb-4">
      <h1 class="text-xl font-bold">Alarme <span class="ml-2 text-sm font-normal text-gray-400 dark:text-slate-500">{{ alarms.length }}</span></h1>
      <router-link to="/alarms/new" class="btn-primary">+ Neuer Alarm (Assistent)</router-link>
    </div>
    <p class="text-sm text-gray-500 dark:text-slate-400 mb-4">
      Die Buttons des <router-link to="/panel" class="underline">Alarmbedienfelds</router-link>. Ausgelöst werden dürfen sie von Administratoren und Mitgliedern der jeweiligen Alarmgruppe.
      Wer wann wie alarmiert wird, steht in der zugehörigen Regel (Quelle <code>MANUAL</code>, Stichwort wie hier).
    </p>

    <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ error }}</div>
    <div v-if="info" class="text-amber-800 dark:text-amber-200 text-sm bg-amber-50 dark:bg-amber-900/30 border border-amber-200 dark:border-amber-700 rounded-lg px-3 py-2 mb-3">{{ info }}</div>

    <div class="card overflow-hidden p-0">
      <table class="w-full text-sm">
        <thead>
          <tr class="bg-gray-50 dark:bg-slate-700/60 border-b border-gray-200 dark:border-slate-700 text-left">
            <th class="th">Alarm</th><th class="th">Stichwort</th><th class="th">Alarmgruppe</th><th class="th">Regel</th><th class="th text-center">Aktiv</th><th class="th w-28"></th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-slate-700/60">
          <tr v-if="!alarms.length"><td colspan="6" class="py-10 text-center text-gray-400">Noch keine Alarme — <router-link to="/alarms/new" class="underline">Assistent starten</router-link></td></tr>
          <tr v-for="a in alarms" :key="a.id" class="hover:bg-gray-50 dark:hover:bg-slate-700/30">
            <td class="td">
              <span class="inline-block w-3 h-3 rounded-full mr-2 align-middle" :class="DOT[a.color] ?? DOT.red"></span>
              <span class="font-medium">{{ a.name }}</span>
              <div v-if="a.description" class="text-xs text-gray-500 dark:text-slate-400">{{ a.description }}</div>
            </td>
            <td class="td font-mono text-xs">{{ a.keyword }}</td>
            <td class="td">{{ a.group_name }}</td>
            <td class="td">
              <span v-if="a.rule_active" class="badge bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300">aktiv</span>
              <span v-else class="badge bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300" title="Ohne aktive Regel (Quelle MANUAL) erreicht der Alarm niemanden — Auslösen ist gesperrt">fehlt ⚠</span>
            </td>
            <td class="td text-center">
              <button class="badge cursor-pointer" :class="a.active ? 'bg-green-100 text-green-700 dark:bg-green-900/40 dark:text-green-300' : 'bg-gray-100 text-gray-500 dark:bg-slate-700 dark:text-slate-400'" @click="toggle(a)">{{ a.active ? 'aktiv' : 'aus' }}</button>
            </td>
            <td class="td text-right whitespace-nowrap">
              <button class="text-ks-600 dark:text-ks-300 hover:underline text-xs mr-2" @click="openEdit(a)">Edit</button>
              <button class="text-red-600 hover:underline text-xs" @click="askDelete(a)">Del</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Bearbeiten -->
    <div v-if="edit" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="edit = null">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-lg">
        <h2 class="text-lg font-bold mb-1">Alarm bearbeiten</h2>
        <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">Stichwort <code>{{ edit.keyword }}</code> bleibt fest — es verbindet den Alarm mit seiner Regel.</p>
        <form class="space-y-3" @submit.prevent="save">
          <div><label class="label">Name (Beschriftung des Buttons)</label><input v-model="edit.name" class="input" required maxlength="100" /></div>
          <div><label class="label">Beschreibung</label><input v-model="edit.description" class="input" /></div>
          <div><label class="label">Alarmtext</label><textarea v-model="edit.message" rows="2" class="input"></textarea></div>
          <div class="grid grid-cols-2 gap-3">
            <div>
              <label class="label">Alarmgruppe</label>
              <select v-model.number="edit.group_id" class="input"><option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option></select>
              <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Bestimmt, wer auslösen darf. Wer alarmiert wird, regelt die Regel.</p>
            </div>
            <div>
              <label class="label">Farbe</label>
              <select v-model="edit.color" class="input"><option v-for="(l, k) in COLOR_LABELS" :key="k" :value="k">{{ l }}</option></select>
            </div>
          </div>
          <div class="flex gap-6">
            <label class="flex items-center gap-2 text-sm"><input type="checkbox" v-model="edit.confirm" /> Vor dem Auslösen nachfragen</label>
            <label class="flex items-center gap-2 text-sm"><input type="checkbox" v-model="edit.active" /> Aktiv</label>
          </div>
          <div v-if="editError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ editError }}</div>
          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="btn-ghost" @click="edit = null">Abbrechen</button>
            <button type="submit" class="btn-primary">Speichern</button>
          </div>
        </form>
      </div>
    </div>

    <!-- Löschen -->
    <div v-if="del" class="fixed inset-0 bg-gray-900/40 flex items-center justify-center z-50 p-4" @click.self="del = null">
      <div class="bg-white dark:bg-slate-800 rounded-xl shadow-2xl p-5 w-full max-w-md">
        <h2 class="text-lg font-bold mb-2">Alarm „{{ del.name }}“ löschen?</h2>
        <label class="flex items-start gap-2 text-sm mb-4"><input type="checkbox" v-model="delRules" class="mt-0.5" />
          <span>Auch die zugehörige Regel (Quelle <code>MANUAL</code>, Stichwort <code>{{ del.keyword }}</code>) löschen. Regeln anderer Quellen, z. B. Webhook, bleiben.</span></label>
        <div class="flex justify-end gap-2">
          <button class="btn-ghost" @click="del = null">Abbrechen</button>
          <button class="btn-primary !bg-red-600" @click="remove">Löschen</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { apiClient } from '../api/index.js'
import { useAuthStore } from '../stores/auth.js'

const auth = useAuthStore()

const alarms = ref([])
const groups = ref([])
const error = ref('')
const info = ref('')
const edit = ref(null)
const editError = ref('')
const del = ref(null)
const delRules = ref(true)

const DOT = { red: 'bg-red-600', orange: 'bg-orange-500', yellow: 'bg-yellow-400', blue: 'bg-blue-600', gray: 'bg-gray-500' }
const COLOR_LABELS = { red: 'Rot', orange: 'Orange', yellow: 'Gelb', blue: 'Blau', gray: 'Grau' }
const errText = (e, fb) => (typeof e.response?.data === 'string' ? e.response.data.trim() : fb)

async function load() {
  error.value = ''
  try {
    const [a, g] = await Promise.all([apiClient.get('/api/alarms'), apiClient.get('/api/groups')])
    alarms.value = a.data.alarms
    // Gruppenadmins dürfen nur ihre eigenen Gruppen wählen
    groups.value = auth.can('konfig') ? g.data.groups : g.data.groups.filter((x) => x.my_role === 'admin')
  } catch (e) {
    error.value = errText(e, 'Alarme konnten nicht geladen werden')
  }
}

const body = (a) => ({ name: a.name, description: a.description, group_id: a.group_id, message: a.message, color: a.color, confirm: a.confirm, sort_order: a.sort_order, active: a.active })

async function toggle(a) {
  try { await apiClient.put(`/api/alarms/${a.id}`, { ...body(a), active: !a.active }) } catch (e) { error.value = errText(e, 'Änderung fehlgeschlagen') }
  await load()
}
function openEdit(a) { editError.value = ''; edit.value = { ...a } }
async function save() {
  editError.value = ''
  try {
    await apiClient.put(`/api/alarms/${edit.value.id}`, body(edit.value))
    edit.value = null
    await load()
  } catch (e) {
    editError.value = errText(e, 'Speichern fehlgeschlagen')
  }
}
function askDelete(a) { del.value = a; delRules.value = true; info.value = '' }
async function remove() {
  try {
    const res = await apiClient.delete(`/api/alarms/${del.value.id}`, { params: delRules.value ? { rules: 1 } : {} })
    if (res.data?.rules_deactivated) {
      info.value = `Alarm gelöscht. ${res.data.rules_deactivated} Regel(n) konnten nicht gelöscht werden, weil das Event-Log darauf verweist — sie wurden deaktiviert (Menü Regeln).`
    }
  } catch (e) {
    error.value = errText(e, 'Löschen fehlgeschlagen')
  }
  del.value = null
  await load()
}

onMounted(load)
</script>
