import assert from 'node:assert/strict';
import { test } from 'node:test';
import { loadSettings } from '../page/src/settings.js';

const none = async () => { throw new Error('Settings not found for plugin: synology-hardware'); };

test('no saved file: the defaults', async () => {
  assert.deepEqual(await loadSettings(none), { bay_lights: true, locate_seconds: 30 });
});

test('a saved value stays, the rest is filled in', async () => {
  assert.deepEqual(await loadSettings(async () => ({ bay_lights: false })), { bay_lights: false, locate_seconds: 30 });
});

test('any other failure is told', async () => {
  await assert.rejects(loadSettings(async () => { throw new Error('Error reading settings: broken'); }), /broken/);
});
