<template>
  <div v-loading="loading">
    <div class="notice">
      根目录权限适用于整个仓库；子目录可单独覆盖。未授权账户和匿名访问默认被拒绝。svn:// 与 http(s) 使用同一套规则。
      账户与用户组在「SVN 账户」页面统一管理。
      <router-link to="/accounts">管理账户与用户组 →</router-link>
    </div>

    <!-- root rules -->
    <div class="panel">
      <div class="panel-title">仓库根目录权限</div>
      <div class="panel-sub">按需添加账户或用户组并设置根目录权限。</div>
      <div v-if="isAdmin" class="add-row">
        <el-select v-model="rootPick" placeholder="选择账户或用户组" filterable size="small" style="width: 220px">
          <el-option-group v-for="g in subjectGroups" :key="g.label" :label="g.label">
            <el-option v-for="o in g.options" :key="o.key" :value="o.key" :label="o.label" :disabled="rootRows.some((r) => r.key === o.key)" />
          </el-option-group>
        </el-select>
        <el-button size="small" icon="Plus" :disabled="!rootPick" @click="addRoot">添加</el-button>
      </div>
      <div v-for="(r, i) in rootRows" :key="r.key" class="rule">
        <span class="who">{{ subjectText(r) }}</span>
        <span class="spacer" />
        <el-select v-model="r.access" size="small" style="width: 130px" :disabled="!isAdmin">
          <el-option v-for="a in accessOpts" :key="a.value" v-bind="a" />
        </el-select>
        <el-button v-if="isAdmin" link type="danger" size="small" @click="rootRows.splice(i, 1)">移除</el-button>
      </div>
      <div v-if="!rootRows.length" class="empty-box" style="margin-top: 12px">还没有根目录授权，任何账户都无法访问该仓库。</div>
      <div v-if="isAdmin" class="panel-foot">
        <span>更改后请保存，才会影响实际访问权限。</span>
        <el-button type="primary" :loading="saving === 'root'" @click="saveRoot">保存根目录权限</el-button>
      </div>
    </div>

    <!-- sub-directory rules -->
    <div class="panel">
      <div class="panel-title">子目录授权</div>
      <div class="panel-sub">指定以 / 开头的仓库目录，以及账户或用户组的权限；仅应用于当前仓库。</div>
      <el-button v-if="isAdmin" size="small" icon="Plus" @click="addSub">添加目录</el-button>
      <div v-for="(r, i) in subRows" :key="i" class="rule">
        <el-input v-model="r.path" size="small" placeholder="/trunk/docs" style="width: 240px" :disabled="!isAdmin || !!r.id" />
        <el-select v-model="r.key" size="small" filterable placeholder="账户或用户组" style="width: 200px" :disabled="!isAdmin || !!r.id">
          <el-option-group v-for="g in subjectGroups" :key="g.label" :label="g.label">
            <el-option v-for="o in g.options" :key="o.key" :value="o.key" :label="o.label" />
          </el-option-group>
        </el-select>
        <span class="spacer" />
        <el-select v-model="r.access" size="small" style="width: 130px" :disabled="!isAdmin">
          <el-option v-for="a in accessOpts" :key="a.value" v-bind="a" />
        </el-select>
        <el-button v-if="isAdmin" link type="danger" size="small" @click="subRows.splice(i, 1)">移除</el-button>
      </div>
      <div v-if="!subRows.length" class="empty-box" style="margin-top: 12px">还没有子目录授权。未单独设置的目录继承上级权限。</div>
      <div v-if="isAdmin" class="panel-foot">
        <span>更改后请保存，才会影响实际访问权限。</span>
        <el-button type="primary" :loading="saving === 'sub'" @click="saveSub">保存目录授权</el-button>
      </div>
    </div>

    <!-- effective -->
    <div class="panel">
      <div class="panel-title">目前生效的权限</div>
      <div class="panel-sub">仅展示当前已保存配置中拥有读或读写权限的账户。</div>
      <el-table :data="effective" size="small">
        <el-table-column label="SVN 账户" width="180"><template #default="{ row }"><b>{{ row.username }}</b></template></el-table-column>
        <el-table-column label="所属用户组" min-width="160"><template #default="{ row }">{{ row.groups.join('、') || '—' }}</template></el-table-column>
        <el-table-column label="根目录权限" min-width="200">
          <template #default="{ row }">
            <span class="chip" :class="row.access === 'rw' ? 'brand' : row.access === 'r' ? 'ok' : ''">{{ accessLabel[row.access] }}（{{ row.via }}）</span>
          </template>
        </el-table-column>
        <el-table-column label="子目录覆盖规则" align="right" min-width="160">
          <template #default="{ row }">{{ row.subs || '继承根目录' }}</template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import http from '../../api'
import { isAdmin } from '../../store'

