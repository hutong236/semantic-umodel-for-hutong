<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, client, getWithETag } from '@/api/client'
import { useAuthStore, type UserDTO } from '@/stores/auth'
import { getInteractions } from './settings-interactions'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
// 每次使用时读取，保证测试注入的交互覆盖生效。
const interactions = () => getInteractions()

// ---------- 页签与路由 ----------
type TabName = 'workspace' | 'subsystems' | 'users'
const tabs: { name: TabName; label: string }[] = [
  { name: 'workspace', label: '工作空间与写入' },
  { name: 'subsystems', label: '子系统与调度' },
  { name: 'users', label: '用户' },
]
const activeTab = ref<TabName>(normalizeTab(route.params.tab))
function normalizeTab(value: unknown): TabName {
  const name = typeof value === 'string' ? value : ''
  return tabs.some((t) => t.name === name) ? (name as TabName) : 'workspace'
}
watch(
  () => route.params.tab,
  (value) => {
    activeTab.value = normalizeTab(value)
  },
)
watch(activeTab, (value) => {
  if (route.params.tab !== value) router.replace(`/settings/${value}`)
})

// ---------- 顶栏与登出 ----------
async function logout(): Promise<void> {
  try {
    await auth.logout()
  } finally {
    await router.push('/login')
  }
}

// ---------- 目标 ----------
interface TargetDTO {
  id: string
  endpoint: string
  workspace: string
  environment: string
  domain: string
  formal: boolean
  active: boolean
  revision: number
  execution_revision: number
}
const targets = ref<TargetDTO[]>([])
const targetETags = ref<Record<string, string>>({})
const activeTarget = computed(() => targets.value.find((t) => t.active) ?? null)
const newTarget = reactive({ endpoint: 'http://', workspace: '', environment: 'prod', domain: 'aiops', formal: false, token: '' })
const targetBusy = ref(false)

async function loadTargets(): Promise<void> {
  const { data, etag } = await getWithETag<{ items: TargetDTO[] }>('/targets', { limit: 100 })
  targets.value = data.items
  if (etag) targetETags.value['/targets'] = etag
  const active = targets.value.find((t) => t.active)
  if (active) auth.setActiveTarget(active.id)
}

async function createTarget(): Promise<void> {
  targetBusy.value = true
  try {
    await client.post('/targets', {
      endpoint: newTarget.endpoint,
      workspace: newTarget.workspace,
      environment: newTarget.environment,
      domain: newTarget.domain,
      formal: newTarget.formal,
      ...(newTarget.token ? { token: newTarget.token } : {}),
    })
    interactions().notifySuccess('目标已登记')
    newTarget.workspace = ''
    newTarget.token = ''
    await loadTargets()
  } catch (err) {
    handleApiError(err, '登记目标失败')
  } finally {
    targetBusy.value = false
  }
}

// 目标写操作的 If-Match 统一取目标修订：优先列表请求缓存的 ETag，否则用列表行内修订号。
function targetIfMatch(target: TargetDTO): string {
  return targetETags.value[target.id] ?? `"${target.revision}"`
}

// 切换活动目标：确认弹窗输入名称 → POST activate（If-Match）；412 重读 ETag 后提示。
async function activate(target: TargetDTO): Promise<void> {
  const confirmed = await interactions().confirmSwitch(target.workspace)
  if (confirmed === null) return
  try {
    const updated = await client.post<TargetDTO>(
      `/targets/${target.id}/activate`,
      { confirm_workspace: confirmed },
      targetIfMatch(target),
    )
    auth.setActiveTarget(updated.id)
    interactions().notifySuccess(`活动目标已切换为 ${updated.workspace}`)
    await loadTargets()
  } catch (err) {
    if (err instanceof ApiError && err.status === 412) {
      const fresh = await getWithETag<TargetDTO>(`/targets/${target.id}`)
      targetETags.value[target.id] = fresh.etag ?? ''
      interactions().notifyError('目标修订已变化，请确认当前状态后重试')
      return
    }
    handleApiError(err, '切换失败')
  }
}

// ---------- 凭据 ----------
const owners = ['umodel', 'cmdb', 'log', 'metric', 'trace', 'alert'] as const
interface CredentialStatus {
  configured: boolean
  version?: number
}
const credentials = ref<Record<string, CredentialStatus>>({})
const credentialForm = reactive({ username: '', password: '', token: '' })

