<template>
  <el-dialog v-model="visible" title="Cron 表达式设置" width="920px" :close-on-click-modal="false" @open="onOpen">
    <el-tabs v-model="tab">
      <el-tab-pane v-for="f in fields" :key="f.key" :label="f.label" :name="f.key">
        <el-radio-group v-model="state[f.key].mode" class="cron-modes">
          <el-radio value="every">{{ f.every }}</el-radio>
          <el-radio value="interval">
            每隔
            <el-input-number v-model="state[f.key].interval" :min="1" :max="f.max - f.min + 1" size="small" controls-position="right" @click.stop />
            {{ f.unit }}执行，从
            <el-input-number v-model="state[f.key].start" :min="f.min" :max="f.max" size="small" controls-position="right" @click.stop />
            {{ f.unit }}开始
          </el-radio>
          <el-radio value="specific">具体{{ f.unit }}（可多选）</el-radio>
          <div v-if="state[f.key].mode === 'specific'" class="cron-grid">
            <el-checkbox-group v-model="state[f.key].selected">
              <el-checkbox v-for="n in f.values" :key="n" :value="n">{{ f.format ? f.format(n) : n + f.unit }}</el-checkbox>
            </el-checkbox-group>
          </div>
          <el-radio v-if="f.key === 'dom'" value="last">在这个月的最后一天执行</el-radio>
          <el-radio v-if="f.key === 'dom'" value="lastWeekday">在这个月的最后一个工作日执行</el-radio>
          <el-radio v-if="f.key === 'dom' || f.key === 'dow'" value="unspecified">不指定</el-radio>
        </el-radio-group>
      </el-tab-pane>
    </el-tabs>
    <div class="cron-preview">
      <div><span class="cron-preview-label">Cron 预览：</span><code>{{ expression }}</code></div>
      <div class="cron-preview-label" style="margin-top: 8px">最近 5 次执行时间：</div>
      <div v-if="previewError" class="cron-error">{{ previewError }}</div>
      <div v-else class="cron-times">
        <span v-for="(t, i) in previewTimes" :key="t">{{ i + 1 }}. {{ fmtTime(t) }}</span>
      </div>
    </div>
    <template #footer>
      <el-button @click="visible = false">关闭</el-button>
      <el-button type="primary" @click="confirm">确定</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import http, { fmtTime } from '../api'

const visible = defineModel({ type: Boolean, default: false })
const props = defineProps({ cron: { type: String, default: '0 2 * * *' } })
const emit = defineEmits(['confirm'])

const tab = ref('min')
const previewTimes = ref([])
const previewError = ref('')
let previewSeq = 0

const weekNames = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
const monthNames = ['1月', '2月', '3月', '4月', '5月', '6月', '7月', '8月', '9月', '10月', '11月', '12月']
const yearStart = new Date().getFullYear()

const fields = [
  { key: 'sec', label: '秒', every: '每一秒执行', unit: '秒', min: 0, max: 59, values: range(0, 59) },
  { key: 'min', label: '分', every: '每一分执行', unit: '分', min: 0, max: 59, values: range(0, 59) },
  { key: 'hour', label: '时', every: '每一时执行', unit: '时', min: 0, max: 23, values: range(0, 23) },
  { key: 'dom', label: '天', every: '每一天执行', unit: '天', min: 1, max: 31, values: range(1, 31), format: (n) => n + '日' },
  { key: 'month', label: '月', every: '每一月执行', unit: '月', min: 1, max: 12, values: range(1, 12), format: (n) => monthNames[n - 1] },
  { key: 'dow', label: '周', every: '每一周执行', unit: '周', min: 0, max: 6, values: range(0, 6), format: (n) => weekNames[n] },
  { key: 'year', label: '年', every: '每一年执行', unit: '年', min: yearStart, max: yearStart + 20, values: range(yearStart, yearStart + 20) },
]

const state = reactive(emptyState())

function range(a, b) {
  const out = []
  for (let i = a; i <= b; i++) out.push(i)
  return out
}
function emptyField(min) {
  return { mode: 'every', interval: 1, start: min, selected: [] }
}
function emptyState() {
  return {
    sec: { ...emptyField(0), mode: 'specific', selected: [0] },
    min: { ...emptyField(0), mode: 'specific', selected: [0] },
    hour: { ...emptyField(0), mode: 'specific', selected: [2] },
    dom: emptyField(1),
    month: emptyField(1),
    dow: emptyField(0),
    year: emptyField(yearStart),
  }
}
function assignState(next) {
  for (const f of fields) Object.assign(state[f.key], emptyField(f.min), next[f.key] || {})
}

