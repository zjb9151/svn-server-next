<template>
  <el-drawer
    :model-value="modelValue"
    :size="drawerSize"
    title="告警中心"
    @update:model-value="(v) => emit('update:modelValue', v)"
  >
    <div class="alert-center">
      <div class="ac-summary">
        <div class="ac-sum" :class="{ active: status === 'unresolved' }" @click="switchStatus('unresolved')">
          <div class="ac-sum-num danger">{{ summary.unresolved }}</div>
          <div class="ac-sum-label">未处理</div>
        </div>
        <div class="ac-sum" :class="{ active: status === 'unread' }" @click="switchStatus('unread')">
          <div class="ac-sum-num brand">{{ summary.unread }}</div>
          <div class="ac-sum-label">未读</div>
        </div>
        <div class="ac-sum" :class="{ active: status === 'resolved' }" @click="switchStatus('resolved')">
          <div class="ac-sum-num ok">{{ summary.resolved }}</div>
          <div class="ac-sum-label">已处理</div>
        </div>
        <div class="ac-sum" :class="{ active: status === 'all' }" @click="switchStatus('all')">
          <div class="ac-sum-num">{{ summary.total }}</div>
          <div class="ac-sum-label">全部</div>
        </div>
      </div>

      <div class="ac-toolbar">
        <el-radio-group v-model="status" size="small" @change="load">
          <el-radio-button value="unresolved">未处理</el-radio-button>
          <el-radio-button value="unread">未读</el-radio-button>
          <el-radio-button value="read">已读</el-radio-button>
          <el-radio-button value="resolved">已处理</el-radio-button>
          <el-radio-button value="all">全部</el-radio-button>
        </el-radio-group>
      </div>

      <div class="ac-toolbar">
        <el-select v-model="source" placeholder="全部来源" clearable size="small" style="width: 120px" @change="load">
          <el-option v-for="s in sources" :key="s.value" :label="s.label" :value="s.value" />
        </el-select>
        <el-select v-model="level" placeholder="全部级别" clearable size="small" style="width: 110px" @change="load">
          <el-option label="错误" value="error" />
          <el-option label="警告" value="warning" />
        </el-select>
        <el-input v-model="keyword" placeholder="搜索来源或内容" clearable size="small" style="width: 200px" @keyup.enter="load" @clear="load" />
        <el-button size="small" icon="Refresh" @click="refreshAll">刷新</el-button>
        <span class="spacer" />
        <template v-if="isAdmin">
          <el-button size="small" :disabled="unreadVisible === 0" @click="markVisibleRead">全部标记已读</el-button>
          <el-button size="small" type="primary" :disabled="unresolvedVisible === 0" @click="resolveVisible">全部标记已处理</el-button>
        </template>
      </div>

      <div v-loading="loading" class="ac-table-wrap">
        <el-table :data="list" size="small" class="ac-table" empty-text="暂无告警" @row-click="openDetail" row-class-name="ac-row">
          <el-table-column label="级别" width="72">
            <template #default="{ row }">
              <el-tag size="small" :type="row.level === 'error' ? 'danger' : 'warning'">{{ row.level === 'error' ? '错误' : '警告' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="来源" prop="source" width="88" />
          <el-table-column label="内容" min-width="220">
            <template #default="{ row }">
              <div class="ac-msg-cell" :title="row.message">
                <span v-if="!row.read" class="unread-dot" />
                <span class="ac-msg-text">{{ row.message }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="时间" width="138">
            <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="状态" width="116">
            <template #default="{ row }">
              <div class="ac-state">
                <span class="chip" :class="row.read ? '' : 'brand'">{{ row.read ? '已读' : '未读' }}</span>
                <span class="chip" :class="row.resolved ? 'ok' : 'danger'">{{ row.resolved ? '已处理' : '未处理' }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="148" fixed="right">
            <template #default="{ row }">
              <div class="ac-actions">
                <el-button link type="primary" size="small" @click.stop="openDetail(row)">查看</el-button>
                <el-button v-if="isAdmin && !row.read" link type="primary" size="small" @click.stop="markRead(row)">已读</el-button>
                <el-button v-if="isAdmin && !row.resolved" link type="success" size="small" @click.stop="resolveOne(row)">已处理</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <el-dialog v-model="detailVisible" title="告警详情" width="620px" append-to-body>
      <template v-if="detail">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="级别">
            <el-tag size="small" :type="detail.level === 'error' ? 'danger' : 'warning'">{{ detail.level === 'error' ? '错误' : '警告' }}</el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="来源">{{ detail.source || '-' }}</el-descriptions-item>
          <el-descriptions-item label="状态" :span="2">
            <span class="chip" :class="detail.read ? '' : 'brand'">{{ detail.read ? '已读' : '未读' }}</span>
            <span class="chip" :class="detail.resolved ? 'ok' : 'danger'" style="margin-left: 6px">{{ detail.resolved ? '已处理' : '未处理' }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="发生时间">{{ fmtTime(detail.created_at) }}</el-descriptions-item>
          <el-descriptions-item label="已读时间">{{ fmtTime(detail.read_at) }}</el-descriptions-item>
          <el-descriptions-item label="处理时间">{{ fmtTime(detail.resolved_at) }}</el-descriptions-item>
          <el-descriptions-item label="处理人">{{ detail.resolved_by || '-' }}</el-descriptions-item>
        </el-descriptions>
        <div class="ac-detail-label">告警内容</div>
        <pre class="ac-detail-msg">{{ detail.message }}</pre>
      </template>
      <template #footer>
        <el-button @click="detailVisible = false">关闭</el-button>
        <template v-if="isAdmin && detail">
          <el-button v-if="!detail.read" :loading="busy" @click="markRead(detail)">标记已读</el-button>
          <el-button v-if="!detail.resolved" type="primary" :loading="busy" @click="resolveOne(detail)">标记已处理</el-button>
        </template>
      </template>
    </el-dialog>
  </el-drawer>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  focusId: { type: Number, default: 0 },
})
const emit = defineEmits(['update:modelValue', 'changed'])

const status = ref('unresolved')
const source = ref('')
const level = ref('')
const keyword = ref('')
const list = ref([])
const loading = ref(false)
const busy = ref(false)
const summary = ref({ total: 0, unresolved: 0, resolved: 0, unread: 0 })
const detailVisible = ref(false)
const detail = ref(null)
const drawerSize = ref('720px')

const sources = [
  { value: 'svnserve', label: 'svnserve' },
  { value: 'apache', label: 'Apache' },
  { value: 'subversion', label: 'Subversion' },
  { value: 'cert', label: '证书' },
  { value: 'backup', label: '备份' },
  { value: 'repo', label: '仓库' },
]

const unreadVisible = computed(() => list.value.filter((a) => !a.read).length)
const unresolvedVisible = computed(() => list.value.filter((a) => !a.resolved).length)

function switchStatus(v) {
  if (status.value === v) return
  status.value = v
  load()
}

async function loadSummary() {
  summary.value = await http.get('/alerts/summary')
}

async function load() {
  loading.value = true
  try {
    const params = {}
    if (status.value) params.status = status.value
    if (source.value) params.source = source.value
    if (level.value) params.level = level.value
    if (keyword.value.trim()) params.keyword = keyword.value.trim()
    list.value = await http.get('/alerts', { params })
  } finally {
    loading.value = false
  }
}

async function refreshAll() {
  await Promise.all([loadSummary(), load()])
}

async function onOpen() {
  drawerSize.value = typeof window !== 'undefined' && window.innerWidth < 900 ? '96%' : '760px'
  await refreshAll()
  if (props.focusId) {
    try {
      detail.value = await http.get(`/alerts/${props.focusId}`)
      detailVisible.value = true
    } catch {
      // The alert may have been deleted by retention, ignore and keep the list visible.
    }
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) onOpen()
  },
)

function openDetail(row) {
  detail.value = row
  detailVisible.value = true
}

function applyUpdated(updated) {
  if (!updated) return
  const idx = list.value.findIndex((a) => a.id === updated.id)
  if (idx >= 0) list.value[idx] = updated
  if (detailVisible.value && detail.value?.id === updated.id) detail.value = updated
  loadSummary()
  emit('changed')
}

async function markRead(alert) {
  if (!alert) return
  busy.value = true
  try {
    const updated = await http.post(`/alerts/${alert.id}/read`, {})
    applyUpdated(updated)
    ElMessage.success('已标记为已读')
    if (status.value === 'unread' || status.value === 'unresolved') await load()
  } catch (e) {
    ElMessage.error(e.message || '操作失败')
  } finally {
    busy.value = false
  }
}

async function resolveOne(alert) {
  if (!alert) return
  busy.value = true
  try {
    const updated = await http.post(`/alerts/${alert.id}/resolve`, {})
    applyUpdated(updated)
    ElMessage.success('已标记为已处理')
    if (status.value === 'unresolved' || status.value === 'unread') await load()
  } catch (e) {
    ElMessage.error(e.message || '操作失败')
  } finally {
    busy.value = false
  }
}

async function markVisibleRead() {
  const ids = list.value.filter((a) => !a.read).map((a) => a.id)
  if (!ids.length) return
  busy.value = true
  try {
    await http.post('/alerts/read', { ids })
    ElMessage.success(`已标记 ${ids.length} 条告警为已读`)
    await refreshAll()
    emit('changed')
  } catch (e) {
    ElMessage.error(e.message || '操作失败')
  } finally {
    busy.value = false
  }
}

async function resolveVisible() {
  const ids = list.value.filter((a) => !a.resolved).map((a) => a.id)
  if (!ids.length) return
  busy.value = true
  try {
    await http.post('/alerts/resolve', { ids })
    ElMessage.success(`已处理 ${ids.length} 条告警`)
    await refreshAll()
    emit('changed')
  } catch (e) {
    ElMessage.error(e.message || '操作失败')
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.alert-center {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.ac-summary {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 12px;
}
.ac-sum {
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 12px 14px;
  background: #fafcfe;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}
.ac-sum:hover {
  border-color: #b9dff5;
  background: #f4faff;
}
.ac-sum.active {
  border-color: var(--brand);
  background: #f0f9ff;
}
.ac-sum-num {
  font-size: 22px;
  font-weight: 700;
  color: var(--text);
}
.ac-sum-num.danger {
  color: #e5484d;
}
.ac-sum-num.brand {
  color: var(--brand);
}
.ac-sum-num.ok {
  color: #18a35c;
}
.ac-sum-label {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-2);
}
.ac-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.ac-toolbar .spacer {
  flex: 1;
}
.ac-table-wrap {
  min-height: 180px;
}
.ac-table :deep(.ac-row) {
  cursor: pointer;
}
.ac-table :deep(.ac-row:hover td) {
  background: #f4faff;
}
.ac-msg-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.ac-msg-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.unread-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #e5484d;
  flex-shrink: 0;
}
.ac-state {
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
}
.ac-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex-wrap: wrap;
}
.ac-state .chip {
  padding: 1px 5px;
  font-size: 11px;
}
.ac-detail-label {
  margin: 16px 0 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text);
}
.ac-detail-msg {
  margin: 0;
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: #f7f9fb;
  color: var(--text);
  font-family: Consolas, 'JetBrains Mono', Menlo, monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
