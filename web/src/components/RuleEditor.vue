<script setup lang="ts">
import { computed } from 'vue'

/**
 * 有序候选路径编辑器（cmdb-ui.md 4.2 字段映射）：
 * 每项一个可搜索下拉（字段目录 + 设备根字段），支持添加、删除、上移、下移。
 */
const props = defineProps<{
  /** 候选路径（有序）。 */
  modelValue: string[]
  /** 下拉选项。 */
  options: string[]
  disabled?: boolean
  /** 唯一命名空间（测试定位用）。 */
  name?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: string[]): void
}>()

const rootFields = ['id', 'cmdb_id', 'name', 'status', 'model_id', 'model_name', 'model_category']

const availableOptions = computed(() => [...rootFields, ...props.options])

function update(next: string[]): void {
  emit('update:modelValue', next)
}

function setAt(index: number, value: string): void {
  const next = [...props.modelValue]
  next[index] = value
  update(next)
}

function add(): void {
  update([...props.modelValue, ''])
}

function remove(index: number): void {
  update(props.modelValue.filter((_, i) => i !== index))
}

function move(index: number, delta: number): void {
  const target = index + delta
  if (target < 0 || target >= props.modelValue.length) return
  const next = [...props.modelValue]
  const item = next[index]!
  next[index] = next[target]!
  next[target] = item
  update(next)
}
</script>

<template>
  <div class="rule-editor" :data-testid="`rule-editor-${props.name ?? 'default'}`">
    <div v-for="(path, index) in modelValue" :key="index" class="path-row">
      <span class="order">{{ index + 1 }}.</span>
      <el-select
        :model-value="path"
        filterable
        allow-create
        default-first-option
        :disabled="disabled"
        placeholder="选择候选路径"
        size="small"
        class="path-select"
        :data-testid="`rule-path-${index}`"
        @update:model-value="(value: string) => setAt(index, value)"
      >
        <el-option v-for="opt in availableOptions" :key="opt" :value="opt" :label="opt" />
      </el-select>
      <el-button size="small" link :disabled="disabled || index === 0" :data-testid="`rule-up-${index}`" @click="move(index, -1)">上移</el-button>
      <el-button size="small" link :disabled="disabled || index === modelValue.length - 1" :data-testid="`rule-down-${index}`" @click="move(index, 1)">下移</el-button>
      <el-button size="small" link type="danger" :disabled="disabled" :data-testid="`rule-remove-${index}`" @click="remove(index)">删除</el-button>
    </div>
    <el-button size="small" :disabled="disabled" data-testid="rule-add" @click="add">添加候选路径</el-button>
  </div>
</template>

<style scoped>
.rule-editor {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.path-row {
  display: flex;
  align-items: center;
  gap: 4px;
}
.order {
  width: 22px;
  color: #909399;
  font-size: 12px;
}
.path-select {
  width: 220px;
}
</style>
