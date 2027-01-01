import { defineStore } from 'pinia'
import { client, setCsrfToken } from '@/api/client'

export interface UserDTO {
  id: string
  login: string
  role: 'admin' | 'designer' | 'operator' | 'viewer'
  enabled: boolean
  version: number
}

export interface SessionDTO {
  user: UserDTO
  expires_at: string
  csrf_token: string
  active_target_id?: string
}

/** 会话状态：顶栏活动目标、CSRF 令牌与用户信息统一存放。 */
export const useAuthStore = defineStore('auth', {
  state: () => ({
    user: null as UserDTO | null,
    csrfToken: '',
    activeTargetId: '',
    expiresAt: '',
    loaded: false,
  }),
  getters: {
    isLoggedIn: (state) => state.user !== null && state.user.enabled,
    isAdmin: (state) => state.user?.role === 'admin',
  },
  actions: {
    applySession(session: SessionDTO) {
      this.user = session.user
      this.csrfToken = session.csrf_token
      this.activeTargetId = session.active_target_id ?? ''
      this.expiresAt = session.expires_at
      setCsrfToken(session.csrf_token)
      this.loaded = true
    },
    async login(login: string, password: string): Promise<void> {
      const session = await client.post<SessionDTO>('/session', { login, password })
      this.applySession(session)
    },
    /** 刷新会话（路由守卫与页面加载时调用）；401 抛 ApiError 由守卫跳登录。 */
    async fetchSession(): Promise<SessionDTO> {
      const session = await client.get<SessionDTO>('/session')
      this.applySession(session)
      return session
    },
    /** 激活目标切换后由目标模块刷新活动目标。 */
    setActiveTarget(targetId: string): void {
      this.activeTargetId = targetId
    },
    async logout(): Promise<void> {
      await client.delete('/session')
      this.clear()
    },
    clear(): void {
      this.user = null
      this.csrfToken = ''
      this.activeTargetId = ''
      this.expiresAt = ''
      setCsrfToken(null)
      this.loaded = false
    },
  },
})
