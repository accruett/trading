import { Component, model } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatDatepickerModule } from '@angular/material/datepicker';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatTimepickerModule } from '@angular/material/timepicker';

import { DATE_PICKER_PROVIDERS, toDay } from '../date-picker';

/**
 * The "Up to" filter: a day, a time on it, and a button back to the latest.
 * Its fields sit in the parent's filter row. upTo() turns the two into a query.
 */
@Component({
  selector: 'app-up-to-picker',
  imports: [
    MatButtonModule,
    MatDatepickerModule,
    MatFormFieldModule,
    MatInputModule,
    MatTimepickerModule,
  ],
  providers: DATE_PICKER_PROVIDERS,
  templateUrl: './up-to-picker.html',
  styleUrl: './up-to-picker.scss',
})
export class UpToPicker {
  /** Up to and including that day, or the latest without one. */
  readonly day = model<Date | null>(null);
  /** Up to that time on the day, read as IST; the end of the day without one. */
  readonly time = model<Date | null>(null);

  /** Skips the invalid dates the timepicker emits while a time is half typed. */
  protected setTime(t: Date | null): void {
    if (!t || !Number.isNaN(t.getTime())) {
      this.time.set(t);
    }
  }

  /** Back to the latest. */
  protected clear(): void {
    this.day.set(null);
    this.time.set(null);
  }
}

/**
 * The picked day and time as "2026-11-25T10:15:00" (IST, for istToRFC3339);
 * the day's last second without a time, '' without a day. The pickers' dates
 * are local, so their local fields are what was picked.
 */
export function upTo(day: Date | null, time: Date | null): string {
  if (!day) {
    return '';
  }
  const pad = (n: number) => String(n).padStart(2, '0');
  const clock = time
    ? [time.getHours(), time.getMinutes(), time.getSeconds()].map(pad).join(':')
    : '23:59:59';
  return `${toDay(day)}T${clock}`;
}
