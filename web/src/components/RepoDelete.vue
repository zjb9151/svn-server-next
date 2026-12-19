<template>
  <el-dialog :model-value="modelValue" title="删除仓库" width="480px" @update:model-value="(v) => emit('update:modelValue', v)" @open="reset">
    <el-alert type="error" :closable="false" show-icon title="删除后仓库数据将被永久移除，无法恢复！" />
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
const withBackups = ref(false)

function reset() {
  confirm.value = ''
  withBackups.value = false
}
async function doDelete() {
  await http.delete(`/repos/${props.repo.id}`, { data: { confirm: confirm.value, delete_backups: withBackups.value } })
  ElMessage.success('已删除')
  emit('update:modelValue', false)
  emit('deleted')
}
</script>
