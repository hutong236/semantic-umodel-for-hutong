import { createRouter, createWebHistory, type NavigationGuardNext, type RouteLocationNormalized, type RouteRecordRaw } from 'vue-router'
import { setUnauthorizedHandler } from '@/api/client'
import { useAuthStore } from '@/stores/auth'

const routes: RouteRecordRaw[] = [
  { path: '/login', name: 'login', component: () => import('@/views/Login.vue') },
  {
    path: '/settings/:tab',
    name: 'settings',
    component: () => import('@/views/Settings.vue'),
    meta: { requiresAuth: true },
  },
  {
    // CMDB 来源四页共享布局（架构 §2.2：SourceLayout + StageNav）。
    path: '/sources/cmdb',
    component: () => import('@/components/SourceLayout.vue'),
    meta: { requiresAuth: true },
    children: [
      { path: 'discover', name: 'cmdb-discover', component: () => import('@/views/DiscoverView.vue') },
      { path: 'collect', name: 'cmdb-collect', component: () => import('@/views/CollectView.vue') },
      { path: 'mapping', name: 'cmdb-mapping', component: () => import('@/views/MappingView.vue') },
      { path: 'input', name: 'cmdb-input', component: () => import('@/views/InputView.vue') },
    ],
  },
  {
    // 同步公共页（五子系统共用）：列表与运行详情。
    path: '/sync',
    component: () => import('@/components/SourceLayout.vue'),
    meta: { requiresAuth: true },
    children: [
      { path: '', name: 'sync-list', component: () => import('@/views/SyncListView.vue') },
      { path: ':runId', name: 'sync-detail', component: () => import('@/views/RunDetailView.vue') },
    ],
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

/** API 401 统一跳登录：携带回跳地址，登录成功后回到原页面（AC16）。 */
setUnauthorizedHandler(() => {
  const current = router.currentRoute.value.fullPath
  void router.push({ name: 'login', query: current === '/login' ? {} : { redirect: current } })
})
