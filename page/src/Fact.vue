<!-- One value with the place it was read from. An empty value is "Not known".
     In a table (brief) the places are named once, under it, by ReadFrom. -->
<template>
  <div :style="{ overflowWrap: brief ? 'break-word' : 'anywhere' }">
    <span :class="{ unknown: !fact.value }">{{ fact.value || 'Not known' }}</span>
    <div v-if="!brief || !fact.value" class="text-caption text-medium-emphasis">{{ fact.value ? 'from ' : '' }}{{ fact.source }}</div>
  </div>
</template>

<script setup>
defineProps({ fact: { type: Object, required: true }, brief: Boolean });
</script>

<style scoped>
/* The theme's colour, moved towards the text colour until it reads on every ground. */
.unknown { color: color-mix(in srgb, rgb(var(--v-theme-warning)) 55%, rgb(var(--v-theme-on-surface))); }
</style>
