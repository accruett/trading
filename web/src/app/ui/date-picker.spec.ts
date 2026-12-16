import { TestBed } from '@angular/core/testing';
import { DateAdapter } from '@angular/material/core';

import { DATE_PICKER_PROVIDERS, fromDay, toDay } from './date-picker';

describe('date picker days', () => {
  it('writes the local day, padded', () => {
    expect(toDay(new Date(2026, 0, 2))).toBe('2026-01-02');
    expect(toDay(new Date(2026, 11, 31, 23, 59))).toBe('2026-12-31');
  });

  it('reads a day back as the same day', () => {
    expect(fromDay('2026-12-01')).toEqual(new Date(2026, 11, 1));
    expect(toDay(fromDay('2026-12-01'))).toBe('2026-12-01');
  });
});

describe('typed dates', () => {
  let adapter: DateAdapter<Date>;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: DATE_PICKER_PROVIDERS });
    adapter = TestBed.inject<DateAdapter<Date>>(DateAdapter);
  });

  it('reads numbers day first, and month names', () => {
    for (const text of ['05/12/2026', '5-12-2026', '5 Dec 2026']) {
      expect(adapter.parse(text, null)).toEqual(new Date(2026, 11, 5));
    }
    expect(adapter.parse('25/12/2026', null)).toEqual(new Date(2026, 11, 25));
  });

  it('refuses a day that does not exist', () => {
    for (const text of ['31/02/2026', '12/25/2026']) {
      expect(adapter.isValid(adapter.parse(text, null)!)).toBe(false);
    }
  });
});
