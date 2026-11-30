import axios from 'axios'

export const apiClient = axios.create({
  baseURL: import.meta.env.VITE_API_BASE ?? '/',
  headers: { 'Content-Type': 'application/json' },
})

apiClient.interceptors.response.use(
  (response) => response,
  (error) => {
    if (error.response?.status === 401 && !error.config?.url?.includes('/auth/login')) {
      localStorage.removeItem('alarmcore_token')
      localStorage.removeItem('alarmcore_user')
      window.location.href = '/login'
    }
    if (error.response?.status === 403) {
      // Für diese Aktion fehlt die Rolle — App.vue zeigt einen Hinweis.
      window.dispatchEvent(new CustomEvent('alarm:forbidden'))
    }
    return Promise.reject(error)
  },
)

export function setAuthToken(token) {
  if (token) {
    apiClient.defaults.headers.common.Authorization = `Bearer ${token}`
  } else {
    delete apiClient.defaults.headers.common.Authorization
  }
}
