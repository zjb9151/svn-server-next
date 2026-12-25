<template>
  <el-table :data="records" size="small">
    <el-table-column v-if="showRepo" label="仓库" prop="repo_name" width="140" />
    <el-table-column label="备份文件" prop="file" min-width="260" show-overflow-tooltip>
      <template #default="{ row }"><span class="mono">{{ row.file }}</span></template>
    </el-table-column>
    <el-table-column label="版本" width="80"><template #default="{ row }">r{{ row.revision }}</template></el-table-column>
    <el-table-column label="类型" width="80">
      <template #default="{ row }">{{ row.kind === 'incremental' ? '增量' : '全量' }}</template>
    </el-table-column>
    <el-table-column label="大小" width="100"><template #default="{ row }">{{ fmtSize(row.size) }}</template></el-table-column>
    <el-table-column label="方式" width="80"><template #default="{ row }">{{ row.trigger === 'manual' ? '手动' : '定时' }}</template></el-table-column>
    <el-table-column label="状态" width="90">
      <template #default="{ row }">
        <el-tooltip :disabled="!row.message" :content="row.message">
          <el-tag size="small" :type="{ success: 'success', failed: 'danger', running: 'warning' }[row.status]">{{ statusLabel[row.status] }}</el-tag>
        </el-tooltip>
      </template>
    </el-table-column>
    <el-table-column label="操作人" prop="operator" width="100" />
    <el-table-column label="开始时间" width="160"><template #default="{ row }">{{ fmtTime(row.started_at) }}</template></el-table-column>
    <el-table-column label="操作" width="200" v-if="isAdmin" fixed="right">
      <template #default="{ row }">
        <template v-if="row.status === 'success'">
          <el-button link type="primary" @click="download(row)">下载</el-button>
          <el-button link type="warning" @click="restore(row)">恢复</el-button>
        </template>
        <el-button link type="danger" @click="remove(row)" :disabled="row.status === 'running'">删除</el-button>
      </template>
    </el-table-column>
  </el-table>
</template>

<script setup>
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtSize, fmtTime } from '../api'
import { isAdmin } from '../store'

defineProps({ records: Array, showRepo: { type: Boolean, default: true } })
const emit = defineEmits(['changed'])
const statusLabel = { success: '成功', failed: '失败', running: '进行中' }

function download(row) {
  window.open(`/api/backups/${row.id}/download`)
}
async function restore(row) {
  const chainHint = row.kind === 'incremental'
    ? `将按备份链恢复到 r${row.revision}（先装载对应全量备份，再依次装载增量备份）`
    : `将使用 r${row.revision} 的全量备份`
  const { value } = await ElMessageBox.prompt(
    `${chainHint}覆盖仓库 ${row.repo_name} 的当前内容，备份之后的提交将丢失（恢复失败会自动回滚）。建议先执行一次立即备份。请输入仓库名称确认：`,
    '从备份恢复',
    { type: 'warning', confirmButtonText: '恢复' },
  )
  if (value !== row.repo_name) return ElMessage.error('仓库名称不匹配')
  await http.post(`/backups/${row.id}/restore`)
  ElMessage.success('恢复完成')
  emit('changed')
}
async function remove(row) {
  const extra = row.kind === 'incremental' ? '' : ' 若仍有依赖它的增量备份，需要先删除那些增量备份。'
  await ElMessageBox.confirm(`删除备份 ${row.file}？${extra}`, '确认', { type: 'warning' })
  await http.delete(`/backups/${row.id}`)
  emit('changed')
}
</script>
