<template>
  <div v-loading="loading">
    <div class="toolbar">
      <el-radio-group v-model="days" @change="load">
        <el-radio-button :value="90">近 3 个月</el-radio-button>
        <el-radio-button :value="180">近半年</el-radio-button>
        <el-radio-button :value="365">近一年</el-radio-button>
      </el-radio-group>
      <span class="muted" v-if="data">共 {{ data.total }} 次提交</span>
    </div>
    <div ref="heat" style="height: 200px"></div>
    <el-row :gutter="16">
      <el-col :span="8"><div ref="authorsEl" style="height: 300px"></div></el-col>
      <el-col :span="8"><div ref="hoursEl" style="height: 300px"></div></el-col>
      <el-col :span="8"><div ref="weekEl" style="height: 300px"></div></el-col>
    </el-row>
  </div>
</template>

<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import * as echarts from 'echarts'
import http from '../../api'

const props = defineProps({ repo: Object })
const days = ref(365)
const data = ref(null)
const loading = ref(false)
const heat = ref()
const authorsEl = ref()
const hoursEl = ref()
const weekEl = ref()
let charts = []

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
    data.value = await http.get(`/repos/${props.repo.id}/heatmap`, { params: { days: days.value } })
  } finally {
    loading.value = false
  }
  await nextTick()
  render()
}

function render() {
  const d = data.value
  const vals = Object.entries(d.days)
  const max = Math.max(1, ...vals.map((v) => v[1]))
  chart(heat.value).setOption(
    {
      tooltip: { formatter: (p) => `${p.value[0]}：${p.value[1]} 次提交` },
      visualMap: { min: 0, max, show: false, inRange: { color: ['#ebedf0', '#9be9a8', '#40c463', '#30a14e', '#216e39'] } },
      calendar: { range: [d.from, d.to], cellSize: ['auto', 14], top: 30, left: 40, right: 20, dayLabel: { nameMap: 'ZH' }, monthLabel: { nameMap: 'ZH' }, yearLabel: { show: false }, itemStyle: { borderColor: '#fff', borderWidth: 2 }, splitLine: { show: false } },
      series: [{ type: 'heatmap', coordinateSystem: 'calendar', data: vals }],
    },
    true,
  )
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
      series: [{ type: 'bar', data: d.hours, itemStyle: { color: '#409eff' } }],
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
      series: [{ type: 'bar', data: d.weekdays, itemStyle: { color: '#67c23a' } }],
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