// 凭据 GET 不返回 ETag（契约只含 configured/version）；凭据写操作的乐观锁
// 统一使用目标修订 ETag（凭据变更推进目标修订），成功后按响应修订更新缓存。
async function loadCredentials(targetId: string): Promise<void> {
  const next: Record<string, CredentialStatus> = {}
  for (const owner of owners) {
    next[owner] = await client.get<CredentialStatus>(`/targets/${targetId}/credentials/${owner}`)
  }
  credentials.value = next
}

async function saveCredential(target: TargetDTO, owner: string): Promise<void> {
  const body =
    credentialForm.token !== ''
      ? { token: credentialForm.token }
      : { username: credentialForm.username, password: credentialForm.password }
  try {
    const revision = await client.put<{ revision: number }>(
      `/targets/${target.id}/credentials/${owner}`,
      body,
      targetIfMatch(target),
    )
    targetETags.value[target.id] = `"${revision.revision}"`
    interactions().notifySuccess('凭据已保存')
    credentialForm.username = ''
    credentialForm.password = ''
    credentialForm.token = ''
    await Promise.all([loadCredentials(target.id), loadTargets()])
  } catch (err) {
    handleApiError(err, '保存凭据失败')
  }
}

async function deleteCredential(target: TargetDTO, owner: string): Promise<void> {
  try {
    const revision = await client.delete<{ revision: number }>(
      `/targets/${target.id}/credentials/${owner}`,
      targetIfMatch(target),
    )
    targetETags.value[target.id] = `"${revision.revision}"`
    interactions().notifySuccess('凭据已删除')
    await Promise.all([loadCredentials(target.id), loadTargets()])
  } catch (err) {
    handleApiError(err, '删除凭据失败')
  }
}

// ---------- 子系统与调度 ----------
interface SettingsDTO {
  domain: string
  formal: boolean
  batch_size: number
  history_retention_days: number
  enabled_sources: string[]
  umodel_auth: string
  umodel_timeout_seconds: number
  umodel_retries: number
}
interface ScheduleDTO {
  enabled: boolean
  sync_interval_seconds: number
  sync_retry_count: number
  sync_retry_delay_seconds: number
}
const allSources = ['cmdb', 'log', 'metric', 'trace', 'alert']
const settingsForm = reactive<SettingsDTO>({
  domain: 'aiops',
  formal: false,
  batch_size: 100,
  history_retention_days: 90,
  enabled_sources: [],
  umodel_auth: 'none',
  umodel_timeout_seconds: 20,
  umodel_retries: 3,
})
const scheduleForm = reactive<ScheduleDTO>({
  enabled: false,
  sync_interval_seconds: 300,
  sync_retry_count: 0,
  sync_retry_delay_seconds: 60,
})
let settingsEtag: string | null = null
let scheduleEtag: string | null = null

async function loadConfiguration(targetId: string): Promise<void> {
  const settings = await getWithETag<SettingsDTO>(`/targets/${targetId}/settings`)
  Object.assign(settingsForm, settings.data)
  settingsEtag = settings.etag
  const schedule = await getWithETag<ScheduleDTO>(`/targets/${targetId}/schedule`)
  Object.assign(scheduleForm, schedule.data)
  scheduleEtag = schedule.etag
}

// settings 保存：412 时重读 ETag 并保留输入。
async function saveSettings(): Promise<void> {
  const target = activeTarget.value
  if (!target) return
  try {
    const revision = await client.put<{ revision: number }>(`/targets/${target.id}/settings`, toSettingsPayload(), settingsEtag ?? undefined)
    interactions().notifySuccess(`设置已保存（修订 ${revision.revision}）`)
    await loadConfiguration(target.id)
    await loadTargets()
  } catch (err) {
    if (err instanceof ApiError && err.status === 412) {
      const fresh = await getWithETag<SettingsDTO>(`/targets/${target.id}/settings`)
      settingsEtag = fresh.etag
      Object.assign(settingsForm, fresh.data)
      interactions().notifyError('设置已被他人修改，已载入最新版本，请调整后重新保存')
      return
    }
    handleApiError(err, '保存设置失败')
  }
}

// 调度保存：纯调度修改只推进修订，不动执行修订。
async function saveSchedule(): Promise<void> {
  const target = activeTarget.value
  if (!target) return
  try {
    await client.put<{ revision: number }>(
      `/targets/${target.id}/schedule`,
      { ...scheduleForm },
      scheduleEtag ?? undefined,
    )
    interactions().notifySuccess('调度已保存')
    await loadConfiguration(target.id)
    await loadTargets()
  } catch (err) {
    if (err instanceof ApiError && err.status === 412) {
      const fresh = await getWithETag<ScheduleDTO>(`/targets/${target.id}/schedule`)
      scheduleEtag = fresh.etag
      Object.assign(scheduleForm, fresh.data)
      interactions().notifyError('调度已被他人修改，已载入最新版本，请调整后重新保存')
      return
    }
    handleApiError(err, '保存调度失败')
  }
}

