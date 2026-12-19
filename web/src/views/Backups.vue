<template>
  <div>
    <PageHead title="备份管理" sub="查看和管理所有仓库的备份任务和执行记录。" />
    
    <div class="panel">
      <div class="toolbar">
        <el-select v-model="repoId" clearable placeholder="全部仓库" style="width: 200px" @change="load(1)">
          <el-option v-for="r in repos" :key="r.id" :value="r.id" :label="r.name" />
        </el-select>
        <el-button icon="Refresh" @click="load()">刷新</el-button>
        <span class="spacer" />
        <span class="muted">定时备份策略在"仓库详情 → 备份"中配置</span>
      </div>
      <BackupTable :records="list" @changed="load()" />
      <el-pagination style="margin-top: 12px" layout="total, prev, pager, next" :total="total" :page-size="20" v-model:current-page="page" @current-change="load" />
    </div>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import http from '../api'
import PageHead from '../components/PageHead.vue'
import BackupTable from '../components/BackupTable.vue'

const repos = ref([])
const repoId = ref(null)
const list = ref([])
const total = ref(0)
const page = ref(1)

async function load(p) {
  if (p) page.value = p
  const d = await http.get('/backups', { params: { repo_id: repoId.value || undefined, page: page.value, size: 20 } })
  list.value = d.list
  total.value = d.total
}
onMounted(async () => {
  repos.value = await http.get('/repos')
  load()
})
</script>

<style scoped>
.toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--line);
}
.spacer {
  flex: 1;
}
.muted {
  color: var(--text-2);
  font-size: 12px;
}
</style>
