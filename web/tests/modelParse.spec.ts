import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { modelElements, parseModel, type ModelDTO, type ModelElementDTO } from '@/api/types'

/** 前端镜像解析与 Go 侧同口径验证（BUG-8，BUG-6 的另一半）：
 * 真实查询响应形状（internal/model/testdata/aiops-query-real.json，data.data 行式 +
 * header 列名定位）下的 modelElements/parseModel，与旧推断形状的兼容回退。 */

/** 直接读取 Go 侧同一份实测夹具（ymall-test 22 行代表性裁剪），保证两侧同输入。
 * jsdom 环境的 import.meta.url 非 file 协议，按运行目录（web/ 或仓库根）解析仓库相对路径。 */
function readRealFixture(): string {
  for (const base of ['..', '.']) {
    try {
      return readFileSync(resolve(process.cwd(), base, 'internal/model/testdata/aiops-query-real.json'), 'utf-8')
    } catch {
      continue
    }
  }
  throw new Error('未找到 internal/model/testdata/aiops-query-real.json（请从 web/ 或仓库根目录运行）')
}

const realDocument = JSON.parse(readRealFixture()) as ModelDTO['document']

function modelOf(document: ModelDTO['document']): ModelDTO {
  return { fingerprint: 'fp-full-1', compatibility: 'fp-compat-1', read_at: '2026-12-28T20:00:00Z', cached: false, document }
}

/** 旧形状元素宽松构造：DTO 的 name 必有键与 fields 项窄化类型装不下的缺口夹具，经 Record 转入。 */
function elementOf(value: Record<string, unknown>): ModelElementDTO {
  return value as ModelElementDTO
}

const realModel = modelOf(realDocument)

describe('modelElements：data.data 行式信封提取', () => {
  it('按 header 列名定位提取 22 行元素', () => {
    const elements = modelElements(realModel)
    expect(elements).toHaveLength(22)
    expect(elements[0]).toMatchObject({ kind: 'entity_set', name: 'aiops.alert', version: 'v1.0.0' })
    expect(elements[1]).toMatchObject({ kind: 'entity_set_link', name: 'aiops.alert_affects_service' })
  })

  it('data.data 为空数组返回空列表（不算缺失，不走旧形状兜底）', () => {
    const model = modelOf({ data: { header: ['kind', 'name'], data: [] } })
    expect(modelElements(model)).toEqual([])
  })

  it('header 非字符串项置空名不压缩位置', () => {
    const model = modelOf({ data: { header: ['kind', 'name', 42, 'spec'], data: [['entity_set', 'aiops.x', '占位', { label: 'X' }]] } })
    const elements = modelElements(model)
    expect(elements).toHaveLength(1)
    expect(elements[0]).toEqual({ kind: 'entity_set', name: 'aiops.x', spec: { label: 'X' } })
  })

  it('无 header 的数组行走旧形状兜底（返回 null 后按 data 探测失败得空列表）', () => {
    const model = modelOf({ data: { data: [['entity_set', 'aiops.x']] } })
    expect(modelElements(model)).toEqual([])
  })

  it('旧形状兼容回退：data 数组 / items / elements / result 零改动', () => {
    const element = { name: 'aiops.app', kind: 'entity_set', label: '应用' }
    expect(modelElements(modelOf({ data: [element] }))).toEqual([element])
    expect(modelElements(modelOf({ items: [element] }))).toEqual([element])
    expect(modelElements(modelOf({ elements: [element] }))).toEqual([element])
    expect(modelElements(modelOf({ result: [element] }))).toEqual([element])
  })
})

describe('parseModel：真实形状语义（与 internal/model.ParseQueryResponse 同口径）', () => {
  const parsed = parseModel(realModel)

  it('entity_set → 5 个实体集：name 全名、short 去前缀、label 走 spec.label', () => {
    expect(parsed.entitySets).toHaveLength(5)
    expect(parsed.entitySets.map((es) => es.name)).toEqual([
      'aiops.alert', 'aiops.application', 'aiops.dataset', 'aiops.resource', 'aiops.service',
    ])
    const alert = parsed.entitySets.find((es) => es.name === 'aiops.alert')
    expect(alert).toMatchObject({ short: 'alert', label: '告警' })
    const application = parsed.entitySets.find((es) => es.name === 'aiops.application')
    expect(application).toMatchObject({ short: 'application', label: '应用' })
    const dataset = parsed.entitySets.find((es) => es.name === 'aiops.dataset')
    expect(dataset).toMatchObject({ label: '数据集' })
  })

  it('alert 14 个字段，字段显示名走 display_name 双语归一（zh_cn 优先）', () => {
    const alert = parsed.entitySets.find((es) => es.name === 'aiops.alert')
    expect(alert?.fields).toHaveLength(14)
    expect(alert?.fields.find((f) => f.name === 'id')).toMatchObject({ label: 'id', type: 'string' })
    const application = parsed.entitySets.find((es) => es.name === 'aiops.application')
    expect(application?.fields.find((f) => f.name === 'environment')).toMatchObject({ label: '环境', type: 'string' })
    expect(application?.fields.find((f) => f.name === 'display_name')).toMatchObject({ label: '显示名称', type: 'string' })
    expect(application?.fields.find((f) => f.name === 'observed_sources')).toMatchObject({ label: '观测来源', type: 'json_array' })
  })

  it('entity_set_link → 9 个关系：type 短类型、src/dst 端点全名', () => {
    expect(parsed.links).toHaveLength(9)
    const contains = parsed.links.find((l) => l.name === 'aiops.application_contains_service')
    expect(contains).toEqual({ name: 'aiops.application_contains_service', type: 'contains', src: 'aiops.application', dst: 'aiops.service' })
    const affects = parsed.links.find((l) => l.name === 'aiops.alert_affects_service')
    expect(affects).toEqual({ name: 'aiops.alert_affects_service', type: 'affects', src: 'aiops.alert', dst: 'aiops.service' })
  })

  it('其余 kind 不入实体集与关系', () => {
    const names = parsed.entitySets.map((es) => es.name)
    for (const absent of ['aiops.event.alert', 'aiops.log.service', 'aiops.metric.service', 'aiops.trace.service', 'aiops.victoriametrics.prod']) {
      expect(names).not.toContain(absent)
    }
    const linkNames = parsed.links.map((l) => l.name)
    for (const absent of ['aiops.storage_link.log_service_vm', 'aiops.data_link.log_service_vm', 'aiops.external_storage.victoriametrics']) {
      expect(linkNames).not.toContain(absent)
    }
  })
})

