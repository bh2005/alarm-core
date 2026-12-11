import { ref } from 'vue'
import { defineStore } from 'pinia'

export const useThemeStore = defineStore('theme', () => {
  // Ohne gespeicherte Wahl gilt die Einstellung des Betriebssystems
  const saved  = localStorage.getItem('alarmcore_theme')
  const isDark = ref(saved ? saved === 'dark' : !!window.matchMedia?.('(prefers-color-scheme: dark)').matches)

  function apply() {
    document.documentElement.classList.toggle('dark', isDark.value)
  }

  function toggle() {
    isDark.value = !isDark.value
    localStorage.setItem('alarmcore_theme', isDark.value ? 'dark' : 'light')
    apply()
  }

  apply()

  return { isDark, toggle }
})
