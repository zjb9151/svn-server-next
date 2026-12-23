<template>
  <div>
    <PageHead title="仓库管理" sub="让每一次修改，都有迹可循。">
      <el-button v-if="isAdmin" type="primary" icon="Plus" @click="$router.push('/repos?create=1')">新建仓库</el-button>
    </PageHead>

    <template v-if="repo">
      <div class="panel head">
        <div class="icon-tile"><el-icon><Folder /></el-icon></div>
        <div class="head-main">
          <div class="name">{{ repo.name }}</div>
          <div class="chips">
            <span class="chip" :class="repo.enabled ? 'ok' : ''">{{ repo.enabled ? '已启用' : '已停用' }}</span>
            <span class="chip">最新版本 r{{ repo.revision }}</span>
            <span class="chip">占用 {{ fmtSize(repo.size) }}</span>
            <span v-if="repo.external" class="chip">保留原目录</span>
            <span v-if="repo.description" class="chip">{{ repo.description }}</span>
          </div>
          <div v-if="repo.uuid" class="meta-row">
            <span class="meta-label">UUID</span>
            <span class="meta-value mono" :title="repo.uuid">{{ repo.uuid }}</span>
          </div>
          <div v-if="repo.path" class="meta-row">
            <span class="meta-label">存储路径</span>
            <span class="meta-value mono" :title="repo.path">{{ repo.path }}</span>
            <el-button link size="small" icon="CopyDocument" @click="copy(repo.path)">复制</el-button>
          </div>
        </div>
        <div class="head-actions">
          <template v-if="isAdmin">
            <el-switch :model-value="repo.enabled" size="small" @change="toggle" />
            <el-button size="small" @click="$router.push('/repos')">← 所有仓库</el-button>
            <el-button size="small" @click="editDlg = true">仓库详情</el-button>
            <el-button size="small" @click="runBackup">创建备份</el-button>
            <el-button size="small" @click="rename">改名</el-button>
            <el-button size="small" type="danger" plain @click="delDlg = true">删除仓库</el-button>
            <el-button size="small" @click="go('hooks')">提交规则与通知</el-button>
          </template>
          <el-button v-else size="small" @click="$router.push('/repos')">← 所有仓库</el-button>
        </div>
      </div>

      <div class="panel addr-bar">
        <div v-for="u in urls" :key="u" class="addr">
          <span>{{ u }}</span>
          <el-button size="small" icon="CopyDocument" @click="copy(u)">复制地址</el-button>
        </div>
        <div v-if="!urls.length" class="muted">该仓库未开放任何访问协议</div>
      </div>
      <el-alert v-if="repo.error" type="error" :title="repo.error" :closable="false" style="margin-bottom: 16px" />

      <el-tabs :model-value="tab" class="repo-tabs panel" @tab-change="go">
        <el-tab-pane label="文件浏览" name="browse" lazy><Browse :repo="repo" /></el-tab-pane>
        <el-tab-pane label="提交日志" name="log" lazy><Log :repo="repo" /></el-tab-pane>
        <el-tab-pane label="提交热力图" name="stats" lazy><Stats :repo="repo" /></el-tab-pane>
        <el-tab-pane label="文件锁" name="locks" lazy><Locks :repo="repo" /></el-tab-pane>
        <el-tab-pane label="访问权限" name="perms" lazy><Perms :repo="repo" /></el-tab-pane>
        <el-tab-pane label="钩子" name="hooks" lazy><Hooks :repo="repo" @changed="load" /></el-tab-pane>
        <el-tab-pane label="备份" name="backup" lazy><Backup :repo="repo" /></el-tab-pane>
      </el-tabs>
    </template>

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

    <RepoDelete v-model="delDlg" :repo="repo" @deleted="$router.push('/repos')" />
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtSize, copyText } from '../api'
import { isAdmin, ui } from '../store'
import PageHead from '../components/PageHead.vue'
import RepoDelete from '../components/RepoDelete.vue'
import Browse from './repo/Browse.vue'
import Log from './repo/Log.vue'
import Stats from './repo/Stats.vue'
import Locks from './repo/Locks.vue'
import Perms from './repo/Perms.vue'
import Hooks from './repo/Hooks.vue'
import Backup from './repo/Backup.vue'

const route = useRoute()
const router = useRouter()
const repo = ref(null)
const tab = computed(() => route.params.tab || 'browse')
const urls = computed(() => [repo.value.svn_url, repo.value.http_url, repo.value.https_url].filter(Boolean))
const editDlg = ref(false)
const delDlg = ref(false)
const edit = reactive({})

async function load() {
  repo.value = await http.get(`/repos/${route.params.id}`)
  ui.crumb = repo.value.name
}
const go = (t) => router.replace(`/repos/${repo.value.id}/${t}`)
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
async function toggle() {
  await http.put(`/repos/${repo.value.id}`, { enabled: !repo.value.enabled })
  load()
}
async function rename() {
  const { value } = await ElMessageBox.prompt('新的仓库名称（检出地址会随之改变）', '重命名仓库', { inputValue: repo.value.name })
  if (!value || value === repo.value.name) return
  await http.post(`/repos/${repo.value.id}/rename`, { name: value })
  ElMessage.success('已重命名')
  load()
}
async function copy(t) {
  if (await copyText(t)) ElMessage.success('已复制')
  else ElMessage.error('复制失败，请手动选择地址复制')
}
async function runBackup() {
  ElMessage.success('正在创建备份...')
  try {
    await http.post(`/repos/${repo.value.id}/backups`)
    ElMessage.success('备份完成')
  } catch (e) {
    ElMessage.error(e.response?.data?.error || '备份失败')
  }
}
onMounted(load)
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 20px 22px;
  border-bottom: 1px solid var(--line);
}
.head-main {
  flex: 1;
  min-width: 0;
}
.name {
  font-size: 20px;
  font-weight: 700;
  margin-bottom: 10px;
  color: var(--text);
}
.chips {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  align-items: center;
}
.meta-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 6px;
  font-size: 12px;
  color: var(--text-2);
  min-width: 0;
}
.meta-row:first-of-type {
  margin-top: 8px;
}
.meta-label {
  flex-shrink: 0;
  width: 52px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-2);
}
.meta-value {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text);
}
.head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-left: auto;
  white-space: nowrap;
}
.head-actions .el-button {
  margin-left: 0;
}
.addr-bar {
  padding: 16px 20px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  border-bottom: 1px solid var(--line);
}
.addr-bar .addr {
  background: #f7f9fb;
  border: 1px solid var(--line);
  padding: 8px 12px;
  border-radius: 6px;
  font-family: Consolas, 'JetBrains Mono', Menlo, monospace;
  font-size: 12px;
  color: var(--text-2);
  display: flex;
  align-items: center;
  gap: 8px;
}
.addr-bar .addr span {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.repo-tabs :deep(.el-tabs__header) {
  margin: 0;
  border-bottom: 1px solid var(--line);
}
.repo-tabs :deep(.el-tabs__item) {
  font-size: 13px;
  color: var(--text-2);
}
.repo-tabs :deep(.el-tabs__item.is-active) {
  color: var(--brand);
}
.repo-tabs :deep(.el-tabs__active-bar) {
  background: var(--brand);
}
.repo-tabs :deep(.el-tabs__content) {
  padding-top: 16px;
}
</style>
