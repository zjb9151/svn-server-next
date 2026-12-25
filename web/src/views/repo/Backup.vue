<template>
  <div>
    <el-card shadow="never" class="page-card" header="备份设置">
      <el-form :model="task" inline>
        <el-form-item label="备份路径">
          <el-select v-model="task.storage_id" style="width: 180px" :disabled="!isAdmin" placeholder="选择备份路径">
            <el-option v-for="s in storages" :key="s.id" :value="s.id" :label="storageLabel(s)" />
          </el-select>
        </el-form-item>
        <el-form-item label="备份方式">
          <el-select v-model="task.mode" style="width: 140px" :disabled="!isAdmin">
            <el-option label="全量备份" value="full" />
            <el-option label="增量备份" value="incremental" />
          </el-select>
        </el-form-item>
        <el-form-item label="保留份数">
          <el-input-number v-if="task.mode !== 'incremental'" v-model="task.keep" :min="1" :max="1000" :disabled="!isAdmin" />
          <el-input v-else model-value="" disabled style="width: 120px" />
        </el-form-item>
        <div class="form-break"></div>
        <el-form-item label="定时备份"><el-switch v-model="task.enabled" :disabled="!isAdmin" /></el-form-item>
        <el-form-item v-if="task.enabled" label="Cron">
          <el-input :model-value="task.cron" style="width: 200px" readonly :disabled="!isAdmin" placeholder="点击设置" @click="openCron" />
        </el-form-item>
      </el-form>
      <div v-if="isAdmin" class="settings-actions">
        <el-button type="primary" :loading="savingSettings" @click="saveSettings">保存设置</el-button>
      </div>
      <el-alert v-if="storageMissing" type="error" :closable="false" show-icon style="margin-bottom: 12px" title="当前备份路径已被删除，备份已停止。请重新选择备份路径后再进行手动或定时备份。" />
      <div class="muted">
        手动备份和定时备份都使用这里的路径、备份方式和保留份数。备份路径默认填充系统默认路径，路径列表在「仓库备份」页维护。
        增量备份不使用保留份数，历史备份会全部保留以便按链恢复。
        <template v-if="task.enabled">
          点击 Cron 输入框可打开可视化设置，并预览最近 5 次执行时间。
          增量定时备份会在缺少基础全量备份时自动先做一次全量备份；没有新提交时跳过。
        </template>
        <span v-if="task.enabled && nextRun">下次执行：{{ fmtTime(nextRun) }}</span>
        <span v-if="task.last_run_at"><template v-if="task.enabled && nextRun">；</template>上次执行：{{ fmtTime(task.last_run_at) }}</span>
      </div>
    </el-card>
    <div class="toolbar">
      <el-button icon="Refresh" @click="loadRecords">刷新</el-button>
      <span class="spacer" />
      <el-button v-if="isAdmin" :loading="running === 'incremental'" @click="runNow('incremental')">立即增量备份</el-button>
      <el-button v-if="isAdmin" type="primary" :loading="running === 'full'" @click="runNow('full')">立即全量备份</el-button>
    </div>
    <div class="muted" style="margin-bottom: 8px">成功的备份可下载，或恢复到当前仓库。增量备份恢复时会自动装载对应的全量备份链。恢复会覆盖仓库当前内容。</div>
    <BackupTable :records="records" :show-repo="false" @changed="loadRecords" />

    <el-dialog v-model="switchDlg" :title="switchCopy.title" width="560px" :close-on-click-modal="false" @closed="onSwitchClosed">
      <p class="switch-hint">{{ switchCopy.hint }}</p>
      <div class="switch-actions">
        <el-button type="danger" plain :loading="savingSettings" @click="confirmSwitch('delete')">{{ switchCopy.deleteLabel }}</el-button>
        <el-button type="primary" :loading="savingSettings" @click="confirmSwitch('keep')">{{ switchCopy.keepLabel }}</el-button>
      </div>
      <template #footer>
        <el-button :disabled="savingSettings" @click="cancelSwitch">取消</el-button>
      </template>
    </el-dialog>
    <CronEditor v-model="cronDlg" :cron="task.cron" @confirm="onCronConfirm" />
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import http, { fmtTime } from '../../api'
import { isAdmin } from '../../store'
import BackupTable from '../../components/BackupTable.vue'
import CronEditor from '../../components/CronEditor.vue'

