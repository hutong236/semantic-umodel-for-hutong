<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import StageNav from './StageNav.vue'

/** 来源页面共享布局：顶栏 + 阶段导航（仅来源页）+ 内容区。挂载时拉取共享状态。 */
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const draft = useSourceDraftStore()

const showStageNav = computed(() => route.path.startsWith('/sources/cmdb'))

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
  <div class="source-layout">
    <header class="topbar">
      <span class="brand">uModel 同步平台</span>
      <span class="spacer" />
      <el-tag v-if="draft.workspace" type="success" data-testid="active-target">
        活动目标：{{ draft.workspace }}（{{ draft.environment }}）
      </el-tag>
      <el-tag v-else type="info" data-testid="active-target">未选择活动目标</el-tag>
      <el-button link data-testid="nav-sync" @click="router.push('/sync')">同步</el-button>
      <el-button link data-testid="nav-settings" @click="router.push('/settings/workspace')">设置</el-button>
      <span class="user">{{ auth.user?.login }}（{{ auth.user?.role }}）</span>
      <el-button link @click="logout">退出</el-button>
    </header>
    <StageNav v-if="showStageNav" />
    <el-alert
      v-if="draft.bootstrapError"
      type="warning"
      :title="draft.bootstrapError"
      :closable="false"
      class="bootstrap-error"
    />
    <main class="content">
      <router-view />
    </main>
  </div>
</template>

<style scoped>
.source-layout {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}
.topbar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 16px;
  border-bottom: 1px solid #ebeef5;
}
.topbar .spacer {
  flex: 1;
}
.bootstrap-error {
  margin: 12px 16px 0;
}
.content {
  flex: 1;
  padding: 16px;
}
</style>
