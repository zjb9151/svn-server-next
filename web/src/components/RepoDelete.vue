<template>
  <el-dialog :model-value="modelValue" title="删除仓库" width="480px" @update:model-value="(v) => emit('update:modelValue', v)" @open="reset">
    <el-alert
      :type="permanent ? 'error' : 'warning'"
      :closable="false"
      show-icon
      :title="permanent ? '删除后仓库数据将被永久移除，无法恢复！' : '将从平台移除该仓库的管理，但不会删除仓库数据。'"
    />
    <div style="margin: 12px 0">
      <el-checkbox v-model="permanent">永久删除仓库（同时删除仓库数据目录）</el-checkbox>
      <div class="muted" style="font-size: 12px; margin-top: 4px; line-height: 1.7">
        不勾选：仅移除管理（账号权限、钩子、备份任务等），仓库目录
        <span class="mono">{{ repo?.path }}</span> 保留；
        勾选：移除管理，并彻底删除仓库目录。
      </div>
    </div>
    <p>请输入仓库名称 <b>{{ repo?.name }}</b> 确认：</p>
    <el-input v-model="confirm" />
    <el-checkbox v-model="withBackups" style="margin-top: 8px">同时删除该仓库的全部备份</el-checkbox>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="danger" :disabled="confirm !== repo?.name" @click="doDelete">确认删除</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import http from '../api'

const props = defineProps({ modelValue: Boolean, repo: Object })
const emit = defineEmits(['update:modelValue', 'deleted'])
const confirm = ref('')
const permanent = ref(false)
const withBackups = ref(false)

function reset() {
  confirm.value = ''
  permanent.value = false
  withBackups.value = false
}
async function doDelete() {
  await http.delete(`/repos/${props.repo.id}`, {
    data: { confirm: confirm.value, permanent: permanent.value, delete_backups: withBackups.value },
  })
  ElMessage.success(permanent.value ? '已删除仓库并删除数据目录' : '已移除管理，仓库数据目录保留')
  emit('update:modelValue', false)
  emit('deleted')
}
</script>
