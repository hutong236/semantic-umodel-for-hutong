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
  <nav class="stage-nav" data-testid="stage-nav">
    <template v-for="(stage, idx) in stages" :key="stage.key">
      <span v-if="idx > 0" class="connector" :class="{ lit: stages[idx - 1].done && stage.done }" />
      <component
        :is="stage.disabled ? 'span' : 'router-link'"
        :to="stage.disabled ? undefined : stage.to"
        class="stage"
        :class="[`stage-${stageState(stage)}`, { disabled: stage.disabled }]"
        :data-testid="`stage-${stage.key}`"
        :title="stage.disabled ? stage.disabledReason : stage.label"
      >
        <span class="marker">
          <span v-if="stageState(stage) === 'done'" class="check">✓</span>
          <span v-else class="no">{{ idx + 1 }}</span>
        </span>
        <span class="text">
          <span class="name">{{ stage.label }}<small class="subtitle">{{ stage.subtitle }}</small></span>
          <span class="metrics">
            <span v-for="m in stage.metrics" :key="m.label" class="metric" :class="`tone-${m.tone ?? 'normal'}`">
              {{ m.label }} {{ m.value }}
            </span>
            <span v-for="b in stage.badges" :key="b.label" class="badge" :class="`badge-${b.tone}`">{{ b.label }}</span>
          </span>
        </span>
      </component>
    </template>
    <span v-if="draft.hasUnsaved" class="unsaved" data-testid="unsaved-note">按未保存的修改计算</span>
  </nav>
</template>

<style scoped>
.stage-nav {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 16px;
  border-bottom: 1px solid #ebeef5;
  background: #fff;
  overflow-x: auto;
}
.connector {
  width: 28px;
  height: 2px;
  background: #dcdfe6;
  flex: none;
}
.connector.lit {
  background: #409eff;
}
.stage {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 8px;
  text-decoration: none;
  color: inherit;
  flex: none;
}
.stage.disabled {
  cursor: not-allowed;
  opacity: 0.45;
}
.marker {
  width: 26px;
  height: 26px;
  border-radius: 50%;
  border: 2px solid #c0c4cc;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  color: #909399;
  flex: none;
  box-sizing: border-box;
}
.stage-current .marker {
  border-color: #409eff;
  background: #409eff;
  color: #fff;
  box-shadow: 0 0 0 3px #d9ecff;
}
.stage-done .marker {
  border-color: #409eff;
  background: #ecf5ff;
  color: #409eff;
}
.stage .check {
  color: #409eff;
}
.stage-current .check {
  color: #fff;
}
.text {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.name {
  font-size: 13px;
  font-weight: 600;
}
.subtitle {
  margin-left: 6px;
  font-weight: 400;
  color: #909399;
}
.metrics {
  display: flex;
  gap: 8px;
  font-size: 12px;
  color: #606266;
}
.tone-muted {
  color: #909399;
}
.tone-warn {
  color: #e6a23c;
}
.badge {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 8px;
}
.badge-skip {
  background: #f4f4f5;
  color: #909399;
}
.badge-warn {
  background: #fdf6ec;
  color: #e6a23c;
}
.badge-ok {
  background: #f0f9eb;
  color: #67c23a;
}
.badge-error {
  background: #fef0f0;
  color: #f56c6c;
}
.unsaved {
  margin-left: auto;
  font-size: 12px;
  color: #e6a23c;
  flex: none;
}
</style>
