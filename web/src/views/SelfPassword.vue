<template>
  <div class="wrap">
    <el-card style="width: 420px">
      <h3 style="margin-top: 0">SVN 账号修改密码</h3>
      <el-form :model="form" label-width="90px">
        <el-form-item label="SVN 账号"><el-input v-model="form.username" /></el-form-item>
        <el-form-item label="原密码"><el-input v-model="form.old_password" type="password" show-password /></el-form-item>
        <el-form-item label="新密码"><el-input v-model="form.new_password" type="password" show-password /></el-form-item>
        <el-form-item label="确认密码"><el-input v-model="confirm" type="password" show-password /></el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="loading" @click="submit">提交</el-button>
          <router-link to="/login" style="margin-left: 12px" class="muted">返回登录</router-link>
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import http from '../api'

const form = reactive({ username: '', old_password: '', new_password: '' })
const confirm = ref('')
const loading = ref(false)

async function submit() {
  if (form.new_password !== confirm.value) return ElMessage.error('两次输入的新密码不一致')
  loading.value = true
  try {
    await http.post('/self/password', form)
    ElMessage.success('密码已修改，svn:// 与 http(s) 协议同时生效')
    Object.assign(form, { old_password: '', new_password: '' })
    confirm.value = ''
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.wrap {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
}
</style>