function toSettingsPayload(): SettingsDTO {
  return { ...settingsForm, enabled_sources: [...settingsForm.enabled_sources] }
}

// ---------- 用户 ----------
const users = ref<UserDTO[]>([])
const newUser = reactive({ login: '', password: '', role: 'viewer' })

async function loadUsers(): Promise<void> {
  if (!auth.isAdmin) return
  const { data } = await getWithETag<{ items: UserDTO[] }>('/users', { limit: 100 })
  users.value = data.items
}

async function createUser(): Promise<void> {
  try {
    await client.post('/users', { login: newUser.login, password: newUser.password, role: newUser.role })
    interactions().notifySuccess('账号已创建')
    newUser.login = ''
    newUser.password = ''
    await loadUsers()
  } catch (err) {
    handleApiError(err, '创建账号失败')
  }
}

async function patchUser(user: UserDTO, patch: { role?: string; enabled?: boolean }): Promise<void> {
  try {
    await client.patch(`/users/${user.id}`, patch, `"${user.version}"`)
    interactions().notifySuccess('账号已更新')
    await loadUsers()
  } catch (err) {
    handleApiError(err, '更新账号失败')
  }
}

function handleApiError(err: unknown, fallback: string): void {
  if (err instanceof ApiError) {
    interactions().notifyError(`${fallback}：${err.message}（${err.code}）`)
    return
  }
  interactions().notifyError(fallback)
}

onMounted(async () => {
  try {
    await loadTargets()
    if (activeTarget.value) {
      await loadConfiguration(activeTarget.value.id)
      await loadCredentials(activeTarget.value.id)
    }
    await loadUsers()
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return // client 已跳登录
    handleApiError(err, '加载设置失败')
  }
})
</script>

