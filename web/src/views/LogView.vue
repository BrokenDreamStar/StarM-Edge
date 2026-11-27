<script setup lang="ts">
import LogConsole from '../components/LogConsole.vue'
import PageHeader from '../components/PageHeader.vue'
</script>

<template>
  <div>
    <PageHeader title="日志" subtitle="边缘运行日志实时通道 · 保留最近 400 条" />

    <LogConsole expand />
  </div>
</template>
