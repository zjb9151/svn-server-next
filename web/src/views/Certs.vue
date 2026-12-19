<template>
  <div>
    <div class="page-head">
      <div>
        <div class="eyebrow">系统管理</div>
        <h1>证书管理</h1>
        <div class="sub">SSL/TLS 证书申请、上传与 HTTPS 绑定管理</div>
      </div>
    </div>

    <!-- Main Tabs -->
    <div class="panel tabs-panel">
      <el-tabs v-model="activeTab" class="cert-tabs" @tab-change="onTabChange">
        <el-tab-pane label="证书列表" name="list">
          <div class="toolbar">
            <el-button type="primary" icon="Plus" @click="openApply" v-if="isAdmin">申请证书</el-button>
            <el-button icon="Upload" @click="openUpload()" v-if="isAdmin">上传证书</el-button>
            <span class="spacer" />
            <el-input v-model="search" placeholder="搜索域名" style="width:200px" clearable>
              <template #prefix><el-icon><Search /></el-icon></template>
            </el-input>
            <el-button icon="Refresh" circle @click="load" />
          </div>

          <el-table :data="filteredList" style="width:100%">
            <el-table-column type="selection" width="40" />
            <el-table-column label="ID" prop="id" width="60" />
            <el-table-column label="域名" min-width="160">
              <template #default="{ row }">
                <div style="font-weight:600;color:var(--text)">{{ primaryDomain(row) }}</div>
              </template>
            </el-table-column>
            <el-table-column label="其他域名" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="muted">{{ extraDomains(row) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="申请方式" width="100">
              <template #default="{ row }">
                {{ row.source === 'acme' ? 'DNS 账号' : '上传' }}
              </template>
            </el-table-column>
            <el-table-column label="ACME 账号" width="140" show-overflow-tooltip>
              <template #default="{ row }">
                <span v-if="row.source === 'acme'" class="muted">{{ row.acme_email || cfg.acme.email }}</span>
                <span v-else class="muted">-</span>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tooltip :disabled="!row.message" :content="row.message">
                  <span :class="['chip', statusChip[row.status]]">{{ statusLabel[row.status] || row.status }}</span>
                </el-tooltip>
              </template>
            </el-table-column>
            <el-table-column label="日志" width="70">
              <template #default="{ row }">
                <el-button link type="primary" size="small" @click="showLog(row)">查看</el-button>
              </template>
            </el-table-column>
            <el-table-column label="颁发机构" width="120" show-overflow-tooltip>
              <template #default="{ row }">{{ row.issuer_short || '-' }}</template>
            </el-table-column>
            <el-table-column label="备注" width="100" show-overflow-tooltip>
              <template #default="{ row }">{{ row.remark || '' }}</template>
            </el-table-column>
            <el-table-column label="自动续签" width="90">
              <template #default="{ row }">
                <el-switch
                  v-if="row.source === 'acme'"
                  :model-value="row.auto_renew"
                  @change="toggleAuto(row)"
                  :disabled="!isAdmin"
                />
                <span v-else class="muted">-</span>
              </template>
            </el-table-column>
            <el-table-column label="过期时间" width="160" sortable>
              <template #default="{ row }">
                <span v-if="row.status === 'pending'" class="muted">-</span>
                <span v-else>{{ fmtTime(row.not_after) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="160" v-if="isAdmin" fixed="right">
              <template #default="{ row }">
                <el-button link type="primary" size="small" @click="showDetail(row)">详情</el-button>
                <el-button v-if="row.source === 'acme'" link type="primary" size="small" @click="confirmRenew(row)">申请</el-button>
                <el-button link type="primary" size="small" @click="row.source === 'acme' ? openApplyEdit(row) : openUpload(row)">编辑</el-button>
                <el-dropdown trigger="click" @command="(cmd) => handleMore(cmd, row)">
                  <el-button link type="primary" size="small">更多<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
                  <template #dropdown>
                    <el-dropdown-menu>
                      <el-dropdown-item command="bind">{{ row.bound ? '解绑 HTTPS' : '绑定 HTTPS' }}</el-dropdown-item>
                      <el-dropdown-item command="download">下载</el-dropdown-item>
                      <el-dropdown-item command="delete" divided style="color:#d03838">删除并吊销</el-dropdown-item>
                    </el-dropdown-menu>
                  </template>
                </el-dropdown>
              </template>
            </el-table-column>
          </el-table>

        </el-tab-pane>

        <el-tab-pane label="ACME 账户" name="acme_accounts">
          <div class="toolbar">
            <el-button type="primary" icon="Plus" @click="openAcmeAccount(null)" v-if="isAdmin">创建</el-button>
          </div>
          <p class="muted" style="margin:0 0 12px">ACME 账户用于申请免费证书</p>
          <el-table :data="acmeAccounts" style="width:100%">
            <el-table-column label="邮箱" prop="email" min-width="200" />
            <el-table-column label="账号类型" width="150">
              <template #default="{ row }">{{ row.ca_type || `Let's Encrypt` }}</template>
            </el-table-column>
            <el-table-column label="密钥算法" width="120">
              <template #default="{ row }">{{ row.key_type || 'RSA 2048' }}</template>
            </el-table-column>
            <el-table-column label="URL" min-width="300" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="muted mono">{{ row.directory_url || acmeProviderUrl(row.ca_type) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="80" v-if="isAdmin">
              <template #default="{ row }">
                <el-button link type="danger" size="small" @click="deleteAcmeAccount(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="DNS 账户" name="dns_accounts">
          <div class="toolbar">
            <el-button type="primary" icon="Plus" @click="openDnsAccount(null)" v-if="isAdmin">创建</el-button>
          </div>
          <el-table :data="dnsAccounts" style="width:100%">
            <el-table-column label="名称" prop="name" min-width="200" />
            <el-table-column label="类型" prop="provider_type" min-width="160" />
            <el-table-column label="操作" width="120" v-if="isAdmin">
              <template #default="{ row }">
                <el-button link type="primary" size="small" @click="openDnsAccount(row)">编辑</el-button>
                <el-dropdown trigger="click" @command="(cmd) => handleDnsMore(cmd, row)">
                  <el-button link type="primary" size="small">更多<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
                  <template #dropdown>
                    <el-dropdown-menu>
                      <el-dropdown-item command="delete" style="color:#d03838">删除</el-dropdown-item>
                    </el-dropdown-menu>
                  </template>
                </el-dropdown>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </div>
  </div>

  <!-- ===== 申请/编辑证书 Dialog ===== -->
  <el-dialog v-model="applyDlg" :title="applyForm.id ? '编辑证书' : '申请证书'" width="680px" destroy-on-close>
    <el-tabs v-model="applyType" class="apply-type-tabs" v-if="!applyForm.id">
      <el-tab-pane label="ACME" name="acme" />
      <el-tab-pane label="自签证书" name="self" />
    </el-tabs>

    <el-form :model="applyForm" label-width="110px" class="apply-form">
      <el-form-item label="主域名" required>
        <el-row :gutter="12" style="width:100%">
          <el-col :span="14">
            <el-input v-model="applyForm.domain" placeholder="server.example.com" />
          </el-col>
          <el-col :span="10">
            <el-form-item label="从网站中获取" label-width="100px" style="margin-bottom:0">
              <el-select v-model="applyForm.site_ref" placeholder="请选择" clearable style="width:100%">
                <el-option label="（不关联）" value="" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
      </el-form-item>
      <el-form-item label="">
        <el-checkbox v-model="applyForm.ip_cert">IP 证书</el-checkbox>
      </el-form-item>
      <el-form-item label="其他域名">
        <el-input v-model="applyForm.other_domains" type="textarea" :rows="3" placeholder="每行一个域名，支持通配符 *.example.com" />
      </el-form-item>
      <el-form-item label="备注">
        <el-input v-model="applyForm.remark" />
      </el-form-item>
      <template v-if="applyType === 'acme'">
        <el-form-item label="ACME 账户" required>
          <el-select v-model="applyForm.acme_account_id" placeholder="选择 ACME 账户" style="width:100%">
            <el-option
              v-for="a in acmeAccounts"
              :key="a.id"
              :label="getAcmeAccountLabel(a)"
              :value="a.id"
            />
            <el-option v-if="!acmeAccounts.length" label="使用系统默认账户" :value="0" />
          </el-select>
        </el-form-item>
        <el-form-item label="密钥算法" required>
          <el-select v-model="applyForm.key_type" style="width:100%">
            <el-option label="RSA 2048" value="RSA2048" />
            <el-option label="RSA 4096" value="RSA4096" />
            <el-option label="EC 256" value="EC256" />
            <el-option label="EC 384" value="EC384" />
          </el-select>
        </el-form-item>
        <el-form-item label="验证方式" required>
          <el-radio-group v-model="applyForm.challenge">
            <el-radio value="dns">DNS 账号</el-radio>
            <el-radio value="manual">手动解析</el-radio>
            <el-radio value="http">HTTP</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="applyForm.challenge === 'dns'" label="DNS 账号" required>
          <el-select v-model="applyForm.dns_account_id" placeholder="选择 DNS 账号" style="width:100%">
            <el-option
              v-for="d in dnsAccounts"
              :key="d.id"
              :label="`${d.name} [${d.provider_type}]`"
              :value="d.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item v-if="applyForm.challenge === 'http'" label="">
          <div class="notice" style="margin:0;width:100%">使用 HTTP-01 验证：需启用 HTTP 协议并监听 80 端口，且域名已解析到本机</div>
        </el-form-item>
        <el-form-item v-if="applyForm.challenge === 'manual'" label="">
          <div class="notice" style="margin:0;width:100%">手动解析：申请后按提示在 DNS 中添加 TXT 记录</div>
        </el-form-item>
        <el-form-item label="">
          <el-checkbox v-model="applyForm.auto_renew">自动续签</el-checkbox>
        </el-form-item>
        <el-form-item v-if="applyForm.challenge === 'dns'" label="">
          <el-checkbox v-model="applyForm.disable_cname">禁用 CNAME</el-checkbox>
          <div class="muted" style="margin-left:0;font-size:12px">有 CNAME 配置的域名，如果申请失败，可以勾选此处</div>
        </el-form-item>
        <el-form-item v-if="applyForm.challenge === 'dns'" label="">
          <el-checkbox v-model="applyForm.skip_dns_check">跳过 DNS 校验</el-checkbox>
          <div class="muted" style="font-size:12px">如果出现申请超时问题，请勾选此处，其他情况没有必要勾选</div>
        </el-form-item>
        <template v-if="applyForm.challenge === 'dns'">
          <el-form-item label="DNS 服务器1">
            <el-input v-model="applyForm.dns1" placeholder="223.5.5.5" />
            <div class="muted">使用自定义的 DNS 服务器来校验域名</div>
          </el-form-item>
          <el-form-item label="DNS 服务器2">
            <el-input v-model="applyForm.dns2" placeholder="223.6.6.6" />
            <div class="muted">使用自定义的 DNS 服务器来校验域名</div>
          </el-form-item>
        </template>
        <el-form-item label="">
          <el-checkbox v-model="applyForm.push_to_local">推送证书到本地目录</el-checkbox>
        </el-form-item>
        <el-form-item label="">
          <el-checkbox v-model="applyForm.exec_script">申请证书之后执行脚本</el-checkbox>
        </el-form-item>
      </template>
    </el-form>

    <template #footer>
      <el-button @click="applyDlg = false">取消</el-button>
      <el-button type="primary" @click="submitApply" :loading="applyLoading">确认</el-button>
    </template>
  </el-dialog>

  <!-- ===== 上传证书 Dialog ===== -->
  <el-dialog v-model="upDlg" :title="up.id ? '替换证书' : '上传证书'" width="680px" destroy-on-close>
    <el-form :model="up" label-width="90px">
      <el-form-item label="名称"><el-input v-model="up.name" placeholder="默认使用第一个域名" /></el-form-item>
      <el-form-item label="证书 (PEM)" required>
        <el-input v-model="up.cert" type="textarea" :rows="7" class="mono"
          placeholder="-----BEGIN CERTIFICATE-----（包含中间证书链）" @blur="previewCert" />
        <el-upload :auto-upload="false" :show-file-list="false" accept=".pem,.crt,.cer"
          :on-change="(f) => readFile(f, 'cert')">
          <el-button size="small" link type="primary">从文件读取</el-button>
        </el-upload>
      </el-form-item>
      <el-form-item label="私钥 (PEM)" required>
        <el-input v-model="up.key" type="textarea" :rows="5" class="mono"
          placeholder="-----BEGIN PRIVATE KEY-----" />
        <el-upload :auto-upload="false" :show-file-list="false" accept=".pem,.key"
          :on-change="(f) => readFile(f, 'key')">
          <el-button size="small" link type="primary">从文件读取</el-button>
        </el-upload>
      </el-form-item>
    </el-form>
    <el-descriptions v-if="certPreviewInfo" :column="2" border size="small" title="证书预览" style="margin-top:12px">
      <el-descriptions-item label="域名" :span="2">{{ certPreviewInfo.domains?.join(', ') }}</el-descriptions-item>
      <el-descriptions-item label="颁发者" :span="2">{{ certPreviewInfo.issuer }}</el-descriptions-item>
      <el-descriptions-item label="生效">{{ fmtTime(certPreviewInfo.not_before) }}</el-descriptions-item>
      <el-descriptions-item label="到期">{{ fmtTime(certPreviewInfo.not_after) }}</el-descriptions-item>
      <el-descriptions-item label="签名算法">{{ certPreviewInfo.sig_alg }}</el-descriptions-item>
      <el-descriptions-item label="证书链">{{ certPreviewInfo.chain_len }} 张</el-descriptions-item>
    </el-descriptions>
    <template #footer>
      <el-button @click="upDlg = false">取消</el-button>
      <el-button type="primary" @click="uploadCert">保存</el-button>
    </template>
  </el-dialog>

  <!-- ===== 证书详情 Dialog ===== -->
  <el-dialog v-model="detailDlg" title="证书详情" width="600px">
    <template v-if="detailCert">
      <el-descriptions :column="2" border size="small">
        <el-descriptions-item label="名称" :span="2">{{ detailCert.name }}</el-descriptions-item>
        <el-descriptions-item label="域名" :span="2">
          <div>{{ allDomains(detailCert) }}</div>
        </el-descriptions-item>
        <el-descriptions-item label="来源">{{ detailCert.source === 'acme' ? 'ACME 自动申请' : '手动上传' }}</el-descriptions-item>
        <el-descriptions-item label="状态">
          <span :class="['chip', statusChip[detailCert.status]]">{{ statusLabel[detailCert.status] }}</span>
        </el-descriptions-item>
        <el-descriptions-item label="颁发者" :span="2">{{ detailCert.issuer || '-' }}</el-descriptions-item>
        <el-descriptions-item label="生效时间">{{ fmtTime(detailCert.not_before) }}</el-descriptions-item>
        <el-descriptions-item label="到期时间">{{ fmtTime(detailCert.not_after) }}</el-descriptions-item>
        <el-descriptions-item label="自动续期">{{ detailCert.auto_renew ? '是' : '否' }}</el-descriptions-item>
        <el-descriptions-item label="HTTPS 绑定">
          <span :class="['chip', detailCert.bound ? 'ok' : '']">{{ detailCert.bound ? '已绑定' : '未绑定' }}</span>
        </el-descriptions-item>
      </el-descriptions>
    </template>
    <template #footer>
      <el-button @click="detailDlg = false">关闭</el-button>
      <el-button type="primary" @click="bind(detailCert, !detailCert.bound); detailDlg=false" v-if="isAdmin">
        {{ detailCert?.bound ? '解绑 HTTPS' : '绑定 HTTPS' }}
      </el-button>
    </template>
  </el-dialog>

  <!-- ===== 证书日志 Dialog ===== -->
  <el-dialog v-model="logDlg" title="申请日志" width="600px">
    <pre class="output" style="min-height:80px">{{ logContent || '暂无日志' }}</pre>
    <template #footer>
      <el-button @click="logDlg = false">关闭</el-button>
    </template>
  </el-dialog>

  <!-- ===== ACME 账户 Dialog ===== -->
  <el-dialog v-model="acmeAccountDlg" :title="acmeAccountForm.id ? '编辑 ACME 账户' : '创建 ACME 账户'" width="560px" destroy-on-close>
    <el-form :model="acmeAccountForm" label-width="110px">
      <el-form-item label="邮箱" required>
        <el-input v-model="acmeAccountForm.email" placeholder="your@email.com" />
      </el-form-item>
      <el-form-item label="CA 类型" required>
        <el-select v-model="acmeAccountForm.ca_type" style="width:100%" @change="onCaTypeChange">
          <el-option label="Let&apos;s Encrypt" value="Let's Encrypt" />
          <el-option label="ZeroSSL" value="ZeroSSL" />
          <el-option label="自定义" value="custom" />
        </el-select>
      </el-form-item>
      <el-form-item label="密钥算法">
        <el-select v-model="acmeAccountForm.key_type" style="width:100%">
          <el-option label="RSA 2048" value="RSA2048" />
          <el-option label="RSA 4096" value="RSA4096" />
          <el-option label="EC 256" value="EC256" />
          <el-option label="EC 384" value="EC384" />
        </el-select>
      </el-form-item>
      <el-form-item label="ACME 目录 URL" v-if="acmeAccountForm.ca_type === 'custom'">
        <el-input v-model="acmeAccountForm.directory_url" placeholder="https://..." />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="acmeAccountDlg = false">取消</el-button>
      <el-button type="primary" @click="saveAcmeAccount">确认</el-button>
    </template>
  </el-dialog>

  <!-- ===== DNS 账户 Dialog ===== -->
  <el-dialog v-model="dnsAccountDlg" :title="dnsAccountForm.id ? '编辑 DNS 账户' : '创建 DNS 账户'" width="560px" destroy-on-close>
    <el-form :model="dnsAccountForm" label-width="110px">
      <el-form-item label="名称" required>
        <el-input v-model="dnsAccountForm.name" placeholder="AliyunDNS" />
      </el-form-item>
      <el-form-item label="类型" required>
        <el-select v-model="dnsAccountForm.provider_type" style="width:100%">
          <el-option label="阿里云" value="阿里云" />
          <el-option label="腾讯云" value="腾讯云" />
          <el-option label="Cloudflare" value="Cloudflare" />
          <el-option label="华为云" value="华为云" />
          <el-option label="DNSPod" value="DNSPod" />
        </el-select>
      </el-form-item>
      <el-form-item label="Access Key" required>
        <el-input v-model="dnsAccountForm.access_key" show-password />
      </el-form-item>
      <el-form-item label="Secret Key" required>
        <el-input v-model="dnsAccountForm.secret_key" show-password />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="dnsAccountDlg = false">取消</el-button>
      <el-button type="primary" @click="saveDnsAccount">确认</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { onBeforeUnmount, onMounted, reactive, ref, computed } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Search, ArrowDown, ArrowLeft, Plus, Upload, Refresh } from '@element-plus/icons-vue'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'

// ===== State =====
const activeTab = ref('list')
const list = ref([])
const search = ref('')
const cfg = ref({ acme: {} })
const isAdmin_v = isAdmin

// Certificate states
const detailDlg = ref(false)
const detailCert = ref(null)
const logDlg = ref(false)
const logContent = ref('')
let logTimer

// Upload dialog
const upDlg = ref(false)
const up = reactive({ id: 0, name: '', cert: '', key: '' })
const certPreviewInfo = ref(null)

// Apply dialog
const applyDlg = ref(false)
const applyType = ref('acme')
const applyLoading = ref(false)
const applyForm = reactive({
  id: 0,
  domain: '',
  site_ref: '',
  ip_cert: false,
  other_domains: '',
  remark: '',
  acme_account_id: 0,
  key_type: 'RSA2048',
  challenge: 'dns',
  dns_account_id: 0,
  auto_renew: true,
  disable_cname: false,
  skip_dns_check: false,
  dns1: '223.5.5.5',
  dns2: '223.6.6.6',
  push_to_local: false,
  exec_script: false
})

// ACME Accounts
const acmeAccounts = ref([])
const acmeAccountDlg = ref(false)
const acmeAccountForm = reactive({
  id: 0,
  email: '',
  ca_type: `Let's Encrypt`,
  key_type: 'RSA2048',
  directory_url: ''
})

// DNS Accounts
const dnsAccounts = ref([])
const dnsAccountDlg = ref(false)
const dnsAccountForm = reactive({
  id: 0,
  name: '',
  provider_type: '阿里云',
  access_key: '',
  secret_key: ''
})

// Status mapping
const statusLabel = {
  valid: '有效',
  expiring: '即将过期',
  expired: '已过期',
  pending: '申请中',
  error: '申请失败'
}

const statusChip = {
  valid: 'ok',
  expiring: 'brand',
  expired: 'danger',
  pending: '',
  error: 'danger'
}

// ===== Computed =====
const filteredList = computed(() => {
  if (!search.value) return list.value
  const q = search.value.toLowerCase()
  return list.value.filter(c => {
    const domains = (c.domains || '').toLowerCase()
    const name = (c.name || '').toLowerCase()
    return domains.includes(q) || name.includes(q)
  })
})

// ===== Helper Functions =====
function primaryDomain(cert) {
  if (!cert.domains) return cert.name || ''
  const domains = cert.domains.split(',').filter(Boolean)
  return domains[0] || cert.name || ''
}

function extraDomains(cert) {
  if (!cert.domains) return ''
  const domains = cert.domains.split(',').filter(Boolean)
  return domains.slice(1).join(', ') || '-'
}

function allDomains(cert) {
  return (cert.domains || '').split(',').filter(Boolean).join('\n')
}

function getAcmeAccountLabel(a) {
  return `${a.email} [${a.ca_type || 'Let\'s Encrypt'}]`
}

function acmeProviderUrl(provider) {
  const urls = {
    [`Let's Encrypt`]: 'https://acme-v02.api.letsencrypt.org/directory',
    'ZeroSSL': 'https://acme.zerossl.com/v2/DV90'
  }
  return urls[provider] || ''
}

// ===== CRUD: Certificates =====
async function load() {
  try {
    list.value = await http.get('/certs')
    cfg.value = (await http.get('/system/settings')).config
  } catch (e) {
    ElMessage.error(e.message)
  }
}

function openApply() {
  Object.assign(applyForm, {
    id: 0,
    domain: '',
    site_ref: '',
    ip_cert: false,
    other_domains: '',
    remark: '',
    acme_account_id: 0,
    key_type: 'RSA2048',
    challenge: 'dns',
    dns_account_id: 0,
    auto_renew: true,
    disable_cname: false,
    skip_dns_check: false,
    dns1: '223.5.5.5',
    dns2: '223.6.6.6',
    push_to_local: false,
    exec_script: false
  })
  applyType.value = 'acme'
  applyDlg.value = true
}

function openApplyEdit(cert) {
  Object.assign(applyForm, {
    id: cert.id,
    domain: primaryDomain(cert),
    other_domains: extraDomains(cert),
    remark: cert.remark || '',
    auto_renew: cert.auto_renew
  })
  applyType.value = 'acme'
  applyDlg.value = true
}

async function submitApply() {
  if (!applyForm.domain.trim()) {
    return ElMessage.error('请输入主域名')
  }
  applyLoading.value = true
  try {
    const domains = [applyForm.domain]
    if (applyForm.other_domains) {
      domains.push(...applyForm.other_domains.split(/[\s,]+/).filter(Boolean))
    }
    const payload = {
      name: applyForm.domain,
      domains,
      auto_renew: applyForm.auto_renew,
      remark: applyForm.remark
    }
    await http.post('/certs/acme', payload)
    ElMessage.success('已提交申请，签发通常需要 1 分钟左右')
    applyDlg.value = false
    load()
  } finally {
    applyLoading.value = false
  }
}

function openUpload(cert) {
  if (cert) {
    Object.assign(up, { id: cert.id, name: cert.name, cert: '', key: '' })
  } else {
    Object.assign(up, { id: 0, name: '', cert: '', key: '' })
  }
  certPreviewInfo.value = null
  upDlg.value = true
}

function readFile(f, field) {
  const r = new FileReader()
  r.onload = () => {
    up[field] = r.result
    if (field === 'cert') previewCert()
  }
  r.readAsText(f.raw)
}

async function previewCert() {
  if (!up.cert.trim()) return (certPreviewInfo.value = null)
  try {
    certPreviewInfo.value = await http.post('/certs/preview', { cert: up.cert })
  } catch (e) {
    ElMessage.error('证书格式错误: ' + e.message)
  }
}

async function uploadCert() {
  if (!up.cert.trim() || !up.key.trim()) {
    return ElMessage.error('请提供证书和私钥')
  }
  try {
    await http.post('/certs/upload', {
      id: up.id,
      name: up.name,
      cert: up.cert,
      key: up.key
    })
    ElMessage.success('证书已保存')
    upDlg.value = false
    load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

async function bind(cert, b) {
  try {
    await http.post(`/certs/${cert.id}/bind`, { bind: b })
    ElMessage.success(b ? '已绑定到 HTTPS 站点' : '已解绑')
    load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

async function confirmRenew(cert) {
  ElMessageBox.confirm('确认要立即申请证书续期吗？', '确认', { type: 'warning' }).then(async () => {
    try {
      await http.post(`/certs/${cert.id}/renew`)
      ElMessage.success('已开始续期')
      load()
    } catch (e) {
      ElMessage.error(e.message)
    }
  }).catch(() => {})
}

async function toggleAuto(cert) {
  try {
    await http.put(`/certs/${cert.id}`, { name: cert.name, auto_renew: !cert.auto_renew })
    ElMessage.success('已更新')
    load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

function showDetail(cert) {
  detailCert.value = cert
  detailDlg.value = true
}

function showLog(cert) {
  logContent.value = cert.log || ''
  logDlg.value = true
}

async function handleMore(cmd, cert) {
  if (cmd === 'bind') {
    await bind(cert, !cert.bound)
  } else if (cmd === 'download') {
    ElMessage.info('下载功能开发中')
  } else if (cmd === 'delete') {
    ElMessageBox.confirm(`确认删除证书 ${cert.name}？`, '确认', { type: 'warning' }).then(async () => {
      try {
        await http.delete(`/certs/${cert.id}`)
        ElMessage.success('已删除')
        load()
      } catch (e) {
        ElMessage.error(e.message)
      }
    }).catch(() => {})
  }
}

// ===== ACME Accounts =====
async function loadAcmeAccounts() {
  try {
    acmeAccounts.value = await http.get('/acme_accounts').catch(() => [])
  } catch (e) {
    // ignore
  }
}

function openAcmeAccount(acc) {
  if (acc) {
    Object.assign(acmeAccountForm, acc)
  } else {
    Object.assign(acmeAccountForm, { id: 0, email: '', ca_type: `Let's Encrypt`, key_type: 'RSA2048', directory_url: '' })
  }
  acmeAccountDlg.value = true
}

function onCaTypeChange(val) {
  if (val !== 'custom') {
    acmeAccountForm.directory_url = acmeProviderUrl(val)
  }
}

async function saveAcmeAccount() {
  if (!acmeAccountForm.email.trim()) {
    return ElMessage.error('请输入邮箱')
  }
  try {
    if (acmeAccountForm.id) {
      await http.put(`/acme_accounts/${acmeAccountForm.id}`, acmeAccountForm)
    } else {
      await http.post('/acme_accounts', acmeAccountForm)
    }
    ElMessage.success('已保存')
    acmeAccountDlg.value = false
    loadAcmeAccounts()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

async function deleteAcmeAccount(acc) {
  ElMessageBox.confirm(`确认删除 ACME 账户 ${acc.email}？`, '确认', { type: 'warning' }).then(async () => {
    try {
      await http.delete(`/acme_accounts/${acc.id}`)
      ElMessage.success('已删除')
      loadAcmeAccounts()
    } catch (e) {
      ElMessage.error(e.message)
    }
  }).catch(() => {})
}

// ===== DNS Accounts =====
async function loadDnsAccounts() {
  try {
    dnsAccounts.value = await http.get('/dns_accounts').catch(() => [])
  } catch (e) {
    // ignore
  }
}

function openDnsAccount(acc) {
  if (acc) {
    Object.assign(dnsAccountForm, acc)
  } else {
    Object.assign(dnsAccountForm, { id: 0, name: '', provider_type: '阿里云', access_key: '', secret_key: '' })
  }
  dnsAccountDlg.value = true
}

async function saveDnsAccount() {
  if (!dnsAccountForm.name.trim()) {
    return ElMessage.error('请输入账户名称')
  }
  try {
    if (dnsAccountForm.id) {
      await http.put(`/dns_accounts/${dnsAccountForm.id}`, dnsAccountForm)
    } else {
      await http.post('/dns_accounts', dnsAccountForm)
    }
    ElMessage.success('已保存')
    dnsAccountDlg.value = false
    loadDnsAccounts()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

async function handleDnsMore(cmd, acc) {
  if (cmd === 'delete') {
    ElMessageBox.confirm(`确认删除 DNS 账户 ${acc.name}？`, '确认', { type: 'warning' }).then(async () => {
      try {
        await http.delete(`/dns_accounts/${acc.id}`)
        ElMessage.success('已删除')
        loadDnsAccounts()
      } catch (e) {
        ElMessage.error(e.message)
      }
    }).catch(() => {})
  }
}

// ===== Lifecycle =====
function onTabChange(tab) {
  if (tab === 'acme_accounts') {
    loadAcmeAccounts()
  } else if (tab === 'dns_accounts') {
    loadDnsAccounts()
  }
}

onMounted(() => {
  load()
})

onBeforeUnmount(() => {
  clearTimeout(logTimer)
})
</script>

<style scoped>
.tabs-panel {
  padding: 0;
  overflow: hidden;
}

.cert-tabs :deep(.el-tabs__header) {
  margin: 0;
  border-bottom: 1px solid var(--line);
  background: #fafbfc;
  padding: 0 20px;
}

.cert-tabs :deep(.el-tabs__item) {
  font-size: 13px;
  color: var(--text-2);
  height: 48px;
}

.cert-tabs :deep(.el-tabs__item.is-active) {
  color: var(--brand);
}

.cert-tabs :deep(.el-tabs__active-bar) {
  background: var(--brand);
}

.cert-tabs :deep(.el-tabs__content) {
  padding: 20px;
}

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

.apply-type-tabs :deep(.el-tabs__header) {
  margin-bottom: 20px;
  border-bottom: 1px solid var(--line);
}

.apply-form :deep(.el-form-item) {
  margin-bottom: 16px;
}

.apply-form .muted {
  display: block;
  margin-left: 10px;
  margin-top: 4px;
}

.mono {
  font-family: Consolas, 'JetBrains Mono', Menlo, monospace;
  font-size: 12px;
}
</style>
