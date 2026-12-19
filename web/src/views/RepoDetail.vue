<template>
  <div v-if="repo">
    <el-card class="page-card">
      <div class="toolbar" style="margin-bottom: 0">
        <el-button link icon="ArrowLeft" @click="$router.push('/repos')" />
        <h3 style="margin: 0">{{ repo.name }}</h3>
        <el-tag size="small">r{{ repo.revision }}</el-tag>
        <el-tag :type="repo.enabled ? 'success' : 'info'" size="small">{{ repo.enabled ? '启用' : '禁用' }}</el-tag>
        <span class="muted">{{ repo.description }}</span>
        <span class="spacer" />
        <el-button v-if="isAdmin" size="small" @click="editDlg = true">仓库设置</el-button>
      </div>
      <div style="margin-top: 8px">
        <span v-for="u in [repo.svn_url, repo.http_url, repo.https_url].filter(Boolean)" :key="u" class="mono" style="margin-right: 24px">{{ u }}</span>
      </div>
      <el-alert v-if="repo.error" type="error" :title="repo.error" :closable="false" style="margin-top: 8px" />
    </el-card>

    <el-card>
      <el-tabs :model-value="tab" @tab-change="(t) => $router.replace(`/repos/${repo.id}/${t}`)">
        <el-tab-pane label="文件浏览" name="browse" lazy><Browse :repo="repo" /></el-tab-pane>
        <el-tab-pane label="提交日志" name="log" lazy><Log :repo="repo" /></el-tab-pane>
        <el-tab-pane label="提交热力图" name="stats" lazy><Stats :repo="repo" /></el-tab-pane>
        <el-tab-pane label="文件锁" name="locks" lazy><Locks :repo="repo" /></el-tab-pane>
        <el-tab-pane label="访问权限" name="perms" lazy><Perms :repo="repo" /></el-tab-pane>
        <el-tab-pane label="钩子" name="hooks" lazy><Hooks :repo="repo" @changed="load" /></el-tab-pane>
        <el-tab-pane label="备份" name="backup" lazy><Backup :repo="repo" /></el-tab-pane>
      </el-tabs>
    </el-card>

    <el-dialog v-model="editDlg" title="仓库设置" width="480px" @open="initEdit">
      <el-form :model="edit" label-width="140px">
        <el-form-item label="描述"><el-input v-model="edit.description" /></el-form-item>
        <el-form-item label="启用仓库"><el-switch v-model="edit.enabled" /></el-form-item>
        <el-form-item label="允许 svn:// 访问"><el-switch v-model="edit.svn_enabled" /></el-form-item>
        <el-form-item label="允许 http(s) 访问"><el-switch v-model="edit.http_enabled" /></el-form-item>
        <el-form-item label="允许修改提交日志">
          <el-switch v-model="edit.allow_revprop_change" />
          <div class="muted">关闭时 pre-revprop-change 默认拒绝修改</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editDlg = false">取消</el-button>
        <el-button type="primary" @click="saveEdit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import http from '../api'
import { isAdmin } from '../store'
import Browse from './repo/Browse.vue'
import Log from './repo/Log.vue'
import Stats from './repo/Stats.vue'
import Locks from './repo/Locks.vue'
import Perms from './repo/Perms.vue'
import Hooks from './repo/Hooks.vue'
import Backup from './repo/Backup.vue'

const route = useRoute()
const repo = ref(null)
const tab = computed(() => route.params.tab || 'browse')
const editDlg = ref(false)
const edit = reactive({})

async function load() {
  repo.value = await http.get(`/repos/${route.params.id}`)
}
function initEdit() {
  const r = repo.value
  Object.assign(edit, {
    description: r.description, enabled: r.enabled, svn_enabled: r.svn_enabled,
    http_enabled: r.http_enabled, allow_revprop_change: r.allow_revprop_change,
  })
}
async function saveEdit() {
  await http.put(`/repos/${repo.value.id}`, edit)
  ElMessage.success('已保存')
  editDlg.value = false
  load()
}
onMounted(load)
</script>
