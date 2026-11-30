<template>
  <div class="max-w-4xl">
    <div v-if="loadError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2 mb-3">{{ loadError }}</div>

    <form v-if="loaded" class="space-y-5" @submit.prevent="save">
      <div class="card">
        <div class="flex items-center justify-between mb-3">
          <h2 class="text-base font-semibold">Anmeldung über Active Directory</h2>
          <label class="flex items-center gap-2 text-sm cursor-pointer">
            <input type="checkbox" v-model="f.enabled" />
            <span :class="f.enabled ? 'text-green-700 dark:text-green-300 font-medium' : 'text-gray-500'">{{ f.enabled ? 'eingeschaltet' : 'ausgeschaltet' }}</span>
          </label>
        </div>
        <p class="text-xs text-gray-500 dark:text-slate-400 mb-4">
          Lokale Konten bleiben immer nutzbar und werden nie an das AD weitergereicht. Änderungen gelten sofort, ein Neustart ist nicht nötig.
        </p>

        <div class="space-y-3">
          <div>
            <label class="label">Server (URL)</label>
            <input v-model="f.url" class="input font-mono text-xs" placeholder="ldaps://dc1.example.com:636 ldaps://dc2.example.com:636" />
            <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Mehrere Server mit Leerzeichen oder Komma trennen = Ausfallsicherung. Abgelehnte Passwörter werden nie auf einem zweiten Server wiederholt.</p>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div>
              <label class="label">Base-DN</label>
              <input v-model="f.base_dn" class="input font-mono text-xs" placeholder="DC=corp,DC=example,DC=com" />
            </div>
            <div>
              <label class="label">Domain (UPN-Suffix)</label>
              <input v-model="f.domain" class="input" placeholder="example.com" />
              <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Anmeldung ohne Service-Konto als <code>benutzer@domain</code>.</p>
            </div>
          </div>
          <div>
            <label class="label">Benutzerfilter</label>
            <input v-model="f.user_filter" class="input font-mono text-xs" />
            <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Muss <code>{username}</code> enthalten.</p>
          </div>

          <details class="rounded-lg border border-gray-200 dark:border-slate-700 p-3">
            <summary class="text-sm font-medium cursor-pointer">Erweitert: Service-Konto, CA-Zertifikat, Pflichtgruppe</summary>
            <div class="space-y-3 mt-3">
              <div class="grid grid-cols-2 gap-3">
                <div>
                  <label class="label">Bind-DN (optional)</label>
                  <input v-model="f.bind_dn" class="input font-mono text-xs" placeholder="leer = UPN-Bind" />
                </div>
                <div>
                  <label class="label">Bind-Passwort</label>
                  <input v-model="f.bind_password" type="password" class="input" autocomplete="new-password"
                    :placeholder="pub.bind_password_set ? '•••••• gesetzt (leer lassen = behalten)' : ''" />
                  <label v-if="pub.bind_password_set" class="flex items-center gap-1 text-xs mt-1 cursor-pointer">
                    <input type="checkbox" v-model="f.clear_bind_password" /> Gespeichertes Passwort löschen
                  </label>
                </div>
              </div>
              <div>
                <label class="label">CA-Zertifikat (PEM, mehrere hintereinander möglich)</label>
                <textarea v-model="f.ca_pem" rows="5" class="input font-mono text-xs" placeholder="-----BEGIN CERTIFICATE-----&#10;…&#10;-----END CERTIFICATE-----"></textarea>
                <p class="text-xs text-gray-500 dark:text-slate-400 mt-1">Für ldaps:// mit interner CA (Root- und Zwischenzertifikat der internen CA). Leer = Zertifikate des Systems.</p>
              </div>
              <div>
                <label class="label">Pflichtgruppe (DN, optional)</label>
                <input v-model="f.required_group" class="input font-mono text-xs" placeholder="nur Mitglieder dieser Gruppe dürfen sich anmelden" />
              </div>
              <label class="flex items-center gap-2 text-sm cursor-pointer">
                <input type="checkbox" v-model="f.nested_groups" /> Verschachtelte Gruppen auflösen
              </label>
            </div>
          </details>
        </div>
      </div>

      <div class="card">
        <h2 class="text-base font-semibold mb-1">Rollen aus AD-Gruppen</h2>
        <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">
          Pro Rolle kann eine AD-Gruppe (DN) eingetragen werden. Sobald mindestens eine Gruppe zugeordnet ist, bestimmt das Verzeichnis die Rollen bei <strong>jeder</strong> Anmeldung.
          Ohne Zuordnung bleiben von Hand vergebene Rollen erhalten. Die Gruppen-DNs zeigt der Verbindungstest unten unter „Gruppen des Benutzers“.
        </p>
        <div class="space-y-2">
          <div v-for="r in roles" :key="r.id" class="grid grid-cols-[9rem_1fr] gap-3 items-center">
            <label class="text-sm font-medium">{{ r.label }}</label>
            <input v-model="f.group_roles[r.id]" class="input font-mono text-xs" placeholder="CN=…,OU=…,DC=…" />
          </div>
        </div>

        <div class="mt-4 pt-4 border-t border-gray-100 dark:border-slate-700/60">
          <label class="label">Rollen für Benutzer ohne passende Gruppe</label>
          <div class="flex flex-wrap gap-4 mb-1">
            <label v-for="r in roles.filter((x) => x.id !== 'admin')" :key="r.id" class="flex items-center gap-1.5 text-sm cursor-pointer">
              <input type="checkbox" :checked="f.default_roles.includes(r.id)" @change="toggleDefault(r.id, $event.target.checked)" /> {{ r.label }}
            </label>
          </div>
          <p class="text-xs text-gray-500 dark:text-slate-400">
            Nichts angekreuzt = das Konto wird angelegt, hat aber <strong>keine Rechte</strong> und sieht nur einen Hinweis, bis ein Administrator eine Rolle vergibt.
            „Administrator“ kann hier nicht als Standard vergeben werden.
          </p>
          <label class="flex items-center gap-2 text-sm cursor-pointer mt-3">
            <input type="checkbox" v-model="f.auto_create" /> Konten beim ersten AD-Login automatisch anlegen
          </label>
        </div>
      </div>

      <div v-if="saveError" class="text-red-600 text-sm bg-red-50 border border-red-200 rounded-lg px-3 py-2">{{ saveError }}</div>
      <div v-if="saved" class="text-green-700 text-sm bg-green-50 border border-green-200 rounded-lg px-3 py-2">Gespeichert und aktiv.</div>
      <div class="flex justify-end"><button type="submit" class="btn-primary" :disabled="busy">Speichern</button></div>
    </form>

    <!-- Verbindungstest -->
    <div v-if="loaded" class="card mt-5">
      <h2 class="text-base font-semibold mb-1">Verbindungstest</h2>
      <p class="text-xs text-gray-500 dark:text-slate-400 mb-3">
        Prüft die Einstellungen aus dem Formular (auch ungespeichert). Mit Benutzername und Passwort läuft die komplette Anmeldung durch; das Passwort wird nicht gespeichert.
      </p>
      <div class="grid grid-cols-2 gap-3 mb-3">
        <input v-model="test.username" class="input" placeholder="Testbenutzer (z. B. ks12345)" autocomplete="off" />
        <input v-model="test.password" type="password" class="input" placeholder="Passwort" autocomplete="new-password" />
      </div>
      <button class="btn-ghost" :disabled="testing" @click="runTest">{{ testing ? 'Teste …' : 'Verbindung testen' }}</button>

      <div v-if="result" class="mt-4">
        <div class="text-sm font-medium mb-2" :class="result.ok ? 'text-green-700 dark:text-green-300' : 'text-red-600'">
          {{ result.ok ? 'Test erfolgreich' : 'Test fehlgeschlagen' }}
        </div>
        <ul class="space-y-1 text-sm">
          <li v-for="(s, i) in result.steps" :key="i" class="flex gap-2">
            <span :class="s.ok ? 'text-green-600' : 'text-red-600'">{{ s.ok ? '✓' : '✗' }}</span>
            <span><span class="font-medium">{{ s.step }}</span><span v-if="s.detail" class="text-gray-600 dark:text-slate-300 break-all"> — {{ s.detail }}</span></span>
          </li>
        </ul>
        <div v-if="result.user" class="mt-3 text-xs text-gray-600 dark:text-slate-300">
          Konto: <strong>{{ result.user.Username }}</strong>
          <span v-if="result.user.FullName"> · {{ result.user.FullName }}</span>
          · Rollen aus Gruppen: {{ (result.user.Roles || []).join(', ') || 'keine' }}
        </div>
      </div>
      <div v-if="testError" class="mt-3 text-red-600 text-sm">{{ testError }}</div>
    </div>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { apiClient } from '../../api/index.js'

