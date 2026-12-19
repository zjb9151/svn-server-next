<template>
  <div class="page-head">
    <div>
      <div class="eyebrow">你的版本工作空间</div>
      <h1>{{ title }}</h1>
      <div v-if="sub" class="sub">{{ sub }}</div>
    </div>
    <div class="actions"><slot /></div>
  </div>
</template>

<script setup>
defineProps({ title: String, sub: String })
</script>
