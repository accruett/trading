/**
 * Whether a click on a table row is meant for the row: not for a link or
 * button in it, and not the end of selecting its text.
 */
export function isRowClick(e: Event): boolean {
  const onControl = (e.target as Element).closest('a, button') !== null;
  return !onControl && !window.getSelection()?.toString();
}