const props = defineProps({ repo: Object })
const task = ref({ cron: '0 2 * * *', enabled: false, keep: 7, mode: 'full', storage_id: null })
const storages = ref([])
const defaultStorageId = ref(null)
const storageMissing = ref(false)
const savedMode = ref('full')
const nextRun = ref(null)
const records = ref([])
const running = ref('')
const savingSettings = ref(false)
const switchDlg = ref(false)
const switchConfirmed = ref(false)
const cronDlg = ref(false)

const switchCopy = computed(() => {
  if (task.value.mode === 'full') {
    return {
      title: '切换为全量备份',
      hint: '当前备份方式将改为全量备份。请选择如何处理已有的历史增量备份。',
      deleteLabel: '删除历史增量备份并重新开始全量备份',
      keepLabel: '保留历史增量备份并重新开始全量备份',
    }
  }
  return {
    title: '切换为增量备份',
    hint: '当前备份方式将改为增量备份。请选择如何处理已有的历史全量备份。删除历史全量备份后，仍保留的增量备份将无法恢复。',
    deleteLabel: '删除历史全量备份并重新开始增量备份',
    keepLabel: '保留历史全量备份并重新开始增量备份',
  }
})

function storageLabel(s) {
  return s.is_default ? `${s.name}（默认）` : s.name
}
async function loadTask() {
  const d = await http.get(`/repos/${props.repo.id}/backup-task`)
  storages.value = d.storages || []
  defaultStorageId.value = d.default_storage_id
  storageMissing.value = !!d.storage_missing
  task.value = { mode: 'full', ...d.task }
  if (!task.value.mode) task.value.mode = 'full'
  if (!task.value.storage_id) task.value.storage_id = d.default_storage_id
  if (!task.value.cron) task.value.cron = '0 2 * * *'
  savedMode.value = task.value.mode
  nextRun.value = d.next_run
}
async function loadRecords() {
  const d = await http.get('/backups', { params: { repo_id: props.repo.id, size: 100 } })
  records.value = d.list
}
async function persistSettings(historyAction) {
  savingSettings.value = true
  try {
    await http.put(`/repos/${props.repo.id}/backup-settings`, {
      storage_id: task.value.storage_id,
      mode: task.value.mode,
      keep: task.value.mode === 'incremental' ? 0 : task.value.keep,
      enabled: !!task.value.enabled,
      cron: task.value.cron,
      history_action: historyAction,
    })
    ElMessage.success('备份设置已保存')
    switchConfirmed.value = true
    switchDlg.value = false
    await loadTask()
    await loadRecords()
  } finally {
    savingSettings.value = false
  }
}
function openCron() {
  if (!isAdmin.value) return
  cronDlg.value = true
}
function onCronConfirm(expr) {
  task.value.cron = expr
}
async function saveSettings() {
  if (!task.value.storage_id) {
    ElMessage.error('请选择备份路径')
    return
  }
  if (task.value.enabled && (storageMissing.value || !task.value.storage_id)) {
    ElMessage.error('请先选择有效的备份路径后再启用定时备份')
    return
  }
  if (task.value.enabled && !task.value.cron) {
    ElMessage.error('请设置 Cron')
    return
  }
  if ((task.value.mode || 'full') !== savedMode.value) {
    switchConfirmed.value = false
    switchDlg.value = true
    return
  }
  await persistSettings()
}
async function confirmSwitch(historyAction) {
  await persistSettings(historyAction)
}
function cancelSwitch() {
  switchDlg.value = false
}
function onSwitchClosed() {
  if (!switchConfirmed.value) task.value.mode = savedMode.value
}
async function runNow(kind) {
  if (storageMissing.value || !task.value.storage_id) {
    ElMessage.error('请先选择有效的备份路径')
    return
  }
  running.value = kind
  try {
    await http.post(`/repos/${props.repo.id}/backups`, { kind })
    ElMessage.success(kind === 'incremental' ? '增量备份完成' : '全量备份完成')
  } finally {
    running.value = ''
    loadRecords()
  }
}
onMounted(() => {
  loadTask()
  loadRecords()
})
</script>

<style scoped>
.form-break {
  width: 100%;
  height: 0;
}
.settings-actions {
  margin: 4px 0 12px;
}
.switch-hint {
  margin: 0 0 16px;
  line-height: 1.6;
  color: var(--text);
}
.switch-actions {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.switch-actions .el-button {
  margin-left: 0;
  width: 100%;
}
</style>