defineProps({ roles: { type: Array, default: () => [] } })

const loaded = ref(false)
const loadError = ref('')
const pub = ref({})
const f = reactive({
  enabled: false, url: '', base_dn: '', domain: '', bind_dn: '', bind_password: '', clear_bind_password: false,
  user_filter: '', ca_pem: '', required_group: '', group_roles: {}, default_roles: [], auto_create: true, nested_groups: true,
})
const busy = ref(false)
const saveError = ref('')
const saved = ref(false)
const test = reactive({ username: '', password: '' })
const testing = ref(false)
const result = ref(null)
const testError = ref('')

function fill(p) {
  pub.value = p
  Object.assign(f, {
    enabled: p.enabled, url: p.url, base_dn: p.base_dn, domain: p.domain, bind_dn: p.bind_dn, bind_password: '', clear_bind_password: false,
    user_filter: p.user_filter, ca_pem: p.ca_pem, required_group: p.required_group,
    group_roles: { admin: '', konfig: '', betrieb: '', viewer: '', ...(p.group_roles || {}) },
    default_roles: [...(p.default_roles || [])], auto_create: p.auto_create, nested_groups: p.nested_groups,
  })
}

async function load() {
  try {
    fill((await apiClient.get('/api/ldap')).data)
    loaded.value = true
  } catch (e) {
    loadError.value = typeof e.response?.data === 'string' ? e.response.data : 'Einstellungen konnten nicht geladen werden'
  }
}

function toggleDefault(id, on) {
  const s = new Set(f.default_roles)
  if (on) s.add(id)
  else s.delete(id)
  f.default_roles = ['konfig', 'betrieb', 'viewer'].filter((x) => s.has(x))
}

const patch = () => ({ ...f })

async function save() {
  busy.value = true
  saveError.value = ''
  saved.value = false
  try {
    fill((await apiClient.put('/api/ldap', patch())).data)
    saved.value = true
  } catch (e) {
    saveError.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Speichern fehlgeschlagen'
  } finally {
    busy.value = false
  }
}

async function runTest() {
  testing.value = true
  result.value = null
  testError.value = ''
  try {
    const res = await apiClient.post('/api/ldap/test', { ...patch(), test_username: test.username, test_password: test.password })
    result.value = res.data
  } catch (e) {
    testError.value = typeof e.response?.data === 'string' ? e.response.data.trim() : 'Test konnte nicht ausgeführt werden'
  } finally {
    testing.value = false
    test.password = ''
  }
}

onMounted(load)
</script>
