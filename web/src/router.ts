import { createRouter, createWebHistory, type RouteLocationRaw, type Router } from 'vue-router'
import { useSessionStore } from '@/stores/session'

declare module 'vue-router' {
  interface RouteMeta {
    /** 不需要登录 */
    public?: boolean
    /** 只有管理员能进入 */
    admin?: boolean
  }
}

// 页面清单见 docs/05 §2.2。
export function createAppRouter(): Router {
  const router = createRouter({
    history: createWebHistory(),
    routes: [
      {
        path: '/setup',
        name: 'setup',
        component: () => import('./views/SetupView.vue'),
        meta: { public: true },
      },
      {
        path: '/login',
        name: 'login',
        component: () => import('./views/LoginView.vue'),
        meta: { public: true },
      },
      // 邀请链接页（docs/05 §4）：已登录也能打开，不跳走
      {
        path: '/invite/:code',
        name: 'invite',
        component: () => import('./views/InviteView.vue'),
        meta: { public: true },
      },
      {
        path: '/',
        component: () => import('./layouts/AppLayout.vue'),
        children: [
          { path: '', redirect: { name: 'live' } },
          { path: 'live', name: 'live', component: () => import('./views/LiveView.vue') },
          {
            path: 'playback/:cameraId?',
            name: 'playback',
            component: () => import('./views/PlaybackView.vue'),
          },
          // “管理”下的三个页面：摄像头、家庭成员、系统
          {
            path: 'system',
            name: 'system',
            component: () => import('./views/SystemView.vue'),
            meta: { admin: true },
          },
          {
            path: 'cameras',
            name: 'cameras',
            component: () => import('./views/CamerasView.vue'),
            meta: { admin: true },
          },
          {
            path: 'members',
            name: 'members',
            component: () => import('./views/MembersView.vue'),
            meta: { admin: true },
          },
          { path: 'account', name: 'account', component: () => import('./views/AccountView.vue') },
        ],
      },
      { path: '/:pathMatch(.*)*', redirect: '/' },
    ],
  })
  router.beforeEach(guard)
  return router
}

/**
 * 尚未初始化时只能进初始化向导；未登录时去登录页，登录后回到原来要去的页面。
 * 服务器连不上时放行，由页面显示错误。
 */
export async function guard(to: {
  name?: unknown
  fullPath: string
  meta: { public?: boolean; admin?: boolean }
  query: Record<string, unknown>
}): Promise<true | RouteLocationRaw> {
  const session = useSessionStore()
  if (!session.loaded) {
    try {
      await session.load()
    } catch {
      return true
    }
  }
  if (session.info?.setupRequired) return to.name === 'setup' ? true : { name: 'setup' }
  if (to.name === 'setup') return { name: session.user ? 'live' : 'login' }
  if (to.meta.public) {
    if (to.name === 'login' && session.user) return safeRedirect(to.query.redirect)
    return true
  }
  if (!session.user) return { name: 'login', query: { redirect: to.fullPath } }
  if (to.meta.admin && session.user.role !== 'admin') return { name: 'live' }
  return true
}

/** 只接受站内路径，防止 /login?redirect=https://evil.example 这类开放跳转。 */
export function safeRedirect(target: unknown): RouteLocationRaw {
  if (
    typeof target === 'string' &&
    target.startsWith('/') &&
    !target.startsWith('//') &&
    !target.startsWith('/\\')
  ) {
    return target
  }
  return { name: 'live' }
}
