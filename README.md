# Synology Hardware for MOS

A plugin for [MOS](https://docs.mos-official.net/), the Modular Operating System for servers and homelabs, on a
Synology NAS (network-attached storage): the DS2415+, alone or with a DX1215 expansion unit. It shows which disk is
in which drive bay, finds a disk by the bay's LED (light-emitting diode), reads the expansion unit's fan state and
the board temperatures, and carries the Linux kernel driver (`synology_dx`) these need.

**Experimental.** See [Tested on real hardware](#tested-on-real-hardware) for what has and has not run on a unit.

## Install

Open Settings, System Configuration, MOS Hub Settings and add [mos-templates](https://github.com/luuvasara/mos-templates), the list of our plugins and app templates: `https://github.com/luuvasara/mos-templates`. Then install "Synology Hardware" from the hub.

## Use

- **Bays.** Every bay with its disk, serial number, MOS pool and slot, temperature and power state. The page follows
  changed and pulled disks by itself. The program sends no command to a disk for this: it reads what the kernel
  kept when it found the disk, and MOS supplies the power state and temperature.
- **Light column.** With the bay lights on, a bay with a disk is shown green and one without dark. These two are
  derived from the driver's setting and the disk that is seen, not read from the lamp, and are marked so.
- **Blink.** Flashes a bay's orange light for 30 seconds (1 to 300, under Settings) so that you find the tray. The plugin runs
  no service: if the program that times a blink is killed, the light stays on past its time until the page is
  opened again.
- **Bay lights.** On by default; off for a quiet room. Without the driver the DS2415+ bays stay dark.
- **Fans.** The fan state of the DX1215 is read, not set. The DS2415+ rear fans can be neither set nor read by
  this plugin. Neither this plugin nor MOS regulates the fans of these units.

Only administrators can use the page: MOS guards plugin commands that way.

## Tested on real hardware

A DS2415+ with a DX1215 running MOS, with an earlier build of this plugin:

- Blink on each of the 24 bays turned only the asked bay orange, and the light then went back. Judged from
  photographs. In both boxes the bay numbers run left to right, then down.
- With the program that times a 60 second blink killed, the light was still orange about 36 seconds later and the
  status still said it was blinking. After the 60 seconds, the next reading of the status put it out.
- The driver was already loaded by the unit's own start script. The plugin used it and left it loaded. Removing the
  package left it loaded and the unit's fan level unchanged.

- Two disks put to sleep stayed asleep through 36 readings of the status in three minutes.

Not tried there: a disk pulled and put back, whether a sleeping disk stays asleep while the page itself is open (it
also asks MOS for its disk data), and the plugin loading the driver itself.

PENDING-VERIFY: a disk pulled and put back.

## Which machines

The plugin drives a machine only when its firmware identity (DMI) is `Insyde` `MohonPeak`, the one a DS2415+
reports, and its SATA controllers are those of a DS2415+. Anywhere else the page says why and nothing is loaded or
written. A kernel started without the firmware's EFI tables gives no identity on a DS2415+; the plugin then does
nothing either. MOS must already start on the unit; this plugin does not help with that.

## The driver and MOS updates

`synology_dx` is not part of the MOS kernel and fits exactly one kernel release. The plugin carries one build for
each kernel listed in [driver/kernels](driver/kernels) and loads the one that matches, at installation and at every
start. It loads only on a DS2415+ with an expansion unit switched on.

After a MOS update to a kernel that is not listed, no driver is loaded and nothing is written to the hardware: the
DS2415+ bay lights stay dark, the expansion unit's fan state is not shown, and the fans run as the hardware runs
them. MOS shows a warning before the restart and at every start. A plugin update with a build for that kernel
restores the functions.

## Limits

| | |
|---|---|
| Other models, ex. DS415+, DS1815+, DX513 | not known: nothing is driven |
| Fan control | none; fans are never set |
| DS2415+ rear fans | can be neither set nor read by this plugin |
| Fan speeds | the fans have no speed reading |
| Status LEDs, buzzer, network MAC addresses | not handled |
| DS2415+ without an expansion unit | bays and disks are shown, its bay lights are not driven |

## Uninstall

Remove it on the Plugins page. Blinking stops and the driver is unloaded if this plugin loaded it. A driver loaded
by something else is used and left loaded.

## Build and test

`./test.sh` runs the tests and `./build.sh` builds the package, both in containers. The same commit gives the same
package.

## Licence

GPL-2.0. See [LICENSE](LICENSE). The driver in [driver/src](driver/src) is that of
[unraid-synology-expansion](https://github.com/luuvasara/unraid-synology-expansion) at commit `0507a0b`, unchanged.
Not made or endorsed by Synology.
