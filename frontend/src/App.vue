<template>
  <router-view v-if="route.meta.public" />

  <div v-else class="flex h-screen overflow-hidden bg-[#e8edf3] dark:bg-slate-900">
    <AppSidebar @open-help="helpOpen = true" />

    <main class="flex-1 overflow-y-auto px-8 py-7">
      <router-view />
    </main>

    <HelpPanel :open="helpOpen" @close="helpOpen = false" />

    <!-- Für die Aktion fehlt die Rolle (Antwort 403 des Servers) -->
    <transition name="fade">
      <div v-if="forbidden" class="fixed bottom-4 right-4 z-[60] max-w-sm bg-amber-50 dark:bg-amber-900/80 border border-amber-300 dark:border-amber-700 text-amber-900 dark:text-amber-100 text-sm rounded-lg shadow-lg px-4 py-3">
        <strong>Keine Berechtigung</strong> für diese Aktion. Dafür ist eine andere Rolle nötig — ein Administrator kann sie unter „Benutzer“ vergeben.
      </div>
    </transition>
  </div>
</template>

<script setup>
import { ref, onMounted, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'
import AppSidebar from './components/AppSidebar.vue'
import HelpPanel from './components/HelpPanel.vue'
import { useAuthStore } from './stores/auth.js'
import { useThemeStore } from './stores/theme.js'

const route = useRoute()
const auth = useAuthStore()
useThemeStore()

const helpOpen = ref(false)
const forbidden = ref(false)
let forbiddenTimer = null
function onForbidden() {
  forbidden.value = true
  clearTimeout(forbiddenTimer)
  forbiddenTimer = setTimeout(() => { forbidden.value = false }, 5000)
}

function onKeydown(e) {
  if (e.key === 'F1') { e.preventDefault(); helpOpen.value = !helpOpen.value }
}

onMounted(async () => {
  if (auth.isLoggedIn) {
    await auth.fetchMe().catch((e) => {
      if (e.response?.status === 401) auth.logout()
    })
  }
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('alarm:forbidden', onForbidden)
})
onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('alarm:forbidden', onForbidden)
})
</script>
