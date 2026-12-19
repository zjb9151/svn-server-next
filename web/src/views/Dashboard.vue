<template>
  <div v-loading="!data">
    <template v-if="data">
      <el-row :gutter="16" class="page-card">
        <el-col :span="4" v-for="s in stats" :key="s.label">
          <el-card shadow="hover">
            <div class="stat-value" :style="{ color: s.color }">{{ s.value }}</div>
            <div class="stat-label">{{ s.label }}</div>
          </el-card>
        </el-col>
      </el-row>

      <el-card class="page-card" header="服务状态">
        <el-table :data="data.services" size="small">
          <el-table-column label="服务" prop="name" width="120" />
          <el-table-column label="启用" width="80">
            <template #default="{ row }"><el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '是' : '否' }}</el-tag></template>
          </el-table-column>
          <el-table-column label="运行状态" width="110">
            <template #default="{ row }">
              <el-tag v-if="!row.enabled" type="info" size="small">未启用</el-tag>
              <el-tag v-else :type="row.running ? 'success' : 'danger'" size="small">{{ row.running ? '运行中' : '未运行' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="端口">
            <template #default="{ row }">
              <el-tag v-for="p in row.ports" :key="p.proto" :type="p.listening ? 'success' : 'danger'" size="small" style="margin-right: 6px">
                {{ p.proto }}:{{ p.port }} {{ p.listening ? '监听中' : '未监听' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="PID" prop="pid" width="80" />
          <el-table-column label="模式/版本" width="200">
            <template #default="{ row }">{{ row.mode || row.version }}</template>
          </el-table-column>
          <el-table-column label="最近错误" prop="last_error" show-overflow-tooltip />
        </el-table>
      </el-card>

      <el-row :gutter="16">
        <el-col :span="12">
          <el-card header="未处理告警" class="page-card">
            <el-empty v-if="!data.recent_alerts.length" description="暂无告警" :image-size="60" />
            <div v-for="a in data.recent_alerts" :key="a.id" class="item">
              <el-tag :type="a.level === 'error' ? 'danger' : 'warning'" size="small">{{ a.source }}</el-tag>
              <span style="margin: 0 8px">{{ a.message }}</span>
              <span class="muted">{{ fmtTime(a.created_at) }}</span>
            </div>
            <div v-if="data.certs_attention.length" style="margin-top: 8px">
              <div v-for="c in data.certs_attention" :key="c.id" class="item">
                <el-tag type="danger" size="small">证书</el-tag>
                <span style="margin-left: 8px">{{ c.name }}（{{ certStatus[c.status] }}，到期 {{ fmtTime(c.not_after) }}）</span>
              </div>
            </div>
          </el-card>
        </el-col>
        <el-col :span="12">
          <el-card header="最近操作" class="page-card">
            <div v-for="l in data.recent_audit" :key="l.id" class="item">
              <span class="muted">{{ fmtTime(l.created_at) }}</span>
              <span style="margin: 0 8px">{{ l.actor }}</span>
              <el-tag size="small" :type="l.success ? '' : 'danger'">{{ l.category }}/{{ l.action }}</el-tag>
              <span style="margin-left: 8px">{{ l.target }}</span>
            </div>
          </el-card>
        </el-col>
      </el-row>
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import http, { fmtTime } from '../api'

const data = ref(null)
const certStatus = { expiring: '即将过期', expired: '已过期', error: '签发失败' }
const stats = computed(() => {
  const d = data.value
  return [
    { label: '仓库', value: d.repos },
    { label: 'SVN 账号', value: d.accounts },
    { label: '分组', value: d.groups },
    { label: '近 7 天成功备份', value: d.backups_7d },
    { label: '近 7 天钩子失败', value: d.hook_failures_7d, color: d.hook_failures_7d ? '#e6a23c' : '' },
    { label: '未处理告警', value: d.alerts, color: d.alerts ? '#f56c6c' : '' },
  ]
})
async function load() {
  data.value = await http.get('/dashboard')
}
let timer
onMounted(() => {
  load()
  timer = setInterval(load, 15000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<style scoped>
.item {
  padding: 6px 0;
  border-bottom: 1px dashed #ebeef5;
  font-size: 13px;
}
</style>
