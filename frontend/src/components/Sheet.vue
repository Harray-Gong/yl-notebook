<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
defineProps<{ small?: boolean; wide?: boolean; split?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const box = ref<HTMLElement>()
const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); emit('close') } }
onMounted(() => { box.value?.focus(); window.addEventListener('keydown', key) })
onUnmounted(() => window.removeEventListener('keydown', key))
</script>
<template>
  <div class="scrim" @mousedown.self="emit('close')">
    <div ref="box" class="sheet" :class="{ small, wide, split }" role="dialog" aria-modal="true" tabindex="-1"><slot /></div>
  </div>
</template>
