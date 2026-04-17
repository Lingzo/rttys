/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

import { createWebHistory, createRouter } from 'vue-router'
import axios from 'axios'

import Login from '../views/Login.vue'
import Home from '../views/Home.vue'
import Rtty from '../views/Rtty.vue'
import Error from '../views/Error.vue'
import Admin from '../views/Admin.vue'
import AuditLog from '../views/AuditLog.vue'

const routes = [
  {
    path: '/login',
    name: 'Login',
    component: Login
  },
  {
    path: '/',
    name: 'Home',
    component: Home
  },
  {
    path: '/rtty/:devid',
    name: 'Rtty',
    component: Rtty,
    props: true
  },
  {
    path: '/error/:err',
    name: 'Error',
    component: Error,
    props: true
  },
  {
    path: '/admin',
    name: 'Admin',
    component: Admin
  },
  {
    path: '/audit-log',
    name: 'AuditLog',
    component: AuditLog
  }
]

const router = createRouter({
  history: createWebHistory(),
  routes
})

router.beforeEach((to, from, next) => {
  if (to.path !== '/login') {
    axios.get('/alive').then((res) => {
      if (res.data) {
        sessionStorage.setItem('username', res.data.username || '')
        sessionStorage.setItem('role', res.data.role || '')
      }
      if ((to.path === '/admin' || to.path === '/audit-log') && res.data?.role !== 'admin') {
        next({ name: 'Home' })
      } else {
        next()
      }
    }).catch(() => {
      next({ name: 'Login' })
    })
  } else {
    next()
  }
})

export default router
