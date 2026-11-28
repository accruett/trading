import { Sort } from '@angular/material/sort';

/** A row's value for a column, compared by sortRows. */
export type SortKey<T> = (row: T, column: string) => string | number;

/**
 * Rows ordered by a mat-sort state: by key(row, sort.active), ascending or
 * descending. No active column or direction leaves the order as it came.
 */
export function sortRows<T>(rows: readonly T[], sort: Sort, key: SortKey<T>): T[] {
  if (!sort.active || !sort.direction) {
    return [...rows];
  }
  const dir = sort.direction === 'asc' ? 1 : -1;
  return [...rows].sort((a, b) => {
    const x = key(a, sort.active);
    const y = key(b, sort.active);
    const c =
      typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y));
    return c * dir;
  });
}
