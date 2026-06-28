import { createRouter, createWebHistory } from 'vue-router'
import type { RouteRecordRaw } from 'vue-router'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/views/Login.vue'),
  },
  {
    path: '/',
    component: () => import('@/layouts/MainLayout.vue'),
    redirect: () => {
      // 根据角色跳转到不同首页
      const userStr = localStorage.getItem('user_info')
      if (userStr) {
        try {
          const user = JSON.parse(userStr)
          return user.role === 'admin' ? '/dashboard' : '/my'
        } catch {
          return '/my'
        }
      }
      return '/my'
    },
    children: [
      // 普通用户仪表盘
      {
        path: 'my',
        name: 'UserDashboard',
        component: () => import('@/views/UserDashboard.vue'),
        meta: { title: '我的面板' },
      },
      // 管理员仪表盘
      {
        path: 'dashboard',
        name: 'Dashboard',
        component: () => import('@/views/Dashboard.vue'),
        meta: { title: '仪表盘', requiresAdmin: true },
      },
      {
        path: 'servers',
        name: 'Servers',
        component: () => import('@/views/Servers.vue'),
        meta: { title: '服务器管理', requiresAdmin: true },
      },
      {
        path: 'nodes',
        name: 'Nodes',
        component: () => import('@/views/Nodes.vue'),
        meta: { title: '节点管理', requiresAdmin: true },
      },
      {
        path: 'users',
        name: 'Users',
        component: () => import('@/views/Users.vue'),
        meta: { title: '用户管理', requiresAdmin: true },
      },
      {
        path: 'stats',
        name: 'Stats',
        component: () => import('@/views/Stats.vue'),
        meta: { title: '统计信息', requiresAdmin: true },
      },
      {
        path: 'settings',
        name: 'Settings',
        component: () => import('@/views/Settings.vue'),
        meta: { title: '系统设置', requiresAdmin: true },
      },
    ],
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach((to, from, next) => {
  const token = localStorage.getItem('token')

  // 未登录且访问非登录页 → 跳转登录
  if (to.path !== '/login' && !token) {
    next('/login')
    return
  }

  // 已登录且访问登录页 → 跳转首页
  if (to.path === '/login' && token) {
    const userStr = localStorage.getItem('user_info')
    if (userStr) {
      try {
        const user = JSON.parse(userStr)
        next(user.role === 'admin' ? '/dashboard' : '/my')
        return
      } catch { }
    }
    next('/')
    return
  }

  // 管理员路由权限检查
  if (to.meta.requiresAdmin) {
    const userStr = localStorage.getItem('user_info')
    if (userStr) {
      try {
        const user = JSON.parse(userStr)
        if (user.role !== 'admin') {
          next('/my')
          return
        }
      } catch { }
    }
  }

  next()
})

export default router
