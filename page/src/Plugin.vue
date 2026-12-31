<template>
  <v-container class="pa-0">
    <v-alert v-if="error" type="error" class="mb-4" closable @click:close="error = ''">{{ error }}</v-alert>
    <v-alert v-if="mosError" type="warning" variant="tonal" class="mb-4">MOS did not give its {{ mosError }}. Disks are
      shown without it until it does.</v-alert>

    <v-card v-if="!report" class="mb-4">
      <v-card-text>{{ error ? 'The hardware could not be read, so nothing is shown.' : 'Reading the hardware...' }}</v-card-text>
    </v-card>

    <template v-else>
      <v-alert v-for="note in report.notes" :key="note" type="info" variant="tonal" class="mb-2">{{ note }}</v-alert>

      <v-card v-if="!report.supported" class="mb-4">
        <v-card-title class="text-wrap">This machine is not driven</v-card-title>
        <v-card-text>
          <p class="mb-2">{{ report.model.source }}</p>
          <p>No bays, lights or fans are shown and no driver is loaded. This plugin is for the Synology DS2415+, alone or
            with a DX1215.</p>
        </v-card-text>
      </v-card>

      <template v-else>
        <v-card class="mb-4">
          <v-card-title>This machine</v-card-title>
          <v-card-text>
            <Fact :fact="report.model" />
            <v-alert :type="report.driver.state === 'loaded' ? 'success' : 'warning'" variant="tonal" class="mt-3">
              {{ report.driver.message }}
              <Help text="synology_dx is the kernel driver for the bay lights and the expansion unit's readings. The plugin carries one build for each MOS kernel it supports." />
              <div class="text-caption">
                <template v-if="report.driver.version">synology_dx {{ report.driver.version }}, </template>kernel {{ report.driver.kernel || 'not known' }};
                builds in this version: {{ report.driver.builds.join(', ') || 'none' }} (from /sys/module and /usr/lib/mos-synology-hardware)
              </div>
            </v-alert>
            <p class="mt-3">No fan can be set here. The DS2415+ rear fans can be neither set nor read by this plugin; of the DX1215 it reads the fan state.<Help text="This plugin does not regulate the fans of these units: they run as the hardware runs them. Ex. if disks get warm, move the unit to a cooler place." /></p>
          </v-card-text>
        </v-card>

        <p v-if="report.units.length" class="text-caption text-medium-emphasis mb-2">This page shows the bays on every MOS.
          The bay badges beside disks on MOS's own Disks and Pools pages and dashboard need our MOS version.</p>
        <BayView :units="report.units" :drives="drives" :busy="busy" @locate="locate" />
        <v-btn v-if="report.units.length" class="mb-4" variant="outlined" :disabled="busy" @click="stop">Stop all blinking</v-btn>
      </template>

      <v-card v-if="report.disks_without_bay.length" class="mb-4">
        <v-card-title class="text-wrap">Disks without a bay number</v-card-title>
        <v-card-text>
          <v-table density="compact">
            <thead><tr><th class="px-1 px-sm-4">Device</th><th class="px-1 px-sm-4">Model, serial</th><th class="px-1 px-sm-4">State</th></tr></thead>
            <tbody class="zebra">
              <tr v-for="d in report.disks_without_bay" :key="d.device">
                <td class="px-1 px-sm-4">{{ d.device }}</td>
                <td class="px-1 px-sm-4 wrap"><Fact :fact="d.model" brief /><Fact :fact="d.serial" brief /></td>
                <td class="px-1 px-sm-4">{{ drives[d.device]?.stateText || 'MOS does not list this disk' }}</td>
              </tr>
            </tbody>
          </v-table>
          <ReadFrom :columns="['model', 'serial'].map((k) => [k[0].toUpperCase() + k.slice(1), report.disks_without_bay.map((d) => d[k])])" />
        </v-card-text>
      </v-card>

      <v-card class="mb-4">
        <v-card-title>Temperatures<Help text="Board and processor sensors the Linux kernel offers. Disk temperatures are shown with each disk." /></v-card-title>
        <v-card-text>
          <p v-if="!report.temperatures.length" class="warn-text">Not known: the kernel offers no sensor in /sys/class/hwmon.</p>
          <v-table v-else density="compact">
            <tbody class="zebra">
              <tr v-for="t in report.temperatures" :key="t.source">
                <td class="px-1 px-sm-4">{{ t.name }}</td>
                <td class="px-1 px-sm-4"><Fact :fact="t" brief /></td>
              </tr>
            </tbody>
          </v-table>
          <ReadFrom :columns="[['Temperatures', report.temperatures]]" />
        </v-card-text>
      </v-card>
    </template>

    <v-card v-if="settings && report?.supported">
      <v-card-title>Settings</v-card-title>
      <v-card-text>
        <v-switch v-model="settings.bay_lights" label="Bay lights" color="primary" hide-details>
          <template #append><Help text="Finding a disk by its light needs them on. The synology_dx driver drives them, and it loads only with an expansion unit attached." /></template>
        </v-switch>
        <p class="text-caption mb-6">ex. off for a machine in a bedroom. Default on</p>
        <v-text-field v-model.number="settings.locate_seconds" type="number" label="Blink for (seconds)" min="1" max="300"
          :error="badSeconds" hide-details>
          <template #append><Help text="How long Blink flashes a bay's light. It then stops by itself, also if this page is closed." /></template>
        </v-text-field>
        <p class="text-caption" :class="{ 'bad-text': badSeconds }">{{ badSeconds ? 'A whole number from 1 to 300, ex. 60'
          : '1 to 300; ex. 60 gives time to walk to the machine. Default 30' }}</p>
      </v-card-text>
      <v-card-actions>
        <v-btn color="primary" :disabled="badSeconds || busy" @click="save">Save</v-btn>
        <span v-if="saved" class="text-caption">Saved, being applied. A failure arrives as a MOS notification.</span>
      </v-card-actions>
    </v-card>
  </v-container>
