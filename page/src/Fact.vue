<!-- One value with the place it was read from. An empty value is "Not known".
     In a table (brief) the places are named once, under it, by ReadFrom. -->
<template>
  <div :style="{ overflowWrap: brief ? 'break-word' : 'anywhere' }">
    <span :class="{ 'text-warning': !fact.value }">{{ fact.value || 'Not known' }}</span>
    <div v-if="!brief || !fact.value" class="text-caption text-medium-emphasis">{{ fact.value ? 'from ' : '' }}{{ fact.source }}</div>
  </div>
</template>

<script setup>
defineProps({ fact: { type: Object, required: true }, brief: Boolean });
</script>
