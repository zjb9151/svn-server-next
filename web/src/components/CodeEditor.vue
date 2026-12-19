<template>
  <div ref="el" class="code-editor" :style="{ height }"></div>
</template>

<script setup>
import { ref, onMounted, onBeforeUnmount, watch } from 'vue'
import { EditorView, basicSetup } from 'codemirror'
import { EditorState, Compartment } from '@codemirror/state'
import { StreamLanguage } from '@codemirror/language'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { powerShell } from '@codemirror/legacy-modes/mode/powershell'
import { python } from '@codemirror/lang-python'

const props = defineProps({
  modelValue: { type: String, default: '' },
  language: { type: String, default: 'bash' },
  height: { type: String, default: '360px' },
  readonly: { type: Boolean, default: false },
})
const emit = defineEmits(['update:modelValue'])
const el = ref()
let view
const lang = new Compartment()
const ro = new Compartment()

function langExt(l) {
  if (l === 'python') return python()
  if (l === 'powershell') return StreamLanguage.define(powerShell)
  return StreamLanguage.define(shell)
}

onMounted(() => {
  view = new EditorView({
    parent: el.value,
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        basicSetup,
        lang.of(langExt(props.language)),
        ro.of(EditorState.readOnly.of(props.readonly)),
        EditorView.updateListener.of((u) => {
          if (u.docChanged) emit('update:modelValue', u.state.doc.toString())
        }),
        EditorView.theme({ '&': { height: '100%', fontSize: '13px' }, '.cm-scroller': { fontFamily: 'Consolas, Menlo, monospace' } }),
      ],
    }),
  })
})

watch(
  () => props.modelValue,
  (v) => {
    if (view && v !== view.state.doc.toString()) {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: v || '' } })
    }
  },
)
watch(
  () => props.language,
  (l) => view?.dispatch({ effects: lang.reconfigure(langExt(l)) }),
)
watch(
  () => props.readonly,
  (r) => view?.dispatch({ effects: ro.reconfigure(EditorState.readOnly.of(r)) }),
)
onBeforeUnmount(() => view?.destroy())
</script>

<style scoped>
.code-editor {
  border: 1px solid #dcdfe6;
  border-radius: 4px;
  overflow: hidden;
  width: 100%;
}
</style>
