import { createRouter, createWebHistory, type NavigationGuardNext, type RouteLocationNormalized, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const routes: RouteRecordRaw[] = [
  { path: '/login', name: 'login', component: () => import('@/views/Login.vue') },
  {
    path: '/settings/:tab',
    name: 'settings',
    component: () => import('@/views/Settings.vue'),
    meta: { requiresAuth: true },
  },
  { path: '/', redirect: '/settings/workspace' },
  { path: '/:pathMatch(.*)*', redirect: '/settings/workspace' },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
})

/** 无会话跳登录（03-api.md 第 1 节：会话过期清理页面缓存再登录）。 */
export function guard(to: RouteLocationNormalized, _from: RouteLocationNormalized, next: NavigationGuardNext): void {
  const auth = useAuthStore()
  if (!to.meta.requiresAuth) {
    next()
    return
  }
  if (!auth.isLoggedIn) {
    auth
      .fetchSession()
      .then(() => next())
      .catch(() => next({ name: 'login', query: { redirect: to.fullPath } }))
    return
  }
  next()
}

router.beforeEach(guard)