</template>

<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue';
import { applySettings, getSettings, hw, mosDisks, mosPools, saveSettings } from './api.js';
import BayView from './BayView.vue';
import Fact from './Fact.vue';
import Help from './Help.vue';
import ReadFrom from './ReadFrom.vue';

const report = ref(null);
const settings = ref(null);
const disks = ref([]);
const pools = ref([]);
const error = ref('');
const mosFailed = reactive({ disks: false, pools: false });
const busy = ref(false);
const saved = ref(false);
let timers = [];

const mosError = computed(() => [mosFailed.disks && 'disk list', mosFailed.pools && 'pool list'].filter(Boolean).join(' and its '));
const badSeconds = computed(() => {
  const n = settings.value?.locate_seconds;
  return !(Number.isInteger(n) && n >= 1 && n <= 300);
});

// device name -> the pool and slot MOS lists it in.
const members = computed(() => {
  const out = {};
  for (const p of pools.value) {
    for (const [list, kind] of [[p.data_devices, 'disk'], [p.parity_devices, 'parity']]) {
      for (const d of list || []) {
        const m = /^\/dev\/(sd[a-z]+)[0-9]*$/.exec(d.device || '');
        if (m) out[m[1]] = `Pool ${p.name}, ${kind} ${d.slot}`;
      }
    }
  }
  return out;
});

const drives = computed(() => {
  const out = {};
  for (const d of disks.value) {
    const name = d.name || String(d.device).replace('/dev/', '');
    let stateText = 'power state not known';
    if (d.powerStatus === 'standby') stateText = 'asleep (spun down); not woken to read its temperature';
    else if (d.powerStatus === 'active') stateText = d.temperature == null ? 'awake, temperature not readable' : `awake, ${d.temperature} °C`;
    out[name] = { serial: d.serial && d.serial !== 'Unknown' ? d.serial : '', stateText, poolText: members.value[name] };
  }
  return out;
});

const attempt = async (fn) => {
  error.value = '';
  busy.value = true;
  try {
    await fn();
  } catch (e) {
    error.value = e.message;
  } finally {
    busy.value = false;
  }
};

// A poll that works clears the error an earlier poll left, not that of a button.
let pollError = '';
const refresh = async () => {
  report.value = await hw('status');
};
const poll = () => refresh().then(
  () => { if (pollError && error.value === pollError) error.value = ''; },
  (e) => { error.value = pollError = e.message; },
);

const readDisks = async () => {
  try {
    disks.value = await mosDisks();
    mosFailed.disks = false;
  } catch {
    mosFailed.disks = true;
  }
};
const readPools = async () => {
  try {
    pools.value = await mosPools();
    mosFailed.pools = false;
  } catch {
    mosFailed.pools = true;
  }
};

const locate = (bay) => attempt(async () => {
  await hw('locate', bay);
  await refresh();
});
const stop = () => attempt(async () => {
  await hw('locate', 'stop');
  await refresh();
});
const save = () => attempt(async () => {
  saved.value = false;
  await saveSettings(settings.value);
  await applySettings();
  saved.value = true;
  await refresh();
});

onMounted(async () => {
  await attempt(async () => {
    const s = await getSettings();
    s.bay_lights ??= true;
    s.locate_seconds ||= 30;
    settings.value = s;
    await refresh();
  });
  await Promise.all([readDisks(), readPools()]);
  // A hidden page asks nothing. 10 s for the bays, so a changed disk or a light
  // that went out shows soon; MOS keeps its disk temperatures about that long.
  timers = [
    setInterval(() => !document.hidden && !busy.value && poll(), 10000),
    setInterval(() => !document.hidden && readDisks(), 20000),
    setInterval(() => !document.hidden && readPools(), 60000),
  ];
});
onUnmounted(() => timers.forEach(clearInterval));
</script>

<style scoped>
/* Text in a tinted box: the tint and the icon carry the colour, the words are read like any other. */
:deep(.v-alert--variant-tonal .v-alert__content) { color: rgb(var(--v-theme-on-surface)); }
.wrap { overflow-wrap: anywhere; }
/* The theme's colours, moved towards the text colour until they read on every ground. */
.warn-text { color: color-mix(in srgb, rgb(var(--v-theme-warning)) 55%, rgb(var(--v-theme-on-surface))); }
.bad-text { color: color-mix(in srgb, rgb(var(--v-theme-error)) 55%, rgb(var(--v-theme-on-surface))); }
/* Every second row has a shade of its own, which hover stands out from. */
.zebra > tr:where(:nth-child(even)) { background: rgba(var(--v-theme-on-surface), 0.04); }
</style>
