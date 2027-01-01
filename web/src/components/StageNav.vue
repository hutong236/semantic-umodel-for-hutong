<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useSourceDraftStore } from '@/stores/sourceDraft'

/**
 * 阶段导航条（cmdb-ui.md 第 1 节）：四步轨道——发现 → 采集配置 → 映射配置 → 输入。
 * 状态分当前（实心蓝圆）、已完成（对勾）、未开始（灰序号）；未采集成功时后三步
 * 置灰并提示先完成一次采集；指标按当前草稿实时计算，有未保存修改时注明。
 */
const route = useRoute()
const draft = useSourceDraftStore()

interface StageMetric {
  label: string
  value: string
  tone?: 'ok' | 'warn' | 'muted'
}

interface Stage {
  key: string
  label: string
  subtitle: string
  to: string
  metrics: StageMetric[]
  badges: { label: string; tone: 'skip' | 'warn' | 'ok' | 'error' }[]
  done: boolean
  disabled: boolean
  disabledReason: string
}

const currentKey = computed(() => {
  const path = route.path
  if (path.startsWith('/sources/cmdb/discover')) return 'discover'
  if (path.startsWith('/sources/cmdb/collect')) return 'collect'
  if (path.startsWith('/sources/cmdb/mapping')) return 'mapping'
  if (path.startsWith('/sources/cmdb/input')) return 'input'
  return ''
})

function num(n: number | undefined): string {
  return typeof n === 'number' ? String(n) : '—'
}

const stages = computed<Stage[]>(() => {
  const counts = draft.snapshotCounts
  const trial = draft.latestTrial
  const summary = trial?.summary ?? {}
  const entityTotal = Object.values(summary.entity_counts ?? {}).reduce((a, b) => a + b, 0)
  const relationTotal = Object.values(summary.relation_counts ?? {}).reduce((a, b) => a + b, 0)
  const noSnapshot = !draft.hasSnapshot
  const noSnapshotReason = '先完成一次采集'

  const discover: Stage = {
    key: 'discover',
    label: '发现',
    subtitle: '采集入库',
    to: '/sources/cmdb/discover',
    metrics: [
      { label: '设备', value: num(counts['devices']) },
      { label: '关系', value: num(counts['relations']) },
    ],
    badges: [],
    done: draft.hasSnapshot,
    disabled: false,
    disabledReason: '',
  }

  const selectionCount = draft.selectionDirty ? draft.selectionIds.length : draft.savedSelectionIds.length
  const collect: Stage = {
    key: 'collect',
    label: '采集配置',
    subtitle: '选对象',
    to: '/sources/cmdb/collect',
    metrics: [
      { label: '已选', value: String(selectionCount) },
      { label: '相关关系', value: num(draft.relationStats?.bothIn ?? counts['relations']) },
    ],
    badges: [],
    done: draft.selectionReady,
    disabled: noSnapshot,
    disabledReason: noSnapshotReason,
  }

  const entityEntries = (draft.mappingDirty ? draft.mapping : draft.savedMapping)?.entities ?? []
  const relationEntries = (draft.mappingDirty ? draft.mapping : draft.savedMapping)?.relations ?? []
  const mappingEntityCount = entityEntries.filter((e) => e.record !== '*' && e.entityType !== '').length
  const mappingRelationCount = relationEntries.filter((r) => r.type !== '').length
  const mapping: Stage = {
    key: 'mapping',
    label: '映射配置',
    subtitle: '转换',
    to: '/sources/cmdb/mapping',
    metrics: [
      { label: '实体', value: String(mappingEntityCount) },
      { label: '关系', value: String(mappingRelationCount) },
    ],
    badges: [
      { label: `跳过 ${summary.skipped ?? 0}`, tone: 'skip' },
      { label: `警告 ${summary.warnings ?? 0}`, tone: 'warn' },
    ],
    done: draft.mappingReady,
    disabled: noSnapshot,
    disabledReason: noSnapshotReason,
  }

  const inputMetrics: StageMetric[] = []
  const inputBadges: Stage['badges'] = []
  let inputDone = false
  let inputDisabledReason = noSnapshot ? noSnapshotReason : ''
  if (noSnapshot) {
    inputMetrics.push({ label: '试算', value: '—' })
  } else if (!draft.configsSaved) {
    inputMetrics.push({ label: '试算', value: '—' })
    inputDisabledReason = draft.selectionDirty || draft.savedSelectionIds.length === 0 ? '先保存采集配置' : '先保存映射配置'
  } else if (draft.trialState === 'none') {
    inputMetrics.push({ label: '试算', value: '还没有试算', tone: 'muted' })
  } else if (draft.trialState === 'stale') {
    inputMetrics.push({ label: '试算', value: '试算已过期', tone: 'warn' })
    inputBadges.push({ label: '已过期', tone: 'warn' })
  } else if (draft.trialState === 'error') {
    inputMetrics.push({ label: '试算', value: '试算出错', tone: 'warn' })
    inputBadges.push({ label: '错误', tone: 'error' })
  } else {
    inputMetrics.push({ label: '实体', value: num(entityTotal) }, { label: '关系', value: num(relationTotal) })
    inputBadges.push({ label: '可写入', tone: 'ok' })
    inputDone = true
  }
  const input: Stage = {
    key: 'input',
    label: '输入',
    subtitle: '写入',
    to: '/sources/cmdb/input',
    metrics: inputMetrics,
    badges: inputBadges,
    done: inputDone,
    disabled: inputDisabledReason !== '',
    disabledReason: inputDisabledReason,
  }

  return [discover, collect, mapping, input]
})

function stageState(stage: Stage): 'current' | 'done' | 'todo' {
  if (stage.key === currentKey.value) return 'current'
  return stage.done ? 'done' : 'todo'
}
</script>

<template>
  <nav class="stage-bar" data-testid="stage-nav">
    <ol class="step-track">
      <li v-for="(stage, idx) in stages" :key="stage.key" class="step-item">
        <component
          :is="stage.disabled ? 'span' : 'router-link'"
          :to="stage.disabled ? undefined : stage.to"
          class="step"
          :class="[`step-${stageState(stage)}`, { disabled: stage.disabled }]"
          :data-testid="`stage-${stage.key}`"
          :title="stage.disabled ? stage.disabledReason : stage.label"
        >
          <span class="step-rail">
            <span class="step-dot">
              <template v-if="stageState(stage) === 'done'">✓</template>
              <template v-else>{{ idx + 1 }}</template>
            </span>
            <span class="step-line" />
          </span>
          <span class="step-titles">
            <span class="step-name">{{ stage.label }}</span>
            <span class="step-sub">{{ stage.subtitle }}</span>
          </span>
          <span class="step-meta">
            <span v-for="m in stage.metrics" :key="m.label" class="m"><span class="u">{{ m.label }}</span> <b :class="m.tone === 'warn' ? 'warn' : m.tone === 'muted' ? 'muted' : ''">{{ m.value }}</b></span>
            <span v-for="b in stage.badges" :key="b.label" class="m-tag" :class="b.tone === 'ok' ? 'ok' : b.tone === 'warn' ? 'warn' : b.tone === 'error' ? 'err' : ''">{{ b.label }}</span>
          </span>
        </component>
      </li>
    </ol>
    <div class="stage-side">
      <span v-if="draft.hasUnsaved" class="m-note warn" data-testid="unsaved-note">按未保存的修改计算</span>
    </div>
  </nav>
</template>

