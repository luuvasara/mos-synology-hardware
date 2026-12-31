// The saved settings over the defaults. MOS has a file only once something was saved, and answers
// "Settings not found" until then.
export async function loadSettings(get) {
  let saved = {};
  try {
    saved = await get();
  } catch (e) {
    if (!e.message.startsWith('Settings not found')) throw e;
  }
  return { ...saved, bay_lights: saved.bay_lights ?? true, locate_seconds: saved.locate_seconds || 30 };
}
