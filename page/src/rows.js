// A press anywhere on a row is a press on its one button. Buttons, links and fields in the row keep
// their own press, and a press that ends a selection of text is not one.
const OWN = 'a, button, input, select, textarea, label, .v-selection-control';

const ownPress = (event) => Boolean(event.target.closest(OWN) || String(window.getSelection()));

// The button is marked data-row-main; one that is off stays off.
export function pressRow(event) {
  if (!ownPress(event)) event.currentTarget.querySelector('[data-row-main]')?.click();
}
