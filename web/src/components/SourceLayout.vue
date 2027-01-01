<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import StageNav from './StageNav.vue'

/**
 * 来源页面共享布局：阶段导航（仅来源页）+ bootstrap 错误警示 + 内容区。
 * 品牌区、顶栏（页面标题/活动目标/用户徽标/退出）与公共导航已上移至 AppShell 全局壳。
 */
const route = useRoute()
const draft = useSourceDraftStore()

const showStageNav = computed(() => route.path.startsWith('/sources/cmdb'))

onMounted(() => {
  void draft.bootstrap()
})
</script>

<template>
  <div class="source-layout">
    <StageNav v-if="showStageNav" />
    <el-alert
      v-if="draft.bootstrapError"
      type="warning"
      :title="draft.bootstrapError"
      :closable="false"
      class="bootstrap-error"
    />
    <main class="content">
      <div class="inner">
        <router-view />
      </div>
    </main>
  </div>
</template>

<style scoped>
.source-layout {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.bootstrap-error {
  margin: 12px 24px 0;
}
</style>
