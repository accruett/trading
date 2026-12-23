import { TestBed } from '@angular/core/testing';

import { UpToPicker, upTo } from './up-to-picker';

describe('UpToPicker', () => {
  it('ignores a half-typed time', () => {
    const fixture = TestBed.createComponent(UpToPicker);
    fixture.componentRef.setInput('day', new Date(2026, 10, 25));
    fixture.detectChanges();
    const input = (fixture.nativeElement as HTMLElement).querySelector<HTMLInputElement>(
      'input[name=time]',
    )!;
    const type = (text: string) => {
      input.value = text;
      input.dispatchEvent(new Event('input'));
    };
    type('1');
    expect(fixture.componentInstance.time()).toBeNull();
    type('14:30');
    expect(fixture.componentInstance.time()?.getHours()).toBe(14);
    expect(fixture.componentInstance.time()?.getMinutes()).toBe(30);
  });
});

describe('upTo', () => {
  it('is empty without a day', () => {
    expect(upTo(null, new Date(2026, 10, 25, 9, 5))).toBe('');
  });

  it('is the end of the day without a time', () => {
    expect(upTo(new Date(2026, 0, 2), null)).toBe('2026-01-02T23:59:59');
  });

  it('is the time on that day', () => {
    expect(upTo(new Date(2026, 0, 2), new Date(2026, 0, 2, 9, 5))).toBe('2026-01-02T09:05:00');
  });
});
