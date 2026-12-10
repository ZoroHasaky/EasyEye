import { createRouter, createWebHistory } from 'vue-router'

// 页面清单见 docs/05 §2.2，M1 起逐步补齐。
export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', redirect: '/live' },
    { path: '/live', name: 'live', component: () => import('./views/LiveView.vue') },
  ],
})
