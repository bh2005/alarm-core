import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../stores/auth.js'
import HandbuchView     from '../views/HandbuchView.vue'
import LoginView        from '../views/LoginView.vue'
import DashboardView    from '../views/DashboardView.vue'
import RulesView        from '../views/RulesView.vue'
import GroupsView       from '../views/GroupsView.vue'
import EventLogView     from '../views/EventLogView.vue'
import AnnouncementsView from '../views/AnnouncementsView.vue'
import UsersView        from '../views/UsersView.vue'
import ChannelsView     from '../views/ChannelsView.vue'
import CertificateView  from '../views/CertificateView.vue'
import ApiKeysView      from '../views/ApiKeysView.vue'
import MeView            from '../views/MeView.vue'
import MaintenanceView         from '../views/MaintenanceView.vue'
import HeartbeatsView          from '../views/HeartbeatsView.vue'
import TemplatesView           from '../views/TemplatesView.vue'
import StatsView               from '../views/StatsView.vue'
import EscalationPoliciesView  from '../views/EscalationPoliciesView.vue'
import WebhookTargetsView      from '../views/WebhookTargetsView.vue'
import LogsView                from '../views/LogsView.vue'
import AlarmPanelView          from '../views/AlarmPanelView.vue'
import AlarmsView              from '../views/AlarmsView.vue'
import AlarmWizardView         from '../views/AlarmWizardView.vue'
import NoRightsView            from '../views/NoRightsView.vue'

// meta.roles: erforderliche Rolle(n) (admin darf immer); ohne roles genügt irgendeine Rolle.
// meta.openToAll: auch Konten ohne Rolle (Hinweisseite, Profil, Handbuch).
const KONFIG = ['konfig']
const KONFIG_BETRIEB = ['konfig', 'betrieb']
const ADMIN = ['admin']   // nur admin (can() ohne Argumente hieße: irgendeine Rolle!)

const routes = [
  { path: '/login',        name: 'Login',        component: LoginView,        meta: { public: true } },
  { path: '/no-rights',    name: 'NoRights',     component: NoRightsView,     meta: { requiresAuth: true, openToAll: true } },
  { path: '/me',           name: 'Me',           component: MeView,           meta: { requiresAuth: true, openToAll: true } },
  { path: '/profile',      redirect: '/me' },
  { path: '/dashboard',    name: 'Dashboard',    component: DashboardView,    meta: { requiresAuth: true } },
  { path: '/panel',        name: 'AlarmPanel',   component: AlarmPanelView,   meta: { requiresAuth: true } },
  { path: '/alarms',       name: 'Alarms',       component: AlarmsView,       meta: { requiresAuth: true, roles: KONFIG, orGroupAdmin: true } },
  { path: '/alarms/new',   name: 'AlarmWizard',  component: AlarmWizardView,  meta: { requiresAuth: true, roles: KONFIG, orGroupAdmin: true } },
  { path: '/',             name: 'Rules',        component: RulesView,        meta: { requiresAuth: true } },
  { path: '/groups',       name: 'Groups',       component: GroupsView,       meta: { requiresAuth: true } },
  { path: '/events',       name: 'EventLog',     component: EventLogView,     meta: { requiresAuth: true } },
  { path: '/announcements',name: 'Announcements',component: AnnouncementsView,meta: { requiresAuth: true } },
  { path: '/users',        name: 'Users',        component: UsersView,        meta: { requiresAuth: true, roles: ADMIN } },
  { path: '/channels',     name: 'Channels',     component: ChannelsView,     meta: { requiresAuth: true, roles: ADMIN } },
  { path: '/certificate',  name: 'Certificate',  component: CertificateView,  meta: { requiresAuth: true, roles: ADMIN } },
  { path: '/logs',        name: 'Logs',        component: LogsView,        meta: { requiresAuth: true, roles: ADMIN } },
  { path: '/apikeys',      name: 'ApiKeys',      component: ApiKeysView,      meta: { requiresAuth: true, roles: ADMIN } },
  { path: '/maintenance',  name: 'Maintenance',  component: MaintenanceView,  meta: { requiresAuth: true } },
  { path: '/heartbeats',   name: 'Heartbeats',   component: HeartbeatsView,   meta: { requiresAuth: true } },
  { path: '/templates',    name: 'Templates',    component: TemplatesView,    meta: { requiresAuth: true } },
  { path: '/stats',               name: 'Stats',              component: StatsView,              meta: { requiresAuth: true } },
  { path: '/escalation-policies',name: 'EscalationPolicies', component: EscalationPoliciesView, meta: { requiresAuth: true } },
  { path: '/webhook-targets',    name: 'WebhookTargets',     component: WebhookTargetsView,     meta: { requiresAuth: true, roles: KONFIG } },
  { path: '/me/groups',          redirect: '/me' },
  { path: '/handbuch',     name: 'Handbuch',     component: HandbuchView,     meta: { requiresAuth: true, openToAll: true } },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (to.meta.requiresAuth && !auth.isLoggedIn) return { name: 'Login' }

  // Alte Sitzung ohne Rollen-Information (vor dem Update): Konto neu laden.
  if (auth.isLoggedIn && !auth.user?.roles) {
    try { await auth.fetchMe() } catch { /* 401 → Interceptor leitet zum Login */ }
    if (!auth.isLoggedIn) return { name: 'Login' }
  }

  if (to.name === 'Login' && auth.isLoggedIn) return auth.noRights ? { name: 'NoRights' } : { name: 'Dashboard' }

  if (to.meta.requiresAuth && !to.meta.openToAll) {
    if (auth.noRights) return { name: 'NoRights' }
    if (to.meta.roles && !auth.can(...to.meta.roles) && !(to.meta.orGroupAdmin && auth.groupAdmin)) return { name: 'Dashboard' }
  }
  // Wer Rechte hat, braucht die Hinweisseite nicht.
  if (to.name === 'NoRights' && auth.isLoggedIn && !auth.noRights) return { name: 'Dashboard' }
  return true
})

export default router
