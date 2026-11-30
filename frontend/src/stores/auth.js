import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { apiClient, setAuthToken } from '../api/index.js'

// Rollen (kombinierbar) — Namen wie im Backend (internal/auth/roles.go)
export const ROLE_LABELS = {
  admin:   'Administrator',
  konfig:  'Konfiguration',
  betrieb: 'Betrieb',
  viewer:  'Betrachter',
}

export const useAuthStore = defineStore('auth', () => {
  const token = ref(localStorage.getItem('alarmcore_token') || '')
  const user = ref(JSON.parse(localStorage.getItem('alarmcore_user') || 'null'))

  if (token.value) setAuthToken(token.value)

  const isLoggedIn = computed(() => !!token.value)
  const roles = computed(() => user.value?.roles ?? [])
  const isAdmin = computed(() => roles.value.includes('admin'))
  // Gruppenadmin: verwaltet mindestens eine Gruppe (Mitglieder + deren Alarme), ohne globale Rolle konfig
  const groupAdmin = computed(() => !!user.value?.group_admin)
  // Konto ist angemeldet, hat aber noch keine Rolle (Freischaltung durch einen Administrator offen)
  const noRights = computed(() => isLoggedIn.value && !!user.value?.roles && roles.value.length === 0)
  const roleLabels = computed(() => roles.value.map((r) => ROLE_LABELS[r] ?? r))

  /**
   * Darf der Benutzer das? Ohne Argumente: mindestens eine beliebige Rolle.
   * Mit Rollen: admin immer, sonst eine der genannten Rollen.
   */
  function can(...wanted) {
    if (!roles.value.length) return false
    if (isAdmin.value) return true
    if (!wanted.length) return true
    return wanted.some((r) => roles.value.includes(r))
  }

  // Alarme anlegen/ändern: konfig überall, Gruppenadmins in ihren Gruppen
  const canManageAlarms = computed(() => can('konfig') || (roles.value.length > 0 && groupAdmin.value))

  function store(u) {
    user.value = u
    localStorage.setItem('alarmcore_user', JSON.stringify(u))
  }

  async function login(username, password) {
    const res = await apiClient.post('/auth/login', { username, password })
    token.value = res.data.token
    localStorage.setItem('alarmcore_token', token.value)
    setAuthToken(token.value)
    if (res.data.user) store(res.data.user)
    else await fetchMe()
  }

  async function fetchMe() {
    const res = await apiClient.get('/auth/me')
    store(res.data)
  }

  // Eigene Stammdaten ändern (nur lokale Konten); der Server liefert das aktualisierte Konto.
  async function updateProfile(payload) {
    const res = await apiClient.post('/auth/profile', payload)
    if (res.data) store(res.data)
  }

  // Eigenes Passwort ändern; der Server beendet alle Sitzungen und liefert ein frisches Token.
  async function changePassword(current_password, new_password) {
    const res = await apiClient.post('/auth/password', { current_password, new_password })
    token.value = res.data.token
    localStorage.setItem('alarmcore_token', token.value)
    setAuthToken(token.value)
  }

  function logout() {
    token.value = ''
    user.value = null
    localStorage.removeItem('alarmcore_token')
    localStorage.removeItem('alarmcore_user')
    setAuthToken(null)
  }

  return { token, user, roles, roleLabels, isLoggedIn, isAdmin, groupAdmin, canManageAlarms, noRights, can, login, fetchMe, updateProfile, changePassword, logout }
})
