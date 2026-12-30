import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/auth/LoginView.vue'),
    meta: { guestOnly: true, title: '登录' },
  },
  {
    path: '/register',
    name: 'register',
    component: () => import('@/views/auth/RegisterView.vue'),
    meta: { guestOnly: true, title: '注册' },
  },
  {
    path: '/forgot-password',
    name: 'forgot-password',
    component: () => import('@/views/auth/ForgotPasswordView.vue'),
    meta: { guestOnly: true, title: '找回密码' },
  },
  {
    path: '/reset-password',
    name: 'reset-password',
    component: () => import('@/views/auth/ResetPasswordView.vue'),
    meta: { guestOnly: true, title: '重置密码' },
  },
  {
    path: '/',
    component: AppLayout,
    meta: { requiresAuth: true },
    children: [
      {
        path: '',
        redirect: () => {
          const auth = useAuthStore()
          return auth.isAdmin ? '/admin/dashboard' : '/dashboard'
        },
      },
      // User Portal
      {
        path: 'dashboard',
        name: 'user-dashboard',
        component: () => import('@/views/user/DashboardView.vue'),
        meta: { title: '我的仪表盘' },
      },
      {
        path: 'keys',
        name: 'user-keys',
        component: () => import('@/views/user/KeysView.vue'),
        meta: { title: 'API Keys' },
      },
      {
        path: 'usage',
        name: 'user-usage',
        component: () => import('@/views/user/UsageView.vue'),
        meta: { title: '用量记录' },
      },
      {
        path: 'subscriptions',
        name: 'user-subscriptions',
        component: () => import('@/views/user/SubscriptionsView.vue'),
        meta: { title: '我的订阅' },
      },
      {
        path: 'redeem',
        name: 'user-redeem',
        component: () => import('@/views/user/RedeemView.vue'),
        meta: { title: '卡密兑换' },
      },
      {
        path: 'profile',
        name: 'user-profile',
        component: () => import('@/views/user/ProfileView.vue'),
        meta: { title: '个人设置' },
      },
      {
        path: 'theme',
        name: 'theme-settings',
        component: () => import('@/views/common/ThemeSettingsView.vue'),
        meta: { title: '主题外观' },
      },
      // Admin Portal
      {
        path: 'admin',
        redirect: '/admin/dashboard',
        meta: { requiresAdmin: true },
      },
      {
        path: 'admin/dashboard',
        name: 'admin-dashboard',
        component: () => import('@/views/admin/DashboardView.vue'),
        meta: { requiresAdmin: true, title: '管理仪表盘' },
      },
      {
        path: 'admin/users',
        name: 'admin-users',
        component: () => import('@/views/admin/UsersView.vue'),
        meta: { requiresAdmin: true, title: '用户管理' },
      },
      {
        path: 'admin/groups',
        name: 'admin-groups',
        component: () => import('@/views/admin/GroupsView.vue'),
        meta: { requiresAdmin: true, title: '账号分组' },
      },
      {
        path: 'admin/accounts',
        name: 'admin-accounts',
        component: () => import('@/views/admin/AccountsView.vue'),
        meta: { requiresAdmin: true, title: '上游账号' },
      },
      {
        path: 'admin/proxies',
        name: 'admin-proxies',
        component: () => import('@/views/admin/ProxiesView.vue'),
        meta: { requiresAdmin: true, title: '代理管理' },
      },
      {
        path: 'admin/api-keys',
        name: 'admin-api-keys',
        component: () => import('@/views/admin/ApiKeysView.vue'),
        meta: { requiresAdmin: true, title: '全站 API Keys' },
      },
      {
        path: 'admin/subscriptions',
        name: 'admin-subscriptions',
        component: () => import('@/views/admin/SubscriptionsView.vue'),
        meta: { requiresAdmin: true, title: '分组订阅管理' },
      },
      {
        path: 'admin/redeem',
        name: 'admin-redeem',
        component: () => import('@/views/admin/RedeemView.vue'),
        meta: { requiresAdmin: true, title: '兑换码与优惠码' },
      },
      {
        path: 'admin/usage',
        name: 'admin-usage',
        component: () => import('@/views/admin/UsageView.vue'),
        meta: { requiresAdmin: true, title: '全站用量明细' },
      },
      {
        path: 'admin/plugins',
        name: 'admin-plugins',
        component: () => import('@/views/admin/PluginsView.vue'),
        meta: { requiresAdmin: true, title: '平台插件中心' },
      },
      {
        path: 'admin/ops',
        name: 'admin-ops',
        component: () => import('@/views/admin/OpsView.vue'),
        meta: { requiresAdmin: true, title: '巡检、审核与审计' },
      },
      {
        path: 'admin/settings',
        name: 'admin-settings',
        component: () => import('@/views/admin/SettingsView.vue'),
        meta: { requiresAdmin: true, title: '系统设置' },
      },
    ],
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: '/',
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (!auth.initialized) {
    await auth.init()
  }

  if (to.meta.guestOnly && auth.isAuthenticated) {
    return auth.isAdmin ? '/admin/dashboard' : '/dashboard'
  }

  if (to.meta.requiresAuth && !auth.isAuthenticated) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }

  if (to.meta.requiresAdmin && !auth.isAdmin) {
    return '/dashboard'
  }

  return true
})

router.afterEach((to) => {
  const appStore = useAppStore()
  const siteName = appStore.publicSettings.site_name || 'Chat2API'
  const pageTitle = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = pageTitle ? `${pageTitle} · ${siteName}` : siteName
})

export default router
