<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import AppShell from '@/components/AppShell.vue'

/** 登录页直出不套壳；其余登录后路由统一渲染全局壳（侧边栏 + 顶栏 + 内容区）。 */
const route = useRoute()
const showShell = computed(() => route.name !== 'login' && route.matched.length > 0)
</script>

<template>
  <AppShell v-if="showShell">
    <router-view />
  </AppShell>
  <router-view v-else />
</template>
