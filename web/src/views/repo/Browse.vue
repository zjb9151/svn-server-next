<template>
  <div>
    <div class="browse-head panel" style="margin-bottom: 0; border-bottom: 1px solid var(--line); border-radius: 0">
      <div class="breadcrumb-wrap">
        <el-breadcrumb separator="/" class="file-breadcrumb">
          <el-breadcrumb-item><a @click="go('/')">{{ repo.name }}</a></el-breadcrumb-item>
          <el-breadcrumb-item v-for="(seg, i) in segs" :key="i"><a @click="go('/' + segs.slice(0, i + 1).join('/'))">{{ seg }}</a></el-breadcrumb-item>
        </el-breadcrumb>
      </div>
      <div class="rev-selector">
        <span class="label">版本</span>
        <el-input v-model="rev" placeholder="HEAD" style="width: 140px" clearable size="small" @change="load" />
      </div>
    </div>
    <div class="panel" style="padding: 0; overflow: hidden">
      <el-table :data="entries" v-loading="loading" size="small" @row-click="open" style="cursor: pointer">
        <el-table-column label="名称" min-width="260">
          <template #default="{ row }">
            <div class="file-item">
              <el-icon class="file-icon" :color="row.kind === 'dir' ? '#e6a23c' : '#909399'">
                <Folder v-if="row.kind === 'dir'" /><Document v-else />
              </el-icon>
              <span class="file-name">{{ row.name }}</span>
              <el-tooltip v-if="row.lock" :content="`已被 ${row.lock.owner} 锁定`">
                <el-icon class="lock-icon"><Lock /></el-icon>
              </el-tooltip>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="大小" width="100" align="right"><template #default="{ row }">{{ row.kind === 'dir' ? '—' : fmtSize(row.size) }}</template></el-table-column>
        <el-table-column label="版本" width="90" align="center"><template #default="{ row }"><span class="chip brand mono">r{{ row.commit.revision }}</span></template></el-table-column>
        <el-table-column label="作者" width="120"><template #default="{ row }"><b>{{ row.commit.author }}</b></template></el-table-column>
        <el-table-column label="修改时间" width="180"><template #default="{ row }">{{ fmtTime(row.commit.date) }}</template></el-table-column>
      </el-table>
    </div>

    <el-drawer v-model="drawer" :title="file?.path" size="70%" @open="onDrawerOpen">
      <div v-if="file">
        <div class="file-info">
          <div class="info-item">
            <span class="label">大小</span>
            <span>{{ fmtSize(file.size) }}</span>
          </div>
          <div class="spacer" />
          <el-button size="small" type="primary" icon="Download" @click="download(file.path)">下载文件</el-button>
        </div>
        <el-empty v-if="file.too_large" description="文件超过 1MB，请下载查看" style="margin-top: 60px" />
        <el-empty v-else-if="file.binary" description="二进制文件，请下载查看" style="margin-top: 60px" />
        <div v-else class="code-viewer">
          <div class="code-header">
            <span class="mono" style="font-size: 12px; color: var(--text-2)">{{ file.name }}</span>
          </div>
          <pre class="hljs code"><code v-html="highlighted"></code></pre>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import hljs from 'highlight.js/lib/common'
import 'highlight.js/styles/github.css'
import http, { fmtSize, fmtTime } from '../../api'

const props = defineProps({ repo: Object })
const path = ref('/')
const rev = ref('')
const entries = ref([])
const loading = ref(false)
const drawer = ref(false)
const file = ref(null)
const segs = computed(() => path.value.split('/').filter(Boolean))

async function load() {
  loading.value = true
  try {
    const list = await http.get(`/repos/${props.repo.id}/tree`, { params: { path: path.value, rev: rev.value } })
    list.sort((a, b) => (a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'dir' ? -1 : 1))
    entries.value = list
  } finally {
    loading.value = false
  }
}
function go(p) {
  path.value = p
  load()
}
function join(name) {
  return (path.value === '/' ? '' : path.value) + '/' + name
}
async function open(row) {
  if (row.kind === 'dir') return go(join(row.name))
  file.value = await http.get(`/repos/${props.repo.id}/file`, { params: { path: join(row.name), rev: rev.value } })
  drawer.value = true
}
const highlighted = computed(() => {
  const c = file.value?.content ?? ''
  const ext = (file.value?.name.split('.').pop() || '').toLowerCase()
  try {
    if (hljs.getLanguage(ext)) return hljs.highlight(c, { language: ext }).value
    return hljs.highlightAuto(c.slice(0, 200000)).value
  } catch {
    return c.replace(/[&<>]/g, (s) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[s])
  }
})
function download(p) {
  const q = new URLSearchParams({ path: p })
  if (rev.value) q.set('rev', rev.value)
  window.open(`/api/repos/${props.repo.id}/download?${q}`)
}
function onDrawerOpen() {
  // reset scroll when drawer opens
}
onMounted(load)
</script>

<style scoped>
.browse-head {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 20px;
}
.breadcrumb-wrap {
  flex: 1;
}
.file-breadcrumb :deep(.el-breadcrumb__item) {
  font-size: 13px;
}
.file-breadcrumb :deep(.el-breadcrumb__inner a) {
  color: var(--brand);
  cursor: pointer;
}
.rev-selector {
  display: flex;
  align-items: center;
  gap: 8px;
}
.rev-selector .label {
  font-size: 12px;
  color: var(--text-2);
  white-space: nowrap;
}
.file-item {
  display: flex;
  align-items: center;
  gap: 6px;
}
.file-icon {
  font-size: 15px;
  flex-shrink: 0;
}
.file-name {
  font-size: 13px;
  color: var(--text);
  font-weight: 500;
}
.lock-icon {
  color: #f56c6c;
  font-size: 12px;
}
.file-info {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 0 16px;
  border-bottom: 1px solid var(--line);
  margin-bottom: 16px;
}
.info-item {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  color: var(--text-2);
}
.info-item .label {
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  color: var(--text-2);
}
.spacer { flex: 1; }
.code-viewer {
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow: hidden;
}
.code-header {
  background: #f7f9fb;
  padding: 8px 12px;
  border-bottom: 1px solid var(--line);
}
.code {
  font-size: 13px;
  padding: 12px;
  overflow: auto;
  margin: 0;
  max-height: calc(100vh - 240px);
}
a {
  cursor: pointer;
}
</style>
