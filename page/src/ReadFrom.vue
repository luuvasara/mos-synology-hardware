<!-- Where the values of one table were read, once per column: device and
     controller numbers are left out. -->
<template>
  <div class="text-caption text-medium-emphasis mt-2" style="overflow-wrap: anywhere">
    <div v-for="line in lines" :key="line">{{ line }}</div>
  </div>
</template>

<script setup>
import { computed } from 'vue';

const props = defineProps({ columns: { type: Array, required: true } }); // [label, facts]

const general = (source) => source
  .replace(/\/sys\/block\/[^/]+\//, '/sys/block/<disk>/')
  .replace(/[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]/, '<controller>')
  .replace(/hwmon\d+\//, 'hwmon*/')
  .replace(/temp\d+_input/, 'temp*_input')
  .replace(/\/host\d+\//, '/host*/');

const lines = computed(() => props.columns.map(([label, facts]) => {
  const from = [...new Set(facts.filter((f) => f?.value).map((f) => general(f.source)))];
  return from.length ? `${label} from ${from.join(', ')}` : '';
}).filter(Boolean));
</script>
