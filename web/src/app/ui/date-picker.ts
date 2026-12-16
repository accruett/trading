import { Injectable, Provider } from '@angular/core';
import {
  DateAdapter,
  MAT_DATE_FORMATS,
  MAT_DATE_LOCALE,
  MatDateFormats,
  NativeDateAdapter,
} from '@angular/material/core';

/** How the date and time pickers show values: "2 Dec 2026" and a 24-hour "14:30". */
const PICKER_FORMATS: MatDateFormats = {
  parse: { dateInput: null, timeInput: null },
  display: {
    dateInput: { day: 'numeric', month: 'short', year: 'numeric' },
    monthYearLabel: { month: 'short', year: 'numeric' },
    dateA11yLabel: { day: 'numeric', month: 'long', year: 'numeric' },
    monthYearA11yLabel: { month: 'long', year: 'numeric' },
    timeInput: { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
    timeOptionLabel: { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
  },
};

/** Reads a typed 05/12/2026 as 5 December; the native adapter reads it as 12 May. */
@Injectable()
export class DayFirstDateAdapter extends NativeDateAdapter {
  override parse(value: unknown, parseFormat?: unknown): Date | null {
    const m =
      typeof value === 'string' && /^\s*(\d{1,2})[/.-](\d{1,2})[/.-](\d{4})\s*$/.exec(value);
    if (!m) {
      return super.parse(value, parseFormat);
    }
    const [day, month, year] = [Number(m[1]), Number(m[2]), Number(m[3])];
    const d = new Date(year, month - 1, day);
    // 31/02 would roll over into March.
    return d.getMonth() === month - 1 && d.getDate() === day ? d : this.invalid();
  }
}

/** What a component using Material's date or time picker puts in its providers. */
export const DATE_PICKER_PROVIDERS: Provider[] = [
  { provide: DateAdapter, useClass: DayFirstDateAdapter },
  { provide: MAT_DATE_FORMATS, useValue: PICKER_FORMATS },
  { provide: MAT_DATE_LOCALE, useValue: 'en-GB' },
];

/** A picked date as "2026-12-02". Pickers work in local time, so its local fields are the day. */
export function toDay(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** "2026-12-02" as a picker's date: local midnight of that day. */
export function fromDay(day: string): Date {
  return new Date(`${day}T00:00`);
}
