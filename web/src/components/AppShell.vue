<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useSourceDraftStore } from '@/stores/sourceDraft'

/**
 * App 级全局壳（视觉权威 docs/product/prototype app.js render()）：深色侧边栏 + 顶栏 + 内容插槽。
 * login 直出不套壳（App.vue 控制）。侧栏分组与顶栏徽标只读 store 既有状态（bootstrap 为既有动作），
 * 不新增 API 端点；未采集成功时来源组后续项置灰为纯展示。写入目标为只读徽标（有意偏离原型的下拉切换）。
 */
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const draft = useSourceDraftStore()

/** CMDB 来源组：未采集成功时后续三项置灰（纯展示，与 StageNav 同口径：hasSnapshot）。 */
const sourceReady = computed(() => draft.hasSnapshot)
/** 状态点优先级对齐原型 app.js sidebar()：collectError（err）优先于已采集（ok）。 */
const sourceDot = computed(() => {
  if (draft.bootstrapError) return 'err'
  if (draft.hasSnapshot) return 'ok'
  if (draft.connectionConfigured) return 'warn'
  return 'off'
})

interface CmdbNavItem {
  key: string
  label: string
  to: string
  stage: string
  needsReady: boolean
}

const cmdbItems: CmdbNavItem[] = [
  { key: 'discover', label: '发现', to: '/sources/cmdb/discover', stage: '', needsReady: false },
  { key: 'collect', label: '采集配置', to: '/sources/cmdb/collect', stage: '整理', needsReady: true },
  { key: 'mapping', label: '映射配置', to: '/sources/cmdb/mapping', stage: '整理', needsReady: true },
  { key: 'input', label: '输入', to: '/sources/cmdb/input', stage: '', needsReady: true },
]

function itemActive(to: string): boolean {
  return route.path === to
}

const syncActive = computed(() => route.path.startsWith('/sync'))
const settingsActive = computed(() => route.path.startsWith('/settings'))

const settingsTabLabels: Record<string, string> = {
  workspace: '工作空间与写入',
  subsystems: '子系统与调度',
  users: '用户',
}

const pageTitle = computed(() => {
  switch (route.name) {
    case 'cmdb-discover':
      return 'CMDB · 发现'
    case 'cmdb-collect':
      return 'CMDB · 整理 · 采集配置'
    case 'cmdb-mapping':
      return 'CMDB · 整理 · 映射配置'
    case 'cmdb-input':
      return 'CMDB · 输入'
    case 'sync-list':
      return '同步'
    case 'sync-detail':
      return `同步 · 第 ${String(route.params.runId ?? '')} 轮`
    case 'settings': {
      const tab = String(route.params.tab ?? '')
      const label = settingsTabLabels[tab]
      return label ? `设置 · ${label}` : '设置'
    }
    default:
      return ''
  }
})

const userInitial = computed(() => (auth.user?.login ?? '?').slice(0, 1).toUpperCase())
const footText = computed(() => (draft.workspace ? `${draft.workspace}（${draft.environment}）` : '未选择活动目标'))

async function logout(): Promise<void> {
  try {
    await auth.logout()
  } finally {
    await router.push('/login')
  }
}

onMounted(() => {
  void draft.bootstrap()
})
</script>

<template>
  <div class="layout">
    <aside class="sidebar" data-testid="app-sidebar">
      <div class="brand">
        <h1>uModel 同步平台</h1>
        <div class="sub">CMDB 数据接入控制台</div>
      </div>
      <nav>
        <div class="nav-group">
          <div class="group-head" title="CMDB">
            <span class="dot" :class="sourceDot" />
            <span class="name">CMDB</span>
          </div>
          <template v-for="item in cmdbItems" :key="item.key">
            <router-link
              v-if="!item.needsReady || sourceReady"
              class="nav-item"
              :class="{ active: itemActive(item.to) }"
              :to="item.to"
            >
              <span v-if="item.stage" class="stage">{{ item.stage }}</span>{{ item.label }}
            </router-link>
            <span
              v-else
              class="nav-item disabled"
              :class="{ active: itemActive(item.to) }"
              title="先完成一次采集"
            >
              <span v-if="item.stage" class="stage">{{ item.stage }}</span>{{ item.label }}
            </span>
          </template>
        </div>
        <div class="nav-group">
          <div class="group-head"><span class="name">公共页面</span></div>
          <router-link class="nav-item" :class="{ active: syncActive }" to="/sync" data-testid="nav-sync">同步</router-link>
          <router-link class="nav-item" :class="{ active: settingsActive }" to="/settings/workspace" data-testid="nav-settings">设置</router-link>
        </div>
      </nav>
      <div class="foot">
        <span class="dot" :class="draft.workspace ? 'ok' : 'err'" />
        <span>活动目标</span>
        <span class="mono ellipsis">{{ footText }}</span>
      </div>
    </aside>
    <div class="main">
      <header class="topbar">
        <div class="title">{{ pageTitle }}</div>
        <span v-if="draft.workspace" class="badge ok" data-testid="active-target">
          活动目标：{{ draft.workspace }}（{{ draft.environment }}）
        </span>
        <span v-else class="badge" data-testid="active-target">未选择活动目标</span>
        <div class="user" :title="`当前登录：${auth.user?.login ?? ''}（${auth.user?.role ?? ''}）`">
          <span class="avatar" aria-hidden="true">{{ userInitial }}</span>
          <span class="who">
            <span class="uname">{{ auth.user?.login }}</span>
            <span class="urole">{{ auth.user?.role }}</span>
          </span>
        </div>
        <el-button link @click="logout">退出</el-button>
      </header>
      <slot />
    </div>
  </div>
</template>
