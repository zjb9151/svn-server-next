<template>
  <div>
    <div class="toolbar">
      <el-date-picker v-model="range" type="daterange" value-format="YYYY-MM-DD" start-placeholder="开始日期" end-placeholder="结束日期" style="width: 260px" />
      <el-input v-model="author" placeholder="提交人" clearable style="width: 140px" />
      <el-input v-model="search" placeholder="搜索备注/路径" clearable style="width: 200px" />
      <el-select v-model="limit" style="width: 110px">
        <el-option v-for="n in [50, 100, 200, 500]" :key="n" :value="n" :label="`最近 ${n} 条`" />
      </el-select>
      <el-button type="primary" @click="load">查询</el-button>
    </div>
    <el-table :data="list" v-loading="loading" @row-click="openRev" style="cursor: pointer">
      <el-table-column label="版本" width="90"><template #default="{ row }">r{{ row.revision }}</template></el-table-column>
      <el-table-column label="提交人" prop="author" width="130" />
      <el-table-column label="时间" width="170"><template #default="{ row }">{{ fmtTime(row.date) }}</template></el-table-column>
      <el-table-column label="提交备注" prop="msg" show-overflow-tooltip />
      <el-table-column label="变更文件" width="100"><template #default="{ row }">{{ row.paths?.length || 0 }}</template></el-table-column>
    </el-table>

    <el-drawer v-model="drawer" :title="`r${detail?.log.revision} 变更详情`" size="65%">
      <template v-if="detail">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="提交人">{{ detail.log.author }}</el-descriptions-item>
          <el-descriptions-item label="时间">{{ fmtTime(detail.log.date) }}</el-descriptions-item>
          <el-descriptions-item label="备注" :span="2"><pre style="margin: 0; white-space: pre-wrap">{{ detail.log.msg }}</pre></el-descriptions-item>
        </el-descriptions>
        <h4>变更文件</h4>
        <div v-for="p in detail.log.paths" :key="p.path" class="mono">
          <el-tag :type="actType[p.action]" size="small" style="width: 24px">{{ p.action }}</el-tag>
          {{ p.path }}
          <span v-if="p.copy_from" class="muted">（复制自 {{ p.copy_from }}@{{ p.copy_rev }}）</span>
        </div>
        <h4>差异 <span v-if="detail.diff_truncated" class="muted">（内容过大，已截断）</span></h4>
        <pre class="diff mono"><span v-for="(l, i) in diffLines" :key="i" :class="l.c">{{ l.t }}
</span></pre>
      </template>
    </el-drawer>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import http, { fmtTime } from '../../api'

const props = defineProps({ repo: Object })
const list = ref([])
const loading = ref(false)
const range = ref(null)
const author = ref('')
const search = ref('')
const limit = ref(50)
const drawer = ref(false)
const detail = ref(null)
const actType = { A: 'success', M: 'primary', D: 'danger', R: 'warning' }

async function load() {
  loading.value = true
  try {
    list.value = await http.get(`/repos/${props.repo.id}/log`, {
      params: { limit: limit.value, author: author.value, search: search.value, from: range.value?.[0], to: range.value?.[1] },
    })
  } finally {
    loading.value = false
  }
}
async function openRev(row) {
  detail.value = await http.get(`/repos/${props.repo.id}/revision/${row.revision}`)
  drawer.value = true
}
const diffLines = computed(() =>
  (detail.value?.diff || '').split('\n').map((t) => ({
    t,
    c: t.startsWith('+') && !t.startsWith('+++') ? 'add' : t.startsWith('-') && !t.startsWith('---') ? 'del' : t.startsWith('@@') ? 'hunk' : t.startsWith('Index:') || t.startsWith('Modified:') || t.startsWith('Added:') || t.startsWith('Deleted:') ? 'file' : '',
  })),
)
onMounted(load)
</script>

<style scoped>
.diff {
  background: #fafafa;
  border: 1px solid #ebeef5;
  padding: 8px;
  overflow: auto;
  max-height: 60vh;
  margin: 0;
}
.add { background: #e6ffed; color: #22863a; }
.del { background: #ffeef0; color: #b31d28; }
.hunk { color: #6f42c1; }
.file { font-weight: 600; color: #005cc5; }
</style>
