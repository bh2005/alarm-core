<template>
  <div class="max-w-xl mx-auto mt-16">
    <div class="card text-center">
      <div class="mx-auto w-12 h-12 rounded-full bg-amber-100 dark:bg-amber-900/40 flex items-center justify-center mb-4">
        <svg class="w-6 h-6 text-amber-600 dark:text-amber-300" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z"/>
        </svg>
      </div>
      <h1 class="text-xl font-bold mb-2">Noch keine Berechtigung</h1>
      <p class="text-sm text-gray-600 dark:text-slate-300 mb-1">
        Sie sind als <strong>{{ auth.user?.full_name || auth.user?.username }}</strong> angemeldet, Ihrem Konto ist aber noch keine Rolle zugewiesen.
      </p>
      <p class="text-sm text-gray-600 dark:text-slate-300 mb-5">
        Bitte wenden Sie sich an einen Administrator des Alarmservers. Sobald eine Rolle vergeben ist, endet diese Sitzung — bitte melden Sie sich danach neu an.
      </p>
      <div v-if="msg" class="text-sm text-gray-600 dark:text-slate-300 mb-3">{{ msg }}</div>
      <div class="flex justify-center gap-2">
        <button class="btn-primary" :disabled="busy" @click="recheck">Erneut prüfen</button>
        <button class="btn-ghost" @click="logout">Abmelden</button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '../stores/auth.js'

const auth = useAuthStore()
const router = useRouter()
const busy = ref(false)
const msg = ref('')

async function recheck() {
  busy.value = true
  msg.value = ''
  try {
    await auth.fetchMe()
    if (auth.noRights) msg.value = 'Es ist weiterhin keine Rolle zugewiesen.'
    else router.push('/dashboard')
  } catch {
    msg.value = 'Prüfung fehlgeschlagen — bitte erneut anmelden.'
  } finally {
    busy.value = false
  }
}

function logout() {
  auth.logout()
  router.push('/login')
}
</script>