<template>
  <div class="settings-page">
    <header class="topbar">
      <span class="brand">uModel 同步平台</span>
      <span class="spacer" />
      <el-tag v-if="activeTarget" type="success" data-testid="active-target">
        活动目标：{{ activeTarget.workspace }}（{{ activeTarget.environment }}）
      </el-tag>
      <el-tag v-else type="info" data-testid="active-target">未选择活动目标</el-tag>
      <span class="user">{{ auth.user?.login }}（{{ auth.user?.role }}）</span>
      <el-button link @click="logout">退出</el-button>
    </header>

    <el-tabs v-model="activeTab">
      <el-tab-pane label="工作空间与写入" name="workspace">
        <section>
          <h3>目标</h3>
          <el-table :data="targets" size="small">
            <el-table-column prop="workspace" label="工作空间" />
            <el-table-column prop="environment" label="环境" />
            <el-table-column prop="domain" label="domain" />
            <el-table-column prop="endpoint" label="地址" />
            <el-table-column label="正式">
              <template #default="{ row }">{{ row.formal ? '是' : '否' }}</template>
            </el-table-column>
            <el-table-column label="状态">
              <template #default="{ row }">
                <el-tag v-if="row.active" type="success">活动</el-tag>
                <el-tag v-else type="info">备用</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="操作">
              <template #default="{ row }">
                <el-button v-if="!row.active" size="small" type="primary" @click="activate(row)">切换到此目标</el-button>
              </template>
            </el-table-column>
          </el-table>
        </section>
        <section>
          <h3>登记目标</h3>
          <el-form inline>
            <el-form-item label="地址"><el-input v-model="newTarget.endpoint" /></el-form-item>
            <el-form-item label="工作空间"><el-input v-model="newTarget.workspace" /></el-form-item>
            <el-form-item label="环境"><el-input v-model="newTarget.environment" /></el-form-item>
            <el-form-item label="domain"><el-input v-model="newTarget.domain" /></el-form-item>
            <el-form-item label="正式空间"><el-switch v-model="newTarget.formal" /></el-form-item>
            <el-form-item label="只写 token"><el-input v-model="newTarget.token" type="password" /></el-form-item>
            <el-button type="primary" :loading="targetBusy" @click="createTarget">登记</el-button>
          </el-form>
        </section>
        <section>
          <h3>凭据（umodel）</h3>
          <el-form inline>
            <el-form-item label="用户名"><el-input v-model="credentialForm.username" data-testid="credential-username" /></el-form-item>
            <el-form-item label="口令"><el-input v-model="credentialForm.password" type="password" data-testid="credential-password" /></el-form-item>
            <el-form-item label="或 token"><el-input v-model="credentialForm.token" type="password" data-testid="credential-token" /></el-form-item>
            <template v-if="activeTarget">
              <el-button type="primary" data-testid="credential-save" @click="saveCredential(activeTarget, 'umodel')">保存凭据</el-button>
              <el-button type="danger" data-testid="credential-delete" @click="deleteCredential(activeTarget, 'umodel')">删除凭据</el-button>
            </template>
          </el-form>
          <p>状态：{{ credentials['umodel']?.configured ? `已配置（版本 ${credentials['umodel']?.version}）` : '未配置' }}</p>
        </section>
      </el-tab-pane>

      <el-tab-pane label="子系统与调度" name="subsystems">
        <section>
          <h3>启用来源与写入参数</h3>
          <el-checkbox-group v-model="settingsForm.enabled_sources">
            <el-checkbox v-for="source in allSources" :key="source" :value="source">{{ source }}</el-checkbox>
          </el-checkbox-group>
          <el-form inline>
            <el-form-item label="每批条数"><el-input-number v-model="settingsForm.batch_size" :min="1" /></el-form-item>
            <el-form-item label="历史保留天数"><el-input-number v-model="settingsForm.history_retention_days" :min="1" /></el-form-item>
            <el-form-item label="uModel 认证">
              <el-select v-model="settingsForm.umodel_auth">
                <el-option value="none" label="无" />
                <el-option value="token" label="token" />
              </el-select>
            </el-form-item>
            <el-button type="primary" @click="saveSettings">保存设置</el-button>
          </el-form>
        </section>
        <section>
          <h3>调度</h3>
          <el-form inline>
            <el-form-item label="启用调度"><el-switch v-model="scheduleForm.enabled" /></el-form-item>
            <el-form-item label="间隔（秒，最小 60）">
              <el-input-number v-model="scheduleForm.sync_interval_seconds" :min="60" />
            </el-form-item>
            <el-form-item label="整轮重试次数"><el-input-number v-model="scheduleForm.sync_retry_count" :min="0" /></el-form-item>
            <el-form-item label="重试间隔（秒）">
              <el-input-number v-model="scheduleForm.sync_retry_delay_seconds" :min="1" />
            </el-form-item>
            <el-button type="primary" @click="saveSchedule">保存调度</el-button>
          </el-form>
        </section>
      </el-tab-pane>

      <el-tab-pane v-if="auth.isAdmin" label="用户" name="users">
        <section>
          <h3>账号</h3>
          <el-table :data="users" size="small">
            <el-table-column prop="login" label="登录名" />
            <el-table-column prop="role" label="角色" />
            <el-table-column label="启用">
              <template #default="{ row }">{{ row.enabled ? '是' : '否' }}</template>
            </el-table-column>
            <el-table-column label="操作">
              <template #default="{ row }">
                <el-select :model-value="row.role" size="small" @change="(role: string) => patchUser(row, { role })">
                  <el-option v-for="role in ['admin', 'designer', 'operator', 'viewer']" :key="role" :value="role" :label="role" />
                </el-select>
                <el-button v-if="row.enabled" size="small" type="danger" @click="patchUser(row, { enabled: false })">停用</el-button>
                <el-button v-else size="small" @click="patchUser(row, { enabled: true })">启用</el-button>
              </template>
            </el-table-column>
          </el-table>
        </section>
        <section>
          <h3>创建账号</h3>
          <el-form inline>
            <el-form-item label="登录名"><el-input v-model="newUser.login" /></el-form-item>
            <el-form-item label="口令"><el-input v-model="newUser.password" type="password" /></el-form-item>
            <el-form-item label="角色">
              <el-select v-model="newUser.role">
                <el-option v-for="role in ['admin', 'designer', 'operator', 'viewer']" :key="role" :value="role" :label="role" />
              </el-select>
            </el-form-item>
            <el-button type="primary" @click="createUser">创建</el-button>
          </el-form>
        </section>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.settings-page {
  max-width: 1080px;
  margin: 0 auto;
  padding: 16px;
}
.topbar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding-bottom: 8px;
  border-bottom: 1px solid #ebeef5;
}
.topbar .spacer {
  flex: 1;
}
section {
  margin-bottom: 24px;
}
h3 {
  margin: 8px 0;
}
</style>
