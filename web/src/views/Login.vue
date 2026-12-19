<template>
  <div class="login-wrap">
    <el-card class="login-card">
      <h2>SVN Server Next</h2>
      <p class="muted">Subversion 服务管理平台</p>
      <el-form :model="form" @submit.prevent="submit">
        <el-form-item>
          <el-input v-model="form.username" placeholder="管理员用户名" prefix-icon="User" />
        </el-form-item>
        <el-form-item>
          <el-input v-model="form.password" type="password" show-password placeholder="密码" prefix-icon="Lock" @keyup.enter="submit" />
        </el-form-item>
        <el-button type="primary" style="width: 100%" :loading="loading" @click="submit">登录</el-button>
      </el-form>
      <div style="margin-top: 16px; text-align: right">
        <router-link to="/self-password" class="muted">SVN 账号自助修改密码</router-link>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import http from '../api'
import { loadMe } from '../store'

const form = reactive({ username: 'admin', password: '' })
const loading = ref(false)
const route = useRoute()
const router = useRouter()

async function submit() {
  if (!form.username || !form.password) return
  loading.value = true
  try {
    await http.post('/auth/login', form)
    await loadMe()
    router.replace(route.query.redirect || '/')
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.login-wrap {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg, #1f3a60, #3a6ea5);
}
.login-card {
  width: 380px;
  padding: 8px 12px;
}
h2 {
  margin: 0 0 4px;
}
</style>
