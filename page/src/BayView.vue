<!-- The units and their bays. What a bay holds comes from the program (sysfs),
     power state, temperature and pool from MOS, matched by device name. -->
<template>
  <v-card v-for="unit in units" :key="unit.id" class="mb-4">
    <v-card-title class="text-wrap">
      {{ unit.name.value || 'Unit not identified' }}
      <div class="text-medium-emphasis wrap" style="font-size: 0.75rem; line-height: 1.25rem">from {{ unit.name.source }}</div>
    </v-card-title>
    <v-card-text>
      <v-table v-if="unit.bays.length" density="compact">
        <thead>
          <tr>
            <th class="px-1 px-sm-4">Bay<Help text="The bay's number in this unit, worked out from the controller port the disk is on. Ex. bay 1 is the top left tray." /></th>
            <th class="px-1 px-sm-4">Disk<Help text="Model and serial are what the kernel kept when it found the disk. Power state, temperature and pool are MOS's own; a sleeping disk is not woken for them. The list follows changes by itself." /></th>
            <th class="px-1 px-sm-4">Light<Help text="Green: the bay has a disk. Dark: no disk is seen in it. Both are marked derived: the lamp follows the disk, and the state is worked out from the driver's setting and the disk that is seen, not read from the lamp. Orange: fault. Blinking orange: being located. Without the driver the state is not known." /></th>
            <th class="px-1 px-sm-4">Find<Help text="Blink flashes the bay's orange light so you can find the tray. It touches no disk and stops by itself after the time set under Settings (default 30 s). Should the program that times it be killed, the light stays on until this page is read again. A press anywhere on a bay's row does the same as Blink." /></th>
          </tr>
        </thead>
        <tbody class="zebra">
          <tr v-for="bay in unit.bays" :key="bay.id" :data-bay="bay.id"
            :data-row-action="!busy && !bay.locating && drivable(bay) ? '' : null" @click="pressRow">
            <td class="px-1 px-sm-4">{{ bay.number }}</td>
            <td v-if="bay.disk" class="py-2 px-1 px-sm-4 wrap">
              <Fact :fact="bay.disk.model" brief />
              <Fact :fact="bay.disk.serial" brief />
              <div class="text-caption">{{ known(bay).stateText }}</div>
              <div class="text-caption">{{ known(bay).poolText }}</div>
            </td>
            <td v-else class="text-medium-emphasis px-1 px-sm-4">No disk seen: the bay is empty, or the disk does not answer.</td>
            <td class="py-2 px-1 px-sm-4 wrap">
              <Fact :fact="bay.light" brief />
              <div v-if="bay.light.derived" class="text-caption text-medium-emphasis">derived</div>
            </td>
            <td class="px-1 px-sm-4">
              <v-btn data-row-main size="small" variant="tonal" :aria-label="`Blink bay ${bay.id}`" :disabled="busy || bay.locating || !drivable(bay)"
                @click="$emit('locate', bay.id)">{{ bay.locating ? 'Blinking' : 'Blink' }}</v-btn>
            </td>
          </tr>
        </tbody>
      </v-table>
      <template v-if="unit.bays.length">
        <ReadFrom :columns="columns(unit)" />
        <div class="text-caption text-medium-emphasis">Power state, temperature and pool from MOS (/api/v1/disks and /api/v1/pools), by device name</div>
        <p v-if="unit.bays.some((b) => !drivable(b))" class="text-caption mt-2">Blink is greyed out where the bay's light
          cannot be driven; the Light column says why.</p>
      </template>
      <p v-else class="warn-text">Bays not numbered.</p>
      <v-table v-if="unit.fans.length || unit.facts.length" density="compact" class="mt-4">
        <tbody class="zebra">
          <tr v-for="r in [...unit.fans, ...unit.facts]" :key="r.name">
            <td class="px-1 px-sm-4">{{ r.name }}<Help :text="r.about" /></td>
            <td class="px-1 px-sm-4 wrap" :class="{ 'failed font-weight-bold': r.value === 'FAILED' }"><Fact :fact="r" brief /></td>
          </tr>
        </tbody>
      </v-table>
      <ReadFrom v-if="unit.fans.length || unit.facts.length" :columns="[['Fans and power', [...unit.fans, ...unit.facts]]]" />
    </v-card-text>
  </v-card>
</template>

<script setup>
import Fact from './Fact.vue';
import Help from './Help.vue';
import { pressRow } from './rows.js';
import ReadFrom from './ReadFrom.vue';

const props = defineProps({
  units: { type: Array, required: true },
  drives: { type: Object, required: true }, // device name -> what MOS knows
  busy: Boolean,
});
defineEmits(['locate']);

const drivable = (bay) => bay.light.value && !bay.light.value.startsWith('off');
// MOS's entry for the bay's disk. A serial that differs means MOS's list is
// still the one from before a disk was changed, so nothing of it is shown.
const known = (bay) => {
  const d = props.drives[bay.disk.device];
  const serial = bay.disk.serial.value;
  if (!d || (serial && d.serial && d.serial !== serial)) {
    return { stateText: `${bay.disk.device}: MOS does not list this disk yet`, poolText: '' };
  }
  return { stateText: `${bay.disk.device}: ${d.stateText}`, poolText: d.poolText || 'In no pool MOS lists' };
};
const columns = (unit) => {
  const disks = unit.bays.map((b) => b.disk).filter(Boolean);
  return [['Model', disks.map((d) => d.model)], ['Serial', disks.map((d) => d.serial)], ['Light', unit.bays.map((b) => b.light)]];
};
</script>

<style scoped>
.wrap { overflow-wrap: anywhere; }
/* The theme's colours, moved towards the text colour until they read on every ground. */
.warn-text { color: color-mix(in srgb, rgb(var(--v-theme-warning)) 55%, rgb(var(--v-theme-on-surface))); }
.failed { color: color-mix(in srgb, rgb(var(--v-theme-error)) 55%, rgb(var(--v-theme-on-surface))); }
/* Every second row has a shade of its own, which hover stands out from. */
.zebra > tr:where(:nth-child(even)) { background: rgba(var(--v-theme-on-surface), 0.04); }
tr[data-row-action]:hover > td, tr[data-row-action]:focus-within > td { background: rgba(var(--v-theme-on-surface), 0.09); }
tr[data-row-action] { cursor: pointer; }
tr[data-row-action]:has(:focus-visible) { outline: 2px solid rgb(var(--v-theme-primary)); outline-offset: -2px; }
</style>