const props = defineProps({ repo: Object })
const loading = ref(false)
const saving = ref('')
const perms = ref([])
const accounts = ref([])
const groups = ref([])
const rootRows = ref([])
const subRows = ref([])
const rootPick = ref('')

const accessOpts = [
  { value: 'rw', label: '读写' },
  { value: 'r', label: '只读' },
  { value: 'none', label: '禁止访问' },
]
const accessLabel = { rw: '读写', r: '只读', none: '无权限' }
const rank = { none: 0, r: 1, rw: 2 }

const keyOf = (p) => (p.subject_type === 'all' ? 'all:0' : `${p.subject_type}:${p.subject_id}`)
const subjectGroups = computed(() => [
  { label: '全部', options: [{ key: 'all:0', label: '所有账户 (*)' }] },
  { label: '用户组', options: groups.value.map((g) => ({ key: `group:${g.id}`, label: `用户组 @${g.name}` })) },
  { label: '账户', options: accounts.value.map((a) => ({ key: `user:${a.id}`, label: `账户 ${a.username}` })) },
])
function subjectText(r) {
  for (const g of subjectGroups.value) {
    const o = g.options.find((x) => x.key === r.key)
    if (o) return o.label
  }
  return r.key
}
const toInput = (path, r) => {
  const [type, id] = r.key.split(':')
  return { path, subject_type: type, subject_id: Number(id), access: r.access }
}

async function load() {
  loading.value = true
  try {
    ;[perms.value, accounts.value, groups.value] = await Promise.all([
      http.get(`/repos/${props.repo.id}/permissions`),
      http.get('/accounts'),
      http.get('/groups'),
    ])
    rootRows.value = perms.value.filter((p) => p.path === '/').map((p) => ({ id: p.id, key: keyOf(p), access: p.access }))
    subRows.value = perms.value.filter((p) => p.path !== '/').map((p) => ({ id: p.id, path: p.path, key: keyOf(p), access: p.access }))
  } finally {
    loading.value = false
  }
}

function addRoot() {
  rootRows.value.push({ id: 0, key: rootPick.value, access: 'rw' })
  rootPick.value = ''
}
function addSub() {
  subRows.value.push({ id: 0, path: '/', key: '', access: 'r' })
}

// Sync one scope: upsert all current rows, delete saved rules that were removed.
async function sync(scope, rows, inScope) {
  saving.value = scope
  try {
    const keep = new Set()
    for (const r of rows) {
      await http.post(`/repos/${props.repo.id}/permissions`, toInput(r.path ?? '/', r))
      keep.add(`${r.path ?? '/'}|${r.key}`)
    }
    for (const p of perms.value.filter(inScope)) {
      if (!keep.has(`${p.path}|${keyOf(p)}`)) await http.delete(`/repos/${props.repo.id}/permissions/${p.id}`)
    }
    ElMessage.success('已保存，权限文件已同步')
  } finally {
    saving.value = ''
    load()
  }
}
function saveRoot() {
  sync('root', rootRows.value, (p) => p.path === '/')
}
function saveSub() {
  const bad = subRows.value.find((r) => !r.key || !r.path.startsWith('/') || r.path === '/')
  if (bad) return ElMessage.warning('请为每条子目录规则选择授权对象，并填写以 / 开头的子目录路径')
  sync('sub', subRows.value, (p) => p.path !== '/')
}

// Effective root access per account. Subversion grants the union of all matching entries on a path,
// so the most permissive applicable rule wins.
const effective = computed(() => {
  const saved = perms.value
  const out = []
  for (const a of accounts.value) {
    const gids = (a.groups || []).map((g) => g.id)
    const applies = (p) => p.subject_type === 'all' || (p.subject_type === 'group' && gids.includes(p.subject_id)) || (p.subject_type === 'user' && p.subject_id === a.id)
    let access = 'none'
    let via = ''
    for (const p of saved.filter((x) => x.path === '/' && applies(x))) {
      if (rank[p.access] > rank[access]) {
        access = p.access
        via = p.subject_type === 'user' ? '直接授权' : p.subject_type === 'all' ? '所有账户' : `用户组 ${p.subject_name}`
      }
    }
    if (access === 'none') continue
    const subs = saved.filter((p) => p.path !== '/' && applies(p)).map((p) => `${p.path} ${accessLabel[p.access]}`)
    out.push({ username: a.username, groups: (a.groups || []).map((g) => g.name), access, via, subs: subs.join('；') })
  }
  return out
})

onMounted(load)
</script>

<style scoped>
.add-row {
  display: flex;
  gap: 8px;
  margin-bottom: 4px;
}
.rule {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 0;
  border-bottom: 1px solid var(--line);
}
.rule:first-of-type {
  margin-top: 12px;
  border-top: 1px solid var(--line);
}
.who {
  font-weight: 600;
  font-size: 13px;
}
.spacer {
  flex: 1;
}
</style>