describe('parseModel：显示名与关系端点的归一细节', () => {
  it('spec.label 为双语对象时 zh_cn 优先，无 label 时回退 spec.display_name（en_us 兜底）', () => {
    const parsed = parseModel(modelOf({
      data: [
        { name: 'aiops.app', kind: 'entity_set', spec: { label: { en_us: 'App', zh_cn: '应用' }, fields: [] } },
        { name: 'aiops.job', kind: 'entity_set', spec: { label: '', display_name: { en_us: 'Job', zh_cn: '' }, fields: [] } },
      ],
    }))
    expect(parsed.entitySets[0]).toMatchObject({ short: 'app', label: '应用' })
    expect(parsed.entitySets[1]).toMatchObject({ short: 'job', label: 'Job' })
  })

  it('字段无 display_name 时回退 f.label / f.name（旧形状行为不变）', () => {
    const parsed = parseModel(modelOf({
      data: [
        elementOf({ name: 'aiops.app', kind: 'entity_set', fields: [
          { name: 'display_name', label: '显示名称', type: 'string' },
          { name: 'spec_only', display_name: { en_us: 'Spec Only', zh_cn: '' } },
          { name: 'bare' },
          { name: '__proto', label: '协议字段' },
        ] }),
      ],
    }))
    const fields = parsed.entitySets[0].fields
    expect(fields.find((f) => f.name === 'display_name')?.label).toBe('显示名称')
    expect(fields.find((f) => f.name === 'spec_only')?.label).toBe('Spec Only')
    expect(fields.find((f) => f.name === 'bare')?.label).toBe('bare')
    expect(fields.find((f) => f.name === '__proto')).toBeUndefined()
  })

  it('关系端点取 src/dest 对象的 name，缺端点或缺类型的关系不入', () => {
    const parsed = parseModel(modelOf({
      data: [
        { name: 'aiops.ok', kind: 'entity_set_link', spec: { src: { name: 'aiops.a' }, dest: { name: 'aiops.b' }, entity_link_type: 'contains' } },
        { name: 'aiops.no_src', kind: 'entity_set_link', spec: { dest: { name: 'aiops.b' }, entity_link_type: 'contains' } },
        { name: 'aiops.no_type', kind: 'entity_set_link', spec: { src: { name: 'aiops.a' }, dest: { name: 'aiops.b' } } },
      ],
    }))
    expect(parsed.links).toEqual([{ name: 'aiops.ok', type: 'contains', src: 'aiops.a', dst: 'aiops.b' }])
  })

  it('旧形状关系（relation_type/src/dst 全名字符串）解析不变', () => {
    const parsed = parseModel(modelOf({
      data: [{ name: 'aiops.app_contains_res', kind: 'entity_set_link', src: 'aiops.app', dst: 'aiops.res', relation_type: 'contains' }],
    }))
    expect(parsed.links).toEqual([{ name: 'aiops.app_contains_res', type: 'contains', src: 'aiops.app', dst: 'aiops.res' }])
  })

  it('旧形状实体集（顶层 label/fields）与无名元素跳过行为', () => {
    const parsed = parseModel(modelOf({
      data: [
        { name: 'aiops.app', kind: 'entity_set', label: '应用', fields: [{ name: 'app_code', label: '应用编码', type: 'string' }] },
        elementOf({ kind: 'entity_set', label: '无名不入' }),
      ],
    }))
    expect(parsed.entitySets).toEqual([
      { name: 'aiops.app', short: 'app', label: '应用', fields: [{ name: 'app_code', label: '应用编码', type: 'string' }] },
    ])
  })
})
