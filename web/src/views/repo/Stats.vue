<template>
  <div>
    <div class="panel" v-loading="loading">
      <div class="head">
        <div>
          <div class="panel-title">提交热力图</div>
          <div class="panel-sub">{{ rangeSub }}</div>
        </div>
        <span class="spacer" />
        <span class="lbl">时间范围</span>
        <el-select v-model="days" size="small" style="width: 120px" @change="load">
          <el-option :value="90" label="近 3 个月" />
          <el-option :value="180" label="近半年" />
          <el-option :value="365" label="近一年" />
          <el-option :value="1095" label="近三年" />
          <el-option :value="0" label="全部" />
        </el-select>
        <span class="lbl">提交人</span>
        <el-select v-model="author" size="small" style="width: 140px" @change="load">
          <el-option value="" label="全部提交人" />
          <el-option v-for="a in authorList" :key="a" :value="a" :label="a" />
        </el-select>
      </div>
      <template v-if="data">
        <div class="summary">
          {{ data.from }} 至 {{ data.to }} · 共 {{ data.total }} 次提交<span v-if="!data.total"> · 此期间暂无提交</span>
        </div>
        <div class="heat-wrap">
          <div class="heat">
            <div v-for="(w, i) in weeks" :key="i" class="col">
              <span v-for="c in w" :key="c.date" class="cell" :class="[`l${c.level}`, { out: c.out }]" :title="`${c.date}：${c.n} 次提交`" />
            </div>
          </div>
        </div>
        <div class="legend">
          较少 <span class="cell l0" /><span class="cell l1" /><span class="cell l2" /><span class="cell l3" /><span class="cell l4" /> 较多
        </div>
      </template>
    </div>

    <div v-if="data && data.total" class="charts">
      <div class="panel"><div ref="authorsEl" class="chart" /></div>
      <div class="panel"><div ref="hoursEl" class="chart" /></div>
      <div class="panel"><div ref="weekEl" class="chart" /></div>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import * as echarts from 'echarts'
import http from '../../api'

const props = defineProps({ repo: Object })
const days = ref(365)
const author = ref('')
const data = ref(null)
const loading = ref(false)
const authorsEl = ref()
const hoursEl = ref()
const weekEl = ref()
let charts = []

const authorList = computed(() => Object.keys(data.value?.authors || {}).sort())
const rangeSub = computed(() => (days.value ? `最近 ${days.value} 天的提交次数，按本地日期统计。` : '全部历史提交次数，按本地日期统计。'))

const pad = (v) => String(v).padStart(2, '0')
const key = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`

// Columns of 7 days (Sunday first), aligned so the first column starts on a Sunday.
const weeks = computed(() => {
  const d = data.value
  if (!d) return []
  const counts = d.days || {}
  const max = Math.max(0, ...Object.values(counts))
  const level = (n) => (!n ? 0 : Math.min(4, Math.ceil((n / max) * 4)))
  const from = new Date(d.from + 'T00:00:00')
  const to = new Date(d.to + 'T00:00:00')
  const cur = new Date(from)
  cur.setDate(cur.getDate() - cur.getDay())
  const out = []
  while (cur <= to) {
    const w = []
    for (let i = 0; i < 7; i++) {
      const k = key(cur)
      const n = counts[k] || 0
      w.push({ date: k, n, level: level(n), out: cur < from || cur > to })
      cur.setDate(cur.getDate() + 1)
    }
    out.push(w)
  }
  return out
})

function chart(el) {
  let c = echarts.getInstanceByDom(el)
  if (!c) {
    c = echarts.init(el)
    charts.push(c)
  }
  return c
}

async function load() {
  loading.value = true
  try {
    data.value = await http.get(`/repos/${props.repo.id}/heatmap`, { params: { days: days.value, author: author.value || undefined } })
  } finally {
    loading.value = false
  }
  await nextTick()
  render()
}

function render() {
  const d = data.value
  if (!d?.total || !authorsEl.value) {
    charts.forEach((c) => c.dispose())
    charts = []
    return
  }
  const authors = Object.entries(d.authors).sort((a, b) => b[1] - a[1]).slice(0, 10)
  chart(authorsEl.value).setOption(
    {
      title: { text: '提交人 Top 10', textStyle: { fontSize: 14 } },
      tooltip: {},
      series: [{ type: 'pie', radius: ['35%', '65%'], top: 20, data: authors.map(([name, value]) => ({ name, value })) }],
    },
    true,
  )
  chart(hoursEl.value).setOption(
    {
      title: { text: '按小时分布', textStyle: { fontSize: 14 } },
      tooltip: {},
      grid: { left: 40, right: 10, bottom: 30 },
      xAxis: { type: 'category', data: [...Array(24).keys()].map((h) => h + '时') },
      yAxis: { type: 'value', minInterval: 1 },
      series: [{ type: 'bar', data: d.hours, itemStyle: { color: '#0a8fd8', borderRadius: [4, 4, 0, 0] } }],
    },
    true,
  )
  chart(weekEl.value).setOption(
    {
      title: { text: '按星期分布', textStyle: { fontSize: 14 } },
      tooltip: {},
      grid: { left: 40, right: 10, bottom: 30 },
      xAxis: { type: 'category', data: ['周日', '周一', '周二', '周三', '周四', '周五', '周六'] },
      yAxis: { type: 'value', minInterval: 1 },
      series: [{ type: 'bar', data: d.weekdays, itemStyle: { color: '#18a35c', borderRadius: [4, 4, 0, 0] } }],
    },
    true,
  )
}
const onResize = () => charts.forEach((c) => c.resize())
onMounted(() => {
  load()
  window.addEventListener('resize', onResize)
})
onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  charts.forEach((c) => c.dispose())
  charts = []
})
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.spacer {
  flex: 1;
}
.lbl {
  font-size: 12px;
  color: var(--text-2);
  margin-left: 8px;
}
.summary {
  font-size: 12px;
  font-weight: 600;
  margin: 10px 0 12px;
}
.heat-wrap {
  overflow-x: auto;
  padding-bottom: 4px;
}
.heat {
  display: flex;
  gap: 3px;
}
.col {
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.cell {
  width: 12px;
  height: 12px;
  border-radius: 3px;
  display: inline-block;
  background: #e8eef4;
}
.cell.out {
  visibility: hidden;
}
.cell.l1 { background: #c6e6f8; }
.cell.l2 { background: #7cc6ee; }
.cell.l3 { background: #2a9fe0; }
.cell.l4 { background: #0b6fb8; }
.legend {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  color: var(--text-2);
  margin-top: 12px;
}
.charts {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
}
.chart {
  height: 280px;
}
</style>
