<template>
  <div>
    <div class="toolbar">
      <el-breadcrumb separator="/">
        <el-breadcrumb-item><a @click="go('/')">{{ repo.name }}</a></el-breadcrumb-item>
        <el-breadcrumb-item v-for="(seg, i) in segs" :key="i"><a @click="go('/' + segs.slice(0, i + 1).join('/'))">{{ seg }}</a></el-breadcrumb-item>
      </el-breadcrumb>
      <span class="spacer" />
      <el-input v-model="rev" placeholder="版本号（默认 HEAD）" style="width: 180px" clearable @change="load" />
    </div>
    <el-table :data="entries" v-loading="loading" size="small" @row-click="open" style="cursor: pointer">
      <el-table-column label="名称" min-width="260">
        <template #default="{ row }">
          <el-icon style="vertical-align: middle; margin-right: 4px" :color="row.kind === 'dir' ? '#e6a23c' : '#909399'">
            <Folder v-if="row.kind === 'dir'" /><Document v-else />
          </el-icon>
          {{ row.name }}
          <el-tooltip v-if="row.lock" :content="`已被 ${row.lock.owner} 锁定`"><el-icon color="#f56c6c"><Lock /></el-icon></el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="大小" width="100"><template #default="{ row }">{{ row.kind === 'dir' ? '' : fmtSize(row.size) }}</template></el-table-column>
      <el-table-column label="版本" width="80"><template #default="{ row }">r{{ row.commit.revision }}</template></el-table-column>
      <el-table-column label="作者" width="120" prop="commit.author" />
      <el-table-column label="修改时间" width="170"><template #default="{ row }">{{ fmtTime(row.commit.date) }}</template></el-table-column>
    </el-table>

    <el-drawer v-model="drawer" :title="file?.path" size="60%">
      <div v-if="file">
        <div class="toolbar">
          <span class="muted">{{ fmtSize(file.size) }}</span>
          <span class="spacer" />
          <el-button size="small" icon="Download" @click="download(file.path)">下载</el-button>
        </div>
        <el-empty v-if="file.too_large" description="文件超过 1MB，请下载查看" />
        <el-empty v-else-if="file.binary" description="二进制文件，请下载查看" />
        <pre v-else class="hljs code"><code v-html="highlighted"></code></pre>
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
onMounted(load)
</script>

<style scoped>
.code {
  font-size: 13px;
  padding: 12px;
  border: 1px solid #ebeef5;
  overflow: auto;
  margin: 0;
}
a {
  cursor: pointer;
}
</style>
