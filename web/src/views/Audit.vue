<template>
  <div>
    <div class="page-head">
      <div>
        <div class="eyebrow">系统管理</div>
        <h1>审计日志</h1>
        <div class="sub">记录所有用户操作行为，支持按时间、操作人、分类和关键字查询。</div>
      </div>
    </div>

    <div class="panel">
      <div class="toolbar">
        <el-date-picker v-model="range" type="daterange" value-format="YYYY-MM-DD" start-placeholder="开始日期" end-placeholder="结束日期" style="width: 260px" />
        <el-input v-model="q.actor" placeholder="操作人" clearable style="width: 130px" />
        <el-select v-model="q.category" clearable placeholder="全部分类" style="width: 130px">
          <el-option v-for="(l, k) in categories" :key="k" :value="k" :label="l" />
        </el-select>
        <el-input v-model="q.keyword" placeholder="关键字" clearable style="width: 180px" />
        <el-button type="primary" @click="load(1)">查询</el-button>
      </div>
    <el-table :data="list" size="small">
      <el-table-column label="时间" width="160"><template #default="{ row }">{{ fmtTime(row.created_at) }}</template></el-table-column>
      <el-table-column label="操作人" width="120">
        <template #default="{ row }">{{ row.actor }} <span class="muted" v-if="row.actor_type !== 'admin'">({{ row.actor_type }})</span></template>
      </el-table-column>
      <el-table-column label="分类" width="90"><template #default="{ row }">{{ categories[row.category] || row.category }}</template></el-table-column>
      <el-table-column label="动作" width="130">
        <template #default="{ row }">{{ actionLabel(row) }}</template>
      </el-table-column>
      <el-table-column label="对象" prop="target" min-width="160" show-overflow-tooltip />
      <el-table-column label="详情" prop="detail" min-width="200" show-overflow-tooltip />
      <el-table-column label="IP" prop="ip" width="130" />
      <el-table-column label="结果" width="70">
        <template #default="{ row }"><el-tag size="small" :type="row.success ? 'success' : 'danger'">{{ row.success ? '成功' : '失败' }}</el-tag></template>
      </el-table-column>
    </el-table>
    <el-pagination style="margin-top: 12px" layout="total, prev, pager, next" :total="total" :page-size="20" v-model:current-page="page" @current-change="load" />
    </div>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import http, { fmtTime } from '../api'

const categories = { auth: '登录', admin: '管理员', account: '账号', group: '分组', permission: '权限', repo: '仓库', lock: '锁', hook: '钩子', backup: '备份', cert: '证书', system: '系统', svn: 'SVN' }
const svnActions = { checkout: '检出', update: '更新', commit: '提交' }
function actionLabel(row) {
  if (row.category === 'svn') return svnActions[row.action] || row.action
  return row.action
}
const range = ref(null)
const q = reactive({ actor: '', category: '', keyword: '' })
const list = ref([])
const total = ref(0)
const page = ref(1)

async function load(p) {
  if (p) page.value = p
  const d = await http.get('/audit-logs', { params: { ...q, from: range.value?.[0], to: range.value?.[1], page: page.value, size: 20 } })
  list.value = d.list
  total.value = d.total
}
onMounted(load)
</script>
