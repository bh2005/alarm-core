<template>
  <div class="max-w-3xl">
    <div class="flex items-center justify-between mb-1">
      <h1 class="text-xl font-bold">Neuen Alarm anlegen</h1>
      <router-link to="/alarms" class="text-sm text-gray-500 dark:text-slate-400 underline">abbrechen</router-link>
    </div>
    <p class="text-sm text-gray-500 dark:text-slate-400 mb-4">Der Assistent legt den Button, die Alarmgruppe (falls neu) und die Regel in einem Schritt an.</p>

    <!-- Fortschritt -->
    <ol v-if="!result" class="flex gap-1 mb-5 text-xs">
      <li v-for="(s, i) in STEPS" :key="s" class="flex-1 rounded px-2 py-1.5 text-center font-medium"
        :class="i === step ? 'bg-ks-600 text-white' : (i < step ? 'bg-ks-50 text-ks-700 dark:bg-slate-700 dark:text-ks-300' : 'bg-gray-100 text-gray-400 dark:bg-slate-800 dark:text-slate-500')">
        {{ i + 1 }}. {{ s }}
      </li>
    </ol>

    <div v-if="loadError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ loadError }}</div>

    <!-- Ergebnis -->
    <div v-if="result" class="card">
      <div class="flex items-center gap-2 text-green-700 dark:text-green-300 text-lg font-bold mb-3">✓ Alarm „{{ f.name }}“ ist angelegt und sofort aktiv</div>
      <ul class="text-sm space-y-1.5 mb-4">
        <li v-if="result.alarm">Button im <router-link to="/panel" class="underline">Alarmbedienfeld</router-link> — auslösen dürfen Administratoren und Mitglieder der Gruppe <strong>{{ result.group.name }}</strong>.</li>
        <li v-if="result.group.created">Neue Gruppe <strong>{{ result.group.name }}</strong> angelegt — jetzt noch <router-link to="/groups" class="underline">Mitglieder aufnehmen</router-link>, sonst erreicht der Alarm niemanden.</li>
        <li v-else>Alarmiert wird die Gruppe <strong>{{ result.group.name }}</strong> über {{ f.channels.join(', ') }}.</li>
        <li v-if="result.manual_rule">Regel für den Button: Quelle <code>MANUAL</code>, Stichwort <code>{{ f.keyword }}</code>.</li>
        <li v-if="result.webhook_rule">Regel für automatische Auslösung: Quelle <code>WEBHOOK</code>, Stichwort <code>{{ f.keyword }}</code>.</li>
      </ul>
      <div v-if="result.webhook_example" class="mb-4">
        <div class="text-sm font-medium mb-1">Automatische Auslösung per API</div>
        <pre class="text-xs bg-gray-900 text-gray-100 rounded-lg p-3 overflow-x-auto">curl -X POST {{ origin }}/api/events \
  -H "X-API-Key: &lt;API-Schlüssel&gt;" -H "Content-Type: application/json" \
  -d '{{ JSON.stringify(result.webhook_example.body) }}'</pre>
        <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">API-Schlüssel legen Administratoren unter <em>API Keys</em> an.</p>
      </div>
      <div class="flex gap-2">
        <router-link to="/panel" class="btn-primary">Zum Bedienfeld</router-link>
        <button class="btn-ghost" @click="reset">Weiteren Alarm anlegen</button>
        <router-link to="/alarms" class="btn-ghost">Alle Alarme</router-link>
      </div>
    </div>

    <form v-else class="card space-y-4" @submit.prevent="next">
      <!-- 1 Was -->
      <template v-if="step === 0">
        <h2 class="text-base font-semibold">Was soll ausgelöst werden?</h2>
        <div>
          <label class="label">Name (Beschriftung des Buttons)</label>
          <input v-model="f.name" class="input" required maxlength="100" placeholder="z. B. Brandalarm Werk Mitte" @input="suggestKeyword" />
        </div>
        <div>
          <label class="label">Beschreibung (optional)</label>
          <input v-model="f.description" class="input" placeholder="Kurzer Hinweis, wann dieser Alarm gedacht ist" />
        </div>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="label">Stichwort</label>
            <input v-model="f.keyword" class="input font-mono" required maxlength="50" @input="keywordTouched = true" placeholder="BRAND" />
            <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Verbindet Button, Regel und API-Aufruf. Nur Buchstaben, Ziffern und . _ -</p>
          </div>
          <div>
            <label class="label">Farbe des Buttons</label>
            <div class="flex gap-2 pt-1">
              <button v-for="(cls, k) in SWATCH" :key="k" type="button" class="w-8 h-8 rounded-full border-2" :class="[cls, f.color === k ? 'border-gray-900 dark:border-white ring-2 ring-offset-2 ring-gray-400' : 'border-transparent']" :title="k" @click="f.color = k"></button>
            </div>
          </div>
        </div>
        <div>
          <label class="label">Alarmtext</label>
          <textarea v-model="f.message" rows="3" class="input" maxlength="1000" placeholder="Wird den Alarmierten zugestellt, z. B. „Feueralarm im Werk Mitte — Sammelplatz Nord“"></textarea>
          <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Beim Auslösen wird automatisch „ausgelöst von &lt;Name&gt;“ angehängt. Kanalspezifische Vorlagen (Menü Templates) gelten weiter.</p>
        </div>
        <label class="flex items-center gap-2 text-sm"><input type="checkbox" v-model="f.confirm" /> Vor dem Auslösen eine Sicherheitsabfrage zeigen (empfohlen)</label>
      </template>

      <!-- 2 Wer -->
      <template v-else-if="step === 1">
        <h2 class="text-base font-semibold">Wer wird alarmiert?</h2>
        <div>
          <label class="label">Alarmgruppe</label>
          <div v-if="auth.can('konfig')" class="flex gap-4 mb-2 text-sm">
            <label class="flex items-center gap-1.5"><input type="radio" :value="false" v-model="useNewGroup" /> vorhandene Gruppe</label>
            <label class="flex items-center gap-1.5"><input type="radio" :value="true" v-model="useNewGroup" /> neue Gruppe anlegen</label>
          </div>
          <select v-if="!useNewGroup" v-model.number="f.group_id" class="input" required>
            <option :value="0" disabled>– Gruppe wählen –</option>
            <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }} ({{ g.member_count }} Mitglieder)</option>
          </select>
          <div v-else class="grid grid-cols-2 gap-3">
            <input v-model="f.new_group.name" class="input" placeholder="Name der neuen Gruppe" required />
            <input v-model="f.new_group.description" class="input" placeholder="Beschreibung (optional)" />
          </div>
          <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Die Mitglieder der Gruppe werden alarmiert <strong>und</strong> dürfen den Button auslösen (zusätzlich zu den Administratoren).</p>
        </div>
        <div>
          <label class="label">Über welche Kanäle?</label>
          <div class="flex flex-wrap gap-x-5 gap-y-1.5">
            <label v-for="c in allChannels" :key="c" class="flex items-center gap-1.5 text-sm"><input type="checkbox" :value="c" v-model="f.channels" /> {{ c }}</label>
          </div>
          <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Nur eingerichtete Kanäle (Menü Kanäle) wirken. Zum Beispiel <code>sms</code> und <code>voice</code> für Alarme, die man nicht übersehen darf.</p>
        </div>
      </template>

      <!-- 3 Wie -->
      <template v-else-if="step === 2">
        <h2 class="text-base font-semibold">Wie verhält sich der Alarm?</h2>
        <label class="flex items-start gap-2 text-sm">
          <input type="checkbox" v-model="f.require_ack" class="mt-0.5" />
          <span><strong>Quittierung erwarten</strong> — die Alarmierten bestätigen den Empfang (z. B. per SMS-Antwort oder Taste am Telefon). Voraussetzung für Wiederholung und Eskalation.</span>
        </label>

        <div :class="f.require_ack ? '' : 'opacity-50 pointer-events-none'" class="space-y-4 pl-1">
          <div>
            <label class="flex items-center gap-2 text-sm font-medium"><input type="checkbox" v-model="repeatOn" /> Wiederholen, bis jemand quittiert</label>
            <div v-if="repeatOn" class="flex items-center gap-3 mt-2 text-sm">
              alle <input v-model.number="f.repeat_interval_sec" type="number" min="30" class="input w-24" /> Sekunden, höchstens
              <input v-model.number="f.repeat_max" type="number" min="1" max="20" class="input w-20" /> mal
            </div>
          </div>
          <div>
            <label class="label">Eskalation, wenn niemand quittiert</label>
            <select v-model="escMode" class="input mb-2">
              <option value="none">keine</option>
              <option value="policy" :disabled="!policies.length">Eskalationsrichtlinie verwenden{{ policies.length ? '' : ' (keine vorhanden)' }}</option>
              <option value="own">zusätzliche Kanäle nach Wartezeit</option>
            </select>
            <select v-if="escMode === 'policy'" v-model.number="f.escalation_policy_id" class="input">
              <option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
            <div v-if="escMode === 'own'" class="space-y-2">
              <div class="flex flex-wrap gap-x-5 gap-y-1.5">
                <label v-for="c in allChannels" :key="'e' + c" class="flex items-center gap-1.5 text-sm"><input type="checkbox" :value="c" v-model="f.escalation_channels" /> {{ c }}</label>
              </div>
              <div class="flex items-center gap-2 text-sm">nach <input v-model.number="f.escalation_delay_seconds" type="number" min="0" class="input w-24" /> Sekunden</div>
            </div>
          </div>
        </div>

        <div class="max-w-xs">
          <label class="label">Priorität</label>
          <input v-model.number="f.priority" type="number" min="0" max="100" class="input" />
          <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Kleiner = wichtiger, falls mehrere Regeln passen. Standard 10.</p>
        </div>
      </template>

      <!-- 4 Auslöser -->
      <template v-else-if="step === 3">
        <h2 class="text-base font-semibold">Wie wird der Alarm ausgelöst?</h2>
        <label class="flex items-start gap-2 text-sm rounded-lg border border-gray-200 dark:border-slate-700 p-3">
          <input type="checkbox" v-model="f.manual" class="mt-0.5" />
          <span><strong>Button im Alarmbedienfeld</strong> — Administratoren und Mitglieder der Alarmgruppe lösen per Knopfdruck aus.</span>
        </label>
        <label v-if="auth.can('konfig')" class="flex items-start gap-2 text-sm rounded-lg border border-gray-200 dark:border-slate-700 p-3">
          <input type="checkbox" v-model="f.webhook" class="mt-0.5" />
          <span><strong>Automatisch per API / Webhook</strong> — Monitoring oder andere Systeme melden das Stichwort an <code>/api/events</code>. Nach dem Anlegen zeigt der Assistent den Aufruf.</span>
        </label>
        <p class="text-xs text-gray-500 dark:text-slate-400">Beides ist möglich; die Alarmierung (Gruppe, Kanäle, Quittierung) ist in beiden Fällen dieselbe.</p>
      </template>

      <!-- 5 Prüfen -->
      <template v-else>
        <h2 class="text-base font-semibold">Zusammenfassung</h2>
        <dl class="grid grid-cols-[10rem_1fr] gap-y-1.5 text-sm">
          <dt class="text-gray-500 dark:text-slate-400">Name</dt><dd class="font-medium">{{ f.name }}</dd>
          <dt class="text-gray-500 dark:text-slate-400">Stichwort</dt><dd class="font-mono">{{ f.keyword }}</dd>
          <dt class="text-gray-500 dark:text-slate-400">Alarmtext</dt><dd>{{ f.message || '(Name wird verwendet)' }}</dd>
          <dt class="text-gray-500 dark:text-slate-400">Alarmgruppe</dt><dd>{{ groupLabel }}</dd>
          <dt class="text-gray-500 dark:text-slate-400">Kanäle</dt><dd>{{ f.channels.join(', ') }}</dd>
          <dt class="text-gray-500 dark:text-slate-400">Quittierung</dt><dd>{{ f.require_ack ? 'erwartet' : 'nicht erwartet' }}</dd>
          <dt v-if="repeatOn" class="text-gray-500 dark:text-slate-400">Wiederholung</dt><dd v-if="repeatOn">alle {{ f.repeat_interval_sec }} s, höchstens {{ f.repeat_max }}×</dd>
          <dt v-if="escMode !== 'none'" class="text-gray-500 dark:text-slate-400">Eskalation</dt><dd v-if="escMode !== 'none'">{{ escLabel }}</dd>
          <dt class="text-gray-500 dark:text-slate-400">Auslöser</dt><dd>{{ [f.manual ? 'Button im Bedienfeld' : '', f.webhook ? 'API / Webhook' : ''].filter(Boolean).join(' + ') }}</dd>
        </dl>
        <div class="text-xs bg-amber-50 dark:bg-amber-900/20 border border-amber-200 dark:border-amber-700 rounded-lg px-3 py-2 text-amber-800 dark:text-amber-200">
          Der Alarm ist nach dem Anlegen sofort scharf. Ausgelöst werden echte Benachrichtigungen an die Gruppe — zum Testen am besten zuerst eine Testgruppe verwenden.
        </div>
      </template>

      <div v-if="error" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ error }}</div>
      <div class="flex justify-between pt-2">
        <button type="button" class="btn-ghost" :disabled="step === 0 || busy" @click="back">← Zurück</button>
        <button type="submit" class="btn-primary" :disabled="busy">{{ step === STEPS.length - 1 ? (busy ? 'Lege an …' : 'Alarm anlegen') : 'Weiter →' }}</button>
      </div>
    </form>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { apiClient } from '../api/index.js'
