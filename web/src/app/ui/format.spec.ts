import {
  formatAge,
  formatCount,
  formatDateTimeIST,
  formatLogTimeIST,
  formatPaise,
  formatTimeIST,
} from './format';

describe('format', () => {
  it('shows paise as rupees with Indian grouping', () => {
    expect(formatPaise(245012345)).toBe('24,50,123.45');
    expect(formatPaise(5)).toBe('0.05');
  });

  it('groups counts the Indian way', () => {
    expect(formatCount(1284330)).toBe('12,84,330');
  });

  it('shows times in IST whatever the machine zone', () => {
    expect(formatTimeIST('2026-11-28T06:12:07Z')).toBe('11:42:07 IST');
    expect(formatDateTimeIST('2026-11-28T00:30:00Z')).toBe('28 Nov, 06:00 IST');
    expect(formatLogTimeIST('2026-11-28T06:12:07.045Z')).toBe('28 Nov, 11:42:07.045');
  });

  it('shows ages in the largest whole unit', () => {
    const now = Date.parse('2026-11-28T06:00:00Z');
    const ago = (s: number) => formatAge(new Date(now - s * 1000).toISOString(), now);
    expect(ago(0.4)).toBe('0.4 s');
    expect(ago(42)).toBe('42 s');
    expect(ago(300)).toBe('5 m');
    expect(ago(3 * 3600)).toBe('3 h');
    expect(ago(2 * 86400)).toBe('2 d');
    expect(ago(-5)).toBe('0.0 s'); // clock skew: never negative
  });
});
