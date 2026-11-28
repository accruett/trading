import { sortRows } from './sort';

describe('sortRows', () => {
  const rows = [
    { name: 'b', n: 10 },
    { name: 'a', n: 9 },
    { name: 'c', n: 100 },
  ];
  const key = (r: (typeof rows)[number], col: string) => (col === 'n' ? r.n : r.name);

  it('sorts numbers as numbers, not text', () => {
    expect(sortRows(rows, { active: 'n', direction: 'asc' }, key).map((r) => r.n)).toEqual([
      9, 10, 100,
    ]);
    expect(sortRows(rows, { active: 'n', direction: 'desc' }, key).map((r) => r.n)).toEqual([
      100, 10, 9,
    ]);
  });

  it('sorts text', () => {
    expect(sortRows(rows, { active: 'name', direction: 'asc' }, key).map((r) => r.name)).toEqual([
      'a',
      'b',
      'c',
    ]);
  });

  it('keeps the incoming order with no sort, and never mutates the input', () => {
    expect(sortRows(rows, { active: 'n', direction: '' }, key)).toEqual(rows);
    sortRows(rows, { active: 'n', direction: 'asc' }, key);
    expect(rows.map((r) => r.name)).toEqual(['b', 'a', 'c']);
  });
});
