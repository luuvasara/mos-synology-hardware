# Changelog

## 2027.101.1

- Your settings stay when the plugin is installed over itself: the package no longer brings a settings file, the defaults are in the program.
- The plugin writes down which bay each disk is in, at start and when disks come and go, so that MOS's Disks and
  Pools pages and its dashboard can show the bay beside each disk ("DS 3", "DX 3"). That needs a MOS that reads it; on
  released MOS nothing changes.

## 2026.1231.2

- The Plugins page shows the plugin's picture, the one the hub shows, instead of a one-colour symbol.

## 2026.1231.1

- A press anywhere on a bay's row blinks its light, as its Blink button does.
- Every second row of the tables is lightly shaded.
- "Not known", "FAILED" and the other warnings are easier to read, in light and dark.

## 2026.1230.1

- A driver build for MOS kernel 6.18.71-mos, next to the one for 6.18.66-mos, so the bay lights and the expansion
  unit's readings keep working after that kernel update, and after going back. Install this version before the update.

## 2026.1229.1

- An empty bay is shown dark, and light states that the plugin works out itself are marked as such.
- Rear fans of the expansion unit can be neither set nor read, and the page says so.
- Help buttons work with the keyboard.