function parseField(raw, min, max) {
  const v = String(raw || '*').trim()
  if (v === '*') return { mode: 'every', interval: 1, start: min, selected: [] }
  if (v === '?') return { mode: 'unspecified', interval: 1, start: min, selected: [] }
  if (v.toUpperCase() === 'L') return { mode: 'last', interval: 1, start: min, selected: [] }
  if (v.toUpperCase() === 'LW') return { mode: 'lastWeekday', interval: 1, start: min, selected: [] }
  if (v.includes('/')) {
    const [left, step] = v.split('/')
    const start = left === '*' ? min : Number(left.split('-')[0])
    return { mode: 'interval', interval: Number(step) || 1, start: Number.isFinite(start) ? start : min, selected: [] }
  }
  const selected = []
  for (const part of v.split(',')) {
    if (part.includes('-')) {
      const [a, b] = part.split('-').map(Number)
      for (let i = a; i <= b; i++) selected.push(i)
    } else if (part !== '') {
      selected.push(Number(part))
    }
  }
  return { mode: 'specific', interval: 1, start: min, selected: selected.filter((n) => n >= min && n <= max) }
}

function toSeven(spec) {
  const parts = String(spec || '').trim().split(/\s+/).filter(Boolean)
  if (parts.length === 5) return ['0', ...parts, '*']
  if (parts.length === 6) return [...parts, '*']
  if (parts.length === 7) return parts
  return ['0', '0', '2', '*', '*', '*', '*']
}

function buildField(f, st) {
  if (st.mode === 'every') return '*'
  if (st.mode === 'unspecified') return '?'
  if (st.mode === 'last') return 'L'
  if (st.mode === 'lastWeekday') return 'LW'
  if (st.mode === 'interval') return `${st.start}/${st.interval || 1}`
  const vals = [...new Set(st.selected)].sort((a, b) => a - b)
  return vals.length ? vals.join(',') : String(f.min)
}

const expression = computed(() => fields.map((f) => buildField(f, state[f.key])).join(' '))

function onOpen() {
  const parts = toSeven(props.cron)
  assignState({
    sec: parseField(parts[0], 0, 59),
    min: parseField(parts[1], 0, 59),
    hour: parseField(parts[2], 0, 23),
    dom: parseField(parts[3], 1, 31),
    month: parseField(parts[4], 1, 12),
    dow: parseField(parts[5], 0, 6),
    year: parseField(parts[6], yearStart, yearStart + 20),
  })
  tab.value = 'min'
  refreshPreview()
}

async function refreshPreview() {
  const seq = ++previewSeq
  try {
    const d = await http.get('/cron/preview', { params: { spec: expression.value }, silent: true })
    if (seq !== previewSeq) return
    previewTimes.value = d.times || []
    previewError.value = previewTimes.value.length ? '' : '没有可预览的执行时间'
  } catch (e) {
    if (seq !== previewSeq) return
    previewTimes.value = []
    previewError.value = e.message || 'Cron 表达式无效'
  }
}

function confirm() {
  emit('confirm', expression.value)
  visible.value = false
}

watch(expression, () => {
  if (visible.value) refreshPreview()
})
</script>

<style scoped>
.cron-modes {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
  padding: 4px 4px 8px;
}
.cron-modes :deep(.el-input-number) {
  width: 92px;
  margin: 0 6px;
}
.cron-grid {
  width: 100%;
  background: #f7f8fa;
  border-radius: 8px;
  padding: 10px 12px;
}
.cron-grid :deep(.el-checkbox) {
  width: 96px;
  margin-right: 4px;
}
.cron-grid :deep(.el-checkbox__label) {
  padding-left: 6px;
}
.cron-preview {
  margin-top: 8px;
  padding-top: 12px;
  border-top: 1px solid var(--line);
}
.cron-preview-label {
  color: #e35d6a;
  font-weight: 600;
}
.cron-preview code {
  color: #e35d6a;
}
.cron-times {
  display: flex;
  flex-wrap: nowrap;
  gap: 8px 18px;
  margin-top: 6px;
  color: var(--text);
  line-height: 1.8;
  white-space: nowrap;
}
.cron-error {
  margin-top: 6px;
  color: var(--el-color-danger);
}
</style>