import { useAuthStore } from '../stores/auth.js'

const auth = useAuthStore()

const STEPS = ['Was', 'Wer', 'Wie', 'Auslöser', 'Prüfen']
const SWATCH = { red: 'bg-red-600', orange: 'bg-orange-500', yellow: 'bg-yellow-400', blue: 'bg-blue-600', gray: 'bg-gray-500' }
const step = ref(0)
const busy = ref(false)
const error = ref('')
const loadError = ref('')
const result = ref(null)
const groups = ref([])
const policies = ref([])
const allChannels = ref(['voice', 'voice-smseagle', 'sms', 'email', 'teams'])
const useNewGroup = ref(false)
const repeatOn = ref(false)
const escMode = ref('none')
const keywordTouched = ref(false)
const origin = window.location.origin

const blank = () => ({
  name: '', description: '', keyword: '', message: '', color: 'red', confirm: true,
  group_id: 0, new_group: { name: '', description: '' }, channels: ['sms'],
  require_ack: true, repeat_interval_sec: 300, repeat_max: 3, escalation_policy_id: null, escalation_channels: [], escalation_delay_seconds: 120,
  priority: 10, manual: true, webhook: false,
})
const f = reactive(blank())

const groupLabel = computed(() => (useNewGroup.value ? `${f.new_group.name} (neu)` : groups.value.find((g) => g.id === f.group_id)?.name ?? ''))
const escLabel = computed(() => (escMode.value === 'policy'
  ? `Richtlinie „${policies.value.find((p) => p.id === f.escalation_policy_id)?.name ?? ''}“`
  : `${f.escalation_channels.join(', ')} nach ${f.escalation_delay_seconds} s`))

