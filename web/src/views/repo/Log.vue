<template>
  <div>
    <div class="panel">
      <div class="filter-title"><span class="panel-title">筛选提交</span><span class="muted">按作者、日期或备注查找提交记录</span></div>
      <div class="filters">
        <label>提交作者<el-input v-model="author" placeholder="输入作者名称" clearable @keyup.enter="load" /></label>
        <label>开始日期<el-date-picker v-model="from" type="date" value-format="YYYY-MM-DD" placeholder="年/月/日" style="width: 100%" /></label>
        <label>结束日期<el-date-picker v-model="to" type="date" value-format="YYYY-MM-DD" placeholder="年/月/日" style="width: 100%" /></label>
        <label>备注 / 路径<el-input v-model="search" placeholder="关键字" clearable @keyup.enter="load" /></label>
        <label class="narrow">条数
          <el-select v-model="limit">
            <el-option v-for="n in [50, 100, 200, 500]" :key="n" :value="n" :label="`最近 ${n} 条`" />
          </el-select>
        </label>
        <div class="btns">
          <el-button type="primary" @click="load">搜索</el-button>
          <el-button @click="reset">重置</el-button>
        </div>
      </div>
    </div>
    <div class="panel" style="padding: 0; overflow: hidden">
      <el-table :data="list" v-loading="loading" @row-click="openRev" style="cursor: pointer">
        <el-table-column label="版本" width="110"><template #default="{ row }"><span class="chip brand mono">r{{ row.revision }}</span></template></el-table-column>
        <el-table-column label="提交人" width="180"><template #default="{ row }"><b>{{ row.author }}</b></template></el-table-column>
        <el-table-column label="时间" width="200"><template #default="{ row }">{{ fmtTime(row.date) }}</template></el-table-column>
        <el-table-column label="提交说明" prop="msg" show-overflow-tooltip />
        <el-table-column label="变更文件" width="100"><template #default="{ row }">{{ row.paths?.length || 0 }}</template></el-table-column>
      </el-table>
    </div>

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
const from = ref(null)
const to = ref(null)
const author = ref('')
const search = ref('')
const limit = ref(50)
const drawer = ref(false)
const detail = ref(null)
const actType = { A: 'success', M: 'primary', D: 'danger', R: 'warning' }

async function load() {
  loading.value = true
  try {
    list.value = (await http.get(`/repos/${props.repo.id}/log`, {
      params: { limit: limit.value, author: author.value, search: search.value, from: from.value || undefined, to: to.value || undefined },
    })) || []
  } finally {
    loading.value = false
  }
}
function reset() {
  author.value = search.value = ''
  from.value = to.value = null
  load()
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
.filter-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
  margin-bottom: 12px;
}
.filters {
  display: flex;
  gap: 14px;
  align-items: flex-end;
  flex-wrap: wrap;
}
.filters label {
  flex: 1;
  min-width: 160px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
}
.filters label.narrow {
  flex: 0 0 130px;
  min-width: 0;
}
.btns {
  display: flex;
}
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
