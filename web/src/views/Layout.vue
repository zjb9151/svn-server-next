<template>
  <el-container style="height: 100%">
    <el-aside width="210px" class="aside">
      <div class="logo">SVN Server Next</div>
      <el-menu :default-active="active" router background-color="#1f2d3d" text-color="#bfcbd9" active-text-color="#409eff">
        <el-menu-item index="/"><el-icon><Odometer /></el-icon>仪表盘</el-menu-item>
        <el-menu-item index="/repos"><el-icon><FolderOpened /></el-icon>仓库管理</el-menu-item>
        <el-menu-item index="/accounts"><el-icon><User /></el-icon>账号与分组</el-menu-item>
        <el-menu-item index="/hooks"><el-icon><Connection /></el-icon>钩子中心</el-menu-item>
        <el-menu-item index="/backups"><el-icon><Box /></el-icon>备份管理</el-menu-item>
        <el-menu-item index="/certs"><el-icon><Lock /></el-icon>证书管理</el-menu-item>
        <el-menu-item index="/audit"><el-icon><Document /></el-icon>审计日志</el-menu-item>
        <el-menu-item index="/settings"><el-icon><Setting /></el-icon>系统设置</el-menu-item>
      </el-menu>
    </el-aside>
    <el-container>
      <el-header class="header">
        <span class="title">{{ route.meta.title }}</span>
        <span class="spacer" />
        <el-tag v-if="!isAdmin" type="info" size="small" style="margin-right: 12px">只读</el-tag>
        <el-dropdown @command="onCmd">
          <span class="user"><el-icon><Avatar /></el-icon> {{ session.user?.username }}</span>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="pw">修改密码</el-dropdown-item>
              <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </el-header>
      <el-main>
        <router-view :key="route.params.id || route.path" />
      </el-main>
    </el-container>

    <el-dialog v-model="pwDlg" title="修改管理员密码" width="420px">
      <el-form :model="pw" label-width="80px">
        <el-form-item label="原密码"><el-input v-model="pw.old_password" type="password" show-password /></el-form-item>
        <el-form-item label="新密码"><el-input v-model="pw.new_password" type="password" show-password placeholder="至少 8 位" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="pwDlg = false">取消</el-button>
        <el-button type="primary" @click="savePw">保存</el-button>
      </template>
    </el-dialog>
  </el-container>
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import http from '../api'
import { session, isAdmin } from '../store'

const route = useRoute()
const router = useRouter()
const active = computed(() => {
  const p = route.path
  if (p.startsWith('/repos')) return '/repos'
  return p
})
const pwDlg = ref(false)
const pw = reactive({ old_password: '', new_password: '' })

async function onCmd(c) {
  if (c === 'logout') {
    await http.post('/auth/logout').catch(() => {})
    session.user = null
    router.push('/login')
  } else {
    pw.old_password = pw.new_password = ''
    pwDlg.value = true
  }
}
async function savePw() {
  await http.post('/auth/password', pw)
  ElMessage.success('密码已修改')
  pwDlg.value = false
}
</script>

<style scoped>
.aside {
  background: #1f2d3d;
}
.aside .el-menu {
  border-right: none;
}
.logo {
  height: 56px;
  line-height: 56px;
  color: #fff;
  font-weight: 600;
  font-size: 17px;
  text-align: center;
  letter-spacing: 0.5px;
}
.header {
  display: flex;
  align-items: center;
  background: #fff;
  border-bottom: 1px solid #e6e6e6;
}
.title {
  font-size: 16px;
  font-weight: 500;
}
.spacer {
  flex: 1;
}
.user {
  cursor: pointer;
  display: flex;
  align-items: center;
  gap: 4px;
}
</style>