// Stichwort aus dem Namen vorschlagen, bis man es selbst ändert
function suggestKeyword() {
  if (keywordTouched.value) return
  f.keyword = f.name.normalize('NFD').replace(/[̀-ͯ]/g, '').toUpperCase().replace(/[^A-Z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 30)
}

watch(() => f.require_ack, (on) => { if (!on) { repeatOn.value = false; escMode.value = 'none' } })

function validate() {
  if (step.value === 0) {
    if (!f.name.trim()) return 'Bitte einen Namen eingeben.'
    if (!/^[A-Za-z0-9][A-Za-z0-9_.-]{0,49}$/.test(f.keyword)) return 'Stichwort: nur Buchstaben, Ziffern und . _ - (keine Leerzeichen), z. B. BRAND.'
  }
  if (step.value === 1) {
    if (useNewGroup.value ? !f.new_group.name.trim() : !f.group_id) return 'Bitte eine Alarmgruppe wählen oder anlegen.'
    if (!f.channels.length) return 'Bitte mindestens einen Kanal wählen.'
  }
  if (step.value === 2) {
    if (repeatOn.value && (f.repeat_interval_sec < 30 || f.repeat_max < 1)) return 'Wiederholung: mindestens 30 Sekunden Abstand und 1 Versuch.'
    if (escMode.value === 'policy' && !f.escalation_policy_id) return 'Bitte eine Eskalationsrichtlinie wählen.'
    if (escMode.value === 'own' && !f.escalation_channels.length) return 'Bitte Kanäle für die Eskalation wählen.'
  }
  if (step.value === 3 && !f.manual && !f.webhook) return 'Bitte mindestens einen Auslöser wählen.'
  return ''
}

function back() { error.value = ''; if (step.value > 0) step.value-- }

async function next() {
  error.value = ''
  const msg = validate()
  if (msg) { error.value = msg; return }
  if (step.value < STEPS.length - 1) { step.value++; return }
  busy.value = true
  try {
    const body = {
      name: f.name, description: f.description, keyword: f.keyword, message: f.message, color: f.color, confirm: f.confirm,
      group_id: useNewGroup.value ? 0 : f.group_id, new_group: useNewGroup.value ? f.new_group : null,
      channels: f.channels, priority: f.priority, require_ack: f.require_ack,
      repeat_interval_sec: repeatOn.value ? f.repeat_interval_sec : 0, repeat_max: repeatOn.value ? f.repeat_max : 0,
      escalation_policy_id: escMode.value === 'policy' ? f.escalation_policy_id : null,
      escalation_channels: escMode.value === 'own' ? f.escalation_channels : [],
      escalation_delay_seconds: escMode.value === 'own' ? f.escalation_delay_seconds : 0,
      manual: f.manual, webhook: f.webhook,
    }
    result.value = (await apiClient.post('/api/alarms/wizard', body)).data
  } catch (e) {
    error.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Der Alarm konnte nicht angelegt werden'
  } finally {
    busy.value = false
  }
}

function reset() {
  Object.assign(f, blank())
  step.value = 0; result.value = null; useNewGroup.value = false; repeatOn.value = false; escMode.value = 'none'; keywordTouched.value = false
  load()
}

async function load() {
  try {
    const [g, ep] = await Promise.all([apiClient.get('/api/groups'), apiClient.get('/api/escalation-policies')])
    // Webhook-Ziele dürfen nur Konfigurationsrollen lesen — für Gruppenadmins fehlen sie einfach.
    let wh = { data: [] }
    try { wh = await apiClient.get('/api/webhook-targets') } catch { /* keine Berechtigung */ }
    // Gruppenadmins dürfen nur Alarme für Gruppen anlegen, die sie verwalten
    groups.value = auth.can('konfig') ? g.data.groups : g.data.groups.filter((x) => x.my_role === 'admin')
    policies.value = ep.data ?? []
    allChannels.value = ['voice', 'voice-smseagle', 'sms', 'email', 'teams', ...(wh.data ?? []).filter((t) => t.active).map((t) => t.name)]
    if (!groups.value.length && auth.can('konfig')) useNewGroup.value = true
  } catch (e) {
    loadError.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Daten für den Assistenten konnten nicht geladen werden'
  }
}

onMounted(load)
</script>
